// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
)

// Optional, admin-imported QMI sample. Never changes call routing, the SIM,
// the modem's configuration, or an observed call bearer.
type VoiceCheck struct {
	Epoch uint64 `json:"line_epoch"`
	agentclient.NodeVoiceCheck
}

func (v *VoiceCheck) forLine(epoch uint64, now time.Time) *agentclient.NodeVoiceCheck {
	if v == nil || epoch == 0 || v.Epoch != epoch || v.CheckedAt.After(now) || now.Sub(v.CheckedAt) > 24*time.Hour {
		return nil
	}
	switch v.Result {
	case "volte", "vowifi", "unregistered", "unknown":
		out := v.NodeVoiceCheck
		return &out
	}
	return nil
}

func (f *Fleet) RecordVoiceCheck(id string, value VoiceCheck) error {
	f.edit.Lock()
	defer f.edit.Unlock()
	f.mu.RLock()
	p := f.peers[id]
	f.mu.RUnlock()
	if p == nil {
		return ErrInvalid
	}
	others := f.profiles(id)
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	sample := value.forLine(p.epoch, now)
	if !p.online || sample == nil || now.Sub(value.CheckedAt) > 2*time.Minute {
		return ErrInvalid
	}
	if old := p.profile.VoiceCheck.forLine(p.epoch, now); old != nil && !old.CheckedAt.Before(value.CheckedAt) {
		return ErrInvalid
	}
	profile := p.profile
	profile.VoiceCheck = &value
	if err := f.save(append(others, profile)); err != nil {
		return err
	}
	p.profile.VoiceCheck = &value
	p.line.NodeVoice = sample
	return nil
}
