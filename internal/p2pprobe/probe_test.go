// SPDX-License-Identifier: AGPL-3.0-only
package p2pprobe

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

// fakeDHT runs enough small nodes for the address check to have witnesses.
// They listen on 127.0.0.2 and up, because one address counts as one witness.
type fakeDHT struct {
	mu     sync.Mutex
	items  map[string]map[string]any
	values []string
}

func newFakeDHT(t *testing.T) (*fakeDHT, []string) {
	t.Helper()
	f := &fakeDHT{items: map[string]map[string]any{}}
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

func (f *fakeDHT) serve(conn net.PacketConn, id byte) {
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

func options(bootstrap []string) Options {
	return Options{
		Wait: 10 * time.Second, Punch: 5 * time.Second, Settle: 200 * time.Millisecond,
		Hold: 400 * time.Millisecond, Linger: 500 * time.Millisecond,
		Bootstrap: bootstrap, Local: true, Log: func(string, ...any) {},
	}
}

func TestTwoMachinesFindAndReachEachOther(t *testing.T) {
	f, bootstrap := newFakeDHT(t)
	code := make(chan string, 1)
	type outcome struct {
		report Report
		err    error
	}
	first := make(chan outcome, 1)
	go func() {
		o := options(bootstrap)
		o.Started = func(c string) { code <- c }
		report, err := Run(t.Context(), o)
		first <- outcome{report, err}
	}()
	o := options(bootstrap)
	select {
	case o.Code = <-code:
	case r := <-first:
		t.Fatalf("no code: %v", r.err)
	}
	report, err := Run(t.Context(), o)
	other := <-first
	for _, r := range []outcome{{report, err}, other} {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if len(r.report.Paths) == 0 || r.report.Paths[0].Received == 0 || r.report.Stored == 0 || r.report.Read == 0 {
			t.Fatalf("report = %+v", r.report)
		}
		// Both run here, so this must never read as proof of a direct connection.
		if strings.Contains(r.report.Text(), "不需要中转") {
			t.Fatalf("claims a direct connection:\n%s", r.report.Text())
		}
		if strings.Contains(r.report.Text(), "127.0.0") {
			t.Fatal("summary shows an address")
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, value := range f.values {
		if strings.Contains(value, "127.0.0") || strings.Contains(value, "\"c\":") {
			t.Fatal("published record is readable")
		}
	}
}

func TestSaysWhichStepFailed(t *testing.T) {
	_, bootstrap := newFakeDHT(t)
	o := options(bootstrap)
	o.Wait = 100 * time.Millisecond
	if _, err := Run(t.Context(), o); !errors.Is(err, ErrNoPeer) {
		t.Fatalf("alone: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := Run(ctx, options([]string{"127.0.0.1:9"})); !errors.Is(err, ErrNoDHT) {
		t.Fatalf("no DHT: %v", err)
	}
	o.Code = "WRONG"
	if _, err := Run(t.Context(), o); err == nil {
		t.Fatal("accepted a wrong code")
	}
}

func TestStrangersAndCopiesAreIgnored(t *testing.T) {
	secret, err := parseCode(NewCode())
	if err != nil {
		t.Fatal(err)
	}
	creator, guest := deriveKeys(secret, true), deriveKeys(secret, false)
	packet := creator.packet(kindPing, 7)
	if len(packet) != packetSize {
		t.Fatalf("size = %d", len(packet))
	}
	if kind, sequence, ok := guest.parse(packet); !ok || kind != kindPing || sequence != 7 {
		t.Fatal("the other side cannot read it")
	}
	if _, _, ok := creator.parse(packet); ok {
		t.Fatal("accepts its own packet sent back")
	}
	other, _ := parseCode(NewCode())
	if _, _, ok := deriveKeys(other, false).parse(packet); ok {
		t.Fatal("another code reads it")
	}
	l := &link{keys: guest, pending: map[uint64]sent{}}
	packet[len(packet)-1] ^= 1
	l.receive(packet, netip.MustParseAddrPort("203.0.113.9:4000"))
	if len(l.paths) != 0 {
		t.Fatal("an unverified sender became a path")
	}
	l.receive(creator.packet(kindPong, 99), netip.MustParseAddrPort("203.0.113.9:4000"))
	if len(l.working()) != 0 {
		t.Fatal("an answer to nothing counts as a connection")
	}
}

func TestClassifyRouter(t *testing.T) {
	at := func(texts ...string) (out []netip.AddrPort) {
		for _, text := range texts {
			out = append(out, netip.MustParseAddrPort(text))
		}
		return
	}
	private := netip.MustParseAddr("192.168.1.2")
	for name, c := range map[string]struct {
		seen  []netip.AddrPort
		local netip.Addr
		want  NAT
	}{
		"too few":  {at("203.0.113.1:5", "203.0.113.1:5"), private, NATUnknown},
		"stable":   {at("203.0.113.1:5", "203.0.113.1:5", "203.0.113.1:5", "198.51.100.9:1"), private, NATStable},
		"open":     {at("203.0.113.1:5", "203.0.113.1:5", "203.0.113.1:5", "203.0.113.1:5"), netip.MustParseAddr("203.0.113.1"), NATOpen},
		"changing": {at("203.0.113.1:5", "203.0.113.1:6", "203.0.113.1:7", "203.0.113.1:8"), private, NATChanging},
	} {
		got, address := classify(c.seen, c.local)
		if got != c.want || address.Addr() != netip.MustParseAddr("203.0.113.1") {
			t.Errorf("%s: %s %s", name, got, address)
		}
	}
}
