// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDiagnosticsIndependentLTEReadings(t *testing.T) {
	p := &managedPeer{online: true, routes: &SelectedPaths{}}
	p.line.State = "registered"
	d := &p.diagnostics
	now := time.Now()
	dbm, zero := -112, 0
	s := LineStatus{CellularState: "registered", AccessTechnologies: []string{"lte"}, SignalRSRP: &dbm}
	d.record(p, s, now)
	s.SignalRSRP = nil
	s.SignalPercent = &zero
	d.record(p, s, now.Add(time.Second))
	if d.RSRP != nil || d.Signal == nil || *d.Signal != 0 || len(d.History) != 1 {
		t.Fatal("live reading must expire before the next history sample")
	}
	d.record(p, s, now.Add(15*time.Second))
	s.SignalRSRP = &dbm
	d.record(p, s, now.Add(30*time.Second))
	raw, err := json.Marshal(d.view(p))
	if err != nil {
		t.Fatal(err)
	}
	type sample struct {
		RSRP   *int `json:"rsrp"`
		Signal *int `json:"signal"`
	}
	var data struct {
		sample
		History []sample `json:"history"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.RSRP == nil || *data.RSRP != dbm || data.Signal == nil || *data.Signal != 0 ||
		len(data.History) != 3 || data.History[0].RSRP == nil || *data.History[0].RSRP != dbm ||
		data.History[0].Signal != nil || data.History[1].RSRP != nil || data.History[1].Signal == nil {
		t.Fatalf("mixed RSRP and quality or lost gaps: %s", raw)
	}
	p.online = false
	if v := d.view(p); v.Signal != nil || v.RSRP != nil || v.History[2].RSRP == nil {
		t.Fatal("offline status must preserve only historical signal samples")
	}
}

func TestDiagnosticsRSRPEvidence(t *testing.T) {
	for _, tc := range []struct {
		state, radio string
		dbm          int
		ok           bool
	}{
		{"registered", "lte", -40, true},
		{"registered", "lte", -160, true},
		{"registered", "lte", -39, false},
		{"registered", "lte", -161, false},
		{"registered", "gsm", -90, false},
		{"registered", "", -90, false},
		{"searching", "lte", -90, false},
	} {
		p := &managedPeer{routes: &SelectedPaths{}}
		d := &p.diagnostics
		d.record(p, LineStatus{CellularState: tc.state, AccessTechnologies: []string{tc.radio}, SignalRSRP: &tc.dbm}, time.Now())
		if (d.RSRP != nil) != tc.ok || (d.History[0].RSRP != nil) != tc.ok || d.Signal != nil {
			t.Fatalf("wrong signal evidence for %+v", tc)
		}
	}
}
