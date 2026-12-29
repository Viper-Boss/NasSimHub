// SPDX-License-Identifier: AGPL-3.0-only
package callmedia

// SetLocalHold blocks new uplinks before retiring the browser peer. The
// underlying call, recording subscription and other SIMs stay independent.
// The same media -> lease lock order is used by PendingHandoff.Switch.
func (c *Core) SetLocalHold(id string, hold bool, transition func(func() error) error) error {
	if transition == nil {
		return ErrCanceled
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	lifetime := c.lifetimes[id]
	if c.closed || lifetime == nil || lifetime.ctx.Err() != nil || lifetime.held == hold {
		return ErrCanceled
	}
	current := c.owners[id]
	if hold {
		if current == nil || current.ctx.Err() != nil {
			return ErrCallInUse
		}
		s, ok := current.session.(*Session)
		if !ok {
			return ErrCallInUse
		}
		s.uplinkGate.Lock()
		defer s.uplinkGate.Unlock()
		if s.ctx.Err() != nil {
			return ErrCallInUse
		}
	} else if current != nil {
		return ErrCallInUse
	}
	return transition(func() error {
		if lifetime.ctx.Err() != nil {
			return ErrCanceled
		}
		lifetime.held = hold
		if current != nil {
			delete(c.owners, id)
			c.retireOwner(id, current)
		}
		return nil
	})
}
