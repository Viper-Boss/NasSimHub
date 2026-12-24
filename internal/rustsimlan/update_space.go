// SPDX-License-Identifier: AGPL-3.0-only
package rustsimlan

import "strings"

const maxSafeBytes = 1<<53 - 1

type slotVersion struct {
	Epoch    uint64
	Manifest string `json:"manifest_sha256"`
}

type cleanupSlot struct {
	Version slotVersion
	Bytes   *uint64
}

type cleanupInventory struct {
	Format      int
	Current     slotVersion
	Reclaimable []cleanupSlot
	Unlisted    []cleanupSlot
	RotatesOut  *cleanupSlot `json:"rotates_out"`
}

type spaceReading struct {
	Available *uint64 `json:"available_bytes"`
	Reserve   *uint64 `json:"reserve_bytes"`
}
type trialReading struct {
	spaceReading
	Format     int
	SameVolume bool    `json:"same_volume"`
	Databases  *uint64 `json:"database_bytes"`
}

// SpacePlan is never a submission receipt. Both required amounts are measured
// against the free space BEFORE upload, without credit for future deletions.
type SpacePlan struct {
	Package     uint64   `json:"package_bytes"`
	Free        uint64   `json:"available_bytes"`
	Upload      uint64   `json:"upload_required"`
	Trial       *uint64  `json:"trial_required,omitempty"`
	Reclaimable *uint64  `json:"reclaimable_bytes,omitempty"`
	Protected   []uint64 `json:"protected_epochs,omitempty"`
}

func (p *SpacePlan) blocked() bool {
	if p == nil {
		return false
	}
	if p.Upload > p.Free {
		return true
	}
	return p.Trial != nil && *p.Trial > p.Free && (p.Reclaimable == nil || *p.Reclaimable < *p.Trial-p.Free)
}

func (s uploadStatus) spacePlan(size, installed uint64) *SpacePlan {
	u := s.UploadSpace
	if !s.Available || !s.Submit || size < 76 || size > MaxUpdateBytes || installed == 0 || u == nil || u.Available == nil || u.Reserve == nil || *u.Available > maxSafeBytes || *u.Reserve > maxSafeBytes-size {
		return nil
	}
	p := &SpacePlan{Package: size, Free: *u.Available, Upload: size + *u.Reserve}
	t := s.TrialSpace
	if t != nil && t.Format == 1 && t.SameVolume && t.Available != nil && *t.Available == p.Free &&
		t.Reserve != nil && *t.Reserve == *u.Reserve && *t.Reserve == 16<<20 &&
		t.Databases != nil && *t.Databases <= maxSafeBytes-2*size-*t.Reserve {
		trial := 2*size + *t.Databases + *t.Reserve
		p.Trial = &trial
	}
	p.Protected, p.Reclaimable = s.inventory(installed)
	return p
}

// Never count unlisted slots, rotating backups, duplicate hashes or a
// snapshot referring to another version. Only explicitly listed slots count.
func (s uploadStatus) inventory(installed uint64) ([]uint64, *uint64) {
	r, c := s.Retention, s.Cleanup
	if r.Format != 1 || r.Current.Epoch != installed || r.Backups == nil || len(r.Backups) > 2 {
		return nil, nil
	}
	seen := map[string]bool{}
	accept := func(v slotVersion) bool {
		h := strings.ToLower(v.Manifest)
		if v.Epoch == 0 || v.Epoch > maxSafeBytes || !validHex(h, 32) || seen[h] {
			return false
		}
		seen[h] = true
		return true
	}
	if !accept(r.Current) {
		return nil, nil
	}
	kept := []uint64{installed}
	for _, v := range r.Backups {
		if v.Epoch >= kept[len(kept)-1] || !accept(v) {
			return nil, nil
		}
		kept = append(kept, v.Epoch)
	}
	if c == nil || c.Format != 1 || c.Current != r.Current || c.Reclaimable == nil || c.Unlisted == nil || len(c.Reclaimable) > 6 || len(c.Unlisted) > 6 ||
		(len(r.Backups) == 2) != (c.RotatesOut != nil) || c.RotatesOut != nil && (c.RotatesOut.Version != r.Backups[1] || c.RotatesOut.Bytes == nil || *c.RotatesOut.Bytes > maxSafeBytes) {
		return kept, nil
	}
	var total uint64
	for _, slot := range c.Unlisted {
		if !accept(slot.Version) || slot.Bytes == nil || *slot.Bytes > maxSafeBytes {
			return kept, nil
		}
	}
	for _, slot := range c.Reclaimable {
		if !accept(slot.Version) || slot.Bytes == nil || *slot.Bytes > maxSafeBytes-total {
			return kept, nil
		}
		total += *slot.Bytes
	}
	return kept, &total
}
