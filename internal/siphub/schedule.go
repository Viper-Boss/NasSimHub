// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import "time"

// IncomingPlan lets other answering services yield to the extension legs,
// including the interval between a phone answering and the SIM lease commit.
type IncomingPlan struct {
	Action   string
	RingTime time.Duration
	Busy     bool
}

func (m *Manager) IncomingPlan(line string) IncomingPlan {
	if m == nil {
		return IncomingPlan{}
	}
	if !m.mu.TryLock() {
		return IncomingPlan{Busy: true}
	}
	defer m.mu.Unlock()
	if !m.config.Enabled {
		return IncomingPlan{}
	}
	for _, r := range m.config.Lines {
		if r.LineID != line || len(r.Ring) == 0 {
			continue
		}
		r, _ = r.effective(time.Now())
		groups, interval := r.stages()
		result := IncomingPlan{Action: r.NoAnswer, RingTime: time.Duration(len(groups)) * interval}
		if g := m.gateway; g != nil {
			g.mu.Lock()
			result.Busy = g.busy[line] || g.paused || len(g.noAnswerBlocked[line]) > 0
			g.mu.Unlock()
		}
		return result
	}
	return IncomingPlan{}
}
