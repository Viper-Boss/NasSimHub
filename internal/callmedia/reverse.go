// SPDX-License-Identifier: AGPL-3.0-only
package callmedia

import (
	"context"
	"crypto/rand"
	"sync"
)

func sourceMedia(o *mediaOwner) (*mediaHub, *sync.Mutex, bool) {
	if o == nil || o.ctx.Err() != nil {
		return nil, nil, false
	}
	switch s := o.session.(type) {
	case *PCMLink:
		return s.hub, &s.uplink, s.ctx.Err() == nil
	case *Session:
		return s.hub, &s.uplinkGate, s.ctx.Err() == nil
	}
	return nil, nil, false
}

// Only a connected WebRTC source can start an outbound transfer. The token
// stays inside the server and binds the offer to this exact peer generation.
func (c *Core) WebSource(id string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	o := c.owners[id]
	if o == nil || !o.connected {
		return ""
	}
	if s, ok := o.session.(*Session); ok && s.ctx.Err() == nil {
		if o.handoffID == "" {
			o.handoffID = rand.Text()
		}
		return o.handoffID
	}
	return ""
}

func (c *Core) MoveToPCM(id, source, target string, transfer func(func() error) error) (*PCMLink, error) {
	if source == "" || source == target || transfer == nil {
		return nil, ErrCanceled
	}
	token, err := normalizeOwnerToken(target)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.owners[id]
	hub, gate, ok := sourceMedia(old)
	if c.closed || !ok || old.handoffID != source || old.token == token || !old.connected {
		return nil, ErrCallInUse
	}
	session, ok := old.session.(*Session)
	if !ok {
		return nil, ErrCallInUse
	}
	var next *mediaOwner
	var link *PCMLink
	err = transfer(func() error {
		gate.Lock()
		defer gate.Unlock()
		if session.ctx.Err() != nil || old.ctx.Err() != nil {
			return ErrCanceled
		}
		sub, e := hub.Subscribe(defaultBrowserQueueCapacity)
		if e != nil {
			return e
		}
		// The endpoint is running, but each new subscriber starts inactive.
		if e = sub.Start(session.ctx); e != nil {
			_ = sub.Close()
			return e
		}
		ctx, cancel := context.WithCancel(c.ctx)
		next = &mediaOwner{token: token, ctx: ctx, cancel: cancel, connected: true, done: make(chan struct{})}
		linkCtx, stop := context.WithCancel(ctx)
		link = &PCMLink{ctx: linkCtx, cancel: stop, hub: hub, sub: sub, done: make(chan struct{}), connected: make(chan struct{})}
		close(link.connected)
		next.session = link
		c.owners[id] = next
		session.stop(nil)
		return nil
	})
	if link == nil {
		if err == nil {
			err = ErrCanceled
		}
		return nil, err
	}
	c.retireOwner(id, old)
	go func() {
		select {
		case <-link.ctx.Done():
		case <-hub.Done():
		}
		link.stop(nil)
	}()
	go c.releaseWhenDone(id, next, link)
	return link, nil
}
