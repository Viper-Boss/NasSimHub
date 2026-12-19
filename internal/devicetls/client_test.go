package devicetls

import (
	"context"
	"crypto/sha256"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscoveryAndPinAcrossInterfaceChanges(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected application data") }))
	defer server.Close()
	calls := 0
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		calls++
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	address := "192.0.2.10:7602"
	c, digest, err := Discover(t.Context(), dial, address)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if digest != sha256.Sum256(server.Certificate().Raw) {
		t.Fatal("unexpected identity")
	}
	if _, err = Dial(t.Context(), dial, address, nil); err == nil {
		t.Fatal("missing pin accepted")
	}
	c, err = Dial(t.Context(), dial, address, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	calls = 0
	c, err = Dial(t.Context(), dial, "192.0.2.20:7602", digest[:])
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if calls != 1 {
		t.Fatal("expected a single verified reconnect")
	}
	digest[0] ^= 1
	if _, err = Dial(t.Context(), dial, address, digest[:]); err == nil {
		t.Fatal("substituted pin accepted")
	}
}
