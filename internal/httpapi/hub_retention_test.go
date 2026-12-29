// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type spaceFixture struct {
	Repository
	RecordingService
	info    os.FileInfo
	at      int64
	removed int
}

func (f *spaceFixture) ExpiredRecordings(context.Context, int64) ([]store.ExpiredClip, int, error) {
	return []store.ExpiredClip{{ID: "secret", CallID: "secret-call", Line: "line1", Ended: f.at, Bytes: 4}, {ID: "bad", CallID: "secret-call", Line: "line1", Ended: f.at, Bytes: 6}}, 1, nil
}
func (f *spaceFixture) InspectExpired(c store.ExpiredClip) (os.FileInfo, error) { return f.info, nil }
func (f *spaceFixture) RemoveExpired(ctx context.Context, c store.ExpiredClip, cutoff int64, info os.FileInfo) error {
	if c.ID != "secret" || info != f.info || cutoff <= f.at {
		return errors.New("unconfirmed clip")
	}
	f.removed++
	return nil
}
func TestSpacePlanRequiresLiveBoundPreview(t *testing.T) {
	api, _, _, p := scheduledSMSTestAPI(t)
	h := &api.hub
	h.dir = t.TempDir()
	h.options = hubDefaults()
	h.ready = true
	if h.options.LogDays+h.options.ClipDays != 0 {
		t.Fatal("default cleanup")
	}
	for _, bad := range []string{`{"logDays":-1}`, `{"clipDays":3651}`} {
		if _, err := hubParse([]byte(bad)); err == nil {
			t.Fatal("invalid retention")
		}
	}
	old := time.Now().Add(-48 * time.Hour)
	path := filepath.Join(h.dir, "sample")
	if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f := &spaceFixture{Repository: api.repository, info: info, at: old.Unix()}
	api.repository = f
	api.recordings = f
	h.journal.Events = []hubEvent{{old.UnixMilli(), "warning", "private-warning"}, {old.UnixMilli(), "info", "private-note"}, {time.Now().UnixMilli(), "info", "new"}}
	h.options.ClipDays, h.options.LogDays = 1, 1
	post := func(session, action, token string, confirm bool, want int) spaceReport {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"action": action, "name": token, "confirm": confirm})
		r := newHomeSIMJSONRequest("POST", "/api/v1/settings/hub/action", bytes.NewReader(raw))
		w := httptest.NewRecorder()
		api.hubAction(w, r.WithContext(contextWithCallLeaseSession(auth.ContextWithPrincipal(t.Context(), p), auth.SessionToken(session))))
		if w.Code != want || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body.String())
		}
		var result spaceReport
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("preview decode")
		}
		return result
	}
	post("a", "space-preview", "", false, 403)
	p.Role = auth.RoleAdmin
	post("a", "space-clean", "", true, 409)
	plan := post("a", "space-preview", "", false, 200)
	if plan.Token == "" || plan.Clips != 1 || plan.Logs != 1 || plan.Protected != 1 || plan.Unavailable != 1 || plan.Bytes != 4 {
		t.Fatal("bad preview")
	}
	post("b", "space-clean", plan.Token, true, 409)
	post("a", "space-clean", plan.Token, false, 409)
	h.options.LogDays = 2
	post("a", "space-clean", plan.Token, true, 409)
	h.options.LogDays = 1
	h.spacePlan.report.Expires = 1
	post("a", "space-clean", plan.Token, true, 409)
	if len(h.journal.Events) != 3 || f.removed != 0 {
		t.Fatal("premature cleanup")
	}
	plan = post("a", "space-preview", "", false, 200)
	h.journal.Events = append(h.journal.Events, hubEvent{old.UnixMilli(), "info", "late"})
	result := post("a", "space-clean", plan.Token, true, 200)
	if result.Failed != 0 || result.Logs != 1 || result.Clips != 1 || f.removed != 1 || len(h.journal.Events) != 3 || h.journal.Events[0].Level != "warning" || h.journal.Events[2].Text != "late" {
		t.Fatal("scope mismatch")
	}
	post("a", "space-clean", plan.Token, true, 409)
}

type badDatabase struct{ Repository }

func (badDatabase) ProbeDatabase(context.Context) error { return errors.New("secret database path") }
func TestHubSystemMetricsReasons(t *testing.T) {
	api, _, _, _ := scheduledSMSTestAPI(t)
	api.hub.dir = filepath.Join(t.TempDir(), "missing")
	api.repository = badDatabase{api.repository}
	s := hubSample{Issues: map[string]string{}}
	api.measureSystem(t.Context(), &s)
	if s.DBMS != nil || s.Issues["databaseMs"] != "failed" || s.Disk != nil || s.Issues["disk"] != "filesystem" || s.Issues["clipDisk"] != "unconfigured" || probeIssue(context.DeadlineExceeded) != "timeout" {
		t.Fatal("incorrect unavailable health states")
	}
	raw, _ := json.Marshal(s)
	if bytes.Contains(raw, []byte("secret")) {
		t.Fatal("driver detail leak")
	}
}
