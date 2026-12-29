// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestSIPPreviewUsesOnlyAssignedRoutes(t *testing.T) {
	h, comms, member, _, _, _ := advCrossUserHarness(t)
	admin := h.admin()
	const path = "/api/v1/settings/sip"
	body := func(line string) string {
		return fmt.Sprintf(`{"route":{"line_id":%q,"selector":1,"ring":["201","202"],"fallback":["203"],"schedule":{"zone":"Asia/Shanghai","rules":[{"name":"quiet","day":"all","start":"22:00","end":"07:00","mode":"silent"}]}},"when":"2026-01-01T23:00"}`, line)
	}
	if member.send(http.MethodPost, path, body(advLineAlpha)).Code == http.StatusOK {
		t.Fatal("member edited route")
	}
	if admin.send(http.MethodPost, path, body("other")).Code != http.StatusForbidden {
		t.Fatal("unassigned line")
	}
	result := admin.send(http.MethodPost, path, body(advLineAlpha))
	if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), `"no_answer":"manual"`) || !strings.Contains(result.Body.String(), `"rule":1`) {
		t.Fatalf("draft: %d %s", result.Code, result.Body)
	}
	if admin.send(http.MethodPost, path, strings.Replace(body(advLineAlpha), "22:00", "26:00", 1)).Code != http.StatusBadRequest {
		t.Fatal("invalid time accepted")
	}
	if a, b, c := comms.effects(); a+b+c != 0 {
		t.Fatal("preview caused modem operation")
	}
}
