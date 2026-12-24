// SPDX-License-Identifier: AGPL-3.0-only
package rustsimlan

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Never return arbitrary response text or device identifiers to the UI.
type UpdateError string

func (e UpdateError) Error() string { return string(e) }

var ErrWrongPackage = errors.New("signed package rejected by device")

const MaxUpdateBytes = 24*1024*1024 + 8192 + 76

type UpdateReceipt struct {
	Space    *SpacePlan `json:"space,omitempty"`
	Epoch    uint64     `json:"epoch"`
	Manifest string     `json:"manifest_sha256"`
	Request  string     `json:"request_id,omitempty"`
	State    string     `json:"state"`
	Phase    string     `json:"phase,omitempty"`
	Verified bool       `json:"verified"`
}

func OwnerKey(device []byte, username, password string) (ed25519.PrivateKey, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if len(device) != 32 || username == "" || len(username) > 128 || len(password) < 8 || len(password) > 256 {
		return nil, ErrInvalid
	}
	salt := "RustSimHub.Password.v1\x00" + hex.EncodeToString(device) + "\x00" + username
	seed, e := pbkdf2.Key(sha256.New, password, []byte(salt), 210000, 32)
	if e != nil {
		return nil, ErrInvalid
	}
	defer clear(seed)
	return ed25519.NewKeyFromSeed(seed), nil
}

// Use the device's fixed local name only for HTTP Host and Origin.
// The dial address always remains the pinned private IP, never a DNS lookup.
var deviceName = regexp.MustCompile(`^rustsimhub-[a-z0-9-]{1,48}\.local$`)

func (c *client) updateAuthority(names []string) {
	for _, name := range names {
		if deviceName.MatchString(name) {
			c.authority = name + ":8443"
			return
		}
	}
}

const updateScope = 1 << 8

func (c *client) updateLogin(ctx context.Context, key ed25519.PrivateKey, scope int) (string, error) {
	var login struct{ Token string }
	if e := c.provePrincipal(ctx, key, "login", map[string]any{"op": "challenge"}, "authenticate", &login, scope); e != nil || !validHex(login.Token, 32) {
		return "", ErrDenied
	}
	return login.Token, nil
}

type uploadStatus struct {
	Available   bool
	Submit      bool `json:"can_submit"`
	Delegation  bool `json:"nas_update"`
	Receipt     *UpdateReceipt
	UploadSpace *spaceReading `json:"upload_space"`
	TrialSpace  *trialReading `json:"trial_space"`
	Cleanup     *cleanupInventory
	Retention   struct {
		Format  int
		Current slotVersion
		Backups []slotVersion
	}
}

func (c *client) uploadStatus(ctx context.Context, token string) (uploadStatus, error) {
	var s uploadStatus
	if c.command(ctx, map[string]any{"op": "update_upload_status", "token": token}, &s) != nil || !s.Available || !s.Submit {
		return s, ErrDenied
	}
	return s, nil
}

// GrantUpdate enrolls exactly the key derived for this pairing. No password or
// owner key survives the operation. Existing grants can be checked without it.
func GrantUpdate(ctx context.Context, target Target, user, pass string, key ed25519.PrivateKey, names []string, revoke bool) error {
	if !validHex(target.Certificate, 32) || len(key) != 64 {
		return ErrInvalid
	}
	c, close, e := newClient(target)
	if e != nil {
		return e
	}
	defer close()
	c.updateAuthority(names)
	c.transport.ExpectContinueTimeout = 2 * time.Second
	device, _ := hex.DecodeString(target.DeviceKey)
	owner, e := OwnerKey(device, user, pass)
	if e != nil {
		return e
	}
	defer clear(owner)
	token, e := c.updateLogin(ctx, owner, 0)
	if e != nil {
		return e
	}
	pub := key.Public().(ed25519.PublicKey)
	var ok struct{ OK bool }
	if revoke {
		if c.command(ctx, map[string]any{"op": "revoke", "token": token, "public_key": octets(pub)}, &ok) != nil || !ok.OK {
			return ErrDenied
		}
		return nil
	}
	status, e := c.uploadStatus(ctx, token)
	if e != nil || !status.Delegation {
		return ErrDenied
	}
	if _, e = c.updateLogin(ctx, key, updateScope); e == nil {
		return nil
	}
	if c.command(ctx, map[string]any{"op": "open_pairing", "token": token}, &ok) != nil || !ok.OK {
		return ErrDenied
	}
	scopes := []string{"update.manage"}
	var proof struct {
		ID string `json:"pairing_id"`
	}
	if e = c.provePrincipal(ctx, key, "pair", map[string]any{"op": "pair_challenge", "kind": "nas", "scopes": scopes}, "pair_proof", &proof, updateScope); e != nil || !validHex(proof.ID, 32) {
		return ErrDenied
	}
	var grant struct {
		Kind   string
		Scopes int
		Active bool
		Public []byte `json:"public_key"`
	}
	if e = c.command(ctx, map[string]any{"op": "approve", "token": token, "pairing_id": proof.ID, "public_key": octets(pub), "kind": "nas", "scopes": scopes}, &grant); e != nil || grant.Kind != "nas" || !grant.Active || grant.Scopes != updateScope || !bytes.Equal(grant.Public, pub) {
		return ErrDenied
	}
	return nil
}

func readStatus(ctx context.Context, target Target, key ed25519.PrivateKey, names []string) (uploadStatus, error) {
	var empty uploadStatus
	if !validHex(target.Certificate, 32) || len(key) != ed25519.PrivateKeySize {
		return empty, ErrInvalid
	}
	c, close, e := newClient(target)
	if e != nil {
		return empty, e
	}
	defer close()
	c.updateAuthority(names)
	token, e := c.updateLogin(ctx, key, updateScope)
	if e != nil {
		return empty, UpdateError("login")
	}
	status, e := c.uploadStatus(ctx, token)
	if e != nil {
		return empty, UpdateError("status")
	}
	return status, nil
}

func ReadUpdateReceipt(ctx context.Context, target Target, key ed25519.PrivateKey, names []string, liveEpoch uint64) (UpdateReceipt, error) {
	status, err := readStatus(ctx, target, key, names)
	if err != nil {
		return UpdateReceipt{}, err
	}
	return status.observation(liveEpoch)
}

// ReadSpace uses the already delegated principal. This never previews,
// uploads, consumes an approval, or records an installation in history.
func ReadSpace(ctx context.Context, target Target, key ed25519.PrivateKey, names []string, liveEpoch, size uint64) (*SpacePlan, error) {
	status, err := readStatus(ctx, target, key, names)
	if err != nil {
		return nil, err
	}
	plan := status.spacePlan(size, liveEpoch)
	if !status.Delegation || plan == nil {
		return nil, UpdateError("status")
	}
	return plan, nil
}

// A completed upload belongs only to the identity that submitted it. If the
// device does not expose a receipt for this principal, its root-maintained
// retention.current snapshot may still attest the running installation.
// Never manufacture a request ID, phase, or successful upload from a version.
func (s uploadStatus) observation(liveEpoch uint64) (UpdateReceipt, error) {
	if !s.Available || !s.Submit {
		return UpdateReceipt{}, ErrDenied
	}
	if s.Receipt != nil {
		r := *s.Receipt
		r.Space = nil
		if r.State != "received" || r.Request == "" || r.Epoch == 0 || !validHex(r.Manifest, 32) {
			return UpdateReceipt{}, ErrProtocol
		}
		return r, nil
	}
	current := s.Retention.Current
	if !s.Delegation || s.Retention.Format != 1 || liveEpoch == 0 || current.Epoch != liveEpoch || !validHex(current.Manifest, 32) {
		return UpdateReceipt{}, UpdateError("status")
	}
	return UpdateReceipt{State: "installed", Epoch: liveEpoch, Manifest: current.Manifest}, nil
}

func (c *client) transfer(ctx context.Context, token string, pkg []byte, manifest string) (UpdateReceipt, error) {
	var empty UpdateReceipt
	action := "preview"
	id := ""
	if manifest != "" {
		action = "submit"
		var buf [16]byte
		if _, e := rand.Read(buf[:]); e != nil {
			return empty, e
		}
		buf[6] = buf[6]&15 | 0x40
		buf[8] = buf[8]&63 | 0x80
		raw := hex.EncodeToString(buf[:])
		id = raw[:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:]
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.target.Origin+"/api/update/v1/"+action, bytes.NewReader(pkg))
	if e != nil {
		return empty, ErrInvalid
	}
	req.Host = c.authority
	req.Header.Set("Origin", "https://"+c.authority)
	req.Header.Set("X-RustSimHub-Request", "2")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	if id != "" {
		req.Header.Set("X-RustSimHub-Update-Request", id)
		req.Header.Set("X-RustSimHub-Update-Manifest", manifest)
	}
	req.Header.Set("Expect", "100-continue")

	resp, e := c.transport.RoundTrip(req)
	if e != nil {
		return empty, UpdateError("transfer")
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 16385))
	var reply UpdateReceipt
	if resp.StatusCode == 422 && id == "" {
		return empty, ErrWrongPackage
	}
	switch resp.StatusCode {
	case 403, 401:
		return empty, UpdateError("denied")
	case 409:
		return empty, UpdateError("pending")
	case http.StatusServiceUnavailable:
		// A submit can reach Core before Edge loses its acknowledgement.
		// A preview has no side effects and may safely report a busy device.
		if id != "" {
			return empty, UpdateError("transfer")
		}
		return empty, UpdateError("busy")
	case http.StatusTooManyRequests:
		return empty, UpdateError("busy")
	case 507:
		return empty, UpdateError("space")
	case 422:
		return empty, ErrWrongPackage
	}
	if e != nil || len(b) > 16384 || json.Unmarshal(b, &reply) != nil || reply.Epoch == 0 || !validHex(reply.Manifest, 32) {
		return empty, ErrProtocol
	}
	if id == "" {
		if resp.StatusCode != 200 || !reply.Verified {
			return empty, ErrProtocol
		}
		reply.State = "preview"
	} else if resp.StatusCode != 202 || reply.Request != id || reply.Manifest != manifest || reply.State != "received" {
		return empty, ErrProtocol
	}
	reply.Space = nil // Only locally calculated estimates may cross the NAS boundary.
	return reply, nil
}
