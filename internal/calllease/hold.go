// SPDX-License-Identifier: AGPL-3.0-only
package calllease

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/store"
	"strings"
)

// Held calls retain the same holder, subject and physical line. Only the
// foreground media slot is available to another SIM of this session.
func (m *Manager) SetHold(ctx context.Context, id string, owner Owner, hold bool, commit func() error) error {
	if commit == nil || owner.HolderID == "" || owner.SubjectID == "" {
		return ErrInvalidArgument
	}
	call, err := m.leaseableCall(ctx, id)
	if err != nil {
		return err
	}
	if call.ID != id || call.Phase != "active" || !call.MediaAvailable {
		return ErrCallNotActive
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.findCallLocked(id)
	if r == nil || r.holderID != owner.HolderID || r.subjectID != owner.SubjectID {
		return ErrNotOwner
	}
	if !m.initialized || r.ending || r.lineID == "" || strings.TrimSpace(call.LineID) != r.lineID || r.held == hold || (!r.mediaAlive && !m.now().Before(r.orphanAt)) {
		return ErrCallNotActive
	}
	for _, other := range m.records {
		if other == r {
			continue
		}
		if other.lineID == r.lineID && recordBlocksLine(other) {
			return ErrCallOwned
		}
		if !hold && other.holderID == r.holderID && !other.held {
			return ErrHolderBusy
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := commit(); err != nil {
		return err
	}
	r.held = hold
	r.mediaAlive = false
	r.orphanAt = m.now().UTC().Add(m.duration)
	return nil
}

func (m *Manager) waitingForMeLocked(call store.Call, r *record, holder string) bool {
	if !m.initialized || call.Direction != "incoming" || call.Phase != "ringing" || unclaimedControlState(call) != ControlAvailable || (r != nil && (r.ending || r.holderID != "")) {
		return false
	}
	waiting := false
	for _, other := range m.records {
		if other == r {
			continue
		}
		if other.lineID == call.LineID && recordBlocksLine(other) {
			return false
		}
		if other.holderID == holder && !other.ending && !other.held && other.callID != "" {
			waiting = true
		}
	}
	return waiting
}
