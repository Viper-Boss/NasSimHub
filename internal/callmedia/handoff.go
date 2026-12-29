// SPDX-License-Identifier: AGPL-3.0-only
package callmedia

import (
	"context"
	"github.com/pion/webrtc/v4"
	"sync"
	"time"
)

// PendingHandoff negotiates ICE/DTLS while the desk phone retains exclusive
// access. No subscription or audio worker exists until the lease changes.
type PendingHandoff struct {
	mu          sync.Mutex
	core        *Core
	sourceToken string
	source      *mediaOwner
	lifetime    *callLifetime
	next        *mediaOwner
	session     *Session
	closed      bool
}

func (c *Core) PrepareHandoff(ctx context.Context, offer Offer, sourceToken string) (string, *PendingHandoff, error) {
	p := &PendingHandoff{core: c, sourceToken: sourceToken}
	result, err := c.exchange(ctx, offer, p)
	if err != nil {
		return "", nil, err
	}
	go func() {
		deadline := time.NewTimer(30 * time.Second)
		defer deadline.Stop()
		select {
		case <-p.lifetime.ctx.Done():
		case <-p.source.ctx.Done():
		case <-p.next.ctx.Done():
			return
		case <-deadline.C:
		}
		p.Close()
	}()
	return result.AnswerSDP, p, nil
}

func (p *PendingHandoff) stage(id, token string) (*callLifetime, *mediaOwner, error) {
	c := p.core
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.owners[id]
	if current == nil || p.sourceToken == "" || current.token == token || current.ctx.Err() != nil {
		return nil, nil, ErrCallInUse
	}
	expected := current.token
	if _, web := current.session.(*Session); web {
		expected = current.handoffID
	}
	if expected != p.sourceToken {
		return nil, nil, ErrCallInUse
	}
	_, _, alive := sourceMedia(current)
	if !alive {
		return nil, nil, ErrCallInUse
	}
	lifetime, err := c.activeLifetimeLocked(id)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(c.ctx)
	p.source, p.lifetime = current, lifetime
	p.next = &mediaOwner{token: token, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	c.prepares.Add(1)
	return lifetime, p.next, nil
}

func (p *PendingHandoff) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	p.next.cancel()
	p.session.cancel()
	_ = p.session.peer.Close()
	_ = p.session.codec.Close()
	p.next.finish()
}

// Switch is called by an authenticated polling request. Lock ordering is
// media core -> lease manager, matching OnOwnerStateChange. Transfer must
// execute swap synchronously under its lock and only after all checks pass.
func (p *PendingHandoff) Switch(transfer func(swap func() error) error) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false, ErrCanceled
	}
	c, s := p.core, p.session
	state := s.peer.ConnectionState()
	if state == webrtc.PeerConnectionStateClosed || state == webrtc.PeerConnectionStateFailed || s.ctx.Err() != nil {
		return false, ErrTransportClosed
	}
	// Require actual inbound RTP in addition to ICE connectivity.
	if state != webrtc.PeerConnectionStateConnected || !s.events.trackSeen.Load() {
		return false, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.owners[s.callID] != p.source || c.lifetimes[s.callID] != p.lifetime || p.lifetime.ctx.Err() != nil {
		return false, ErrCanceled
	}
	hub, gate, alive := sourceMedia(p.source)
	if !alive || hub != s.hub {
		return false, ErrCallInUse
	}
	err := transfer(func() error {
		gate.Lock()
		defer gate.Unlock()
		_, _, alive := sourceMedia(p.source)
		if p.closed || !alive || s.ctx.Err() != nil || s.peer.ConnectionState() != webrtc.PeerConnectionStateConnected {
			return ErrCanceled
		}
		select {
		case <-s.events.failure:
			return ErrTransportClosed
		default:
		}
		sub, err := s.hub.Subscribe(defaultBrowserQueueCapacity)
		if err != nil {
			return err
		}
		s.subscription = sub
		p.next.session = s
		p.next.connected = true
		c.owners[s.callID] = p.next
		p.closed = true
		p.source.session.stop(nil)
		return nil
	})
	if !p.closed {
		if err == nil {
			err = ErrCanceled
		}
		return false, err
	}
	c.retireOwner(s.callID, p.source)
	s.start()
	go c.releaseWhenDone(s.callID, p.next, s)
	return true, nil
}
