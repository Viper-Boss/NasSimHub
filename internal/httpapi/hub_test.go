package httpapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestHubConsentAndRules(t *testing.T) {
	o := hubDefaults()
	if o.Filter || o.Assistant || o.Backup || o.Repair != 0 || o.Heartbeat || o.Daily {
		t.Fatal("unexpected background actions")
	}
	c := store.Call{ID: "id", Phase: "ringing", Direction: "incoming", RemoteNumber: "+8613800000000"}
	o.Filter = true
	o.Assistant = true
	o.Deny = []string{"13800000000"}
	if hubCallRule(o, c, time.Minute, true) != "reject" {
		t.Fatal("block")
	}
	o.VIP = []string{"13800000000"}
	if hubCallRule(o, c, time.Minute, true) != "" {
		t.Fatal("priority")
	}
	o.VIP = nil
	o.Deny = nil
	if hubCallRule(o, c, time.Minute, false) != "" || hubCallRule(o, c, time.Second, true) != "" || hubCallRule(o, c, time.Minute, true) != "answer" {
		t.Fatal("timeout")
	}
	c.ContactID = "known"
	if hubCallRule(o, c, time.Minute, true) != "" {
		t.Fatal("known caller")
	}
	c.ContactID = ""
	c.Phase = "active"
	if hubCallRule(o, c, time.Minute, true) != "" {
		t.Fatal("user already answered")
	}
	o.Quiet = true
	o.Zone = "UTC"
	for _, hour := range []int{0, 6, 7, 12, 22, 23} {
		if o.quiet(time.Date(2026, 1, 1, hour, 0, 0, 0, time.UTC)) != (hour < 7 || hour >= 23) {
			t.Fatal(hour)
		}
	}
	for _, s := range []string{`{"delay":0}`, `{"repair":55}`, `{"from":23,"to":23,"quiet":true}`, `{"vip":["123"],"deny":["123"]}`, `{"daily":true}`, `{"zone":"not_existing"}`, `{"address":"http://localhost"}`} {
		if _, e := hubParse([]byte(s)); e == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}
func TestHubDataCASAndInvalidRecovery(t *testing.T) {
	a, _, _, _ := scheduledSMSTestAPI(t)
	send := func(k, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := newHomeSIMJSONRequest("PUT", "/api/v1/settings/hub/data?key="+k, strings.NewReader(body))
		a.hubData(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	const first = `{"revision":0,"value":{"cards":[]}}`
	send("sim-assets", first, 200)
	send("sim-assets", first, 409)
	send("../x", first, 400)
	send("ops", first, 400)
	send("ops", `{"revision":0,"value":{"quiet":true}}`, 200)
	dir, _ := a.homeSIMDataDirectory()
	file := filepath.Join(dir, "hub-sim-assets.json")
	if i, e := os.Stat(file); e != nil || i.Mode().Perm()&0077 != 0 {
		t.Fatal("permissions", e)
	}
	_ = os.WriteFile(file, []byte("invalid"), 0600)
	send("sim-assets", first, 503)
}
func TestHubVoiceRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/audio/speech":
			_, _ = w.Write(bytes.Repeat([]byte{0, 1}, 24000))
		case "/audio/transcriptions":
			f, _, e := r.FormFile("file")
			if e != nil {
				t.Error(e)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if len(b) != 32044 || string(b[:4]) != "RIFF" {
				t.Error("invalid WAV")
			}
			io.WriteString(w, `{"text":"sample-note"}`)
		case "/chat/completions":
			io.WriteString(w, `{"choices":[{"message":{"content":"sample-summary"}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	t.Setenv("NASSIMHUB_AI_KEY", "")
	t.Setenv("NASSIMHUB_AI_BASE_URL", "http://example.com")
	if hubAIReady() {
		t.Fatal("insecure endpoint")
	}
	t.Setenv("NASSIMHUB_AI_BASE_URL", srv.URL)
	pcm, e := hubSpeech(context.Background(), "test")
	if e != nil || len(hubResample(pcm, 8000)) != 16000 {
		t.Fatal(e)
	}
	note, e := hubAnalyze(context.Background(), "test", "test", "message.wav", hubWave(16000, hubResample(pcm, 16000)))
	if e != nil || note.Summary != "sample-summary" || note.Transcript != "sample-note" {
		t.Fatal(e)
	}
	a, _, _, _ := scheduledSMSTestAPI(t)
	a.hub.dir, _ = a.homeSIMDataDirectory()
	if err := a.saveNote(note); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(a.hub.dir, "hub-inbox.json"))
	if len(b) == 0 || strings.Contains(string(b), "sample-note") || len(a.hubInbox()) != 1 {
		t.Fatal("encrypted inbox")
	}
	if a.clearHubInbox() != nil || len(a.hubInbox()) != 0 {
		t.Fatal("delete")
	}
}
func TestHubBackupSnapshot(t *testing.T) {
	d := t.TempDir()
	if !hubSpace(d, 1) {
		t.Skip("no space probe or insufficient free space")
	}
	a, _, _, _ := scheduledSMSTestAPI(t)
	db, e := sql.Open("sqlite", filepath.Join(d, "source.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema, e := os.ReadFile("../platform/database/schema.sql")
	if e != nil {
		t.Fatal(e)
	}
	_, e = db.Exec("PRAGMA journal_mode=WAL;\n" + string(schema) + `
		CREATE TABLE example(n TEXT);
		INSERT INTO example VALUES('ok');
		INSERT INTO modemdeck_auth_sessions(session_token_digest,csrf_token_digest,created_at_unix,last_seen_at_unix)
		VALUES(zeroblob(32),zeroblob(32),1,1);`)
	if e != nil {
		t.Fatal(e)
	}
	a.repository, e = store.New(db)
	if e != nil {
		t.Fatal(e)
	}
	h := &a.hub
	h.dir, _ = a.homeSIMDataDirectory()
	h.options = hubDefaults()
	h.options.Keep = 1
	if e := writeHomeSIMJSON(filepath.Join(h.dir, "hub-sim-assets.json"), map[string]int{"revision": 1}); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e = a.hubBackup(context.Background()); e != nil {
			t.Fatal(e)
		}
	}
	list := h.archives()
	if len(list) != 1 || !list[0].HasManifest {
		t.Fatal(list)
	}
	var sessions int
	if err := db.QueryRow("SELECT COUNT(*) FROM modemdeck_auth_sessions").Scan(&sessions); err != nil || sessions != 1 {
		t.Fatal("backup must preserve live sessions", err)
	}
	h.ready = true
	verify := httptest.NewRecorder()
	a.hubAction(verify, newHomeSIMJSONRequest("POST", "/api/v1/settings/hub/action",
		strings.NewReader(`{"action":"verify-backup","name":"`+list[0].Name+`"}`)))
	var report struct{ Verified bool }
	if verify.Code != 200 || json.Unmarshal(verify.Body.Bytes(), &report) != nil || !report.Verified {
		t.Fatal("backup verification did not succeed", verify.Code)
	}
	f, e := os.Open(filepath.Join(h.archiveDir(), list[0].Name))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	gz, e := gzip.NewReader(f)
	if e != nil {
		t.Fatal(e)
	}
	defer gz.Close()
	ar := tar.NewReader(gz)
	found := 0
	for {
		head, e := ar.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		bytes, e := io.ReadAll(ar)
		if e != nil {
			t.Fatal(e)
		}
		switch head.Name {
		case "modemdeck.db":
			dest := filepath.Join(d, "restore.db")
			if e = os.WriteFile(dest, bytes, 0600); e != nil {
				t.Fatal(e)
			}
			restored, e := sql.Open("sqlite", dest)
			if e != nil {
				t.Fatal(e)
			}
			defer restored.Close()
			if err := restored.QueryRow("SELECT COUNT(*) FROM modemdeck_auth_sessions").Scan(&sessions); err != nil || sessions != 0 {
				t.Fatal("restored snapshot contains live sessions", err)
			}
			var value string
			if e = restored.QueryRow("SELECT n FROM example").Scan(&value); e != nil || value != "ok" {
				t.Fatal("snapshot invalid", e)
			}
			found++
		case "homesim/hub-sim-assets.json":
			if !json.Valid(bytes) {
				t.Fatal("bad assets")
			}
			found++
		case "manifest.json":
			if !json.Valid(bytes) {
				t.Fatal("invalid backup manifest")
			}
			found++
		default:
			t.Fatal("unintended file", head.Name)
		}
	}
	if found != 3 {
		t.Fatal(found)
	}
	h.options.Incremental = true
	h.options.DrillDays = 7
	h.options.Backup = true
	h.journal.LastBackup = 0
	a.runBackupSchedule(context.Background(), time.Now())
	all := h.archives()
	if len(all) != 1 || !all[0].Incremental || all[0].Counts == nil || all[0].Counts.SettingsFiles != 1 {
		t.Fatal(all)
	}
	a.runBackupSchedule(context.Background(), time.Now())
	if h.busy || h.journal.LastDrill == nil || !h.journal.LastDrill.Auto || !h.journal.LastDrill.Verified || h.journal.LastDrill.Name != all[0].Name {
		t.Fatal(h.journal.LastDrill)
	}
	first := h.journal.LastAutoDrill
	h.load()
	a.runBackupSchedule(context.Background(), time.Now().Add(2*time.Hour))
	if first == 0 || first != h.journal.LastAutoDrill {
		t.Fatal("repeated after restart")
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM modemdeck_auth_sessions").Scan(&sessions); err != nil || sessions != 1 {
		t.Fatal("drill touched source database")
	}
	// An unexpected file prevents rotation but must not schedule hourly copies.
	extra := filepath.Join(h.archiveDir(), all[0].Name, "unexpected")
	if err := os.WriteFile(extra, []byte("retain"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.hubBackup(context.Background()); err != errHubRetention || !h.journal.Warnings["backup"] || h.options.backupDue(time.Now().Add(2*time.Hour), h.journal) {
		t.Fatal("retention status", err)
	}
	if _, err := os.Stat(extra); err != nil {
		t.Fatal("unrelated file lost", err)
	}
}

func TestBackupScheduleClockAndAlerts(t *testing.T) {
	opt := hubDefaults()
	now := time.Date(2026, 6, 1, 19, 30, 0, 0, time.UTC)
	if opt.backupDue(now, hubJournal{}) || opt.Incremental || opt.DrillDays != 0 {
		t.Fatal("not opt-in")
	}
	opt.Backup = true
	opt.BackupAt = "03:30"
	if opt.backupDue(now.Add(-time.Minute), hubJournal{}) || !opt.backupDue(now, hubJournal{}) || !opt.backupDue(now.Add(2*time.Hour), hubJournal{}) {
		t.Fatal("wrong local time")
	}
	if opt.backupDue(now.Add(2*time.Hour), hubJournal{LastBackup: now.UnixMilli()}) || opt.backupDue(now, hubJournal{LastBackupFailedAt: now.Add(-time.Minute).UnixMilli()}) {
		t.Fatal("duplicate run")
	}
	for _, raw := range []string{`{"backupAt":"24:01"}`, `{"backupAt":"8:00"}`, `{"drillDays":31}`, `{"drillDays":-1}`} {
		if _, err := hubParse([]byte(raw)); err == nil {
			t.Fatal("accepted invalid options", raw)
		}
	}
	api := &API{}
	h := &api.hub
	h.dir = filepath.Join(t.TempDir(), "homesim")
	h.ready = true
	h.options = opt
	h.options.Channel = "local-test"
	for i := 0; i < 2; i++ {
		if api.hubBackup(context.Background()) == nil {
			t.Fatal("missing repository")
		}
	}
	if !h.journal.Warnings["backup"] || len(h.journal.Pending) != 1 || strings.Contains(h.journal.Pending[0].Text, h.dir) {
		t.Fatal("failure notification not deduplicated")
	}
}
