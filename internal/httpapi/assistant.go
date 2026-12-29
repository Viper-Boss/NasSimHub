// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type assistantRuntime struct {
	mu        sync.Mutex
	nextProbe time.Time
	running   map[string]map[string]context.CancelFunc
}
type aiStore interface {
	AIRead(context.Context, string) (store.AIRecord, error)
	AIWrite(context.Context, string, string, string, []byte) error
	AIReserve(context.Context, string, string, string, string, int) error
	AIReport(context.Context, time.Time, time.Time) ([]store.AIStats, error)
	AISaveReport(context.Context, string, string, string, []byte) error
	AIReportUsers(context.Context) ([]string, error)
	Users(context.Context) ([]store.User, error)
}
type aiPreferences struct {
	Since      int64    `json:"since,omitempty"`
	Lines      []string `json:"lines"`
	External   bool     `json:"external"`
	Provider   string   `json:"provider"`
	Enabled    bool     `json:"report"`
	At         string   `json:"at"`
	QuietStart string   `json:"quiet_start"`
	QuietEnd   string   `json:"quiet_end"`
	Zone       string   `json:"zone"`
}
type aiProvider struct {
	Base  string `json:"base"`
	Model string `json:"model"`
	Key   string `json:"key,omitempty"`
	Limit int    `json:"limit"`
}
type aiRequest struct {
	Action          string        `json:"action"`
	Version         string        `json:"version"`
	ProviderVersion string        `json:"provider_version"`
	Preferences     aiPreferences `json:"preferences"`
	Service         aiProvider    `json:"service"`
	Forget          bool          `json:"forget"`
	Line            string        `json:"line"`
	Text            string        `json:"text"`
	Kind            string        `json:"kind"`
	Target          string        `json:"target"`
	Note            string        `json:"note"`
	Confirm         bool          `json:"confirm"`
}

var errAIDenied = errors.New("AI action unavailable")

func (api *API) aiSeal(scope string, data any) ([]byte, error) {
	if api.settingsSecrets == nil {
		return nil, errAIDenied
	}
	b, e := json.Marshal(data)
	if e != nil {
		return nil, e
	}
	n, c, e := api.settingsSecrets.Seal(b, []byte("assistant/v1/"+scope))
	if e != nil {
		return nil, e
	}
	return json.Marshal(hubEnvelope{Nonce: n, Payload: c})
}
func (api *API) aiOpen(scope string, data []byte, dest any) error {
	var sealed hubEnvelope
	if api.settingsSecrets == nil || json.Unmarshal(data, &sealed) != nil {
		return errAIDenied
	}
	raw, e := api.settingsSecrets.Open(sealed.Nonce, sealed.Payload, []byte("assistant/v1/"+scope))
	if e != nil {
		return errAIDenied
	}
	return json.Unmarshal(raw, dest)
}
func (api *API) aiLoad(ctx context.Context, user string, dest any) (store.AIRecord, error) {
	repo, ok := api.repository.(aiStore)
	if !ok || api.settingsSecrets == nil {
		return store.AIRecord{}, errAIDenied
	}
	row, e := repo.AIRead(ctx, user)
	if e == nil && row.Version != "" {
		e = api.aiOpen("settings/"+user, row.Sealed, dest)
	}
	return row, e
}
func (api *API) allowLocalAI(ctx context.Context, line string) bool {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.CanAccessLine(line) || line == "" {
		return false
	}
	var pref aiPreferences
	_, e := api.aiLoad(ctx, p.UserID, &pref)
	return e == nil && slices.Contains(pref.Lines, line)
}
func (api *API) cancelAI(user string) {
	s := &api.assistant
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, entries := range s.running {
		if user == "" || user == id {
			for _, cancel := range entries {
				cancel()
			}
		}
	}
}
func (api *API) startAI(ctx context.Context, user string) (context.Context, func(), bool) {
	s := &api.assistant
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.running[user]) >= 2 {
		return nil, nil, false
	}
	if s.running == nil {
		s.running = map[string]map[string]context.CancelFunc{}
	}
	if s.running[user] == nil {
		s.running[user] = map[string]context.CancelFunc{}
	}
	id := rand.Text()
	child, cancel := context.WithTimeout(ctx, time.Minute)
	s.running[user][id] = cancel
	return child, func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.running[user], id)
		if len(s.running[user]) == 0 {
			delete(s.running, user)
		}
	}, true
}
func defaultAI() aiPreferences {
	return aiPreferences{Lines: []string{}, At: "19:00", QuietStart: "22:00", QuietEnd: "07:00", Zone: "Asia/Shanghai"}
}
func (api *API) assistantRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	p, ok := auth.PrincipalFromContext(ctx)
	reject := func(code int, reason string) { writeError(w, code, reason, "Assistant request declined", "") }
	if !ok || isMobileRequest(r) || !secureManagementRequest(r) {
		reject(403, "permission_denied")
		return
	}
	var in aiRequest
	if !decodeJSONBodyWithLimit(w, r, &in, 80<<10) {
		return
	}
	repo, ok := api.repository.(aiStore)
	if !ok || api.settingsSecrets == nil {
		reject(503, "not_ready")
		return
	}
	prefs := defaultAI()
	a, e := api.aiLoad(ctx, p.UserID, &prefs)
	svc := aiProvider{Limit: 30}
	provider, err := api.aiLoad(ctx, "", &svc)
	if e != nil || err != nil {
		reject(503, "not_ready")
		return
	}
	now := time.Now()
	local := aiLoopback(svc.Base)
	previousLines := slices.Clone(prefs.Lines)
	prefs.Lines = slices.DeleteFunc(prefs.Lines, func(line string) bool { return !p.CanAccessLine(line) })
	if prefs.Provider != provider.Version || local {
		prefs.External = false
	}
	save := func(user, rev string, x any) bool {
		sealed, e := api.aiSeal("settings/"+user, x)
		if e != nil || repo.AIWrite(ctx, user, rev, rand.Text(), sealed) != nil {
			reject(409, "settings_changed")
			return false
		}
		api.cancelAI(user)
		return true
	}
	switch in.Action {
	case "read":
		if a.Day != now.UTC().Format(time.DateOnly) {
			a.Used = 0
		}
		has := svc.Key != ""
		svc.Key = ""
		writeJSON(w, 200, map[string]any{"version": a.Version, "preferences": prefs, "provider_version": provider.Version, "service": svc, "key_set": has, "local": local, "used": a.Used, "asr": localRecordingBase() != "", "last": api.visibleReport(p, prefs, a)})
		return
	case "provider":
		if !p.IsAdmin() {
			reject(403, "permission_denied")
			return
		}
		next := in.Service
		next.Base = strings.TrimRight(strings.TrimSpace(next.Base), "/")
		if next.Key == "" && !in.Forget && next.Base == svc.Base {
			next.Key = svc.Key
		}
		if in.Forget {
			next.Key = ""
		}
		if !validAIProvider(next) {
			reject(400, "invalid_provider")
			return
		}
		if !save("", in.ProviderVersion, next) {
			return
		}
	case "save", "delete":
		next := in.Preferences
		if in.Action == "delete" {
			next = defaultAI()
		}
		if !validAISchedule(next) || len(next.Lines) > 128 {
			reject(400, "invalid_schedule")
			return
		}
		seen := map[string]bool{}
		for _, line := range next.Lines {
			if line == "" || !p.CanAccessLine(line) || seen[line] {
				reject(403, "permission_denied")
				return
			}
			seen[line] = true
		}
		if next.External && (local || provider.Version == "" || in.ProviderVersion != provider.Version || !in.Confirm) {
			reject(409, "consent_required")
			return
		}
		next.Provider = provider.Version
		next.Since = 0
		if next.Enabled {
			next.Since = now.Truncate(time.Minute).UnixMilli()
		}
		if !save(p.UserID, in.Version, next) {
			return
		}
		if in.Action == "delete" || len(next.Lines) == 0 {
			if errors.Join(api.clearRecordingAI(p.UserID, ""), api.clearAssistantNotes(p.UserID, "")) != nil {
				reject(503, "cleanup_failed")
				return
			}
		} else {
			for _, old := range previousLines {
				if !seen[old] && errors.Join(api.clearRecordingAI(p.UserID, old), api.clearAssistantNotes(p.UserID, old)) != nil {
					reject(503, "cleanup_failed")
					return
				}
			}
		}
	case "report":
		if len(prefs.Lines) == 0 {
			reject(403, "permission_denied")
			return
		}
		report, e := api.makeAIReport(ctx, p, prefs, now)
		if e != nil {
			reject(503, "report_failed")
			return
		}
		writeJSON(w, 200, report)
		return
	case "test", "translate", "transcribe":
		if in.Action == "test" && !p.IsAdmin() {
			reject(403, "permission_denied")
			return
		}
		if in.Action != "test" && (!slices.Contains(prefs.Lines, in.Line) || in.Version != a.Version) {
			reject(403, "permission_denied")
			return
		}
		required := auth.Recordings
		if in.Action == "translate" && in.Kind == "sms" {
			required = auth.SMS
		}
		if in.Action != "test" && !p.Allows(in.Line, required) {
			reject(403, "permission_denied")
			return
		}
		if in.Action != "transcribe" && (provider.Version == "" || in.ProviderVersion != provider.Version) {
			reject(409, "settings_changed")
			return
		}
		if in.Action == "translate" && !local && (!prefs.External || !in.Confirm) {
			reject(403, "consent_required")
			return
		}
		if in.Action == "translate" && !validTranslation(in) {
			reject(400, "sensitive_content")
			return
		}
		job, finish, ok := api.startAI(ctx, p.UserID)
		if !ok {
			reject(429, "busy")
			return
		}
		defer finish()
		var output string
		if in.Action == "transcribe" {
			output, e = api.transcribeFamily(job, in.Line, in.Note)
		} else {
			if in.Action == "translate" {
				if repo.AIReserve(job, p.UserID, a.Version, provider.Version, now.UTC().Format(time.DateOnly), svc.Limit) != nil {
					reject(429, "quota")
					return
				}
			} else if !api.assistant.allowProbe(now) {
				reject(429, "busy")
				return
			}
			output, e = aiComplete(job, svc, in)
		}
		if e != nil || job.Err() != nil {
			reject(502, "provider_unavailable")
			return
		}
		if in.Action == "test" {
			output = ""
		} else if !api.allowLocalAI(job, in.Line) {
			reject(403, "permission_denied")
			return
		}
		writeJSON(w, 200, map[string]string{"text": output})
		return
	default:
		reject(400, "invalid_action")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *assistantRuntime) allowProbe(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Before(s.nextProbe) {
		return false
	}
	s.nextProbe = now.Add(10 * time.Second)
	return true
}

func (api *API) transcribeFamily(ctx context.Context, line, id string) (string, error) {
	repo, ok := api.repository.(familyMailboxStore)
	if !ok || id == "" || localRecordingBase() == "" {
		return "", errAIDenied
	}
	notes, e := repo.VoiceNotes(ctx)
	if e != nil || !slices.ContainsFunc(notes, func(n store.VoiceNote) bool { return n.ID == id && n.Line == line }) {
		return "", errAIDenied
	}
	encrypted, e := repo.ReadVoiceNote(ctx, id, false)
	if e != nil {
		return "", errAIDenied
	}
	var env hubEnvelope
	if json.Unmarshal(encrypted, &env) != nil {
		return "", errAIDenied
	}
	wav, e := api.settingsSecrets.Open(env.Nonce, env.Payload, []byte("member-voice/v1/"+id))
	if e != nil {
		return "", errAIDenied
	}
	n, e := analyzeRecording(ctx, "", "mailbox", "message.wav", wav, true)
	if e != nil || ctx.Err() != nil {
		return "", errAIDenied
	}
	if _, e = repo.ReadVoiceNote(ctx, id, false); e != nil {
		return "", errAIDenied
	}
	return n.Transcript, nil
}
