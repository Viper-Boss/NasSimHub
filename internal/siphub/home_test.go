// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReusableHouseholdPlans(t *testing.T) {
	c := house()
	c.Groups = []ExtensionGroup{{ID: "rooms", Name: "Home", Members: []string{"201", "202"}}}
	c.Lines[0].GroupID = "rooms"
	c.Lines[0].NoAnswer = "mailbox"
	c.Lines[0].Sequential = true
	c.Lines[0].RingSeconds = 9
	c.Lines[1].GroupID = "rooms"
	c.Lines[1].Ring = []string{"201", "202"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	m := Manager{config: c}
	p := m.IncomingPlan("line_a")
	if p.RingTime != 18*time.Second || p.Action != "mailbox" || m.IncomingPlan("line_b").RingTime != 30*time.Second {
		t.Fatal(p)
	}
	m.gateway = &Gateway{busy: map[string]bool{"line_a": true}}
	if !m.IncomingPlan("line_a").Busy || m.IncomingPlan("line_b").Busy {
		t.Fatal("line reservation not isolated")
	}
	other := c.Redacted()
	other.Groups[0].Members[0] = "204"
	if c.Validate() != nil || other.Validate() == nil {
		t.Fatal("stale group or shallow copy")
	}
	c.Lines[1].NoAnswer = "dial_out"
	if c.Validate() == nil {
		t.Fatal("unexpected action")
	}
}
func TestHouseholdIntercomNeverUsesCell(t *testing.T) {
	c := house()
	c.Lines = nil
	for i, n := range []string{"101", "102", "103"} {
		c.Extensions[i].Number = n
		c.Extensions[i].AllowedLines = nil
		c.Extensions[i].DefaultLine = ""
	}
	_, plan, err := RenderAsterisk(c)
	if err != nil || strings.Count(plan, "Dial(PJSIP/") != 6 || strings.Contains(plan, "Stasis(") {
		t.Fatal("not an internal-only plan", err)
	}
	if _, _, err := c.ResolveOutbound("101", "102"); err == nil {
		t.Fatal("internal dial escaped to modem")
	}
}
func TestConsultBridgePrivateAndReversible(t *testing.T) {
	var digits featureDigits
	target := ""
	for _, d := range "***202#" {
		var forward string
		forward, target = digits.input(string(d))
		if forward != "" {
			t.Fatal("digits leaked")
		}
	}
	if target != "*202" {
		t.Fatal(target)
	}
	for _, mode := range []string{"commit", "cancel", "target-hangup", "failed-add", "consult-failed"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			attached := "old"
			mix := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				ch := r.URL.Query().Get("channel")
				switch {
				case strings.HasSuffix(r.URL.Path, "/cell/removeChannel"):
					attached = ""
				case strings.HasSuffix(r.URL.Path, "/cell/addChannel"):
					if mix || attached != "" {
						t.Error("private conversation was still bridged")
					}
					if ch == "new" && mode == "failed-add" {
						w.WriteHeader(409)
						return
					}
					attached = ch
				case r.Method == "DELETE":
					mix = false
				case strings.HasSuffix(r.URL.Path, "/addChannel"):
					if attached != "" || ch != "old,new" {
						t.Error("SIM present in consultation")
					}
					if mode == "consult-failed" {
						w.WriteHeader(409)
						return
					}
					mix = true
				}
				w.WriteHeader(204)
			}))
			defer srv.Close()
			ari, err := newARI(srv.URL+"/ari", "test", "fixture")
			if err != nil {
				t.Fatal(err)
			}
			b := &integrationBackend{owners: map[string]string{"cellcall": "p"}}
			g := Gateway{ari: ari, backend: b}
			from := &ringPhone{id: "old", leg: newPhoneLeg()}
			to := &ringPhone{id: "new", leg: newPhoneLeg()}
			switch mode {
			case "cancel":
				from.leg.dtmf <- "*"
			case "target-hangup":
				close(to.leg.ended)
			default:
				from.leg.dtmf <- "#"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			moved, err := g.consult(ctx, airsimgw.Identity{LineID: "sim-a", UserID: "test-owner", PairingID: "p"}, "cellcall", "cell", from, to, nil)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || mix || moved != (mode == "commit") || moved && attached != "new" || !moved && attached != "old" {
				t.Fatal(moved, attached, mix, err)
			}
		})
	}
}
