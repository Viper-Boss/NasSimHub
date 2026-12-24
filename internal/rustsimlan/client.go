package rustsimlan

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/devicetls"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid RustSimHub address or key")
	ErrTrust    = errors.New("RustSimHub identity verification failed")
	ErrDenied   = errors.New("RustSimHub did not authorize the operation")
	ErrProtocol = errors.New("incompatible RustSimHub API response")
)

type Target struct {
	Origin      string `json:"origin"`
	DeviceKey   string `json:"device_key"`
	Certificate string `json:"certificate,omitempty"`
}

// ParseTarget accepts a single private IP. There is no DNS resolution, proxy,
// redirect, URL path or caller-selected API on the management connection.
func ParseTarget(origin, deviceKey, certificate string) (Target, error) {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.ForceQuery ||
		u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") {
		return Target{}, ErrInvalid
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || ip.Zone() != "" || !ip.IsPrivate() || ip.Is4In6() {
		return Target{}, ErrInvalid
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
			return Target{}, ErrInvalid
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return Target{}, ErrInvalid
	}
	authority := ip.String()
	if ip.Is6() {
		authority = "[" + authority + "]"
	}
	if u.Port() != "" {
		authority = net.JoinHostPort(ip.String(), u.Port())
	}
	u = &url.URL{Scheme: "https", Host: authority}
	deviceKey = strings.ToLower(strings.TrimSpace(deviceKey))
	certificate = strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(certificate)))
	if !validHex(deviceKey, ed25519.PublicKeySize) || certificate != "" && !validHex(certificate, sha256.Size) {
		return Target{}, ErrInvalid
	}
	return Target{u.String(), deviceKey, certificate}, nil
}

func validHex(value string, size int) bool {
	if len(value) != size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

type client struct {
	transport *http.Transport
	target    Target
	authority string
}

func newClient(target Target) (*client, func(), error) {
	target, err := ParseTarget(target.Origin, target.DeviceKey, target.Certificate)
	if err != nil {
		return nil, nil, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	transport := &http.Transport{TLSClientConfig: config, TLSHandshakeTimeout: 4 * time.Second,
		MaxResponseHeaderBytes: 16 << 10, DisableCompression: true}
	if target.Certificate != "" {
		pin, _ := hex.DecodeString(target.Certificate)
		transport.DialTLSContext = func(ctx context.Context, _ string, address string) (net.Conn, error) {
			timeout, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			dial := transport.DialContext
			if dial == nil {
				dial = (&net.Dialer{}).DialContext
			}
			conn, err := devicetls.Dial(timeout, dial, address, pin)
			if errors.Is(err, devicetls.ErrIdentity) {
				return nil, ErrTrust
			}
			if err != nil {
				return nil, err
			}
			return conn, nil
		}
	}
	return &client{transport, target, strings.TrimPrefix(target.Origin, "https://")}, transport.CloseIdleConnections, nil
}

func (c *client) command(ctx context.Context, command map[string]any, result any) error {
	id := rand.Text()
	body, err := json.Marshal(map[string]any{"protocol": 2, "id": id, "command": command})
	if err != nil {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/v2", bytes.NewReader(body))
	if err != nil {
		return ErrInvalid
	}
	req.URL.Scheme, req.URL.Host, req.Host = "https", strings.TrimPrefix(c.target.Origin, "https://"), c.authority
	req.Header.Set("Origin", "https://"+c.authority)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-RustSimHub-Request", "2")
	// A device may only answer this command, never redirect it.
	res, err := c.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return ErrDenied
	}
	if res.StatusCode != http.StatusOK {
		return ErrProtocol
	}
	const limit = 24 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var frame struct {
		Protocol int
		ID       string
		Result   json.RawMessage
	}
	if err != nil || len(data) > limit || json.Unmarshal(data, &frame) != nil || frame.ID != id || frame.Protocol != 2 {
		return ErrProtocol
	}
	var failure struct{ Error json.RawMessage }
	if json.Unmarshal(frame.Result, &failure) != nil {
		return ErrProtocol
	}
	if len(failure.Error) > 0 && string(failure.Error) != "null" {
		return ErrDenied
	}
	if json.Unmarshal(frame.Result, result) != nil {
		return ErrProtocol
	}
	return nil
}

// RustSimHub's wire format uses JSON arrays of octets for signed fields.
func octets(value []byte) []int {
	out := make([]int, len(value))
	for i, b := range value {
		out[i] = int(b)
	}
	return out
}

func (c *client) prove(ctx context.Context, private ed25519.PrivateKey, purpose string, ask map[string]any, answer string, result any) error {
	return c.provePrincipal(ctx, private, purpose, ask, answer, result, 1)
}
func (c *client) provePrincipal(ctx context.Context, private ed25519.PrivateKey, purpose string, ask map[string]any, answer string, result any, scope int) error {
	if len(private) != ed25519.PrivateKeySize {
		return ErrInvalid
	}
	public := private.Public().(ed25519.PublicKey)
	ask["public_key"] = octets(public)
	var challenge struct {
		ID              string
		Transcript      []byte
		DeviceSignature []byte `json:"device_signature"`
		Expires         int    `json:"expires_in_seconds"`
	}
	if err := c.command(ctx, ask, &challenge); err != nil {
		return err
	}
	device, _ := hex.DecodeString(c.target.DeviceKey)
	if !validHex(challenge.ID, 32) || challenge.Expires != 60 ||
		len(challenge.Transcript) == 0 || len(challenge.Transcript) > 4096 ||
		!ed25519.Verify(device, challenge.Transcript, challenge.DeviceSignature) {
		return ErrTrust
	}
	var transcript struct {
		Domain      string
		Purpose     string
		Instance    string
		ChallengeID string `json:"challenge_id"`
		Device      []byte `json:"device_public_key"`
		Client      []byte `json:"client_public_key"`
		Kind        string
		Scopes      int
		Generation  *uint64
	}
	if json.Unmarshal(challenge.Transcript, &transcript) != nil ||
		transcript.Domain != "RustSimHub.Auth.v1" || transcript.Purpose != purpose ||
		!validHex(transcript.Instance, 32) || transcript.ChallengeID != challenge.ID ||
		(scope != 0 && (transcript.Kind != "nas" || transcript.Scopes != scope)) ||
		(scope == 0 && (transcript.Kind != "owner" || purpose != "login" || transcript.Scopes <= 0)) || transcript.Generation == nil ||
		purpose == "login" && *transcript.Generation == 0 ||
		!bytes.Equal(transcript.Device, device) || !bytes.Equal(transcript.Client, public) {
		return ErrTrust
	}
	return c.command(ctx, map[string]any{"op": answer, "challenge_id": challenge.ID,
		"signature": octets(ed25519.Sign(private, challenge.Transcript))}, result)
}

// Request proves ownership of the NAS key. The stick owner still has to
// approve the exact public key and status.read scope on the stick.
func Request(ctx context.Context, target Target, private ed25519.PrivateKey) (string, error) {
	c, close, err := newClient(target)
	if err != nil {
		return "", err
	}
	defer close()
	return c.request(ctx, private)
}

func (c *client) request(ctx context.Context, private ed25519.PrivateKey) (string, error) {
	var receipt struct {
		PairingID string `json:"pairing_id"`
	}
	err := c.prove(ctx, private, "pair",
		map[string]any{"op": "pair_challenge", "kind": "nas", "scopes": []string{"status.read"}},
		"pair_proof", &receipt)
	if err == nil && !validHex(receipt.PairingID, 32) {
		err = ErrProtocol
	}
	return receipt.PairingID, err
}

// Check only succeeds when the owner has authorized this key and the
// resulting session can read health. The session is never stored or exported.
func Check(ctx context.Context, target Target, private ed25519.PrivateKey) error {
	c, close, err := newClient(target)
	if err != nil {
		return err
	}
	defer close()
	return c.check(ctx, private)
}

func (c *client) check(ctx context.Context, private ed25519.PrivateKey) error {
	var login struct {
		Token string
	}
	if err := c.prove(ctx, private, "login", map[string]any{"op": "challenge"}, "authenticate", &login); err != nil {
		return err
	}
	if !validHex(login.Token, 32) {
		return ErrProtocol
	}
	var health struct{ OK bool }
	if err := c.command(ctx, map[string]any{"op": "health", "token": login.Token}, &health); err != nil {
		return err
	}
	if !health.OK {
		return ErrProtocol
	}
	return nil
}
