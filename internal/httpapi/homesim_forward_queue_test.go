package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

func forwardFixture(t *testing.T) (*API, homeSIMForwarderSettings) {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{7}, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	api := &API{settingsSecrets: box, contactBackupDirectory: filepath.Join(t.TempDir(), "backups", "contacts")}
	settings := defaultHomeSIMForwarderSettings()
	for _, id := range []string{"main", "backup"} {
		settings.Forwarders = append(settings.Forwarders, homeSIMForwarder{ID: id, Enabled: true, Events: []string{"sms"}, Type: "webhook", Config: homeSIMForwarderConfig{WebhookURL: "https://example.invalid/" + id}})
	}
	path, _ := api.homeSIMForwarderPath()
	if err := writeHomeSIMJSON(path, settings); err != nil {
		t.Fatal(err)
	}
	return api, settings
}

func TestForwardMatchingAndPrivacy(t *testing.T) {
	_, channels := forwardFixture(t)
	p := forwardPolicy{Revision: 1, TTLMinutes: 60, Unmatched: "all", Rules: []forwardRule{
		{Enabled: true, Name: "skip", Keyword: "skip", Action: "drop"},
		{Enabled: true, Name: "mask", LineID: "slot-a", Category: smsclass.CategoryOTP, Sender: "bank", Keyword: "OTP", Action: "masked", Target: "main", Backup: "backup", Priority: true},
	}}
	m := messageevents.IncomingSMS{LineID: "slot-a", Peer: "BANK", Content: "验证码123456 otp"}
	if !p.valid(channels) {
		t.Fatal("valid policy failed")
	}
	plan := p.route(channels, m)
	if plan.Rule != 2 || !plan.Priority || len(plan.Targets) != 1 || plan.Targets[0] != "main" || plan.Backup != "backup" || plan.TTLMinutes != 5 {
		t.Fatalf("unexpected plan %+v", plan)
	}
	title, body := forwardContent(plan, m)
	if strings.Contains(title, "BANK") || strings.Contains(body, "123456") || strings.Contains(body, "otp") || !strings.Contains(body, "验证码") {
		t.Fatal("unsafe masking")
	}
	m.Content += " skip"
	if p.route(channels, m).Action != "drop" {
		t.Fatal("first rule did not win")
	}
	m.Content = "验证码123456 otp"
	m.LineID = "slot-b"
	if len(p.route(channels, m).Targets) != 2 {
		t.Fatal("legacy fanout changed")
	}
	m.LineID = "slot-a"
	channels.Forwarders[0].Enabled = false
	if p.route(channels, m).Targets[0] != "backup" {
		t.Fatal("missing standby")
	}
	channels.Forwarders[1].Enabled = false
	if p.route(channels, m).Action != "unavailable" || p.valid(channels) {
		t.Fatal("missing channel should fail closed")
	}
	for _, limit := range []int{3, 4, 10, 1800, 2048} {
		result := forwardClip("a"+strings.Repeat("汉🛰", 1000), limit)
		if len(result) > limit || !utf8.ValidString(result) {
			t.Fatal("invalid UTF-8 clipping")
		}
	}
}

func TestForwardProviderResults(t *testing.T) {
	for _, tt := range []struct {
		kind, reply string
		accept      bool
	}{
		{"wecom", `{"errcode":40013}`, false}, {"dingtalk", `{"errcode":0}`, true},
		{"feishu", `{"StatusCode":0}`, true}, {"feishu", `{"code":19001}`, false},
		{"serverchan", `{"code":0}`, true}, {"pushplus", `{"code":"200"}`, true},
		{"pushplus", `{"code":500}`, false}, {"wecom", `{}`, false},
		{"dingtalk", `not JSON`, false}, {"webhook", "", true},
	} {
		if (forwardBusinessResult(tt.kind, strings.NewReader(tt.reply)) == nil) != tt.accept {
			t.Fatalf("bad %s response interpretation", tt.kind)
		}
	}
}

func TestForwardBackupAndRetryGuarantees(t *testing.T) {
	j := forwardJob{forwardReceipt: forwardReceipt{State: "sending", Expires: 1000}, Title: "private", Backup: "backup", Round: 1}
	j.complete(&forwardFailure{reason: "offline", retry: true}, 10)
	if j.Next != 20 || j.State != "retry" {
		t.Fatal(j)
	}
	j.Round = 4
	j.complete(&forwardFailure{reason: "offline", retry: true}, 20)
	if !j.BackupUsed || j.Target != "backup" || j.Backup != "" || j.State != "queued" {
		t.Fatal(j)
	}
	j.complete(errors.New("disconnect after send"), 30)
	if j.State != "unknown" || !j.retryable(31) {
		t.Fatal("ambiguous sends must wait for manual confirmation")
	}
	q := forwardJournal{Jobs: []forwardJob{j}}
	if !q.prune(1000) || q.Jobs[0].retryable(1000) || q.Jobs[0].State != "unknown" || q.Jobs[0].Title != "" {
		t.Fatal("expired payload remained")
	}
}

func forwardRequest(fn func(http.ResponseWriter, *http.Request), method string, value any) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(value)
	r := httptest.NewRequest(method, "/", bytes.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	fn(w, r)
	return w
}

func TestForwardQueueRestartAndManualReplay(t *testing.T) {
	api, settings := forwardFixture(t)
	p := forwardPolicy{Revision: 1, Unmatched: "drop", TTLMinutes: 60, Rules: []forwardRule{{Name: "inbox", Keyword: "private", Enabled: true, Action: "full", Target: "main"}}}
	if got := forwardRequest(api.homeSIMForwarderPolicy, "PUT", p); got.Code != 200 {
		t.Fatal(got.Body.String())
	}
	if got := forwardRequest(api.homeSIMForwarderPolicy, "PUT", p); got.Code != 409 {
		t.Fatal("expected stale policy rejection")
	}
	sample := map[string]any{"policy": p, "content": "private content", "sender": "sensitive"}
	if got := forwardRequest(api.homeSIMForwarderSimulate, "POST", sample); got.Code != 200 || strings.Contains(got.Body.String(), "private") || !strings.Contains(got.Body.String(), "main") {
		t.Fatal(got.Body.String())
	}
	if api.forwardRuntime.journal != nil {
		t.Fatal("simulation changed queue")
	}
	m := messageevents.IncomingSMS{MessageID: "one", LineID: "line", Peer: "sensitive", Content: "private content"}
	if err := api.queueForwardEvent(m); err != nil {
		t.Fatal(err)
	}
	if err := api.queueForwardEvent(m); err != nil {
		t.Fatal(err)
	}
	if len(api.forwardRuntime.journal.Jobs) != 1 {
		t.Fatal("duplicate event")
	}
	dir, _ := api.homeSIMDataDirectory()
	for _, name := range []string{forwardPolicyFile, forwardJournalFile} {
		data, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("sensitive")) {
			t.Fatal("plaintext retained", err)
		}
	}
	api.forwardRuntime = forwardRuntime{}
	job, _, ok := api.claimForward()
	if !ok || job.Body != "private content" {
		t.Fatal("queue did not survive restart")
	}
	api.forwardRuntime = forwardRuntime{wake: make(chan struct{}, 1)}
	if _, _, ok := api.claimForward(); ok {
		t.Fatal("crashed in-flight task replayed")
	}
	got := forwardRequest(api.homeSIMForwarderHistory, "GET", nil)
	if got.Code != 200 || strings.Contains(got.Body.String(), "sensitive") || strings.Contains(got.Body.String(), "private") || !strings.Contains(got.Body.String(), "interrupted") {
		t.Fatal(got.Body.String())
	}
	retry := map[string]any{"id": job.ID, "attempts": job.Attempts}
	if got := forwardRequest(api.homeSIMForwarderHistory, "POST", retry); got.Code != 200 {
		t.Fatal(got.Body.String())
	}
	if got := forwardRequest(api.homeSIMForwarderHistory, "POST", retry); got.Code != 409 {
		t.Fatal("repeated manual replay")
	}
	job, _, ok = api.claimForward()
	if !ok || job.Attempts != 2 {
		t.Fatal("manual retry missing")
	}
	api.finishForward(job.ID, nil)
	if api.forwardRuntime.journal.Jobs[0].Body != "" {
		t.Fatal("completed content retained")
	}
	m.MessageID = "two"
	if err := api.queueForwardEvent(m); err != nil {
		t.Fatal(err)
	}
	settings.Revision++
	path, _ := api.homeSIMForwarderPath()
	if err := writeHomeSIMJSON(path, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := api.claimForward(); ok {
		t.Fatal("queued content sent after configuration changed")
	}
	m.MessageID = "three"
	m.Timestamp = time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	if err := api.queueForwardEvent(m); err != nil {
		t.Fatal(err)
	}
	if api.forwardRuntime.journal.Jobs[0].State != "expired" {
		t.Fatal("old message forwarded")
	}
}
