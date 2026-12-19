// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestSIMAlertEvidence(t *testing.T) {
	p := &managedPeer{online: true, routes: &SelectedPaths{}}
	p.line.State = "searching"
	f := &Fleet{peers: map[string]*managedPeer{"test-peer": p}}
	for _, tc := range []struct{ state, alert string }{
		{"locked", "sim_locked"}, {"absent", "sim_absent"},
		{"", "network"}, {"observing", "network"}, {"unavailable", "network"},
		{"unexpected", "network"},
	} {
		var sample LineStatus
		if err := json.Unmarshal([]byte(`{"sim_state":"`+tc.state+`","cellular_state":"unregistered","sim_inserted":false}`), &sample); err != nil {
			t.Fatal(err)
		}
		d := &p.diagnostics
		d.record(p, sample, time.Now())
		d.SMSReadFailed = tc.alert != "network"
		if snapshot := d.view(p); !slices.Equal(snapshot.Alerts, []string{tc.alert}) || snapshot.SIMState == "unexpected" {
			t.Fatalf("unexpected SIM evidence for %q: %+v", tc.state, snapshot)
		}
		if counts := f.AlertCounts(); len(counts) != 1 || counts[tc.alert] != 1 {
			t.Fatalf("duplicate SIM warnings: %v", counts)
		}
	}
	p.line.State = "registered"
	p.diagnostics.record(p, LineStatus{CellularState: "registered", SIMState: "absent"}, time.Now())
	if snapshot := p.diagnostics.view(p); len(snapshot.Alerts) != 0 || snapshot.SIMState != "" {
		t.Fatal("contradictory SIM state")
	}
	p.diagnostics.record(p, LineStatus{SIMState: "locked"}, time.Now())
	p.online = false
	if snapshot := p.diagnostics.view(p); !slices.Equal(snapshot.Alerts, []string{"offline"}) || snapshot.SIMState != "" {
		t.Fatal("offline device reported stale SIM status")
	}
}
