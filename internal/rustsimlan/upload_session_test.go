// SPDX-License-Identifier: AGPL-3.0-only
package rustsimlan

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUploadSessionSingleUse(t *testing.T) {
	base := previewBinding{UploadBinding: UploadBinding{"session", 5, 213}, Manifest: "hash"}
	for _, change := range []func(*previewBinding){
		func(b *previewBinding) { b.Caller = "other" }, func(b *previewBinding) { b.Line++ },
		func(b *previewBinding) { b.Installed++ }, func(b *previewBinding) { b.Scope++ },
		func(b *previewBinding) { b.Principal[0]++ }, func(b *previewBinding) { b.Package[1]++ },
		func(b *previewBinding) { b.Manifest = "changed" }, func(b *previewBinding) { b.Target.Certificate = "other" },
		func(b *previewBinding) { b.Target.Origin = "other" }, func(b *previewBinding) { b.Target.DeviceKey = "other" },
	} {
		var s UploadSession
		s.remember(base, "token", nil)
		other := base
		change(&other)
		if _, ok := s.take(other); ok {
			t.Fatal("accepted changed binding")
		}
		if _, ok := s.take(base); ok {
			t.Fatal("reused consumed session")
		}
	}
	var s UploadSession
	s.remember(base, "token", nil)
	s.mu.Lock()
	s.pending.expires = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if _, ok := s.take(base); ok {
		t.Fatal("accepted expired session")
	}
	s.remember(base, "token", nil)
	var used atomic.Int32
	done := make(chan bool, 12)
	for range 12 {
		go func() {
			if _, ok := s.take(base); ok {
				used.Add(1)
			}
			done <- true
		}()
	}
	for range 12 {
		<-done
	}
	if used.Load() != 1 {
		t.Fatal("not single use")
	}
}

func TestUploadSessionOneLogin(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scope int
		fail  string
	}{
		{"lost reading", updateScope, "missing"}, {"lost space", updateScope, "space"}, {"owner", 0, ""}, {"paired", updateScope, ""}, {"permission revoked", 0, "status"}, {"receipt lost", updateScope, "receipt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			device, signer, _ := ed25519.GenerateKey(nil)
			pub, key, _ := ed25519.GenerateKey(nil)
			kind, scopes := "nas", tc.scope
			if scopes == 0 {
				kind, scopes = "owner", 511
			}
			challenge := strings.Repeat("b", 64)
			token := strings.Repeat("a", 64)
			manifest := strings.Repeat("d", 64)
			transcript, _ := json.Marshal(map[string]any{"domain": "RustSimHub.Auth.v1", "purpose": "login", "instance": strings.Repeat("c", 64), "challenge_id": challenge, "device_public_key": octets(device), "client_public_key": octets(pub), "kind": kind, "scopes": scopes, "generation": 1})
			var challenges, logins, checks, previews, submits atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" {
					t.Error("method")
				}
				if r.URL.Path == "/api/v2" {
					var req struct {
						ID      string
						Command struct {
							Op, Token string
							Signature []byte
						}
					}
					if json.NewDecoder(r.Body).Decode(&req) != nil {
						t.Error("command")
					}
					var result any
					switch req.Command.Op {
					case "challenge":
						challenges.Add(1)
						result = map[string]any{"id": challenge, "expires_in_seconds": 60, "transcript": octets(transcript), "device_signature": octets(ed25519.Sign(signer, transcript))}
					case "authenticate":
						if !ed25519.Verify(pub, transcript, req.Command.Signature) {
							t.Error("proof")
						}
						logins.Add(1)
						result = map[string]any{"token": token}
					case "update_upload_status":
						if req.Command.Token != token {
							t.Error("wrong session")
						}
						allowed := checks.Add(1) == 1 || tc.fail != "status"
						response := map[string]any{"available": true, "can_submit": allowed}
						if tc.fail == "space" || tc.fail == "missing" {
							free := 64 << 20
							if checks.Load() > 1 {
								if tc.fail == "space" {
									free--
								}
							}
							response["upload_space"] = map[string]any{"available_bytes": free, "reserve_bytes": 16 << 20}
							response["trial_space"] = map[string]any{"format": 1, "same_volume": true, "available_bytes": free, "database_bytes": 4 << 20, "reserve_bytes": 16 << 20}
							if tc.fail == "missing" && checks.Load() > 1 {
								delete(response, "trial_space")
							}
						}
						result = response
					default:
						t.Error("unexpected command")
					}
					json.NewEncoder(w).Encode(map[string]any{"protocol": 2, "id": req.ID, "result": result})
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Error("wrong token")
				}
				io.Copy(io.Discard, r.Body)
				receipt := UpdateReceipt{Manifest: manifest, Epoch: 216}
				switch r.URL.Path {
				case "/api/update/v1/preview":
					previews.Add(1)
					receipt.Verified = true
				case "/api/update/v1/submit":
					submits.Add(1)
					receipt.Request = r.Header.Get("X-RustSimHub-Update-Request")
					receipt.State = "received"
					if receipt.Request == "" || r.Header.Get("X-RustSimHub-Update-Manifest") != manifest {
						t.Error("bad submission")
					}
					w.WriteHeader(202)
					if tc.fail == "receipt" {
						return
					}
				default:
					t.Error("unrelated path")
				}
				json.NewEncoder(w).Encode(receipt)
			}))
			defer server.Close()
			pin := sha256.Sum256(server.Certificate().Raw)
			target := Target{"https://10.0.0.10:8443", hex.EncodeToString(device), hex.EncodeToString(pin[:])}
			var s UploadSession
			run := func(hash string) error {
				c, closeClient, err := newClient(target)
				if err != nil {
					t.Fatal(err)
				}
				defer closeClient()
				c.transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
				}
				pkg := []byte("application")
				if tc.fail == "space" || tc.fail == "missing" {
					pkg = make([]byte, 22<<20)
				}
				reply, err := s.run(t.Context(), c, UploadBinding{"session", 5, 213}, key, tc.scope, pkg, hash)
				if (tc.fail == "space" || tc.fail == "missing") && hash == "" && (reply.Space == nil || reply.Space.Trial == nil || *reply.Space.Trial != 64<<20) {
					t.Fatal("missing estimate")
				}

				return err
			}
			if err := run(""); err != nil {
				t.Fatal(err)
			}
			if err := run(manifest); (err == nil) != (tc.fail == "") {
				t.Fatal("unexpected submit result", err)
			}
			if err := run(manifest); !errors.Is(err, UpdateError("preview_required")) {
				t.Fatal("replay", err)
			}
			want := int32(1)
			if tc.fail == "status" || (tc.fail == "space" || tc.fail == "missing") {
				want = 0
			}
			if challenges.Load() != 1 || logins.Load() != 1 || checks.Load() != 2 || previews.Load() != 1 || submits.Load() != want {
				t.Fatal("incorrect network operation counts")
			}
		})
	}
}
