// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

// UpdateTarget binds both requests to the same authenticated path and
// installed version. Delegation authorizes only signed application updates.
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
	if len(pkg) < 76 {
		return rustsimlan.UpdateReceipt{}, ErrInvalid
	}
	return f.updateAction(ctx, id, username, password, pkg, manifest, expected, "upload")
}
func (f *Fleet) UpdateReceipt(ctx context.Context, id string, expected UpdateTarget) (rustsimlan.UpdateReceipt, error) {
	return f.updateAction(ctx, id, "", "", nil, "", expected, "receipt")
}
func (f *Fleet) GrantUpdate(ctx context.Context, id, user, password string, expected UpdateTarget, revoke bool) error {
	f.edit.Lock()
	defer f.edit.Unlock()
	action := "grant"
	if revoke {
		action = "revoke"
	}
	_, e := f.updateAction(ctx, id, user, password, nil, "", expected, action)
	return e
}

// The app credential is distinct for every paired device and certificate.
// No owner key or password is kept in the encrypted fleet profile.
func pairedUpdateKey(cred Credential, pin string) (ed25519.PrivateKey, error) {
	salt, e := hex.DecodeString(pin)
	if e != nil || len(salt) != 32 || cred.Key == [32]byte{} || cred.Agent == "" {
		return nil, ErrInvalid
	}
	seed, e := hkdf.Key(sha256.New, cred.Key[:], salt, "NasSimHub/signed-update/v1/"+cred.Agent, 32)
	if e != nil {
		return nil, e
	}
	defer clear(seed)
	return ed25519.NewKeyFromSeed(seed), nil
}
func (f *Fleet) updateAction(ctx context.Context, id, username, password string, pkg []byte, manifest string, expected UpdateTarget, action string) (rustsimlan.UpdateReceipt, error) {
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
		return zero, rustsimlan.UpdateError("target")
	}
	if (action == "receipt" || (action == "upload" && username == "" && password == "")) && peer.profile.UpdatePin != route.Certificate {
		peer.mu.Unlock()
		return zero, rustsimlan.UpdateError("grant")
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
		return zero, rustsimlan.UpdateError("device")
	}
	status, e := pinned.Status(ctx)
	if e != nil || !expected.matches(status.LineEpoch, status.Resources) {
		return zero, rustsimlan.UpdateError("line")
	}
	if active, _, err := pinned.Calls(ctx); err != nil || active != nil {
		return zero, rustsimlan.UpdateError("calls")
	}
	pin, _ := hex.DecodeString(route.Certificate)
	conn, _, e := tlsRoute(ctx, route.Address, pin)
	if e != nil {
		return zero, rustsimlan.UpdateError("tls")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = conn.Write([]byte{5}); e != nil {
		return zero, rustsimlan.UpdateError("identity")
	}
	device := make([]byte, 32)
	if _, e = io.ReadFull(conn, device); e != nil {
		return zero, rustsimlan.UpdateError("identity")
	}
	conn.Close()
	target, e := rustsimlan.ParseTarget("https://"+route.Address+":8443", hex.EncodeToString(device), route.Certificate)
	if e != nil {
		return zero, ErrInvalid
	}
	names := conn.ConnectionState().PeerCertificates[0].DNSNames
	if action == "upload" && (username != "" || password != "") {
		return rustsimlan.SignedUpdate(ctx, target, username, password, pkg, manifest, names...)
	}
	key, e := pairedUpdateKey(credential, route.Certificate)
	if e != nil {
		return zero, e
	}
	defer clear(key)
	if action == "grant" || action == "revoke" {
		if e = rustsimlan.GrantUpdate(ctx, target, username, password, key, names, action == "revoke"); e != nil {
			return zero, e
		}
		others := f.profiles(id)
		peer.mu.Lock()
		defer peer.mu.Unlock()
		profile := peer.profile
		profile.UpdatePin = route.Certificate
		if action == "revoke" {
			profile.UpdatePin = ""
		}
		if e = f.save(append(others, profile)); e != nil {
			return zero, e
		}
		peer.profile.UpdatePin = profile.UpdatePin
		return zero, nil
	}
	return rustsimlan.Update(ctx, target, "", "", key, pkg, manifest, names)
}
