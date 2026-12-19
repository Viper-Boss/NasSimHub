// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/hex"
	"io"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

func (f *Fleet) SignedUpdate(ctx context.Context, id, username, password string, pkg []byte, manifest string) (rustsimlan.UpdateReceipt, error) {
	var zero rustsimlan.UpdateReceipt
	f.mu.RLock()
	peer := f.peers[id]
	f.mu.RUnlock()
	if peer == nil {
		return zero, ErrInvalid
	}
	peer.mu.Lock()
	if !peer.online || peer.updating || len(peer.call) > 0 || peer.client.OwnedCall() != "" {
		peer.mu.Unlock()
		return zero, ErrDenied
	}
	route := peer.profile.Paths.WiFi
	if peer.routes.Current() == "usb" && peer.profile.Paths.USB != nil {
		route = peer.profile.Paths.USB
	}
	if route == nil || !route.valid() {
		peer.mu.Unlock()
		return zero, ErrInvalid
	}
	peer.updating = true
	peer.mu.Unlock()
	defer func() { peer.mu.Lock(); peer.updating = false; peer.mu.Unlock() }()
	if active, _, e := peer.client.Calls(ctx); e != nil || active != nil {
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
