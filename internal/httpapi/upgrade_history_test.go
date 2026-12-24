// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/binary"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
	"github.com/human-agent65535/modemdeck/internal/updatecheck"
)

func TestUpgradeHistoryPersistenceAndBinding(t *testing.T) {
	dir := t.TempDir()
	var log upgradeLog
	log.open(dir)
	device := "device-private-01234567"
	key := log.start("cached", device, "218", "219", 9)
	r := rustsimlan.UpdateReceipt{Request: "private-request", Manifest: "private-manifest", Epoch: 219, State: "received"}
	log.change(key, func(row *upgradeEntry) { row.submitted(r, nil, time.Now().UnixMilli()) })
	st, err := os.Stat(log.path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("history file %v %v", st, err)
	}
	api := &API{}
	next := &api.hub.upgrades
	next.open(dir)
	r.Phase = "confirmed"
	next.receipt("other", r)
	for i := 0; i < 3; i++ {
		bad := r
		switch i {
		case 0:
			bad.Request += "2"
		case 1:
			bad.Manifest += "2"
		case 2:
			bad.Epoch++
		}
		next.receipt(device, bad)
	}
	rows, ok := next.snapshot()
	if !ok || len(rows) != 1 || rows[0].Status != "received" || rows[0].Finished != 0 {
		t.Fatal(rows)
	}
	next.expire(time.Now().Add(16 * time.Minute))
	if next.entries[0].Status != "unknown" {
		t.Fatal("timeout must not mean success")
	}
	next.receipt(device, r)
	r.Phase = "restored"
	next.receipt(device, r)
	if next.entries[0].Status != "confirmed" {
		t.Fatal(next.entries)
	}
	w := httptest.NewRecorder()
	api.showUpgradeHistory(w, nil)
	if strings.Contains(w.Body.String(), "private") || !strings.Contains(w.Body.String(), "01234567") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Body.String())
	}
}

func TestUpgradeHistoryObservations(t *testing.T) {
	row := upgradeEntry{upgradeSummary: upgradeSummary{Device: "test", From: "218", To: "219", Started: 1000, Status: "received"}, Line: 9, Request: "request"}
	d := rustsimbt.DeviceView{ID: "test", Online: true, Registered: true, LineEpoch: 10, Seen: time.Unix(2, 0)}
	d.Resources.Version = 219
	row.observe(d)
	d.LineEpoch = 9
	row.observe(d)
	row.observe(d)
	if row.Status != "received" {
		t.Fatal("duplicate or swapped SIM counted twice")
	}
	d.Seen = time.Unix(3, 0)
	row.observe(d)
	if row.Status != "running" || row.Finished != 0 {
		t.Fatal(row)
	}
	d.Resources.Version = 218
	d.Seen = time.Unix(4, 0)
	row.observe(d)
	if row.Status != "rollback" {
		t.Fatal(row)
	}
}

func TestUpgradeHistoryInstaller(t *testing.T) {
	var log upgradeLog
	log.start("native", "", "v1.1.0", "v1.2.0", 0)
	at := time.Now().Unix()
	s := installerStatus{Tag: "v1.2.0", Status: "success", At: at - 10}
	log.native(s)
	if log.entries[0].Status != "pending" {
		t.Fatal("stale installer status")
	}
	s.At = at
	s.Status = "rollback_failed"
	log.native(s)
	log.native(s)
	if len(log.entries) != 1 || log.entries[0].Status != "rollback_failed" {
		t.Fatal(log.entries)
	}
	log.start("native", "", "v1.1.0", "v1.2.0", 0)
	log.native(s)
	if log.entries[0].Status != "pending" {
		t.Fatal("reused receipt")
	}
	base := time.Now()
	op := updatecheck.Operation{ID: "docker", State: updatecheck.OperationRunning, TargetVersion: "1.3.0", StartedAt: base.Add(time.Minute).Format(time.RFC3339)}
	log.managed(op, "1.1.0")
	op.FinishedAt = base.Add(2 * time.Minute).Format(time.RFC3339)
	op.State = updatecheck.OperationFailed
	op.Components = []updatecheck.OperationComponent{{State: updatecheck.OperationComponentRolledBack}}
	log.managed(op, "")
	if len(log.entries) != 3 || log.entries[0].Status != "rollback" || log.entries[0].Finished-log.entries[0].Started != 60000 {
		t.Fatal(log.entries)
	}
}

func TestUpgradeHistoryBoundsAndFailure(t *testing.T) {
	var l upgradeLog
	key := l.start("native", "", "", "", 0)
	for i := 0; i < historyLimit+5; i++ {
		l.add(upgradeEntry{upgradeSummary: upgradeSummary{Finished: 1, Status: "success"}})
	}
	if len(l.entries) != historyLimit || l.entries[0].ID != key {
		t.Fatal("lost active entry")
	}
	d := t.TempDir()
	if err := os.WriteFile(d+"/upgrade-history.json", []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	var broken upgradeLog
	broken.open(d)
	broken.start("native", "", "", "", 0)
	if _, ok := broken.snapshot(); ok {
		t.Fatal("false storage health")
	}
	if b, _ := os.ReadFile(broken.path); string(b) != "incomplete" {
		t.Fatal("overwrote damaged history")
	}
	pkg := make([]byte, 120)
	copy(pkg, "RSHAPP01")
	n := copy(pkg[12:], `{"epoch":219}`)
	binary.BigEndian.PutUint32(pkg[8:12], uint32(n))
	if requestedEpoch(pkg) != "219" || requestedEpoch(pkg[:18]) != "" {
		t.Fatal("invalid version hint")
	}
	var row upgradeEntry
	row.submitted(rustsimlan.UpdateReceipt{}, rustsimlan.UpdateError("space"), 55)
	if row.Reason != "space" || row.Status != "failed" {
		t.Fatal(row)
	}
	row.submitted(rustsimlan.UpdateReceipt{}, rustsimlan.UpdateError("transfer"), 56)
	if row.Status != "unknown" {
		t.Fatal(row)
	}
}

func TestUpgradeObservationBreaksAndLateReceipt(t *testing.T) {
	d := rustsimbt.DeviceView{ID: "stick", Online: true, Registered: true, LineEpoch: 1, Seen: time.Unix(2, 0)}
	d.Resources.Version = 220
	for _, gap := range []rustsimbt.DeviceView{{}, {ID: d.ID, LineEpoch: 1, Online: true}, {ID: d.ID, LineEpoch: 1, Registered: true}, {ID: d.ID, LineEpoch: 2, Online: true, Registered: true}} {
		var log upgradeLog
		log.open(t.TempDir())
		row := upgradeEntry{upgradeSummary: upgradeSummary{Device: d.ID, From: "219", To: "220", Status: "received"}, Line: 1, Request: "req", Manifest: "m"}
		row.observe(d)
		row.observe(gap)
		next := d
		next.Seen = time.Unix(3, 0)
		row.observe(next)
		if row.Status != "received" {
			t.Fatal("counted interrupted samples", row)
		}
		next.Seen = time.Unix(4, 0)
		next.Resources.Version = 219
		row.observe(next)
		if row.Reason != "reverted" {
			t.Fatal(row)
		}
		log.add(row)
		log.receipt(d.ID, rustsimlan.UpdateReceipt{Request: "req", Manifest: "m", Epoch: 220, Phase: "confirmed"})
		if log.entries[0].Status != "confirmed" {
			t.Fatal(log.entries)
		}
	}
}

func TestPartialComponentRollbackCannotMaskRestoreFailure(t *testing.T) {
	var log upgradeLog
	log.open(t.TempDir())
	op := updatecheck.Operation{ID: "mixed", State: updatecheck.OperationRunning, TargetVersion: "1.220", StartedAt: time.Now().Format(time.RFC3339)}
	log.managed(op, "1.219")
	op.State, op.ErrorCode = updatecheck.OperationFailed, "apply_and_rollback_failed"
	op.Components = []updatecheck.OperationComponent{{State: updatecheck.OperationComponentRolledBack}}
	log.managed(op, "")
	if len(log.entries) != 1 || log.entries[0].Status != "rollback_failed" {
		t.Fatal(log.entries)
	}
}

func TestUpgradeHistoryRestartRequiresFreshObservations(t *testing.T) {
	for _, samples := range []int{1, 2} {
		dir := t.TempDir()
		var before, after, final upgradeLog
		before.open(dir)
		id := before.start("cached", "fixture", "219", "220", 1)
		r := rustsimlan.UpdateReceipt{Request: "req", Manifest: "manifest", State: "received", Epoch: 220}
		d := rustsimbt.DeviceView{ID: "fixture", Online: true, Registered: true, LineEpoch: 1, Seen: time.Now().Add(time.Second)}
		d.Resources.Version = 220
		before.change(id, func(row *upgradeEntry) {
			row.submitted(r, nil, time.Now().UnixMilli())
			for range samples {
				row.observe(d)
				d.Seen = d.Seen.Add(time.Second)
			}
		})
		after.open(dir)
		if len(after.entries) != 1 || after.entries[0].Status != "received" || after.entries[0].Seen != 0 {
			t.Fatal("stale samples after restart", after.entries)
		}
		d.Seen = d.Seen.Add(10 * time.Minute)
		after.change(id, func(row *upgradeEntry) { row.observe(d); row.observe(d) })
		if after.entries[0].Status != "received" {
			t.Fatal("first sample counted twice")
		}
		d.Seen = d.Seen.Add(time.Second)
		after.change(id, func(row *upgradeEntry) { row.observe(d) })
		if after.entries[0].Status != "running" {
			t.Fatal("missing fresh observations")
		}
		r.Phase = "confirmed"
		after.receipt(d.ID, r)
		final.open(dir)
		if len(final.entries) != 1 || final.entries[0].Status != "confirmed" {
			t.Fatal("lost receipt binding or terminal outcome")
		}
	}
}
