// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"

	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/netip"
	"strings"
	"time"
)

const bindingLabel = "EXPORTER-RustSimHub-NAS-v1"

// Only sign the purpose-specific transcript issued on this TLS channel.
// Neither the password nor an owner session is sent to a discovered endpoint.
func ownerProof(raw, device, channel []byte, key ed25519.PrivateKey) ([]byte, error) {
	var c struct {
		ID              string
		Transcript      []byte
		DeviceSignature []byte `json:"device_signature"`
		Expires         int    `json:"expires_in_seconds"`
	}
	var t struct {
		Domain, Purpose, Kind, Instance string
		Challenge                       string `json:"challenge_id"`
		Device                          []byte `json:"device_public_key"`
		User                            []byte `json:"client_public_key"`
		Channel                         []byte `json:"session_digest"`
		Generation                      uint64
	}
	if len(device) != 32 || len(channel) != 32 || len(key) != 64 || json.Unmarshal(raw, &c) != nil || c.Expires != 60 || len(c.ID) != 64 ||
		!ed25519.Verify(device, c.Transcript, c.DeviceSignature) || json.Unmarshal(c.Transcript, &t) != nil ||
		t.Domain != "RustSimHub.Auth.v1" || t.Purpose != "nas_enroll" || t.Kind != "owner" || t.Generation == 0 || t.Challenge != c.ID || len(t.Instance) != 64 ||
		!bytes.Equal(t.Device, device) || !bytes.Equal(t.Channel, channel) || !bytes.Equal(t.User, key.Public().(ed25519.PublicKey)) {
		return nil, ErrDenied
	}
	return ed25519.Sign(key, c.Transcript), nil
}

func (f *Fleet) PairOwner(ctx context.Context, address, username, password string, policy Policy) (DeviceView, error) {
	ip, e := netip.ParseAddr(address)
	username = strings.ToLower(strings.TrimSpace(username))
	if e != nil || !ip.Is4() || !ip.IsPrivate() || ip.String() != address || len(username) == 0 || len(username) > 128 || len(password) < 8 || len(password) > 256 || !policy.valid() {
		return DeviceView{}, ErrInvalid
	}
	if !f.enrolling.TryLock() {
		return DeviceView{}, ErrEnrollmentBusy
	}
	defer f.enrolling.Unlock()
	if len(f.all()) >= 16 {
		return DeviceView{}, ErrAlreadyPaired
	}
	route, e := probe(ctx, address)
	if e != nil {
		return DeviceView{}, ErrInvalid
	}
	for _, p := range f.all() {
		p.mu.Lock()
		paths := p.profile.Paths
		p.mu.Unlock()
		for _, r := range []*NetworkRoute{paths.WiFi, paths.USB} {
			if r != nil && r.Certificate == route.Certificate {
				return DeviceView{}, ErrAlreadyPaired
			}
		}
	}
	pin, _ := hex.DecodeString(route.Certificate)
	conn, _, e := tlsRoute(ctx, address, pin)
	if e != nil {
		return DeviceView{}, ErrDenied
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	state := conn.ConnectionState()
	binding, e := state.ExportKeyingMaterial(bindingLabel, nil, 32)
	if e != nil {
		return DeviceView{}, ErrDenied
	}
	if _, e = conn.Write([]byte{5}); e != nil {
		return DeviceView{}, ErrInvalid
	}
	device := make([]byte, 32)
	if _, e = io.ReadFull(conn, device); e != nil {
		return DeviceView{}, ErrInvalid
	}
	key, e := rustsimlan.OwnerKey(device, username, password)
	if e != nil {
		return DeviceView{}, ErrInvalid
	}
	defer clear(key)
	if _, e = conn.Write(key.Public().(ed25519.PublicKey)); e != nil {
		return DeviceView{}, ErrDenied
	}
	var length uint16
	if binary.Read(conn, binary.BigEndian, &length) != nil || length == 0 || length > 16384 {
		return DeviceView{}, ErrDenied
	}
	raw := make([]byte, length)
	if _, e = io.ReadFull(conn, raw); e != nil {
		return DeviceView{}, ErrDenied
	}
	proof, e := ownerProof(raw, device, binding, key)
	if e != nil {
		return DeviceView{}, e
	}
	if _, e = conn.Write(proof); e != nil {
		return DeviceView{}, ErrDenied
	}
	var code [6]byte
	if _, e = io.ReadFull(conn, code[:]); e != nil {
		return DeviceView{}, ErrDenied
	}
	defer clear(code[:])
	paths := Paths{WiFi: &route}
	if strings.HasPrefix(address, "10.55.0.") {
		paths = Paths{USB: &route}
	}
	return f.AddWithPolicy(ctx, paths, string(code[:]), nil, policy)
}
