package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestMessageEvidenceIsolation(t *testing.T) {
	h := newAdvHarness(t)
	h.seedHistory()
	admin, member := h.admin(), h.aliceClient()
	var id int64
	if err := h.db.QueryRow("SELECT id FROM sms WHERE line_id=? AND peer=?", advLineAlpha, advPeerAlpha).Scan(&id); err != nil {
		t.Fatal(err)
	}
	h.exec("INSERT INTO rustsimhub_sms_reads (sms_id) VALUES (?)", id)
	h.api.homeSIMForwarderMu.Lock()
	h.api.forwardRuntime.journal = &forwardJournal{Jobs: []forwardJob{
		{SourceLine: advLineBeta, SourceSMS: id, forwardReceipt: forwardReceipt{State: "expired"}},
		{SourceLine: advLineAlpha, SourceSMS: id + 1, forwardReceipt: forwardReceipt{State: "sending"}},
		{SourceLine: advLineAlpha, SourceSMS: id, Body: "private-text", forwardReceipt: forwardReceipt{State: "sent", Attempts: 2, Target: "private-channel", BackupUsed: true}},
		{SourceLine: advLineAlpha, SourceSMS: id, forwardReceipt: forwardReceipt{State: "failed", Attempts: 4}},
	}}
	h.api.homeSIMForwarderMu.Unlock()
	path := "/api/v1/messages?line_id=" + advLineAlpha + "&peer=" + url.QueryEscape(advPeerAlpha)
	probe := path + fmt.Sprintf("&evidence_id=%d", id)
	get := func(c *advClient) map[string]any {
		r := c.get(probe)
		advRequireStatus(t, r, http.StatusOK, "")
		var result map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.Body.String(), "private-") || strings.Contains(r.Body.String(), advPeerAlpha) || strings.Contains(r.Body.String(), "history") || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected disclosure or caching")
		}
		return result
	}
	m := get(member)
	if m["read"] != false || m["shared_read"] != nil || m["dispatches"] != nil {
		t.Fatalf("member: %v", m)
	}
	a := get(admin)
	rows, ok := a["dispatches"].([]any)
	if !ok || len(rows) != 2 || a["shared_read"] != true || a["read"] != true || rows[0].(map[string]any)["state"] != "sent" || rows[1].(map[string]any)["state"] != "failed" {
		t.Fatalf("admin: %v", a)
	}
	advRequireStatus(t, member.get(strings.Replace(probe, advLineAlpha, advLineBeta, 1)), 404, "line_not_found")
	advRequireStatus(t, member.get(strings.Replace(probe, url.QueryEscape(advPeerAlpha), "wrong", 1)), 404, "message_not_found")
	advRequireStatus(t, member.get(probe+"&evidence_id=2"), 400, "invalid_argument")
	if get(member)["read"] != false {
		t.Fatal("reading details marked read")
	}
	advRequireStatus(t, member.send(http.MethodPatch, "/api/v1/messages/read", fmt.Sprintf(`{"line_id":%q,"peer":%q}`, advLineAlpha, advPeerAlpha)), http.StatusNoContent, "")
	if get(member)["read"] != true {
		t.Fatal("personal read watermark missing")
	}
	h.api.homeSIMForwarderMu.Lock()
	h.api.forwardRuntime.journal = nil
	h.api.homeSIMForwarderMu.Unlock()
	if get(admin)["dispatches"] != nil {
		t.Fatal("missing queue was reported as an empty result")
	}
	h.exec("UPDATE sms SET type=2, delivery_status='delivered' WHERE id=?", id)
	sent := get(admin)
	if sent["read"] != nil || sent["dispatches"] != nil || sent["receipt"] != "delivered" {
		t.Fatalf("outgoing: %v", sent)
	}
	if !strings.Contains(member.get(path).Body.String(), `"delivery_status":"delivered"`) {
		t.Fatal("missing delivery report")
	}
	h.exec("UPDATE sms SET deleted_at=CURRENT_TIMESTAMP WHERE id=?", id)
	advRequireStatus(t, admin.get(probe), 404, "message_not_found")
}
