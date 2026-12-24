// SPDX-License-Identifier: AGPL-3.0-only
package rustsimlan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUploadAndTrialSpace(t *testing.T) {
	const m = 1 << 20
	var s uploadStatus
	if err := json.Unmarshal([]byte(`{"available":true,"can_submit":true,"nas_update":true,
 "upload_space":{"available_bytes":60817408,"reserve_bytes":16777216},
 "trial_space":{"format":1,"same_volume":true,"available_bytes":60817408,"database_bytes":4194304,"reserve_bytes":16777216}}`), &s); err != nil {
		t.Fatal(err)
	}
	plan := func() *SpacePlan { return s.spacePlan(22*m, 223) }
	for _, free := range []uint64{58 * m, 64*m - 1, 64 * m, 65 * m} {
		*s.UploadSpace.Available = free
		*s.TrialSpace.Available = free
		p := plan()
		if p == nil || p.Upload != 38*m || p.Trial == nil || *p.Trial != 64*m || p.blocked() != (free < 64*m) {
			t.Fatalf("unexpected preflight %d: %+v", free, p)
		}
	}
	*s.TrialSpace.Available = 58 * m
	if plan().Trial != nil {
		t.Fatal("mismatched sample")
	}
	*s.UploadSpace.Available = 58 * m
	if p := plan(); *p.Trial-p.Free != 6*m || !p.blocked() {
		t.Fatal("trial undercount")
	}
	s.TrialSpace.SameVolume = false
	if p := plan(); p.Trial != nil || p.blocked() {
		t.Fatal("cross-volume estimate")
	}
	s.TrialSpace.SameVolume = true
	*s.TrialSpace.Databases = ^uint64(0)
	if plan().Trial != nil {
		t.Fatal("overflow")
	}
	s.TrialSpace = nil
	*s.UploadSpace.Available = 38*m - 1
	if !plan().blocked() {
		t.Fatal("legacy upload undercount")
	}
	*s.UploadSpace.Available++
	if plan().blocked() || plan().Trial != nil {
		t.Fatal("legacy trial")
	}
	s.Submit = false
	if plan() != nil {
		t.Fatal("unauthorized data")
	}
	s.Submit = true
	s.UploadSpace = nil
	if plan() != nil || plan().blocked() {
		t.Fatal("missing data")
	}
}

func TestReclaimIsConditionalAndBoundToLiveInventory(t *testing.T) {
	const m = 1 << 20
	ver := func(i uint64, h string) slotVersion { return slotVersion{i, strings.Repeat(h, 64)} }
	s := uploadStatus{Available: true, Submit: true}
	free, reserve, db, reclaim := uint64(58*m), uint64(16*m), uint64(4*m), uint64(6*m)
	s.UploadSpace = &spaceReading{&free, &reserve}
	s.TrialSpace = &trialReading{*s.UploadSpace, 1, true, &db}
	s.Retention.Format = 1
	s.Retention.Current = ver(223, "a")
	s.Retention.Backups = []slotVersion{ver(220, "b"), ver(219, "c")}
	s.Cleanup = &cleanupInventory{Format: 1, Current: s.Retention.Current, RotatesOut: &cleanupSlot{ver(219, "c"), &free},
		Reclaimable: []cleanupSlot{{ver(200, "d"), &reclaim}}, Unlisted: []cleanupSlot{{ver(199, "e"), &free}}}
	plan := func() *SpacePlan { return s.spacePlan(22*m, 223) }
	if p := plan(); p.blocked() || *p.Reclaimable != 6*m || p.Free != 58*m || len(p.Protected) != 3 {
		t.Fatal("invalid inventory")
	}
	reclaim--
	if !plan().blocked() {
		t.Fatal("rotating or manual slots were counted")
	}
	reclaim = 40 * m
	free = 37 * m
	if !plan().blocked() {
		t.Fatal("reclaim before upload")
	}
	free = 58 * m
	if p := s.spacePlan(22*m, 224); p.Reclaimable != nil || p.Protected != nil {
		t.Fatal("stale inventory")
	}
	s.Cleanup.Reclaimable[0].Version = ver(220, "B")
	if !plan().blocked() {
		t.Fatal("duplicate protected manifest")
	}
	s.Cleanup.Current = ver(222, "f")
	if plan().Reclaimable != nil {
		t.Fatal("accepted stale cleanup")
	}
}
