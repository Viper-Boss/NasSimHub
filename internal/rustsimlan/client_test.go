package rustsimlan

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestParseTarget(t *testing.T) {
	key := strings.Repeat("a5", 32)
	for _, origin := range []string{
		"https://10.1.2.3", "https://192.168.1.2:8443/", "https://[fd00::20]:443",
	} {
		if _, err := ParseTarget(origin, key, ""); err != nil {
			t.Errorf("unexpected rejection of %s: %v", origin, err)
		}
	}
	for _, origin := range []string{
		"http://192.168.1.2", "https://localhost", "https://rustsimhub.local",
		"https://127.0.0.1", "https://169.254.169.254", "https://8.8.8.8",
		"https://[::ffff:192.168.1.2]", "https://192.168.1.2:65536",
		"https://192.168.1.2/api/v2", "https://192.168.1.2#anchor", "https://user@192.168.1.2",
	} {
		if _, err := ParseTarget(origin, key, ""); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted %s", origin)
		}
	}
}

func TestPairingAndOwnerApproval(t *testing.T) {
	device, signer, _ := ed25519.GenerateKey(nil)
	nasPublic, nas, _ := ed25519.GenerateKey(nil)
	deviceID := strings.Repeat("a", 64)
	challengeID := strings.Repeat("b", 64)
	pairingID := strings.Repeat("c", 64)
	token := strings.Repeat("d", 64)
	const origin = "https://192.168.1.20"
	var mu sync.Mutex
	var transcript []byte
	var pending, approved bool

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method != "POST" || r.URL.Path != "/api/v2" || r.Host != "192.168.1.20" ||
			r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("X-RustSimHub-Request") != "2" {
			t.Error("wire routing or headers changed")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var frame struct {
			Protocol int
			ID       string
			Command  struct {
				Op          string
				PublicKey   []byte `json:"public_key"`
				ChallengeID string `json:"challenge_id"`
				Signature   []byte
				Kind        string
				Scopes      []string
				Token       string
			}
		}
		if json.NewDecoder(r.Body).Decode(&frame) != nil || frame.Protocol != 2 || frame.ID == "" {
			t.Error("malformed v2 command")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		cmd := frame.Command
		result := map[string]any{"error": "denied"}
		switch cmd.Op {
		case "pair_challenge", "challenge":
			if !cmdMatchesKey(nasPublic, cmd.PublicKey) {
				t.Error("unknown NAS key")
				break
			}
			if cmd.Op == "challenge" && !approved {
				break
			}
			purpose := "login"
			generation := 1
			if cmd.Op == "pair_challenge" {
				if cmd.Kind != "nas" || len(cmd.Scopes) != 1 || cmd.Scopes[0] != "status.read" {
					t.Error("unexpected permissions")
					break
				}
				purpose, generation = "pair", 0
			}
			transcript, _ = json.Marshal(map[string]any{
				"domain": "RustSimHub.Auth.v1", "purpose": purpose, "instance": deviceID,
				"challenge_id": challengeID, "device_public_key": octets(device),
				"client_public_key": octets(nasPublic), "kind": "nas", "scopes": 1, "generation": generation,
			})
			result = map[string]any{"id": challengeID, "expires_in_seconds": 60,
				"transcript": octets(transcript), "device_signature": octets(ed25519.Sign(signer, transcript))}
		case "pair_proof", "authenticate":
			if cmd.ChallengeID != challengeID || !ed25519.Verify(nasPublic, transcript, cmd.Signature) {
				t.Error("proof did not sign exact transcript")
				break
			}
			if cmd.Op == "pair_proof" {
				pending = true
				result = map[string]any{"pairing_id": pairingID}
			} else if approved {
				result = map[string]any{"token": token}
			}
		case "health":
			if approved && cmd.Token == token {
				result = map[string]any{"ok": true}
			}
		default:
			t.Errorf("unexpected op %q", cmd.Op)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"protocol": 2, "id": frame.ID, "result": result})
	}))
	defer server.Close()
	pin := sha256.Sum256(server.Certificate().Raw)
	c, closeClient, err := newClient(Target{Origin: origin, DeviceKey: hex.EncodeToString(device), Certificate: hex.EncodeToString(pin[:])})
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	c.http.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	ctx := t.Context()
	if id, err := c.request(ctx, nas); err != nil || id != pairingID {
		t.Fatalf("request: %v %v", id, err)
	}
	if err := c.check(ctx, nas); !errors.Is(err, ErrDenied) {
		t.Fatalf("authenticated before owner approved: %v", err)
	}
	mu.Lock()
	approved = pending
	mu.Unlock()
	if err := c.check(ctx, nas); err != nil {
		t.Fatalf("approved connection: %v", err)
	}
	c.target.DeviceKey = strings.Repeat("4", 64)
	if err := c.check(ctx, nas); !errors.Is(err, ErrTrust) {
		t.Fatalf("changed device accepted: %v", err)
	}
}

func cmdMatchesKey(key ed25519.PublicKey, value []byte) bool {
	return key.Equal(ed25519.PublicKey(value))
}
