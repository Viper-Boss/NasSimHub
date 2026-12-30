// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestCallerRulesPriorityAndAudit(t *testing.T) {
	for _, bad := range []string{
		`{"screening":{"rejectRemote":true}}`,
		`{"screening":{"directory":["+8613800000000","13800000000"]}}`,
		`{"screening":{"marks":[{"number":"5550000","kind":"other"}]}}`,
		`{"screening":{"url":"https://invalid.example"}}`,
	} {
		if _, err := hubParse([]byte(bad)); err == nil {
			t.Fatal("invalid screening rules accepted")
		}
	}
	api, comm, _, _ := scheduledSMSTestAPI(t)
	o := hubDefaults()
	c := store.Call{ID: "a", LineID: "line1", Phase: "ringing", Direction: "incoming", RemoteNumber: "+8613800000000"}
	if reason, reject := callerRisk(o, c, "spam"); reason != "" || reject || mayQueryCaller(o, c) {
		t.Fatal("unexpected default")
	}
	o.Screening = screeningRules{Directory: []string{"13800000000"}, Lookup: true, RejectRemote: true}
	if r, deny := callerRisk(o, c, "spam"); deny || !strings.Contains(r, "本地") {
		t.Fatal("directory warning")
	}
	o.Screening.Marks = []callerMark{{"13800000000", "fraud"}}
	o.Screening.RejectLocal = true
	if r, deny := callerRisk(o, c, "spam"); !deny || !strings.Contains(r, "诈骗") {
		t.Fatal("mark priority")
	}
	o.VIP = []string{"13800000000"}
	if r, deny := callerRisk(o, c, "spam"); deny || r != "" || mayQueryCaller(o, c) {
		t.Fatal("VIP precedence")
	}
	o.VIP = nil
	api.hub.options = o
	api.callLeases = &fakeCallLeases{}
	comm.active = []store.Call{c}
	api.hubHandleCall(t.Context(), c, "reject", nil, o, time.Second, "")
	if comm.actionCalls != 1 || comm.actionInput.Action != "reject" {
		t.Fatal("missing reject")
	}
	event := api.hub.journal.Events[0].Text
	if !strings.Contains(event, "诈骗") || !strings.Contains(event, "000") || strings.Contains(event, "138000") {
		t.Fatal("unsafe or missing reason")
	}
	api.hub.options.VIP = []string{"13800000000"}
	api.hubHandleCall(t.Context(), c, "reject", nil, o, time.Second, "")
	api.hub.options.VIP = nil
	comm.active[0].Phase = "active"
	api.hubHandleCall(t.Context(), c, "reject", nil, o, time.Second, "")
	if comm.actionCalls != 1 {
		t.Fatal("stale result rejected an answered or allowed call")
	}
}

func TestCallerExternalOptInDigestAndRevocation(t *testing.T) {
	api, repo, _ := assistantFixture(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		data, _ := io.ReadAll(r.Body)
		want := fmt.Sprintf(`{"sha256":"%x"}`, sha256.Sum256([]byte("5550101")))
		if r.Method != "POST" || string(data) != want || r.Header.Get("Authorization") != "Bearer lookup-only" {
			t.Error("unexpected lookup payload")
		}
		io.WriteString(w, `{"kind":"marketing"}`)
	}))
	defer srv.Close()
	t.Setenv("NASSIMHUB_SPAM_URL", "http://invalid.example")
	if spamProvider() != "" {
		t.Fatal("unsafe remote HTTP")
	}
	t.Setenv("NASSIMHUB_SPAM_URL", srv.URL)
	t.Setenv("NASSIMHUB_SPAM_KEY", "lookup-only")
	c := store.Call{ID: "a", LineID: "line1", Phase: "ringing", Direction: "incoming", RemoteNumber: "5550101"}
	o := api.hub.config()
	x := new(callerCheck)
	defer x.reset()
	api.screen(t.Context(), x, o, c)
	if x.pending != nil {
		t.Fatal("no consent")
	}
	o.Screening.Lookup = true
	api.hub.options = o
	c.ContactName = "known"
	api.screen(t.Context(), x, o, c)
	if x.pending != nil {
		t.Fatal("contact queried")
	}
	c.ContactName = ""
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && api.screen(t.Context(), x, o, c) == "" {
		time.Sleep(time.Millisecond)
	}
	if x.result != "marketing" || requests.Load() != 1 || len(api.hub.journal.Events) != 1 {
		t.Fatal("expected one lookup and warning")
	}
	if _, deny := callerRisk(o, c, x.result); deny {
		t.Fatal("implicit remote rejection")
	}
	o.Screening.RejectRemote = true
	api.hub.options = o
	if _, deny := callerRisk(o, c, x.result); !deny {
		t.Fatal("explicit remote rejection ignored")
	}
	comm := api.communications.(*scheduledSMSTestSender)
	comm.active = []store.Call{c}
	api.callLeases = &fakeCallLeases{}
	repo.account.Enabled = false
	api.hubHandleCall(t.Context(), c, "reject", nil, o, time.Second, x.result)
	if comm.actionCalls != 0 {
		t.Fatal("disabled account still rejected a call")
	}
	o.Screening = screeningRules{}
	if api.screen(t.Context(), x, o, c) != "" || x.pending != nil {
		t.Fatal("stale result after revocation")
	}
}
