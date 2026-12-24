// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeskCodeRequiresBothEndpoints(t *testing.T) {
	api := &API{}
	b := airsimBackend{api: api}
	source := airsimgw.Identity{UserID: "admin", PairingID: "sip-test", LineID: "line1"}
	remove := b.SIPHandoffReady(source, "desk1")
	defer remove()
	request := func(call, session, action, token string, want int) deskReply {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"action": action, "ticket": token})
		r := httptest.NewRequest("POST", "https://local/api/v1/calls/"+call+"/handoff", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(contextWithCallLeaseSession(r.Context(), auth.SessionToken(session)))
		w := httptest.NewRecorder()
		api.callHandoff(w, r, call)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d", action, w.Code)
		}
		var reply deskReply
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
		}
		return reply
	}
	first := request("desk1", "session1", "create", "", 200)
	if len(first.Code) != 6 || first.Ticket == "" || first.State != "waiting" {
		t.Fatal("missing code")
	}
	if again := request("desk1", "session1", "create", "", 200); again.Ticket != first.Ticket {
		t.Fatal("second click invalidated pending ticket")
	}
	request("desk1", "session2", "status", first.Ticket, 409)
	request("desk2", "session1", "status", first.Ticket, 409)
	request("desk1", "session2", "cancel", first.Ticket, 409)
	wrong := source
	wrong.PairingID = "replaced"
	if _, err := b.BeginSIPHandoff(t.Context(), wrong, "desk1", first.Code); err == nil {
		t.Fatal("stale desk leg")
	}
	h, err := b.BeginSIPHandoff(t.Context(), source, "desk1", first.Code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.BeginSIPHandoff(t.Context(), source, "desk1", first.Code); err == nil {
		t.Fatal("duplicate code")
	}
	if state := request("desk1", "session1", "status", first.Ticket, 200); state.State != "invited" || state.Ticket != "" || state.Code != "" {
		t.Fatal("unexpected invite state")
	}
	if state := request("desk1", "session1", "cancel", first.Ticket, 200); state.State != "cancelled" {
		t.Fatal("not cancelled")
	}
	select {
	case <-h.Done():
	default:
		t.Fatal("pending transfer not cancelled")
	}
	again := request("desk1", "session1", "create", "", 200)
	v, _ := api.desks.tickets.Load(again.Ticket)
	token := v.(*deskTicket)
	token.mu.Lock()
	token.reply.Expires = time.Now().Add(-time.Second)
	token.mu.Unlock()
	if _, err = b.BeginSIPHandoff(t.Context(), source, "desk1", again.Code); err == nil {
		t.Fatal("expired code accepted")
	}
	if state := request("desk1", "session1", "status", again.Ticket, 200); state.State != "expired" {
		t.Fatal("expiration not reflected")
	}
	remove()
	request("desk1", "session1", "create", "", 409)
}
func TestDeskHandoffPath(t *testing.T) {
	for _, bad := range []string{"/api/v1/calls//handoff", "/api/v1/calls/a/b/handoff", "/calls/x/handoff", "/api/v1/calls/x/handoff/"} {
		if _, ok := handoffResource(bad); ok {
			t.Fatal(bad)
		}
	}
	if id, ok := handoffResource("/api/v1/calls/call-1/handoff"); !ok || id != "call-1" {
		t.Fatal("missing handoff route")
	}
}
