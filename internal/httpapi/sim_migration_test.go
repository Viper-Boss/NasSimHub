// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// Exercise the production document handler, SQLite catalogue, encrypted rules
// and revision checks together. Only the live modem projection is synthetic.
func TestSIMProfileMoveWithOpaqueNodeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		want           int
	}{
		{"verified", "rsh:mock-left:7", "rsh:mock-right:1", 200},
		{"unknown", "", "", 200},
		{"different cards", "physical-left", "physical-right", 409},
		{"busy source", "rsh:mock-left:7", "rsh:mock-right:1", 409},
		{"searching", "", "", 409},
		{"unavailable", "", "", 409},
		{"moved again", "", "rsh:mock-right:1", 409},
		{"not confirmed", "", "", 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAdvHarness(t)
			api, _ := forwardFixture(t)
			api.repository = h.store
			h.exec(`UPDATE modemdeck_lines SET line_label='' WHERE line_id=?`, advLineBeta)
			if tc.from != "" {
				h.exec(`INSERT INTO sim_cards(iccid,line_id) VALUES (?,?)`, tc.from, advLineAlpha)
			}
			if tc.to != "" {
				h.exec(`INSERT INTO sim_cards(iccid,line_id) VALUES (?,?)`, tc.to, advLineBeta)
			}
			dst := store.LineSummary{ID: advLineBeta, State: "registered", EndpointID: "endpoint-new", ICCID: tc.to, Capabilities: store.LineCapabilities{SIM: true}}
			if tc.name == "searching" {
				dst.State = "searching"
			}
			if tc.name == "moved again" {
				dst.ICCID = "rsh:mock-right:2"
			}
			live := communication.Status{Connected: tc.name != "unavailable", Lines: []store.LineSummary{dst}}
			if tc.name == "busy source" {
				live.Lines = append(live.Lines, store.LineSummary{ID: advLineAlpha})
			}
			api.communications = &fakeCommunications{status: live}
			old := forwardPolicy{Revision: 4, Rules: []forwardRule{{LineID: advLineAlpha, Target: "main"}, {Target: "backup"}}}
			if err := api.writeForwardFile(forwardPolicyFile, old); err != nil {
				t.Fatal(err)
			}
			put := func(line string, rev int64, move *simTransfer, want int) {
				t.Helper()
				doc, err := json.Marshal(map[string]any{"cards": []map[string]any{{"id": "line:" + line, "blockRoamingSMS": true, "history": []map[string]any{{"balance": 12.5}}}}})
				if err != nil {
					t.Fatal(err)
				}
				b, err := json.Marshal(hubDocument{Value: doc, Revision: rev, Transfer: move})
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest("PUT", "/hub/data?key=sim-assets", bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				api.hubData(w, req)
				if w.Code != want {
					t.Fatalf("PUT got %d want %d: %s", w.Code, want, w.Body.String())
				}
			}
			put(advLineAlpha, 0, nil, 200)
			move := &simTransfer{Source: "line:" + advLineAlpha, Target: "line:" + advLineBeta, Confirmed: tc.name != "not confirmed"}
			put(advLineBeta, 1, move, tc.want)
			wantLine, wantLabel, rev := advLineAlpha, "", int64(1)
			if tc.want == 200 {
				wantLine, wantLabel, rev = advLineBeta, "alpha", 2
				put(advLineBeta, 1, move, 409) // stale browser
			}
			doc, err := api.hubRead("sim-assets")
			var value struct{ Cards []hubSIM }
			if err != nil || doc.Revision != rev || doc.Transfer != nil || json.Unmarshal(doc.Value, &value) != nil || len(value.Cards) != 1 || value.Cards[0].ID != "line:"+wantLine || !value.Cards[0].BlockRoamingSMS || len(value.Cards[0].History) != 1 {
				t.Fatalf("profile not preserved: %v", err)
			}
			cfg, err := api.readForwardPolicy()
			if err != nil || len(cfg.Rules) != 2 || cfg.Rules[0].LineID != wantLine || cfg.Rules[1] != old.Rules[1] {
				t.Fatal("wrong rule scope", err)
			}
			var label string
			if err = h.db.QueryRow(`SELECT line_label FROM modemdeck_lines WHERE line_id=?`, advLineBeta).Scan(&label); err != nil || label != wantLabel {
				t.Fatal("wrong label", err)
			}
		})
	}
}
