// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestClientCapabilities(t *testing.T) {
	h, _, alice, _, _, _ := advCrossUserHarness(t)
	const route = "/api/v1/client/capabilities"
	for _, url := range []string{route, route + "?api=1&require=runtime-sse&require=line-permissions"} {
		for _, rr := range []*http.Response{alice.get(url).Result(), alice.do(advRequest{path: url, method: "GET", headers: map[string]string{"Authorization": "Bearer " + h.mobileToken(h.alice.ID)}}).Result()} {
			var reply struct {
				API      int            `json:"api"`
				Lines    map[string]int `json:"line_permissions"`
				Features []string       `json:"features"`
			}
			err := json.NewDecoder(rr.Body).Decode(&reply)
			rr.Body.Close()
			if rr.StatusCode != 200 || err != nil || reply.API != 1 || rr.Header.Get("Cache-Control") != "no-store" || len(reply.Lines) != 1 || reply.Lines[advLineAlpha] != 15 || strings.Contains(strings.Join(reply.Features, ","), "nmobile") {
				t.Fatalf("incorrect client scope %d: %#v", rr.StatusCode, reply)
			}
		}
	}
	for _, query := range []string{"api=0", "api=1&api=2", "require=nmobile", "require=unknown-future"} {
		rr := alice.get(route + "?" + query)
		if rr.Code != 406 || strings.Contains(rr.Body.String(), "unknown-future") {
			t.Fatalf("expected safe refusal, got %d", rr.Code)
		}
	}
}
