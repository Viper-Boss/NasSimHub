// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestDailyAccountBoundaries(t *testing.T) {
	_, _, alice, bob, _, _ := advCrossUserHarness(t)
	const path = "/api/v1/daily"
	get := func(client *advClient, body string) []store.DailyItem {
		t.Helper()
		resp := client.send(http.MethodPost, path, body)
		var data struct {
			Items []store.DailyItem `json:"items"`
		}
		if resp.Code != 200 || resp.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(resp.Body.Bytes(), &data) != nil {
			t.Fatalf("daily %d %s", resp.Code, resp.Body)
		}
		if client == alice && (strings.Contains(resp.Body.String(), advLineBeta) || strings.Contains(resp.Body.String(), advPeerBeta) || strings.Contains(resp.Body.String(), "beta history")) {
			t.Fatal("other line exposed")
		}
		return data.Items
	}
	for _, action := range []string{"activity", "notices"} {
		rows := get(alice, fmt.Sprintf(`{"action":"%s"}`, action))
		if len(rows) < 2 {
			t.Fatalf("%s: %#v", action, rows)
		}
		for _, r := range rows {
			if r.Line != advLineAlpha || r.Detail != "" {
				t.Fatalf("unexpected row %#v", r)
			}
		}
	}
	if rows := get(alice, `{"action":"search","query":"history"}`); len(rows) == 0 {
		t.Fatal("missing older SMS")
	}
	get(alice, `{"action":"search","query":"adv"}`)
	const notices = `{"action":"notices"}`
	rows := get(alice, notices)
	read := fmt.Sprintf(`{"action":"notices","read":[%q]}`, rows[0].Token)
	if !get(alice, read)[0].Read || !get(alice, notices)[0].Read {
		t.Fatal("read state lost")
	}
	for _, row := range get(bob, read) {
		if row.Read {
			t.Fatal("foreign marker accepted")
		}
	}
	if alice.send(http.MethodPost, path, `{"action":"search","query":" "}`).Code != 400 {
		t.Fatal("empty search")
	}
}
