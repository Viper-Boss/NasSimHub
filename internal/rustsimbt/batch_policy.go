// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import "time"

// Bound the operation to an explicit set of paired agents. Both policies are
// mandatory, including all-off. No path, key or SIM identity can be imported.
type PolicyChange struct {
	ID     string  `json:"id"`
	Epoch  uint64  `json:"line_epoch"`
	Before *Policy `json:"before"`
	After  *Policy `json:"after"`
}

func (f *Fleet) BatchPolicy(changes []PolicyChange, apply bool) error {
	if len(changes) == 0 || len(changes) > 16 {
		return ErrInvalid
	}
	targets := map[string]PolicyChange{}
	for _, v := range changes {
		if v.ID == "" || targets[v.ID].ID != "" || v.Epoch == 0 || v.Before == nil || v.After == nil || *v.Before == *v.After || !v.After.valid() {
			return ErrInvalid
		}
		targets[v.ID] = v
	}
	if !f.edit.TryLock() {
		return ErrDenied
	}
	defer f.edit.Unlock()
	profiles := []Profile{}
	pending := map[*managedPeer]Profile{}
	// Snapshot non-targets under the same writer lock as single-device edits.
	// Lock selected peers in fleet order up to the single atomic save.
	peers := f.all()
	for _, p := range peers {
		if _, ok := targets[p.profile.Credential.Agent]; !ok {
			p.mu.Lock()
			profiles = append(profiles, p.profile)
			p.mu.Unlock()
		}
	}
	now := time.Now()
	for _, p := range peers {
		v, ok := targets[p.profile.Credential.Agent]
		if !ok {
			continue
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.online || p.epoch != v.Epoch || p.updating || p.readingReceipt || len(p.call) != 0 || p.client.OwnedCall() != "" || p.profile.settings() != *v.Before {
			return ErrDenied
		}
		updated := p.profile
		policy := *v.After
		updated.Backups = updated.snapshot(now)
		updated.Policy = &policy
		pending[p] = updated
		profiles = append(profiles, updated)
	}
	if len(pending) != len(targets) {
		return ErrInvalid
	}
	if !apply {
		return nil
	}
	if err := f.save(profiles); err != nil {
		return err
	}
	for p, profile := range pending {
		p.installPolicy(profile)
	}
	return nil
}
