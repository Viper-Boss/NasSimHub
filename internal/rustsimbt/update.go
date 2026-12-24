// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"strings"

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

func (f *Fleet) SignedUpdate(ctx context.Context, caller, id, username, password string, pkg []byte, manifest string, expected UpdateTarget) (rustsimlan.UpdateReceipt, error) {
	if caller == "" || len(pkg) < 76 {
		return rustsimlan.UpdateReceipt{}, ErrInvalid
	}
	return f.updateAction(ctx, id, username, password, pkg, manifest, expected, "upload", caller, 0)
}
func (f *Fleet) UpdateReceipt(ctx context.Context, id string, expected UpdateTarget) (rustsimlan.UpdateReceipt, error) {
	return f.updateAction(ctx, id, "", "", nil, "", expected, "receipt", "", 0)
}
func (f *Fleet) UpdateSpace(ctx context.Context, id string, expected UpdateTarget, size uint64) (*rustsimlan.SpacePlan, error) {
	if size < 76 || size > rustsimlan.MaxUpdateBytes {
		return nil, ErrInvalid
	}
	result, err := f.updateAction(ctx, id, "", "", nil, "", expected, "space", "", size)
	return result.Space, err
}
func (f *Fleet) GrantUpdate(ctx context.Context, id, user, password string, expected UpdateTarget, revoke bool) error {
	f.edit.Lock()
	defer f.edit.Unlock()
	action := "grant"
	if revoke {
		action = "revoke"
	}
	_, e := f.updateAction(ctx, id, user, password, nil, "", expected, action, "", 0)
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

// A receipt uses its own pinned client. Serialize it with uploads, pairing
// changes and other receipts, but keep polling, incoming calls and SMS live.
type updateReservation struct {
	peer       *managedPeer
	route      NetworkRoute
	credential Credential
}

func (r *updateReservation) release() {
	r.peer.mu.Lock()
	defer r.peer.mu.Unlock()
	r.peer.updating, r.peer.readingReceipt = false, false
}

func (f *Fleet) reserveUpdate(id string, expected UpdateTarget, action string, delegated bool) (*updateReservation, error) {
	f.mu.RLock()
	peer := f.peers[id]
	f.mu.RUnlock()
	if peer == nil {
		return nil, ErrInvalid
	}
	peer.mu.Lock()
	defer peer.mu.Unlock()
	// The peer may have been removed or rebound while the request waited.
	f.mu.RLock()
	current := f.peers[id] == peer
	f.mu.RUnlock()
	route := expected.route(peer.profile.Paths)
	if !current || route == nil || !expected.matches(peer.epoch, peer.resources) || !peer.online || peer.updating || peer.readingReceipt || len(peer.call) > 0 || peer.client.OwnedCall() != "" {
		return nil, rustsimlan.UpdateError("target")
	}
	passive := action == "receipt" || action == "space"
	if (passive || (action == "upload" && delegated)) && peer.profile.UpdatePin != route.Certificate {
		return nil, rustsimlan.UpdateError("grant")
	}
	if action == "grant" || action == "revoke" {
		peer.upload.Reset()
	}
	peer.readingReceipt = passive
	peer.updating = !peer.readingReceipt
	return &updateReservation{peer: peer, route: *route, credential: peer.profile.Credential}, nil
}

func (f *Fleet) updateAction(ctx context.Context, id, username, password string, pkg []byte, manifest string, expected UpdateTarget, action, caller string, size uint64) (rustsimlan.UpdateReceipt, error) {
	var zero rustsimlan.UpdateReceipt
	reservation, err := f.reserveUpdate(id, expected, action, username == "" && password == "")
	if err != nil {
		return zero, err
	}
	defer reservation.release()
	peer, route, credential := reservation.peer, &reservation.route, reservation.credential
	// Do not authenticate over a different fallback route than the upload.
	dial, e := networkDial(*route)
	if e != nil {
		return zero, ErrInvalid
	}
	pinned := newClient(dial, credential)
	if _, e = pinned.Device(ctx); e != nil {
		return zero, rustsimlan.UpdateError("device")
	}
	// Read the device key before the final line and call checks. A busy
	// Core can close the identity stream without producing a reply.
	target, names, e := updateIdentity(ctx, *route, tlsAddress)
	if e != nil {
		return zero, e
	}
	status, e := pinned.Status(ctx)
	if e != nil || !expected.matches(status.LineEpoch, status.Resources) {
		return zero, rustsimlan.UpdateError("line")
	}
	if active, _, err := pinned.Calls(ctx); err != nil || active != nil {
		return zero, rustsimlan.UpdateError("calls")
	}
	binding := rustsimlan.UploadBinding{Caller: caller, Line: expected.LineEpoch, Installed: expected.Installed}
	if action == "upload" && (username != "" || password != "") {
		return peer.upload.Send(ctx, binding, target, username, password, nil, pkg, manifest, names)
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
	if action == "space" {
		plan, err := rustsimlan.ReadSpace(ctx, target, key, names, expected.Installed, size)
		if err != nil {
			return zero, err
		}
		peer.mu.Lock()
		defer peer.mu.Unlock()
		if !peer.online || !expected.matches(peer.epoch, peer.resources) || expected.route(peer.profile.Paths) == nil || peer.profile.UpdatePin != route.Certificate {
			return zero, rustsimlan.UpdateError("target")
		}
		return rustsimlan.UpdateReceipt{Space: plan}, nil
	}
	if action == "receipt" {
		return rustsimlan.ReadUpdateReceipt(ctx, target, key, names, status.Resources.Version)
	}
	return peer.upload.Send(ctx, binding, target, "", "", key, pkg, manifest, names)
}
