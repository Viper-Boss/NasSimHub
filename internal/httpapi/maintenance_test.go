// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMaintenanceBoundaryAndJobs(t *testing.T) {
	o, e := hubParse([]byte(`{"maintenance":true,"maintenanceFrom":"23:15","maintenanceTo":"01:30","zone":"Asia/Shanghai"}`))
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 15, 15, 0, 0, time.UTC)
	for offset, want := range map[int]bool{-1: false, 0: true, 60: true, 134: true, 135: false, 136: false} {
		if o.permitsMaintenance(now.Add(time.Duration(offset)*time.Minute)) != want {
			t.Fatal(offset)
		}
	}
	for _, raw := range []string{`{"maintenance":true,"maintenanceFrom":"05:00"}`, `{"maintenanceTo":"12:60"}`, `{"maintenanceTo":"2:15"}`} {
		if _, e := hubParse([]byte(raw)); e == nil {
			t.Fatal(raw)
		}
	}
	api := &API{}
	api.hub.options = o
	s := &rolloutState{Started: 1}
	s.Stage = "next"
	s.Index = 1
	f := &fleetRollout{maintenance: api.automaticWorkHold}
	if !f.deferAutomatic(s, now.Add(-time.Hour)) || s.Reason != "maintenanceWindow" {
		t.Fatal("new upload outside window")
	}
	api.hub.jobs = map[string]bool{"manual": true}
	if !f.deferAutomatic(s, now) || s.Reason != "maintenanceBusy" {
		t.Fatal("job not held")
	}
	api.hub.jobs = nil
	api.hub.busy = true
	if !f.deferAutomatic(s, now) {
		t.Fatal("backup not held")
	}
	api.hub.busy = false
	if f.deferAutomatic(s, now) || s.Started != now.Unix() || s.Index != 1 || s.Stage != "next" || s.Reason != "" {
		t.Fatal("did not resume at same target", s)
	}
}
func TestSIMRoutingInput(t *testing.T) {
	for _, raw := range []string{`{"backupLine":"a"}`, `{"routeFrom":4}`, `{"preferredPrefixes":"12,+"}`, `{"lastTopUp":"2026-02-30"}`} {
		v := hubSIM{ID: "line:a"}
		if json.Unmarshal([]byte(raw), &v) != nil || v.validRoute() {
			t.Fatal(raw)
		}
	}
	v := hubSIM{ID: "line:a"}
	if json.Unmarshal([]byte(`{"blockRoamingSMS":true,"blockRoamingCalls":true,"preferredPrefixes":"+1,021","routeFrom":23,"routeTo":6}`), &v) != nil || !v.validRoute() || !v.BlockRoamingSMS || !v.BlockRoamingCalls {
		t.Fatal(v)
	}
}
