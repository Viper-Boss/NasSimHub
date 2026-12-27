// SPDX-License-Identifier: AGPL-3.0-only
package siphub

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

// Both phones speak on a separate mixing bridge. No externalMedia leg or
// recorder is ever placed there. The SIM bridge and its lease stay alive.
func (g *Gateway) consult(ctx context.Context, identity airsimgw.Identity, callID, cell string, from, to *ringPhone, fail <-chan error) (bool, error) {
	private := "nsh-talk-" + uuid.NewString()
	if err := g.ari.bridge(ctx, private); err != nil {
		return false, nil
	}
	closed := false
	closeBridge := func() {
		if closed {
			return
		}
		stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		g.ari.deleteBridge(stop, private)
		closed = true
	}
	defer closeBridge()
	remove := func(bridge, id string) error {
		return g.ari.request(ctx, http.MethodPost, "/bridges/"+url.PathEscape(bridge)+"/removeChannel", url.Values{"channel": {id}}, nil)
	}
	restore := func() (bool, error) {
		closeBridge()
		return false, g.ari.addToBridge(ctx, cell, from.id)
	}
	if err := remove(cell, from.id); err != nil {
		return restore()
	}
	if err := g.ari.addToBridge(ctx, private, from.id, to.id); err != nil {
		return restore()
	}
	timeout := time.NewTimer(time.Minute)
	defer timeout.Stop()
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-timeout.C:
			return restore()
		case <-from.leg.ended:
			return false, airsimgw.ErrNotFound
		case <-to.leg.ended:
			return restore()
		case err := <-fail:
			if err == nil {
				err = airsimgw.ErrNotFound
			}
			return false, err
		case <-tick.C:
			if err := g.backend.KeepCall(ctx, identity, callID); err != nil {
				return false, err
			}
			c, err := g.findCall(ctx, identity, callID)
			if err != nil || c.Phase != "active" {
				return false, airsimgw.ErrNotFound
			}
		case digit := <-from.leg.dtmf:
			if digit == "*" {
				return restore()
			}
			if digit != "#" {
				continue
			}
			select {
			case <-to.leg.ended:
				return restore()
			default:
			}
			select {
			case <-from.leg.ended:
				return false, airsimgw.ErrNotFound
			default:
			}
			if err := g.backend.Authorize(ctx, identity); err != nil {
				return false, err
			}
			if err := g.backend.KeepCall(ctx, identity, callID); err != nil {
				return false, err
			}
			if err := remove(private, to.id); err != nil {
				return restore()
			}
			closeBridge()
			if err := g.ari.addToBridge(ctx, cell, to.id); err == nil {
				return true, nil
			}
			// An ambiguous HTTP response must not create an unintended conference.
			if err := remove(cell, to.id); err != nil && !errors.Is(err, errChannelGone) {
				if end := g.ari.request(ctx, http.MethodDelete, "/channels/"+url.PathEscape(to.id), nil, nil); end != nil && !errors.Is(end, errChannelGone) {
					return false, end
				}
			}
			return restore()
		}
	}
}
