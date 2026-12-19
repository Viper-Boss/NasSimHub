// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/hex"
	"io"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

// UpdateTarget binds both requests to the same authenticated path and
// installed version. The owner proof and signed package checks remain mandatory.
type UpdateTarget struct {
	Address     string `json:"address"`
	Certificate string `json:"certificate"`
	LineEpoch   uint64 `json:"line_epoch"`
	Installed   uint64 `json:"installed"`
}

func (t UpdateTarget) matches(line uint64, r Resources) bool {
	version := r.Version
	if version == 0 {
		version = r.Build
	}
	return line != 0 && t.LineEpoch == line && version != 0 && t.Installed == version
}

func (t UpdateTarget) route(paths Paths) *NetworkRoute {
	for _, route := range []*NetworkRoute{paths.USB, paths.WiFi} {
		if route != nil && route.valid() && route.Address == t.Address && strings.EqualFold(route.Certificate, t.Certificate) {
			return route
		}
	}
	return nil
}

func (f *Fleet) SignedUpdate(ctx context.Context, id, username, password string, pkg []byte, manifest string, expected UpdateTarget) (rustsimlan.UpdateReceipt, error) {
	var zero rustsimlan.UpdateReceipt
	f.mu.RLock()
	peer := f.peers[id]
	f.mu.RUnlock()
	if peer == nil {
		return zero, ErrInvalid
	}
	peer.mu.Lock()
	// The peer may have been removed or rebound while the request waited.
	f.mu.RLock()
	current := f.peers[id] == peer
	f.mu.RUnlock()
	route := expected.route(peer.profile.Paths)
	if !current || route == nil || !expected.matches(peer.epoch, peer.resources) || !peer.online || peer.updating || len(peer.call) > 0 || peer.client.OwnedCall() != "" {
		peer.mu.Unlock()
		return zero, ErrDenied
	}
	credential := peer.profile.Credential
	peer.updating = true
	peer.mu.Unlock()
	defer func() { peer.mu.Lock(); peer.updating = false; peer.mu.Unlock() }()
	// Do not authenticate over a different fallback route than the upload.
	dial, e := networkDial(*route)
	if e != nil {
		return zero, ErrInvalid
	}
	pinned := newClient(dial, credential)
	if _, e = pinned.Device(ctx); e != nil {
		return zero, ErrDenied
	}
	status, e := pinned.Status(ctx)
	if e != nil || !expected.matches(status.LineEpoch, status.Resources) {
		return zero, ErrDenied
	}
	if active, _, err := pinned.Calls(ctx); err != nil || active != nil {
		return zero, ErrDenied
	}
	pin, _ := hex.DecodeString(route.Certificate)
	conn, _, e := tlsRoute(ctx, route.Address, pin)
	if e != nil {
		return zero, ErrDenied
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = conn.Write([]byte{5}); e != nil {
		return zero, ErrDenied
	}
	device := make([]byte, 32)
	if _, e = io.ReadFull(conn, device); e != nil {
		return zero, ErrDenied
	}
	conn.Close()
	target, e := rustsimlan.ParseTarget("https://"+route.Address+":8443", hex.EncodeToString(device), route.Certificate)
	if e != nil {
		return zero, ErrInvalid
	}
	return rustsimlan.SignedUpdate(ctx, target, username, password, pkg, manifest)
}
