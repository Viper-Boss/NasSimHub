// Package devicetls validates a pinned device leaf even when the route's
// private IP changes between Wi-Fi and USB Ethernet.
package devicetls

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"sync"
	"time"
)

type DialFunc func(context.Context, string, string) (net.Conn, error)

var ErrIdentity = errors.New("device certificate verification failed")

// The cache never confers trust. Lookup requires the expected leaf digest,
// and each handshake still checks the chain, validity, SAN and exact leaf.
var leaves = struct {
	sync.Mutex
	byPin map[[32]byte]*x509.Certificate
}{byPin: make(map[[32]byte]*x509.Certificate)}

func handshake(ctx context.Context, dial DialFunc, address string, cfg *tls.Config) (*tls.Conn, error) {
	raw, err := dial(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	c := tls.Client(raw, cfg)
	if err := c.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return c, nil
}

// Read a candidate from a rejected handshake against an empty trust store.
// No application data is sent. The peer still has to prove possession of
// the matching private key in a new, fully verified TLS session.
func candidate(ctx context.Context, dial DialFunc, address string) (*x509.Certificate, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	c, err := handshake(ctx, dial, address, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host, RootCAs: x509.NewCertPool()})
	if err == nil {
		c.Close()
		return nil, ErrIdentity
	}
	var invalid *tls.CertificateVerificationError
	if !errors.As(err, &invalid) || len(invalid.UnverifiedCertificates) == 0 {
		return nil, err
	}
	return invalid.UnverifiedCertificates[0], nil
}

// Discover is restricted to public discovery markers. Its result is not
// authorization to send credentials or to bind a device.
func Discover(ctx context.Context, dial DialFunc, address string) (*tls.Conn, [32]byte, error) {
	leaf, err := candidate(ctx, dial, address)
	if err != nil {
		return nil, [32]byte{}, err
	}
	c, err := verify(ctx, dial, address, leaf)
	return c, sha256.Sum256(leaf.Raw), err
}

func Dial(ctx context.Context, dial DialFunc, address string, pin []byte) (*tls.Conn, error) {
	if len(pin) != sha256.Size {
		return nil, ErrIdentity
	}
	key := [32]byte(pin)
	leaves.Lock()
	leaf := leaves.byPin[key]
	leaves.Unlock()
	if leaf == nil {
		var err error
		leaf, err = candidate(ctx, dial, address)
		if err != nil {
			return nil, err
		}
		if sha256.Sum256(leaf.Raw) != key {
			return nil, ErrIdentity
		}
	}
	c, err := verify(ctx, dial, address, leaf)
	if err == nil {
		leaves.Lock()
		if len(leaves.byPin) >= 64 {
			clear(leaves.byPin)
		}
		leaves.byPin[key] = leaf
		leaves.Unlock()
	}
	return c, err
}

func verify(ctx context.Context, dial DialFunc, address string, leaf *x509.Certificate) (*tls.Conn, error) {
	// The exact certificate is the identity. Its SAN can name the other
	// interface; use it for verification without resolving or dialing it.
	var name string
	switch {
	case len(leaf.IPAddresses) > 0:
		name = leaf.IPAddresses[0].String()
	case len(leaf.DNSNames) > 0:
		name = leaf.DNSNames[0]
	default:
		return nil, ErrIdentity
	}
	if name == "" || time.Now().Before(leaf.NotBefore) || time.Now().After(leaf.NotAfter) {
		return nil, ErrIdentity
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return handshake(ctx, dial, address, &tls.Config{
		MinVersion: tls.VersionTLS12, ServerName: name, RootCAs: pool,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || !bytes.Equal(state.PeerCertificates[0].Raw, leaf.Raw) {
				return ErrIdentity
			}
			return nil
		},
	})
}
