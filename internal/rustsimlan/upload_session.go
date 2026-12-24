// SPDX-License-Identifier: AGPL-3.0-only
package rustsimlan

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// UploadBinding is supplied by authenticated NAS handlers, never by the
// browser. The automatic pilot gets its own random scope for each run.
type UploadBinding struct {
	Caller          string
	Line, Installed uint64
}

type previewBinding struct {
	UploadBinding
	Target    Target
	Principal [ed25519.PublicKeySize]byte
	Scope     int
	Package   [sha256.Size]byte
	Manifest  string
}

type pendingPreview struct {
	binding             previewBinding
	hasUpload, hasTrial bool
	token               string
	expires             time.Time
	timer               *time.Timer
}

// UploadSession belongs to one live peer only. No owner password or signing
// key is retained, and nothing is written to the paired profile.
type UploadSession struct {
	mu      sync.Mutex
	pending *pendingPreview
}

func (s *UploadSession) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil {
		s.pending.timer.Stop()
		s.pending = nil
	}
}

const previewLifetime = 2 * time.Minute

func (s *UploadSession) remember(binding previewBinding, token string, plan *SpacePlan) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &pendingPreview{hasUpload: plan != nil, hasTrial: plan != nil && plan.Trial != nil, binding: binding, token: token, expires: time.Now().Add(previewLifetime)}
	p.timer = time.AfterFunc(previewLifetime, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.pending == p {
			s.pending = nil
		}
	})
	s.pending = p
}

// Consume before network I/O. Even a lost acknowledgement cannot cause
// another submission, a fallback login, or a transfer with changed bytes.
func (s *UploadSession) take(binding previewBinding) (*pendingPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending
	if p == nil {
		return nil, false
	}
	s.pending = nil
	p.timer.Stop()
	if p.binding != binding || !time.Now().Before(p.expires) {
		return nil, false
	}
	return p, true
}

func (s *UploadSession) Send(ctx context.Context, b UploadBinding, target Target, username, password string, key ed25519.PrivateKey, pkg []byte, manifest string, names []string) (UpdateReceipt, error) {
	var empty UpdateReceipt
	if b.Caller == "" || b.Line == 0 || b.Installed == 0 || !validHex(target.Certificate, 32) || len(pkg) < 76 || len(pkg) > MaxUpdateBytes || string(pkg[:8]) != "RSHAPP01" || manifest != "" && !validHex(manifest, 32) {
		return empty, ErrInvalid
	}
	c, close, e := newClient(target)
	if e != nil {
		return empty, e
	}
	defer close()
	c.updateAuthority(names)
	c.transport.ExpectContinueTimeout = 2 * time.Second
	scope := updateScope
	if key == nil {
		device, _ := hex.DecodeString(c.target.DeviceKey)
		key, e = OwnerKey(device, username, password)
		if e != nil {
			return empty, e
		}
		defer clear(key)
		scope = 0
	}
	if len(key) != ed25519.PrivateKeySize {
		return empty, ErrInvalid
	}
	return s.run(ctx, c, b, key, scope, pkg, manifest)
}

func (s *UploadSession) run(ctx context.Context, c *client, b UploadBinding, key ed25519.PrivateKey, scope int, pkg []byte, manifest string) (UpdateReceipt, error) {
	var empty UpdateReceipt
	binding := previewBinding{b, c.target, [32]byte(key.Public().(ed25519.PublicKey)), scope, sha256.Sum256(pkg), manifest}
	var token string
	var previous *pendingPreview
	if manifest == "" {
		s.Reset()
		var err error
		token, err = c.updateLogin(ctx, key, scope)
		if err != nil {
			return empty, UpdateError("login")
		}
	} else {
		var ok bool
		previous, ok = s.take(binding)
		if !ok {
			return empty, UpdateError("preview_required")
		}
		token = previous.token
	}
	// Recheck the live permission on the same device before each operation.
	status, err := c.uploadStatus(ctx, token)
	if err != nil {
		return empty, UpdateError("status")
	}
	space := status.spacePlan(uint64(len(pkg)), b.Installed)
	// Older peers may lack trial telemetry. Once shown, it must not
	// silently disappear between approval and submission.
	if previous != nil && (space.blocked() || previous.hasUpload && space == nil || previous.hasTrial && space.Trial == nil) {
		return empty, UpdateError("space")
	}
	receipt, err := c.transfer(ctx, token, pkg, manifest)
	if err == nil && manifest == "" && receipt.Verified && receipt.Epoch > b.Installed && ctx.Err() == nil {
		receipt.Space = space
		if space.blocked() {
			return receipt, nil
		}
		binding.Manifest = receipt.Manifest
		s.remember(binding, token, space)
	}
	return receipt, err
}
