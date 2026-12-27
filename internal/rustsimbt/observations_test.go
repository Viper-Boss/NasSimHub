// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFourStickIncidentDrill(t *testing.T) {
	f, nodes, db := buildFourStickFleet(t)
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE node_incidents(peer BLOB PRIMARY KEY, samples BLOB)"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	poll := func() {
		var wg sync.WaitGroup
		for _, p := range f.all() {
			wg.Go(func() { _ = p.poll(ctx) })
		}
		wg.Wait()
	}
	for i, s := range nodes {
		s.mu.Lock()
		switch i {
		case 0:
			s.online = false
		case 1:
			s.epoch = 0
		case 2:
			s.registered = false
		case 3:
			s.timeoutNext["/api/calls/status?observe=1&history=1"] = true
		}
		s.mu.Unlock()
	}
	poll()
	views := f.List()
	if views[0].Diagnostics.Layers.Management == "online" || views[0].Online {
		t.Fatal("unreachable peer shown online")
	}
	for _, i := range []int{1, 3} {
		if v := views[i]; v.Online || v.Diagnostics.Layers.Management != "online" || v.Diagnostics.Layers.Score != nil || v.Diagnostics.Layers.Voice != "waiting" {
			t.Fatalf("wrong fence #%d: %+v", i, v.Diagnostics.Layers)
		}
	}
	if l := views[2].Diagnostics.Layers; l.Network != "searching" || l.Management != "online" || l.Score == nil || *l.Score != 70 {
		t.Fatal(l)
	}
	if views[3].Diagnostics.Layers.FailureAt != "catalogue" {
		t.Fatal("missing poll stage")
	}
	for _, s := range nodes {
		s.mu.Lock()
		s.epoch = 2
		s.online = true
		s.registered = true
		s.mu.Unlock()
	}
	poll()
	for _, p := range f.all() {
		v := p.view()
		if !v.Registered || !v.Online || v.LineEpoch != 2 || len(v.Diagnostics.Incidents) < 3 || v.Diagnostics.Layers.Voice != "ready" {
			t.Fatal(v.Diagnostics)
		}
		f.persistObservations(ctx, p, time.Now())
		fresh := &managedPeer{profile: p.profile}
		f.restoreObservations(fresh)
		raw, _ := json.Marshal(fresh.observed.changes)
		if len(fresh.observed.changes) != len(v.Diagnostics.Incidents) || strings.Contains(string(raw), "Carrier-") || strings.Contains(string(raw), "sim-stick") {
			t.Fatalf("journal %s", raw)
		}
	}
	// Clearing a lease or revoking identity must not keep a green management status.
	p := f.peers[nodes[0].agentID]
	nodes[0].mu.Lock()
	nodes[0].agentID = "wrong-device"
	nodes[0].epoch++
	nodes[0].mu.Unlock()
	if !errors.Is(p.poll(ctx), ErrDenied) || p.view().Diagnostics.Layers.Management == "online" {
		t.Fatal("bad identity was trusted")
	}
}
func TestRadioTimelineAndHealth(t *testing.T) {
	var r RadioBoot
	_ = json.Unmarshal([]byte(`{"resets":1,"last":37,"recovery":7,"reason":"intentional","wifi":20,"modem":14}`), &r)
	s := uint64(49)
	n := uint64(54)
	bad := uint64(500)
	now := time.Now()
	p := &managedPeer{online: true, last: now, resources: Resources{Uptime: 60}}
	p.line.State = "registered"
	p.line.Capabilities.Media = true
	p.line.Capabilities.MessagingInterface = true
	p.observed.stages = BootStages{SIM: &s, Registered: &n, IMS: &bad}
	d := Diagnostics{SystemHealth: &SystemHealth{Radio: &r}, Alerts: []string{"modem_reset"}, Availability: Availability{State: "online"}}
	v := p.layers(d, now)
	if len(v.Timeline) != 7 || v.Timeline[3].Name != "reset" || v.Timeline[4].Seconds != 44 || v.Score == nil || *v.Score != 85 {
		t.Fatalf("timeline %#v", v)
	}
	for _, raw := range []string{`{"last":300,"resets":0,"reason":"none"}`, `{"reason":"raw"}`, `{"reason":"intentional","resets":1,"last":-5}`} {
		if json.Unmarshal([]byte(raw), &r) != nil || r.Reason != "" {
			t.Fatal("invalid telemetry accepted")
		}
	}
}
func TestIncidentsAreBoundedAndDebounced(t *testing.T) {
	p := &managedPeer{}
	for i := 0; i < 300; i++ {
		p.line.State = []string{"searching", "registered"}[i%2]
		for range 2 {
			p.observed.observe(p, LineStatus{}, "", nil, time.Now())
		}
	}
	if len(p.observed.changes) != 64 || p.observed.revision != 300 {
		t.Fatal("incident storm")
	}
}

func TestDataPolicyNeverDefaultsToOff(t *testing.T) {
	now := time.Now()
	p := &managedPeer{online: true, last: now}
	p.line.State = "registered"
	d := Diagnostics{Availability: Availability{State: "online"}}
	for _, tc := range []struct{ reg, reported, want string }{
		{"home", "home_only", "home_only"}, {"roaming", "allowed", "allowed"}, {"roaming", "", ""},
		{"", "allowed", ""}, {"roaming", "arbitrary", ""},
	} {
		p.observed.observe(p, LineStatus{Registration: tc.reg, DataRoamingPolicy: tc.reported}, "", nil, now)
		if l := p.layers(d, now); l.DataRoamingPolicy != tc.want {
			t.Fatal(l)
		}
		if p.layers(d, now.Add(16*time.Second)).DataRoamingPolicy != "" {
			t.Fatal("stale policy")
		}
	}
}
