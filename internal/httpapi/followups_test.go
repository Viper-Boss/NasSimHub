// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestFollowupsRequireAccountAndRespectLineScope(t *testing.T) {
	_, comm, alice, bob, _, _ := advCrossUserHarness(t)
	const path = "/api/v1/followups"
	list := alice.send(http.MethodPost, path, `{"action":"list"}`)
	if list.Code != 200 || list.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	var data store.FollowupResult
	if err := json.Unmarshal(list.Body.Bytes(), &data); err != nil || len(data.Rows) != 2 || data.Total != 2 {
		t.Fatalf("list: %v %s", err, list.Body)
	}
	for _, bad := range []string{advPeerBeta, advLineBeta, "adv-call-beta", "alpha history", "beta history", "iccid", "imsi"} {
		if strings.Contains(list.Body.String(), bad) {
			t.Fatalf("unexpected field %q", bad)
		}
	}
	for _, r := range data.Rows {
		if r.Line != advLineAlpha || r.Peer != advPeerAlpha || r.TimestampMS == 0 {
			t.Fatalf("bad source %#v", r)
		}
	}
	action := `{"action":"done","items":[{"kind":"missed","id":"adv-call-alpha","revision":0}]}`
	if r := bob.send(http.MethodPost, path, action); r.Code != 409 {
		t.Fatalf("wrong owner: %d", r.Code)
	}
	if r := alice.send(http.MethodPost, path, action); r.Code != 200 {
		t.Fatalf("update %d %s", r.Code, r.Body)
	}
	if r := alice.send(http.MethodPost, path, action); r.Code != 409 {
		t.Fatalf("stale update %d", r.Code)
	}
	if r := alice.send(http.MethodPost, path, `{"action":"summary"}`); r.Code != 200 || strings.Contains(r.Body.String(), advPeerAlpha) || strings.Contains(r.Body.String(), "adv-call-alpha") {
		t.Fatalf("summary %d %s", r.Code, r.Body)
	}
	if r := alice.get(path); r.Code != 405 {
		t.Fatalf("get %d", r.Code)
	}
	if sends, starts, actions := comm.effects(); sends+starts+actions != 0 {
		t.Fatal("a follow-up must not operate a modem")
	}
}

func TestFollowupsDetailWebSessionAndRevocation(t *testing.T) {
	h, _, alice, bob, _, _ := advCrossUserHarness(t)
	const path = "/api/v1/followups"
	const inspect = `{"action":"inspect","items":[{"kind":"call","id":"adv-call-alpha"}]}`
	advRequireStatus(t, h.anonymous().send(http.MethodPost, path, inspect), http.StatusUnauthorized, "authentication_required")
	advRequireStatus(t, alice.do(advRequest{method: http.MethodPost, path: path, body: inspect, noCSRFHeader: true}), http.StatusForbidden, "csrf_failed")
	bearer := h.anonymous().do(advRequest{
		method: http.MethodPost, path: path, body: inspect,
		headers: map[string]string{"Authorization": "Bearer " + h.mobileToken(h.alice.ID)},
	})
	advRequireStatus(t, bearer, http.StatusForbidden, "")
	advRequireStatus(t, bob.send(http.MethodPost, path, inspect), http.StatusConflict, "followup_changed")
	response := alice.send(http.MethodPost, path, inspect)
	advRequireStatus(t, response, http.StatusOK, "")
	var detail store.FollowupResult
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil || detail.NowMS <= 0 || len(detail.Rows) != 1 ||
		detail.Rows[0].Kind != "missed" || detail.Rows[0].Bucket != "open" || detail.Rows[0].Revision != 0 {
		t.Fatalf("inspect: %v %s", err, response.Body)
	}
	schedule := func(extra string) string {
		return fmt.Sprintf(`{"action":"schedule","due_ms":%d,"items":[{"kind":"missed","id":"adv-call-alpha"%s}]}`,
			detail.NowMS+time.Hour.Milliseconds(), extra)
	}
	for _, bad := range []string{"", `,"revision":null`, `,"revision":-1`, `,"revision":0,"owner":"other"`} {
		advRequireStatus(t, alice.send(http.MethodPost, path, schedule(bad)), http.StatusBadRequest, "")
	}
	advRequireStatus(t, alice.send(http.MethodPost, path, `{"action":"list","search":"`+strings.Repeat("x", 33<<10)+`"}`), http.StatusRequestEntityTooLarge, "")
	advRequireStatus(t, alice.send(http.MethodPost, path, schedule(`,"revision":0`)), http.StatusOK, "")
	advRequireStatus(t, alice.send(http.MethodPost, path, schedule(`,"revision":0`)), http.StatusConflict, "followup_changed")

	response = h.updateMember(h.admin(), h.alice, func(input *updateMemberRequest) { input.LineIDs = []string{} })
	advRequireStatus(t, response, http.StatusOK, "")
	advRequireStatus(t, alice.send(http.MethodPost, path, inspect), http.StatusConflict, "followup_changed")
	advRequireStatus(t, alice.send(http.MethodPost, path, schedule(`,"revision":1`)), http.StatusConflict, "followup_changed")
	response = alice.send(http.MethodPost, path, `{"action":"clock"}`)
	advRequireStatus(t, response, http.StatusOK, "")
	var clock store.FollowupResult
	if err := json.Unmarshal(response.Body.Bytes(), &clock); err != nil || clock.NextMS != 0 || clock.DueCount != 0 {
		t.Fatalf("revoked reminder: %v %s", err, response.Body)
	}
}
