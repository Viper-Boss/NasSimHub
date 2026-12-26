// SPDX-License-Identifier: AGPL-3.0-only

// Package dhttest is a small DHT for tests.
package dhttest

import (
	"bytes"
	"crypto/sha1" // #nosec G505 -- DHT key derivation defined by BEP 44
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

// Network runs enough small nodes for the address check to have witnesses.
// They listen on 127.0.0.2 and up, because one address counts as one witness.
type Network struct {
	mu     sync.Mutex
	items  map[string]map[string]any
	values []string
}

// Start returns the network and its bootstrap addresses.
func Start(t *testing.T) (*Network, []string) {
	t.Helper()
	f := &Network{items: map[string]map[string]any{}}
	var addresses []string
	for i := range 6 {
		conn, err := net.ListenPacket("udp4", netip.AddrFrom4([4]byte{127, 0, 0, byte(i + 2)}).String()+":0")
		if err != nil {
			t.Skip("needs the whole 127.0.0.0/8 range:", err)
		}
		t.Cleanup(func() { conn.Close() })
		addresses = append(addresses, conn.LocalAddr().String())
		go f.serve(conn, byte(i+1))
	}
	return f, addresses
}

func (f *Network) serve(conn net.PacketConn, id byte) {
	buffer := make([]byte, 4096)
	for {
		n, from, err := conn.ReadFrom(buffer)
		if err != nil {
			return
		}
		value, err := btlite.Decode(buffer[:n])
		if err != nil {
			continue
		}
		query := value.(map[string]any)
		args := query["a"].(map[string]any)
		body := map[string]any{"id": bytes.Repeat([]byte{id}, 20), "token": "secret"}
		f.mu.Lock()
		switch query["q"] {
		case "get":
			for k, v := range f.items[args["target"].(string)] {
				body[k] = v
			}
		case "put":
			target := sha1.Sum([]byte(args["k"].(string) + args["salt"].(string)))
			f.items[string(target[:])] = map[string]any{"k": args["k"], "seq": args["seq"], "sig": args["sig"], "v": args["v"]}
			f.values = append(f.values, args["v"].(string))
		}
		f.mu.Unlock()
		seen := from.(*net.UDPAddr).AddrPort()
		ip := seen.Addr().Unmap().As4()
		_, _ = conn.WriteTo(btlite.Encode(map[string]any{
			"t": query["t"], "y": "r", "r": body, "ip": binary.BigEndian.AppendUint16(ip[:], seen.Port()),
		}), from)
	}
}

// Values are all stored values, in order.
func (f *Network) Values() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.values)
}
