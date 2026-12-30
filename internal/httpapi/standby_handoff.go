// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

// The NAS never derives ownership from reachability. The device owner
// independently revokes the old single-peer grant and issues a fresh code.
type standbyConfirmation struct {
	Direction string `json:"direction"`
	Ticket    string `json:"ticket"`
	Isolated  bool   `json:"isolated"`
	Revoked   bool   `json:"revoked"`
	Idle      bool   `json:"idle"`
}
type standbyTarget struct {
	Session   string
	Direction string
	Route     rustsimbt.NetworkRoute
	Policy    rustsimbt.Policy
}
type standbyChecks struct {
	mu sync.Mutex
	// One outstanding preflight per device, including across admin sessions.
	entries map[string]standbyCheck
}
type standbyCheck struct {
	target  standbyTarget
	ticket  string
	expires time.Time
}

func (t standbyTarget) valid() bool {
	return (t.Direction == "takeover" || t.Direction == "failback") && t.Session != "" && !t.Policy.Forward
}
func (s *standbyChecks) issue(t standbyTarget, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = map[string]standbyCheck{}
	}
	for cert, v := range s.entries {
		if !now.Before(v.expires) {
			delete(s.entries, cert)
		}
	}
	if !t.valid() || len(s.entries) >= 64 {
		return ""
	}
	ticket := rand.Text()
	s.entries[t.Route.Certificate] = standbyCheck{t, ticket, now.Add(5 * time.Minute)}
	return ticket
}
func (s *standbyChecks) consume(t standbyTarget, confirm standbyConfirmation, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.entries[t.Route.Certificate]
	if !ok || v.ticket != confirm.Ticket || v.target.Session != t.Session {
		return false
	}
	// Consume before attempting the device write, even for rejected changes
	// and lost responses. Never automatically retry an ambiguous pairing.
	delete(s.entries, t.Route.Certificate)
	return t.valid() && t == v.target && confirm.Direction == t.Direction && confirm.Isolated && confirm.Revoked && confirm.Idle && now.Before(v.expires)
}
