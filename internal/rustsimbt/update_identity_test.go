// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

func TestUpdateIdentityReadOnly(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	defer fixture.Close()
	pin := sha256.Sum256(fixture.Certificate().Raw)
	route := NetworkRoute{"10.0.0.9", hex.EncodeToString(pin[:])}
	key := bytes.Repeat([]byte{7}, 32)
	for _, tt := range []struct {
		name    string
		replies [][]byte
		want    string
	}{
		{"fragmented", [][]byte{key}, ""},
		{"busy", [][]byte{nil, key}, ""},
		{"bound", [][]byte{nil, nil, nil}, "identity_read"},
		{"truncated", [][]byte{key[:31]}, "identity_short"},
		{"invalid", [][]byte{make([]byte, 32)}, "identity_invalid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			listener, err := tls.Listen("tcp", "127.0.0.1:0", fixture.TLS.Clone())
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				for _, reply := range tt.replies {
					for {
						raw, e := listener.Accept()
						if e != nil {
							return
						}
						_ = raw.SetDeadline(time.Now().Add(3 * time.Second))
						if raw.(*tls.Conn).Handshake() != nil {
							raw.Close()
							continue
						}
						var op [1]byte
						if _, e = io.ReadFull(raw, op[:]); e != nil || op[0] != 5 {
							t.Error("expected identity only")
						}
						if len(reply) > 0 {
							raw.Write(reply[:1])
							raw.Write(reply[1:])
						}
						raw.Close()
						break
					}
				}
			}()
			attempts := 0
			dial := func(ctx context.Context, address string, p []byte) (*tls.Conn, string, error) {
				attempts++
				if attempts > len(tt.replies) || address != "10.0.0.9:7602" || !bytes.Equal(p, pin[:]) {
					t.Fatal("unexpected dial")
				}
				return tlsAddress(ctx, listener.Addr().String(), p)
			}
			target, _, err := updateIdentity(t.Context(), route, dial)
			if attempts != len(tt.replies) {
				t.Fatal("attempt count", attempts, err)
			}
			if tt.want == "" {
				if err != nil || target.DeviceKey != hex.EncodeToString(key) || target.Certificate != route.Certificate || target.Origin != "https://10.0.0.9:8443" {
					t.Fatal("identity unavailable", err)
				}
			} else if !errors.Is(err, rustsimlan.UpdateError(tt.want)) || target.DeviceKey != "" {
				t.Fatal("expected refusal", err)
			}
			<-done
		})
	}
}

func TestIdentityNoFallbackOrReplay(t *testing.T) {
	route := NetworkRoute{"10.0.0.9", hex.EncodeToString(make([]byte, 32))}
	n := 0
	deny := func(context.Context, string, []byte) (*tls.Conn, string, error) { n++; return nil, "", ErrDenied }
	if _, _, err := updateIdentity(t.Context(), route, deny); err == nil || n != 1 {
		t.Fatal("pin rejection retried")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := updateIdentity(ctx, route, deny); !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatal("ignored cancellation")
	}
	a, b := net.Pipe()
	defer b.Close()
	ctx, cancel = context.WithTimeout(t.Context(), 40*time.Millisecond)
	defer cancel()
	go func() { var op [1]byte; _, _ = io.ReadFull(b, op[:]) }()
	if _, _, err := readUpdateIdentity(ctx, a); err == nil {
		t.Fatal("stalled peer accepted")
	}
}
