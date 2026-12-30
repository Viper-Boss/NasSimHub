// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/recording"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type transcriptRepo struct {
	*fakeRepository
	aiStore
	settings map[string]store.AIRecord
	user     store.User
	revoked  atomic.Bool
	deleted  atomic.Bool
}

func (r *transcriptRepo) AIRead(_ context.Context, user string) (store.AIRecord, error) {
	return r.settings[user], nil
}
func (r *transcriptRepo) Users(context.Context) ([]store.User, error) {
	u := r.user
	if r.revoked.Load() {
		u.LineIDs = nil
	}
	return []store.User{u}, nil
}
func (r *transcriptRepo) RecordingSegment(_ context.Context, c, s string) (store.RecordingSegment, error) {
	if r.deleted.Load() || c != "call-1" || s != "a" && s != "b" {
		return store.RecordingSegment{}, store.ErrRecordingNotFound
	}
	return store.RecordingSegment{ID: s, CallID: c, Status: store.RecordingSegmentReady, SizeBytes: 128, DurationMS: 5000}, nil
}

type transcriptService struct {
	RecordingService
	repo *transcriptRepo
}

func (s transcriptService) Download(ctx context.Context, c, id string) (recording.Download, error) {
	seg, e := s.repo.RecordingSegment(ctx, c, id)
	return recording.Download{Segment: seg, File: recordingReadSeekCloser{Reader: bytes.NewReader(bytes.Repeat([]byte(id), 128))}}, e
}

func transcriptFixture(t *testing.T, handler http.HandlerFunc) (*API, *transcriptRepo, auth.Principal) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	t.Setenv("NASSIMHUB_LOCAL_ASR_URL", srv.URL+"/v1")
	t.Setenv("NASSIMHUB_AI_BASE_URL", "https://example.invalid/v1")
	t.Setenv("NASSIMHUB_AI_KEY", "must-stay-private")
	t.Setenv("NASSIMHUB_AI_ASR_FORMAT", "verbose_json")
	api, _, _, p := scheduledSMSTestAPI(t)
	repo := &transcriptRepo{fakeRepository: &fakeRepository{callLineID: "line1"}, settings: map[string]store.AIRecord{}, user: store.User{ID: p.UserID, Role: p.Role, LineIDs: p.AllowedLineIDs, Enabled: true}}
	api.repository = repo
	api.recordings = transcriptService{repo: repo}
	for _, id := range []string{p.UserID, "other"} {
		b, err := api.aiSeal("settings/"+id, aiPreferences{Lines: []string{"line1"}})
		if err != nil {
			t.Fatal(err)
		}
		repo.settings[id] = store.AIRecord{Version: "v1", Sealed: b}
	}
	return api, repo, p
}

func transcriptAction(t *testing.T, api *API, p auth.Principal, action, segment string, status int) recordingBoard {
	t.Helper()
	data, _ := json.Marshal(map[string]any{"action": action, "call": "call-1", "segment": segment, "local_only": true})
	req := httptest.NewRequest(http.MethodPost, "https://localhost/api/v1/recordings/transcripts", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), p))
	res := httptest.NewRecorder()
	api.recordingTranscripts(res, req)
	if res.Code != status || !strings.Contains(res.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("%d want %d: %s", res.Code, status, res.Body)
	}
	var b recordingBoard
	if err := json.Unmarshal(res.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func waitRecordingIdle(t *testing.T, api *API) {
	t.Helper()
	for stop := time.Now().Add(5 * time.Second); time.Now().Before(stop); time.Sleep(5 * time.Millisecond) {
		api.voiceQueue.mu.Lock()
		done := !api.voiceQueue.running
		api.voiceQueue.mu.Unlock()
		if done {
			return
		}
	}
	t.Fatal("queue did not drain")
}

func TestRecordingQueueLocalWhisperAndAccountScope(t *testing.T) {
	var requests atomic.Int32
	api, repo, p := transcriptFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		if r.URL.Path != "/v1/audio/transcriptions" || header.Filename != "recording.ogg" || r.Header.Get("Authorization") != "" || r.FormValue("response_format") != "verbose_json" || r.FormValue("timestamp_granularities[]") != "segment" || len(r.MultipartForm.Value) != 3 {
			t.Error("unexpected metadata or endpoint")
		}
		io.WriteString(w, `{"text":"您好。商量交货。请明天下午三点回电。验证码 123456。","segments":[{"start":0.2,"end":3.1,"text":"商量交货"}]}`)
	})
	transcriptAction(t, api, auth.Principal{}, "queue", "a", 403)
	hidden := p
	hidden.AllowedLineIDs = nil
	transcriptAction(t, api, hidden, "queue", "a", 404)
	missing := p
	missing.UserID = "disabled"
	transcriptAction(t, api, missing, "queue", "a", 404)
	transcriptAction(t, api, p, "queue", "wrong", 404)
	transcriptAction(t, api, p, "queue", "a", 200)
	waitRecordingIdle(t, api)
	b := transcriptAction(t, api, p, "list", "", 200)
	if requests.Load() != 1 || len(b.Notes) != 1 || len(b.Jobs) != 0 {
		t.Fatalf("unexpected jobs %+v", b)
	}
	n := b.Notes[0]
	if n.Summary != "商量交货" || len(n.Times) != 1 || n.Times[0] != "明天下午三点" || len(n.Tasks) != 1 || len(n.Cues) != 1 || n.Cues[0].Start != 0.2 || !n.Local {
		t.Fatalf("unexpected brief %+v", n)
	}
	if raw, e := os.ReadFile(api.transcriptPath(p.UserID)); e != nil || bytes.Contains(raw, []byte("商量交货")) {
		t.Fatal("not encrypted")
	}
	other := p
	other.UserID = "other"
	for _, actor := range []auth.Principal{other, hidden} {
		if len(transcriptAction(t, api, actor, "list", "", 200).Notes) != 0 {
			t.Fatal("transcript disclosed")
		}
	}
	repo.deleted.Store(true)
	if len(transcriptAction(t, api, p, "list", "", 200).Notes) != 0 {
		t.Fatal("deleted source visible")
	}
	transcriptAction(t, api, other, "delete", "a", 200)
	repo.deleted.Store(false)
	if len(transcriptAction(t, api, p, "list", "", 200).Notes) != 1 {
		t.Fatal("other user removed source")
	}
	if err := api.clearRecordingAI(p.UserID, "line1"); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat(api.transcriptPath(p.UserID)); !os.IsNotExist(e) {
		t.Fatal("revocation kept transcript")
	}
}

func TestRecordingQueueDedupRetryAndPendingRevocation(t *testing.T) {
	var requests atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	api, repo, p := transcriptFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-time.After(5 * time.Second):
			}
			http.Error(w, "private provider details", 503)
			return
		}
		io.WriteString(w, `{"text":"请回电","segments":[{"start":0,"end":999,"text":"请回电"}]}`)
	})
	transcriptAction(t, api, p, "queue", "a", 200)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("not started")
	}
	transcriptAction(t, api, p, "queue", "a", 200)
	transcriptAction(t, api, p, "queue", "b", 200)
	b := transcriptAction(t, api, p, "list", "", 200)
	if len(b.Jobs) != 2 || b.Jobs[0].Stage != "recognizing" || b.Jobs[1].Stage != "queued" {
		t.Fatal("duplicate or missing job", b.Jobs)
	}
	repo.revoked.Store(true)
	close(release)
	waitRecordingIdle(t, api)
	if requests.Load() != 1 {
		t.Fatal("processed queued audio after revocation")
	}
	repo.revoked.Store(false)
	b = transcriptAction(t, api, p, "list", "", 200)
	if len(b.Jobs) != 2 || b.Jobs[0].Stage != "failed" || len(b.Notes) != 0 {
		t.Fatal("failed status missing")
	}
	transcriptAction(t, api, p, "queue", "a", 200)
	waitRecordingIdle(t, api)
	b = transcriptAction(t, api, p, "list", "", 200)
	if requests.Load() != 2 || len(b.Notes) != 1 || len(b.Notes[0].Cues) != 0 || len(b.Jobs) != 1 {
		t.Fatal("retry or timing validation failed")
	}
	transcriptAction(t, api, p, "delete", "a", 200)
	if len(transcriptAction(t, api, p, "list", "", 200).Notes) != 0 {
		t.Fatal("failed to delete")
	}
}

func TestRecordingQueueCancelBeforeResult(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	api, _, p := transcriptFixture(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
		io.WriteString(w, `{"text":"should not return"}`)
	})
	transcriptAction(t, api, p, "queue", "a", 200)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("not started")
	}
	if err := api.clearRecordingAI(p.UserID, ""); err != nil {
		t.Fatal(err)
	}
	close(release)
	waitRecordingIdle(t, api)
	b := transcriptAction(t, api, p, "list", "", 200)
	if len(b.Jobs)+len(b.Notes) != 0 {
		t.Fatal("late result survived cancellation")
	}
	w := httptest.NewRecorder()
	api.hubAssistantAction(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 410 {
		t.Fatal("legacy upload still enabled")
	}
}
