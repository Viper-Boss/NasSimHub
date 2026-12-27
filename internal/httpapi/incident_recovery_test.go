// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"strings"
	"testing"
)

func TestIncidentClearNeedsEvidence(t *testing.T) {
	node := rustsimbt.DeviceView{ID: "node-id", Online: true, Registered: true}
	diag := &node.Diagnostics
	diag.Availability.State = "online"
	diag.Layers.Management = "online"
	report := func() map[string]bool {
		out := map[string]bool{}
		checkStickIncidents([]rustsimbt.DeviceView{node}, func(key, desc string, fail bool) {
			if strings.Contains(key, node.ID) || strings.Contains(desc, node.ID) {
				t.Fatal("device identifier exported")
			}
			out[key[strings.LastIndex(key, ":")+1:]] = fail
		})
		return out
	}
	diag.Alerts = []string{"modem_reset", "hot", "ims_pending"}
	if flags := report(); !flags["modem_reset"] || !flags["hot"] || !flags["ims_pending"] {
		t.Fatal(flags)
	}
	diag.Alerts = []string{"offline"}
	diag.Layers.Management = "offline"
	diag.Availability.State = "offline"
	node.Online = false
	if flags := report(); len(flags) != 1 || !flags["offline"] {
		t.Fatal("lost samples must not recover other issues", flags)
	}
	node.Online = true
	node.Registered = false
	diag.Layers.Management = "online"
	diag.Availability.State = "online"
	diag.Alerts = nil
	one, last, recovery := uint64(1), uint64(37), uint64(10)
	node.Resources.Uptime = 360
	diag.SystemHealth = &rustsimbt.SystemHealth{Radio: &rustsimbt.RadioBoot{Resets: &one, Last: &last, Reason: "intentional"}}
	flags := report()
	for _, key := range []string{"network", "ims_pending", "hot", "modem_reset", "space", "data"} {
		if _, present := flags[key]; present {
			t.Fatal("missing proof", key)
		}
	}
	temp := float64(52)
	node.Resources.Temperature = &temp
	node.Registered = true
	diag.Layers.IMS = "volte"
	diag.SystemHealth.Radio.Recovery = &recovery
	flags = report()
	for _, key := range []string{"offline", "line_pending", "stale_link", "modem_reset", "hot", "ims_pending", "network"} {
		if v, confirmed := flags[key]; !confirmed || v {
			t.Fatal("missing verified recovery", key, flags)
		}
	}
}
