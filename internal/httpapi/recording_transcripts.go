// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// Run one local decoder at a time. Never retain audio, a session cookie, or
// provider output in the queue. A restart requires an explicit new request.
type recordingQueue struct {
	mu      sync.Mutex
	running bool
	items   []*recordingTask
}

type recordingTask struct {
	owner   string
	cancel  context.CancelFunc
	Call    string `json:"call"`
	Segment string `json:"segment"`
	Line    string `json:"line"`
	Stage   string `json:"stage"`
	At      int64  `json:"at"`
}

type recordingNote struct {
	hubNote
	Line  string   `json:"line"`
	Times []string `json:"times,omitempty"`
}

type recordingBoard struct {
	Ready bool            `json:"ready"`
	Lines []string        `json:"lines"`
	Jobs  []recordingTask `json:"jobs"`
	Notes []recordingNote `json:"notes"`
}

type recordingSources interface {
	callLineRepository
	RecordingSegment(context.Context, string, string) (store.RecordingSegment, error)
	Users(context.Context) ([]store.User, error)
}

func (api *API) transcriptPath(owner string) string {
	dir, ok := api.homeSIMDataDirectory()
	if !ok || owner == "" {
		return ""
	}
	return filepath.Join(dir, "recording-notes", fmt.Sprintf("%x.json", sha256.Sum256([]byte(owner))))
}

// All reads and writes use voiceQueue.mu. Account-bound associated data
// prevents one account's encrypted file being opened as another's.
func (api *API) readTranscripts(owner string) ([]recordingNote, error) {
	path := api.transcriptPath(owner)
	if path == "" || api.settingsSecrets == nil {
		return nil, errors.New("storage unavailable")
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var notes []recordingNote
	err = api.aiOpen("recording-notes/"+owner, data, &notes)
	return notes, err
}

func (api *API) writeTranscripts(owner string, notes []recordingNote) error {
	path := api.transcriptPath(owner)
	if path == "" {
		return errors.New("storage unavailable")
	}
	if len(notes) == 0 {
		if err := os.Remove(path); !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := api.aiSeal("recording-notes/"+owner, notes[:min(30, len(notes))])
	if err != nil {
		return err
	}
	return writeHomeSIMJSON(path, json.RawMessage(data))
}

func (api *API) clearRecordingAI(owner, line string) error {
	return api.removeRecordingAI(owner, line, "", "")
}

func (api *API) removeRecordingAI(owner, line, call, segment string) error {
	q := &api.voiceQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	matches := func(l, c, s string) bool {
		return (line == "" || line == l) && (call == "" || call == c && segment == s)
	}
	q.items = slices.DeleteFunc(q.items, func(j *recordingTask) bool {
		if j.owner != owner || !matches(j.Line, j.Call, j.Segment) {
			return false
		}
		if j.cancel != nil {
			j.cancel()
		}
		return true
	})
	path := api.transcriptPath(owner)
	if path == "" {
		return nil
	}
	if line == "" && call == "" {
		return api.writeTranscripts(owner, nil)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	notes, err := api.readTranscripts(owner)
	if err != nil {
		return err
	}
	keep := slices.DeleteFunc(notes, func(n recordingNote) bool { return matches(n.Line, n.Call, n.Segment) })
	if len(keep) == len(notes) {
		return nil
	}
	return api.writeTranscripts(owner, keep)
}

func (api *API) transcriptLine(ctx context.Context, call, segment string) string {
	p, ok := auth.PrincipalFromContext(ctx)
	src, has := api.repository.(recordingSources)
	if !ok || !has || ctx.Err() != nil {
		return ""
	}
	line, err := src.CallLineID(ctx, call)
	if err != nil || line == "" || !p.CanAccessLine(line) {
		return ""
	}
	seg, err := src.RecordingSegment(ctx, call, segment)
	if err != nil || seg.CallID != call || seg.ID != segment || seg.Status != store.RecordingSegmentReady {
		return ""
	}
	return line
}

func (api *API) recordingBoardFor(ctx context.Context, p auth.Principal) (recordingBoard, error) {
	var out recordingBoard
	if api.transcriptPath(p.UserID) == "" || api.settingsSecrets == nil {
		return out, nil
	}
	out.Ready = localRecordingBase() != "" && api.recordings != nil
	q := &api.voiceQueue
	q.mu.Lock()
	notes, err := api.readTranscripts(p.UserID)
	var jobs []recordingTask
	for _, j := range q.items {
		if j.owner == p.UserID {
			jobs = append(jobs, *j)
		}
	}
	q.mu.Unlock()
	if err != nil {
		return out, err
	}
	// Never hold the queue lock while consulting the AI consent store.
	var prefs aiPreferences
	if _, err = api.aiLoad(ctx, p.UserID, &prefs); err != nil {
		return out, err
	}
	for _, line := range prefs.Lines {
		if line != "" && p.CanAccessLine(line) {
			out.Lines = append(out.Lines, line)
		}
	}
	for _, j := range jobs {
		if slices.Contains(out.Lines, j.Line) && api.transcriptLine(ctx, j.Call, j.Segment) == j.Line {
			out.Jobs = append(out.Jobs, j)
		}
	}
	for _, n := range notes {
		if slices.Contains(out.Lines, n.Line) && api.transcriptLine(ctx, n.Call, n.Segment) == n.Line {
			out.Notes = append(out.Notes, n)
		}
	}
	return out, nil
}

func (api *API) recordingTranscripts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || isMobileRequest(r) || !secureManagementRequest(r) {
		writeError(w, 403, "permission_denied", "Web account required", "")
		return
	}
	var req struct {
		Action    string `json:"action"`
		Call      string `json:"call"`
		Segment   string `json:"segment"`
		LocalOnly bool   `json:"local_only"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Action == "list" {
		board, err := api.recordingBoardFor(ctx, p)
		if err != nil {
			writeError(w, 503, "storage_failed", "Transcript storage unavailable", "")
			return
		}
		writeJSON(w, 200, board)
		return
	}
	if !validRecordingPathID(req.Call) || !validRecordingPathID(req.Segment) {
		writeError(w, 400, "invalid_argument", "Invalid recording", "")
		return
	}
	if req.Action == "delete" {
		if err := api.removeRecordingAI(p.UserID, "", req.Call, req.Segment); err != nil {
			writeError(w, 503, "storage_failed", "Transcript storage unavailable", "")
			return
		}
		writeJSON(w, 200, struct{}{})
		return
	}
	if req.Action != "queue" || !req.LocalOnly {
		writeError(w, 400, "invalid_argument", "Explicit local request required", "")
		return
	}
	line := api.transcriptLine(ctx, req.Call, req.Segment)
	if line == "" || !api.allowLocalAI(ctx, line) {
		writeError(w, 404, "not_found", "Recording unavailable", "")
		return
	}
	if localRecordingBase() == "" || api.recordings == nil || api.settingsSecrets == nil || api.transcriptPath(p.UserID) == "" {
		writeError(w, 409, "not_configured", "Local transcription unavailable", "")
		return
	}
	if !api.enqueueRecording(recordingTask{owner: p.UserID, Call: req.Call, Segment: req.Segment, Line: line, Stage: "queued", At: time.Now().UnixMilli()}) {
		writeError(w, 429, "queue_full", "Recording queue is full", "")
		return
	}
	writeJSON(w, 200, struct{}{})
}

func (api *API) enqueueRecording(job recordingTask) bool {
	q := &api.voiceQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	active, own := 0, 0
	for _, j := range q.items {
		if j.Stage == "failed" {
			continue
		}
		active++
		if j.owner == job.owner {
			own++
			if j.Call == job.Call && j.Segment == job.Segment {
				return true
			}
		}
	}
	if active >= 24 || own >= 8 {
		return false
	}
	q.items = slices.DeleteFunc(q.items, func(j *recordingTask) bool {
		return j.owner == job.owner && j.Call == job.Call && j.Segment == job.Segment
	})
	q.items = append(q.items, &job)
	if !q.running {
		q.running = true
		go api.runRecordingQueue()
	}
	return true
}

func (api *API) runRecordingQueue() {
	q := &api.voiceQueue
	for {
		q.mu.Lock()
		idx := slices.IndexFunc(q.items, func(j *recordingTask) bool { return j.Stage == "queued" })
		if idx < 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		j := q.items[idx]
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		j.cancel = cancel
		j.Stage = "reading"
		q.mu.Unlock()
		note := api.processRecording(ctx, j)
		q.mu.Lock()
		if slices.Contains(q.items, j) {
			saved := false
			if note != nil && ctx.Err() == nil {
				if notes, err := api.readTranscripts(j.owner); err == nil {
					notes = slices.DeleteFunc(notes, func(n recordingNote) bool { return n.Call == j.Call && n.Segment == j.Segment })
					saved = api.writeTranscripts(j.owner, append([]recordingNote{*note}, notes...)) == nil
				}
			}
			if saved {
				q.items = slices.DeleteFunc(q.items, func(t *recordingTask) bool { return t == j })
			} else {
				j.Stage = "failed"
				j.cancel = nil
				if len(q.items) > 48 {
					q.items = q.items[1:]
				}
			}
		}
		cancel()
		q.mu.Unlock()
	}
}

func (api *API) recordingAllowed(ctx context.Context, j *recordingTask) bool {
	src, ok := api.repository.(recordingSources)
	if !ok || ctx.Err() != nil {
		return false
	}
	users, err := src.Users(ctx)
	if err != nil {
		return false
	}
	for _, u := range users {
		if u.ID == j.owner && u.Enabled {
			p := auth.Principal{UserID: u.ID, Role: u.Role, AllowedLineIDs: u.LineIDs, LinePermissions: u.LinePermissions}
			if !p.Allows(j.Line, auth.Recordings) {
				return false
			}
			ctx = auth.ContextWithPrincipal(ctx, p.For(auth.Recordings))
			return api.transcriptLine(ctx, j.Call, j.Segment) == j.Line && api.allowLocalAI(ctx, j.Line)
		}
	}
	return false
}

func (api *API) processRecording(ctx context.Context, j *recordingTask) *recordingNote {
	if !api.recordingAllowed(ctx, j) {
		return nil
	}
	d, err := api.recordings.Download(ctx, j.Call, j.Segment)
	if err != nil {
		return nil
	}
	defer d.File.Close()
	if d.Segment.ID != j.Segment || d.Segment.CallID != j.Call || d.Segment.SizeBytes > 24<<20 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(d.File, (24<<20)+1))
	if err != nil || len(data) > 24<<20 || !api.recordingAllowed(ctx, j) {
		return nil
	}
	stage := func(name string) { api.voiceQueue.mu.Lock(); j.Stage = name; api.voiceQueue.mu.Unlock() }
	stage("recognizing")
	n, err := analyzeRecording(ctx, j.Call, "录音", "recording.ogg", data, true)
	if err != nil {
		return nil
	}
	stage("saving")
	if !api.recordingAllowed(ctx, j) {
		return nil
	}
	n.Segment = j.Segment
	if last := len(n.Cues) - 1; last >= 0 && d.Segment.DurationMS > 0 && n.Cues[last].End > float64(d.Segment.DurationMS)/1000+0.5 {
		n.Cues = nil
	}
	var times []string
	n.Summary, times = recordingBrief(n.Transcript)
	return &recordingNote{hubNote: n, Line: j.Line, Times: times}
}

// Preserve the actual wording. Relative dates are evidence, not deadlines.
var recordingTimes = regexp.MustCompile(`(?:今天|明天|后天|今晚|明早|下周[一二三四五六日天]?|(?:周|星期)[一二三四五六日天]|[0-9]{1,2}月[0-9]{1,2}[日号])?(?:凌晨|早上|上午|中午|下午|晚上)?(?:[0-9一二三四五六七八九十两]{1,3}点(?:半|[0-9一二三四五六七八九十]{1,3}分)?|[0-9]{1,2}[:：][0-9]{2})|今天|明天|后天|今晚|明早|下周[一二三四五六日天]?|(?:周|星期)[一二三四五六日天]|[0-9]{1,2}月[0-9]{1,2}[日号]|(?i:\b(?:today|tomorrow|tonight|next (?:week|monday|tuesday|wednesday|thursday|friday|saturday|sunday)|[0-9]{1,2} *(?:am|pm))\b)`)

func recordingBrief(text string) (string, []string) {
	var purpose string
	var times []string
	for _, s := range sentences(text) {
		s = strings.TrimSpace(s)
		if s == "" || sensitiveVoice.MatchString(s) {
			continue
		}
		if purpose == "" && s != "你好" && s != "您好" && s != "喂" {
			purpose = safeBrief(s)
		}
		for _, v := range recordingTimes.FindAllString(s, 6) {
			if len(times) < 6 && !slices.Contains(times, v) {
				times = append(times, v)
			}
		}
	}
	return purpose, times
}
