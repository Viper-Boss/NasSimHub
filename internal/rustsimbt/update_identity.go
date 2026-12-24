// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"syscall"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

type identityDial func(context.Context, string, []byte) (*tls.Conn, string, error)

// Selector 5 sends the public identity before the pairing exchange. Never
// write a client key here. Each read uses a new connection to the same pin.
// Login, pairing, transfer and receipt publication are outside this loop.
func updateIdentity(parent context.Context, route NetworkRoute, dial identityDial) (rustsimlan.Target, []string, error) {
	var zero rustsimlan.Target
	if !route.valid() {
		return zero, nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	pin, _ := hex.DecodeString(route.Certificate)
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return zero, nil, ctx.Err()
		}
		conn, _, err := dial(ctx, net.JoinHostPort(route.Address, NetworkPort), pin)
		if err != nil {
			return zero, nil, rustsimlan.UpdateError("tls")
		}
		key, again, err := readUpdateIdentity(ctx, conn)
		if err == nil {
			target, e := rustsimlan.ParseTarget("https://"+route.Address+":8443", hex.EncodeToString(key[:]), route.Certificate)
			if e != nil {
				return zero, nil, ErrInvalid
			}
			return target, conn.ConnectionState().PeerCertificates[0].DNSNames, nil
		}
		if !again || attempt >= 2 {
			return zero, nil, err
		}
		select {
		case <-ctx.Done():
			return zero, nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 400 * time.Millisecond):
		}
	}
}

func readUpdateIdentity(ctx context.Context, conn net.Conn) ([ed25519.PublicKeySize]byte, bool, error) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var key [ed25519.PublicKeySize]byte
	until := time.Now().Add(4 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(until) {
		until = d
	}
	if conn.SetDeadline(until) != nil {
		return key, false, rustsimlan.UpdateError("identity_deadline")
	}
	if n, err := conn.Write([]byte{5}); err != nil || n != 1 {
		return key, temporaryIdentityError(err), rustsimlan.UpdateError("identity_write")
	}
	n, err := io.ReadFull(conn, key[:])
	if err != nil {
		if n != 0 {
			return [32]byte{}, false, rustsimlan.UpdateError("identity_short")
		}
		return key, temporaryIdentityError(err), rustsimlan.UpdateError("identity_read")
	}
	if key == [32]byte{} {
		return key, false, rustsimlan.UpdateError("identity_invalid")
	}
	return key, false, nil
}

func temporaryIdentityError(err error) bool {
	var ne net.Error
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.As(err, &ne) && ne.Timeout()
}
