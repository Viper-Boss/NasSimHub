// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHealthTransportAndFreshness(t *testing.T) {
	raw := `{"system_health":{"schema":1,"boot":"critical","storage":"warning","pre_eol":2,"life_time_a":0,"life_time_b":0,"free_mb":90,"write_mb":3,"read_only":false,"io_errors":0,"last_shutdown":"incomplete","shutdown_seconds":308,"blocked_unit":"ssh.service","recovery":"backoff","attempts":3,"age_seconds":33,"extra":"private marker"}}`
	var line LineStatus
	if json.Unmarshal([]byte(raw), &line) != nil || !line.SystemHealth.valid() {
		t.Fatal("report rejected")
	}
	p := &managedPeer{online: true, last: time.Now()}
	d := Diagnostics{SystemHealth: line.SystemHealth}
	result := d.view(p)
	for _, code := range []string{"boot_fault", "disk_risk", "slow_stop", "recovery_paused"} {
		if !slices.Contains(result.Alerts, code) {
			t.Fatal(code, result.Alerts)
		}
	}
	data, _ := json.Marshal(result)
	if strings.Contains(string(data), "private marker") {
		t.Fatal("unexpected data forwarded")
	}
	p.online = false
	if d.view(p).SystemHealth != nil {
		t.Fatal("offline telemetry")
	}
	p.online = true
	p.last = time.Now().Add(-2 * time.Minute)
	if d.view(p).SystemHealth != nil || d.view(p).Availability.State != "stale" {
		t.Fatal("cached report")
	}
	p.last = time.Now()
	h := line.SystemHealth
	h.Unit = "secret.service"
	if d.view(p).SystemHealth != nil {
		t.Fatal("unrecognized unit")
	}
	h.Unit = "unknown"
	h.Age = 151
	if h.valid() {
		t.Fatal("expired")
	}
	h.Age = 1
	h.PreEOL = 0
	h.Storage = "unknown"
	h.Boot = "ok"
	h.Shutdown = "normal"
	h.Recovery = "idle"
	if len(h.alerts()) != 0 {
		t.Fatal("invalid eMMC warning")
	}
	if (Diagnostics{}).view(p).SystemHealth != nil {
		t.Fatal("legacy device")
	}
}

func TestAvailabilityIsolatedDebouncedRecovery(t *testing.T) {
	now := time.Now()
	a, b := &managedPeer{}, &managedPeer{}
	b.online = true
	b.last = now
	a.diagnostics.Availability.restored("wifi", false, now)
	f := &Fleet{peers: map[string]*managedPeer{"a": a, "b": b}}
	for i := 0; i < 2; i++ {
		a.diagnostics.Availability.failed("timeout", now)
	}
	if f.AlertCounts()["offline"] != 0 || a.diagnostics.view(a).Availability.State != "retrying" {
		t.Fatal("premature alert")
	}
	a.diagnostics.Availability.failed("timeout", now)
	if f.AlertCounts()["offline"] != 1 || b.diagnostics.view(b).Availability.State != "online" {
		t.Fatal("isolation")
	}
	a.updating = true
	if f.AlertCounts()["offline"] != 0 {
		t.Fatal("upgrade noise")
	}
	a.updating = false
	a.diagnostics.Availability.restored("usb", false, now.Add(20*time.Second))
	a.online = true
	a.last = now
	got := a.diagnostics.view(a).Availability
	if got.Failures != 0 || got.Since != nil || got.Reason != "" || got.OutageSeconds != 20 || got.ReconnectedBy != "route_change" {
		t.Fatal(got)
	}
	a.diagnostics.Availability.failed("unknown", now)
	a.diagnostics.Availability.restored("usb", true, now.Add(time.Minute))
	if a.diagnostics.Availability.ReconnectedBy != "restart" {
		t.Fatal("restart")
	}
}

func TestFailureEvidenceDoesNotLeakOrGuess(t *testing.T) {
	for reason, err := range map[string]error{"timeout": context.DeadlineExceeded, "identity": ErrDenied, "refused": syscall.ECONNREFUSED, "unreachable": syscall.EHOSTUNREACH, "unknown": errors.New("private marker")} {
		route := routeCandidate{"wifi", func(context.Context, byte) (net.Conn, error) { return nil, err }}
		s := SelectedPaths{current: "wifi", verifiedAt: time.Now()}
		_, e := s.selectDial(context.Background(), controlChannel, []routeCandidate{route})
		if !errors.Is(e, errNoRoute) || !errors.Is(e, ErrDenied) || classifyFailure(e) != reason || strings.Contains(e.Error(), "private marker") {
			t.Fatal(reason, e)
		}
	}
	if mergeFailure("timeout", ErrDenied) != "mixed" {
		t.Fatal("ambiguous path")
	}
}

func TestOptionalHealthInvalidDoesNotDropLine(t *testing.T) {
	for _, v := range []string{"null", "true", "{}", "{\"schema\":1,\"io_errors\":-1}", "{\"storage\":\"private marker\"}"} {
		var sample LineStatus
		if err := json.Unmarshal([]byte(`{"line_epoch":17,"system_health":`+v+"}"), &sample); err != nil || sample.LineEpoch != 17 || sample.SystemHealth.valid() {
			t.Fatal("optional health broke line", err)
		}
	}
}
