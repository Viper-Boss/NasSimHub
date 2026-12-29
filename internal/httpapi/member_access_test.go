package httpapi

import (
	"context"
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"net/http"
	"strings"
	"testing"
)

func TestMemberPermissionsRealRoutes(t *testing.T) {
	h, com, alice, _, _, _ := advCrossUserHarness(t)
	admin := h.admin()
	token := h.mobileToken(h.alice.ID)
	check := func(path, allowed, denied string) {
		t.Helper()
		response := alice.get(path)
		if response.Code != 200 || !strings.Contains(response.Body.String(), allowed) || strings.Contains(response.Body.String(), denied) {
			t.Fatal("wrong projection", path, response.Code, response.Body.String())
		}
	}
	update := func(grants map[string]int, want int) {
		t.Helper()
		user, err := h.store.User(context.Background(), h.alice.ID)
		if err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"username": user.Username, "line_ids": []string{advLineAlpha, advLineBeta}, "enabled": true, "ios_pairing_enabled": true, "revision": user.Revision}
		if grants != nil {
			body["line_permissions"] = grants
		}
		raw, _ := json.Marshal(body)
		result := admin.send("PUT", "/api/v1/users/"+user.ID, string(raw))
		if result.Code != want {
			t.Fatal("update", result.Code, result.Body.String())
		}
	}
	update(map[string]int{advLineAlpha: auth.SMS, advLineBeta: auth.Calls}, 200)
	check("/api/v1/messages/threads", "adv alpha history", "adv beta history")
	check("/api/v1/calls", "adv-call-beta", "adv-call-alpha")
	update(nil, 200) // old client must not silently restore removed rights
	check("/api/v1/calls", "adv-call-beta", "adv-call-alpha")
	search := alice.send("POST", "/api/v1/daily", `{"action":"search","query":"history"}`)
	if search.Code != 200 || !strings.Contains(search.Body.String(), "adv alpha") || strings.Contains(search.Body.String(), "adv beta") {
		t.Fatal(search.Code, search.Body)
	}
	advRequireStatus(t, alice.get("/api/v1/calls/adv-call-beta/recordings"), 404, "call_not_found")
	advRequireStatus(t, alice.get("/api/v1/settings/lines"), 403, "permission_denied")
	advRequireStatus(t, alice.send("POST", "/api/v1/messages", `{"request_id":"denied","line_id":"`+advLineBeta+`","to":"+15555550102","content":"test-private"}`), 404, "line_not_found")
	advRequireStatus(t, alice.send("POST", "/api/v1/calls", `{"request_id":"denied","line_id":"`+advLineAlpha+`","number":"+15555550102"}`), 404, "line_not_found")
	mobile := alice.do(advRequest{method: http.MethodGet, path: "/api/v1/messages/threads", headers: map[string]string{"Authorization": "Bearer " + token}})
	if mobile.Code != 200 || strings.Contains(mobile.Body.String(), "adv beta history") {
		t.Fatal("mobile scope", mobile.Code)
	}
	update(map[string]int{advLineAlpha: 0, advLineBeta: 0}, 200)
	check("/api/v1/messages/threads", "", "adv alpha history")
	check("/api/v1/calls", "", "adv-call-beta")
	advRequireStatus(t, alice.send("POST", "/api/v1/messages", `{}`), 403, "permission_denied")
	if sends, starts, actions := com.effects(); sends+starts+actions != 0 {
		t.Fatal("unexpected communication")
	}
	for _, bad := range []map[string]int{{advLineAlpha: 1}, {advLineAlpha: 1, advLineBeta: 16}, {advLineAlpha: 1, "foreign": 3}} {
		user, _ := h.store.User(context.Background(), h.alice.ID)
		raw, _ := json.Marshal(map[string]any{"line_permissions": bad, "username": user.Username, "enabled": true, "revision": user.Revision, "line_ids": []string{advLineAlpha, advLineBeta}})
		result := admin.send("PUT", "/api/v1/users/"+user.ID, string(raw))
		if result.Code < 400 || result.Code >= 500 {
			t.Fatal("accepted invalid grants", result.Code)
		}
	}
}

func TestMemberAuditAndSessionRevoke(t *testing.T) {
	h, _, alice, bob, _, _ := advCrossUserHarness(t)
	admin := h.admin()
	token := h.mobileToken(h.alice.ID)
	const path = "/api/v1/security/member-access"
	advRequireStatus(t, alice.get(path), 403, "admin_required")
	_ = alice.send("POST", "/api/v1/messages", `{"request_id":"denied","line_id":"`+advLineBeta+`","to":"+15555550102","content":"test-private"}`)
	data := admin.get(path)
	if data.Code != 200 {
		t.Fatal(data.Code, data.Body)
	}
	raw := data.Body.String()
	if !strings.Contains(raw, h.alice.ID) || !strings.Contains(raw, `"web":1`) || !strings.Contains(raw, `"operation":"login"`) || !strings.Contains(raw, `"operation":"sms"`) {
		t.Fatal(raw)
	}
	for _, secret := range []string{token, "test-private", advLineAlpha, advLineBeta, "+15555550102", advAlicePassword, "adv-alice", "access_ip", "user_agent", "session_token", "csrf"} {
		if strings.Contains(raw, secret) {
			t.Fatal("audit leaked sensitive data")
		}
	}
	advRequireStatus(t, admin.send("POST", path, `{"user_id":"`+h.adminID+`","confirm":true}`), 404, "user_not_found")
	advRequireStatus(t, admin.send("POST", path, `{"user_id":"`+h.alice.ID+`","confirm":true}`), 200, "")
	if alice.alive() || !bob.alive() || !admin.alive() {
		t.Fatal("wrong session revocation scope")
	}
	mobile := alice.do(advRequest{method: http.MethodGet, path: "/api/v1/messages/threads", headers: map[string]string{"Authorization": "Bearer " + token}})
	if mobile.Code != 401 {
		t.Fatal("mobile session still active", mobile.Code)
	}
}
