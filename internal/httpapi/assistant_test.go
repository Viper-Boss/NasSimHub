// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestAssistantRedactsPreviousReportAfterPartialRevocation(t *testing.T) {
	h, _, _, _, _, _ := advCrossUserHarness(t)
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	h.api.settingsSecrets = box
	p := auth.Principal{UserID: "member", Role: auth.RoleMember, AllowedLineIDs: []string{"a", "b"}, LinePermissions: map[string]int{"a": auth.SMS, "b": auth.Calls}}
	prefs := aiPreferences{Enabled: true, Lines: p.AllowedLineIDs}
	data, err := h.api.aiSeal("report/member", communicationReport{Lines: []store.AIStats{
		{Line: "a", Important: 3, Missed: 7, Notes: 5}, {Line: "b", Important: 3, Missed: 7, Notes: 5},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r := h.api.visibleReport(p, prefs, store.AIRecord{Report: data})
	if r == nil || len(r.Lines) != 2 || r.Lines[0] != (store.AIStats{Line: "a", Important: 3}) || r.Lines[1] != (store.AIStats{Line: "b", Missed: 7}) {
		t.Fatal("stale permissions in report")
	}
}

func TestAssistantFlow(t *testing.T) {
	h, _, alice, bob, _, _ := advCrossUserHarness(t)
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	h.api.settingsSecrets = box
	admin := h.admin()
	const key = "unit-provider-test-value"
	var hits atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key || bytes.Contains(b, []byte(advLineAlpha)) || bytes.Contains(b, []byte("123456")) {
			t.Error("unexpected provider metadata")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"hello"}}]}`)
	}))
	defer provider.Close()
	post := func(c *advClient, in aiRequest, want int) []byte {
		t.Helper()
		b, _ := json.Marshal(in)
		r := c.do(advRequest{method: "POST", path: "https://localhost/api/v1/assistant", body: string(b)})
		if r.Code != want || strings.Contains(r.Body.String(), key) {
			t.Fatalf("%s status=%d want %d", in.Action, r.Code, want)
		}
		return r.Body.Bytes()
	}
	state := func(c *advClient) aiRequest {
		var out struct {
			Version     string        `json:"version"`
			Provider    string        `json:"provider_version"`
			Preferences aiPreferences `json:"preferences"`
		}
		if json.Unmarshal(post(c, aiRequest{Action: "read"}, 200), &out) != nil {
			t.Fatal("bad settings")
		}
		return aiRequest{Version: out.Version, ProviderVersion: out.Provider, Preferences: out.Preferences}
	}
	x := aiRequest{Action: "provider", Service: aiProvider{Base: provider.URL + "/v1", Key: key, Model: "test", Limit: 1}}
	post(alice, x, 403)
	post(admin, x, 200)
	post(admin, x, 409)
	row, err := h.store.AIRead(t.Context(), "")
	if err != nil || bytes.Contains(row.Sealed, []byte(key)) {
		t.Fatal("provider secret at rest")
	}
	x = state(alice)
	x.Action = "test"
	post(admin, x, 200)
	x.Action = "save"
	x.Preferences.Lines = []string{advLineBeta}
	post(alice, x, 403)
	x.Preferences.Lines = []string{advLineAlpha}
	x.Preferences.Enabled = true
	x.Preferences.At = "00:00"
	x.Preferences.QuietStart = x.Preferences.QuietEnd
	post(alice, x, 200)
	x = state(alice)
	x.Action = "translate"
	x.Kind = "sms"
	x.Line = advLineAlpha
	x.Target = "en"
	for _, s := range []string{"验证码 123456", "１ ２ ３ ４", "ＯＴＰ abcdef", "验 证 码 ABCD", "Your passcode: ABC"} {
		x.Text = s
		post(alice, x, 400)
	}
	x.Text = "你好"
	post(bob, x, 403)
	if !bytes.Contains(post(alice, x, 200), []byte("hello")) {
		t.Fatal("no translation")
	}
	post(alice, x, 429)
	if hits.Load() != 2 {
		t.Fatal("unexpected retry or upload")
	}
	x.Action = "report"
	report := post(alice, x, 200)
	if !bytes.Contains(report, []byte(advLineAlpha)) || bytes.Contains(report, []byte(advLineBeta)) || bytes.Contains(report, []byte("alerts")) {
		t.Fatal("report scoping")
	}
	h.api.generateReports(t.Context(), time.Now().Add(24*time.Hour))
	if !bytes.Contains(post(alice, aiRequest{Action: "read"}, 200), []byte(`"last":{`)) {
		t.Fatal("scheduled report missing")
	}
	if bytes.Contains(post(bob, aiRequest{Action: "read"}, 200), []byte(advLineAlpha)) {
		t.Fatal("leaked report")
	}
	x.Action = "delete"
	post(alice, x, 200)
	x.Action = "translate"
	post(alice, x, 403)
	if bytes.Contains(post(alice, aiRequest{Action: "read"}, 200), []byte(advLineAlpha)) {
		t.Fatal("retained consent")
	}
	x = state(admin)
	x.Action = "provider"
	x.Service = aiProvider{Base: "https://example.invalid/v1", Model: "example", Limit: 4}
	post(admin, x, 200)
	x = state(alice)
	x.Action = "save"
	x.Preferences.Lines = []string{advLineAlpha}
	x.Preferences.External = true
	post(alice, x, 409)
	x.Confirm = true
	post(alice, x, 200)
	x = state(alice)
	x.Action = "translate"
	x.Kind = "sms"
	x.Line = advLineAlpha
	x.Text = "hello"
	x.Target = "en"
	post(alice, x, 403)
	change := state(admin)
	change.Action = "provider"
	change.Service = aiProvider{Base: "https://another.invalid/v1", Model: "example", Limit: 4}
	post(admin, change, 200)
	x.Confirm = true
	post(alice, x, 409)
	if state(alice).Preferences.External {
		t.Fatal("consent followed a provider change")
	}
}
func TestAssistantOutboundAndQuietHours(t *testing.T) {
	for _, s := range []string{"https://admin@example.com", "https://10.0.0.1", "http://example.com", "https://example.com/v1?k=value", "https://[::ffff:169.254.169.254]"} {
		if validAIProvider(aiProvider{Base: s, Model: "example", Limit: 3}) {
			t.Fatal("unsafe address accepted")
		}
	}
	if publicAIAddress(netip.MustParseAddr("100.64.0.20")) {
		t.Fatal("shared IP")
	}
	pref := defaultAI()
	pref.Enabled = true
	pref.Zone = "UTC"
	pref.Lines = []string{"a"}
	pref.At = "23:45"
	now := time.Date(2026, 7, 21, 23, 57, 0, 0, time.UTC)
	if aiReportDue(pref, now, "") != "" || aiReportDue(pref, now.Add(8*time.Hour), "2026-07-20") != "2026-07-21" || aiReportDue(pref, now.Add(9*time.Hour), "2026-07-21") != "" {
		t.Fatal("quiet period or daily deduplication")
	}
}
