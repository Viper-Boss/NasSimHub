// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/messageevents"
)

func TestSimulationExplainsEveryMatchWithoutSending(t *testing.T) {
	api, settings := forwardFixture(t)
	p := forwardPolicy{Revision: 1, Unmatched: "all", TTLMinutes: 90, Rules: []forwardRule{
		{Enabled: false, Name: "first private", Action: "drop"},
		{Enabled: true, Name: "second private", Action: "drop", Sender: "other"},
		{Enabled: true, Name: "third private", Action: "masked", Target: "main", Keyword: "private"},
		{Enabled: true, Name: "fourth private", Action: "full", Target: "main"},
	}}
	sample := messageevents.IncomingSMS{Content: "private sample", Peer: "sender-private"}
	result := api.sampleForward(t.Context(), p, settings, sample)
	if result.Rule != 3 || len(result.Checks) != 4 || !result.Checks[3].Repeated || result.Repeated || result.Action != "masked" || len(result.Targets) != 1 {
		t.Fatal(result)
	}
	for i, want := range []string{"disabled", "sender", "match", "shadowed"} {
		if result.Checks[i].Decision != want {
			t.Fatal(i, result.Checks)
		}
	}
	wire, _ := json.Marshal(result)
	if strings.Contains(string(wire), "private") || strings.Contains(string(wire), "https:") || api.forwardRuntime.journal != nil {
		t.Fatal("leaked sample, channel configuration or touched queue")
	}
	p.Rules = []forwardRule{}
	settings.Forwarders[0].Config = settings.Forwarders[1].Config
	if !api.sampleForward(t.Context(), p, settings, sample).Repeated {
		t.Fatal("same webhook missed")
	}
}
func TestForwardTraceSurvivesRetriesAndDoesNotLeak(t *testing.T) {
	api, _ := forwardFixture(t)
	p := forwardPolicy{Revision: 1, Unmatched: "drop", TTLMinutes: 60, Rules: []forwardRule{{Enabled: true, Name: "private", Action: "masked", Target: "main", Backup: "backup"}}}
	if got := forwardRequest(api.homeSIMForwarderPolicy, "PUT", p); got.Code != 200 {
		t.Fatal(got.Body.String())
	}
	m := messageevents.IncomingSMS{MessageID: "71", LineID: "line-a", Peer: "private-peer", Content: "private SMS"}
	for i := 0; i < 2; i++ {
		if err := api.queueForwardEvent(m); err != nil {
			t.Fatal(err)
		}
	}
	job, _, ok := api.claimForward()
	if !ok {
		t.Fatal("not claimed")
	}
	api.finishForward(job.ID, &forwardFailure{reason: "offline", retry: true})
	api.forwardRuntime.journal.Jobs[0].Next = time.Now().Unix() - 1
	job, _, ok = api.claimForward()
	if !ok {
		t.Fatal("not retried")
	}
	api.finishForward(job.ID, &forwardFailure{reason: "rejected"})
	job, _, ok = api.claimForward()
	if !ok || !job.BackupUsed {
		t.Fatal("no standby")
	}
	api.finishForward(job.ID, nil)
	api.forwardRuntime = forwardRuntime{}
	if _, err := api.journalLocked(); err != nil {
		t.Fatal(err)
	}
	rows := *api.smsDispatches("line-a", 71)
	if len(rows) != 1 || rows[0].Rule != 1 || rows[0].Duplicates != 1 || rows[0].LastDuplicate == 0 || rows[0].MatchedAt == 0 {
		t.Fatal(rows)
	}
	trace := rows[0].Trace
	if len(trace) != 3 || trace[0].Result != "retry" || trace[0].Next <= 0 || trace[1].Result != "fallback" || trace[2].Result != "accepted" || !trace[2].Backup || trace[2].Finished == 0 {
		t.Fatal(trace)
	}
	body, _ := json.Marshal(rows)
	for _, secret := range []string{"private", "https://", "main", "example.invalid"} {
		if strings.Contains(string(body), secret) {
			t.Fatal("leaked", string(body))
		}
	}
	if len(*api.smsDispatches("line-b", 71)) != 0 {
		t.Fatal("cross line")
	}
}
func TestMessageLibraryAndTimelineScoped(t *testing.T) {
	h := newAdvHarness(t)
	h.seedHistory()
	user, admin := h.aliceClient(), h.admin()
	const route = "/api/v1/messages/library"
	response := user.send(http.MethodPost, route, `{"action":"search","query":{"view":"all"}}`)
	advRequireStatus(t, response, 200, "")
	if !strings.Contains(response.Body.String(), advLineAlpha) || strings.Contains(response.Body.String(), advLineBeta) || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("scope or cache failure")
	}
	advRequireStatus(t, user.send(http.MethodPost, route, fmt.Sprintf(`{"action":"search","query":{"line_id":%q,"view":"all"}}`, advLineBeta)), 404, "line_not_found")
	var id int64
	if err := h.db.QueryRow("SELECT id FROM sms WHERE line_id=? AND peer=?", advLineAlpha, advPeerAlpha).Scan(&id); err != nil {
		t.Fatal(err)
	}
	h.exec(`INSERT INTO sms_dispatch_trace(sms_id,gate,gate_at,node,node_at) VALUES(?, 'node_gated',1234,?,2345)`, id, []byte(`{"confirmed":2,"failed":1,"other":"secret"}`))
	path := fmt.Sprintf("/api/v1/messages?line_id=%s&peer=%s&evidence_id=%d", advLineAlpha, url.QueryEscape(advPeerAlpha), id)
	for _, c := range []*advClient{user, admin} {
		data := c.get(path)
		advRequireStatus(t, data, 200, "")
		text := data.Body.String()
		if strings.Contains(text, "secret") || strings.Contains(text, "node_gated") != (c == admin) || strings.Contains(text, `"confirmed":2`) != (c == admin) {
			t.Fatal("unexpected receipt visibility")
		}
	}
}
