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
	"io"
	"net/http"
	"strings"
)

const MaxUpdateBytes = 24*1024*1024 + 8192 + 76

type UpdateReceipt struct {
	Epoch    uint64 `json:"epoch"`
	Manifest string `json:"manifest_sha256"`
	Request  string `json:"request_id,omitempty"`
	State    string `json:"state"`
	Verified bool   `json:"verified"`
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

// Only the two signed-application operations on the enrolled device are allowed.
// A preview never grants permission to install. Each submission needs fresh
// owner authentication and is bound to the manifest approved by the user.
func SignedUpdate(ctx context.Context, target Target, username, password string, pkg []byte, manifest string) (UpdateReceipt, error) {
	var empty UpdateReceipt
	if !validHex(target.Certificate, 32) || len(pkg) < 76 || len(pkg) > MaxUpdateBytes || string(pkg[:8]) != "RSHAPP01" || manifest != "" && !validHex(manifest, 32) {
		return empty, ErrInvalid
	}
	c, close, e := newClient(target)
	if e != nil {
		return empty, e
	}
	defer close()
	device, _ := hex.DecodeString(c.target.DeviceKey)
	key, e := OwnerKey(device, username, password)
	if e != nil {
		return empty, e
	}
	defer clear(key)
	var login struct{ Token string }
	if e = c.provePrincipal(ctx, key, "login", map[string]any{"op": "challenge"}, "authenticate", &login, true); e != nil || !validHex(login.Token, 32) {
		return empty, ErrDenied
	}
	var status struct {
		Available bool
		Submit    bool `json:"can_submit"`
	}
	if c.command(ctx, map[string]any{"op": "update_upload_status", "token": login.Token}, &status) != nil || !status.Available || !status.Submit {
		return empty, ErrDenied
	}
	action := "preview"
	id := ""
	if manifest != "" {
		action = "submit"
		var buf [16]byte
		if _, e = rand.Read(buf[:]); e != nil {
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
	req.Header.Set("Origin", c.target.Origin)
	req.Header.Set("X-RustSimHub-Request", "2")
	req.Header.Set("Authorization", "Bearer "+login.Token)
	req.Header.Set("Content-Type", "application/octet-stream")
	if id != "" {
		req.Header.Set("X-RustSimHub-Update-Request", id)
		req.Header.Set("X-RustSimHub-Update-Manifest", manifest)
	}
	resp, e := c.transport.RoundTrip(req)
	if e != nil {
		return empty, e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 16385))
	var reply UpdateReceipt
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
	return reply, nil
}
