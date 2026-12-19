// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"database/sql"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEncryptedPolicySnapshots(t *testing.T) {
	box, e := secretbox.New([]byte(strings.Repeat("z", 32)))
	if e != nil {
		t.Fatal(e)
	}
	db := &sql.DB{}
	file := filepath.Join(t.TempDir(), "paired.json")
	f, e := NewFleet(file, box, db)
	if e != nil {
		t.Fatal(e)
	}
	id := "test-policy-device"
	p, e := buildPeer(Profile{Credential: Credential{Agent: id, Key: [32]byte{4}}, Paths: Paths{WiFi: &NetworkRoute{"10.0.0.5", strings.Repeat("ab", 32)}}})
	if e != nil {
		t.Fatal(e)
	}
	f.peers[id] = p
	alt := DefaultPolicy()
	alt.Sync = false
	v, e := f.UpdatePolicy(id, alt)
	if e != nil || len(v.Backups) != 1 {
		t.Fatal(e)
	}
	saved := v.Backups[0]
	data, e := os.ReadFile(file)
	if e != nil || strings.Contains(string(data), "backups") || strings.Contains(string(data), id) {
		t.Fatal("plaintext snapshot")
	}
	f, e = NewFleet(file, box, db)
	if e != nil {
		t.Fatal(e)
	}
	p = f.peers[id]
	p.updating = true
	if _, e = f.RestorePolicy(id, saved.Revision); e != ErrDenied {
		t.Fatal("busy restore")
	}
	p.updating = false
	if _, e = f.RestorePolicy(id, saved.Revision+1); e != ErrInvalid {
		t.Fatal("unknown restore")
	}
	v, e = f.RestorePolicy(id, saved.Revision)
	if e != nil || v.Policy != DefaultPolicy() || v.Backups[0].Policy != alt {
		t.Fatal("restore and undo", e)
	}
	for range 11 {
		p.profile.Backups = p.profile.snapshot(time.Unix(1, 0))
	}
	if len(p.profile.Backups) != 8 || p.profile.Backups[0].Revision <= p.profile.Backups[1].Revision {
		t.Fatal("bounded unique snapshots")
	}
}
func TestHealthBoundaries(t *testing.T) {
	p := &managedPeer{routes: &SelectedPaths{current: "usb"}, online: true}
	p.line.State = "registered"
	temp := 75.0
	free, total := uint64(32<<20), uint64(100<<20)
	p.resources = Resources{Temperature: &temp, AppFree: &free, AppTotal: &total}
	d := &p.diagnostics
	now := time.Now()
	for i := range 124 {
		p.resources.Uptime = uint64(i + 1)
		d.record(p, LineStatus{}, now.Add(time.Duration(i)*time.Minute))
	}
	p.routes.current = "wifi"
	p.resources.Uptime = 2
	d.record(p, LineStatus{}, now.Add(124*time.Minute))
	view := d.view(p)
	if len(view.History) != 120 || view.Restarts != 1 || view.Switches != 1 || !slices.Contains(view.Alerts, "hot") || !slices.Contains(view.Alerts, "space") {
		t.Fatal("invalid health")
	}
	fleet := &Fleet{peers: map[string]*managedPeer{"fixture-device": p}}
	counts := fleet.AlertCounts()
	if counts["hot"] != 1 || counts["restart"] != 1 || counts["space"] != 1 {
		t.Fatal("alert counts")
	}
	p.online = false
	if !slices.Equal(d.view(p).Alerts, []string{"offline"}) {
		t.Fatal("offline alert")
	}
}

func TestRouteHistory(t *testing.T) {
	a := Paths{WiFi: &NetworkRoute{"10.0.0.5", strings.Repeat("af", 32)}}
	b := Paths{WiFi: &NetworkRoute{"10.0.0.6", strings.Repeat("af", 32)}}
	p := Profile{Paths: a}
	now := time.Now()
	q := p.withPaths(b, now)
	if len(p.RouteHistory) != 0 || len(q.routeRevisions()) != 1 || q.Paths.WiFi.Address != b.WiFi.Address {
		t.Fatal("snapshot not isolated")
	}
	restored, ok := q.previousPaths(q.routeRevisions()[0])
	if !ok || *restored.WiFi != *a.WiFi {
		t.Fatal("wrong route")
	}
	if _, ok := p.previousPaths(q.routeRevisions()[0]); ok {
		t.Fatal("revision crossed profiles")
	}
	if len(q.withPaths(b, now).RouteHistory) != 1 {
		t.Fatal("duplicate backup")
	}
	for range 5 {
		q = q.withPaths(a, now).withPaths(b, now)
	}
	if len(q.RouteHistory) != 8 {
		t.Fatal("unbounded history")
	}
	if _, ok := q.previousPaths(now.UnixMilli()); ok {
		t.Fatal("expired revision")
	}
	q.RouteHistory[0].Paths = Paths{}
	if _, ok := q.previousPaths(q.RouteHistory[0].Revision); ok {
		t.Fatal("invalid route")
	}
}
