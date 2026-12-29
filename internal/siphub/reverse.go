// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import (
	"context"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"time"
)

// TransferToDesk rings a configured local extension, never a dial string. The
// HTTP request owns the invitation only. Once committed the ARI connection
// owns the bridge, so closing the source browser cannot disconnect the call.
func (m *Manager) TransferToDesk(ctx context.Context, line, call, extension string, take func(context.Context, airsimgw.Identity) (airsimgw.PCMStream, error)) error {
	m.mu.Lock()
	g := m.gateway
	if g == nil || !g.connected.Load() || take == nil {
		m.mu.Unlock()
		return ErrHandoffClosed
	}
	allowed := false
	for _, r := range g.config.Lines {
		if r.LineID == line && r.canTransfer("", extension) && g.config.canHandoff(r, extension) {
			allowed = true
			break
		}
	}
	if !allowed || !g.reserve(line) {
		m.mu.Unlock()
		return ErrHandoffClosed
	}
	g.mu.Lock()
	parent := g.connectionCtx
	g.mu.Unlock()
	m.mu.Unlock()
	if parent == nil || parent.Err() != nil {
		g.release(line)
		return ErrHandoffClosed
	}
	result := make(chan error, 1)
	go func() {
		defer g.release(line)
		committed := false
		defer func() {
			if !committed {
				result <- ErrHandoffClosed
			}
		}()
		identity := g.identity(line)
		invitation, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		stop := context.AfterFunc(parent, cancel)
		defer stop()
		if g.backend.Authorize(invitation, identity) != nil {
			return
		}
		phone := g.ringOne(invitation, extension, "NasSimHub")
		if phone == nil {
			return
		}
		defer g.dropPhone(phone)
		g.trackLine(phone.id, line)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
	ringing:
		for {
			select {
			case <-invitation.Done():
				return
			case <-phone.leg.ended:
				return
			case <-phone.leg.answered:
				break ringing
			case <-ticker.C:
				c, err := g.findCall(invitation, identity, call)
				if err != nil || c.Phase != "active" {
					return
				}
				if channel, e := g.ari.channel(invitation, phone.id); e == nil && channel.State == "Up" {
					break ringing
				}
			}
		}
		life, end := context.WithCancel(parent)
		defer end()
		stopTimeout := context.AfterFunc(invitation, end)
		defer stopTimeout()
		err := g.connectBridge(life, identity, call, phone.id, phone.leg, extension, nil, func() (airsimgw.PCMStream, error) {
			if !stopTimeout() || invitation.Err() != nil || life.Err() != nil {
				return nil, ErrHandoffClosed
			}
			select {
			case <-phone.leg.ended:
				return nil, ErrHandoffClosed
			default:
			}
			hctx, done := context.WithCancel(invitation)
			defer done()
			go func() {
				select {
				case <-hctx.Done():
				case <-phone.leg.ended:
					done()
				}
			}()
			pcm, err := take(hctx, identity)
			if err != nil {
				return nil, err
			}
			committed = true
			result <- nil
			cancel()
			return pcm, nil
		})
		if committed && !errors.Is(err, errHandedOff) {
			g.cleanupCell(identity, call)
		}
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
