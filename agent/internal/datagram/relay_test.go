// SPDX-License-Identifier: AGPL-3.0-only
package datagram

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/netip"
	"testing"
	"time"
)

func frameTo(address netip.AddrPort, payload string) []byte {
	frame := make([]byte, headerSize)
	binary.BigEndian.PutUint16(frame, uint16(len(payload)))
	ip := address.Addr().As16()
	copy(frame[3:], ip[:])
	binary.BigEndian.PutUint16(frame[19:], address.Port())
	return append(frame, payload...)
}

func TestRelayMovesDatagramsUntilTheStreamCloses(t *testing.T) {
	host := source("udp4", "192.0.2.1:9")
	if !host.IsValid() {
		t.Skip("needs a non-loopback address")
	}
	relay, err := Open(0)
	if err != nil {
		t.Fatal(err)
	}
	agent, api := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); relay.Serve(agent, bufio.NewReader(agent)) }()
	_ = api.SetDeadline(time.Now().Add(5 * time.Second))
	_, from, payload, err := readFrame(api)
	var info Info
	if err != nil || from.Port() != 0 || json.Unmarshal(payload, &info) != nil || info.IPv4 != host || info.Port4 == 0 {
		t.Fatalf("info = %+v, %s, %v", info, from, err)
	}
	other, err := net.ListenPacket("udp4", net.JoinHostPort(host.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	target := other.LocalAddr().(*net.UDPAddr).AddrPort()
	if _, err := api.Write(frameTo(target, "hello")); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 64)
	_ = other.SetDeadline(time.Now().Add(5 * time.Second))
	n, sender, err := other.ReadFrom(buffer)
	if err != nil || string(buffer[:n]) != "hello" {
		t.Fatalf("received %q, %v", buffer[:n], err)
	}
	if _, err := other.WriteTo([]byte("back"), sender); err != nil {
		t.Fatal(err)
	}
	if _, from, payload, err = readFrame(api); err != nil || string(payload) != "back" || from != target {
		t.Fatalf("answer = %q from %s, %v", payload, from, err)
	}
	_ = api.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the port outlives its connection")
	}
	if _, err := relay.v4.WriteTo([]byte("x"), sender); err == nil {
		t.Fatal("the socket is still open")
	}
}

func TestTheHostItselfIsOutOfReach(t *testing.T) {
	for text, want := range map[string]bool{
		"127.0.0.1:53": false, "[::1]:53": false, "169.254.169.254:80": false, "[fe80::1]:1": false,
		"224.0.0.251:5353": false, "255.255.255.255:9": false, "0.0.0.0:1": false, "203.0.113.1:0": false,
		"203.0.113.1:9": true, "192.168.1.2:9": true, "[2001:db8::1]:9": true,
	} {
		if allowed(netip.MustParseAddrPort(text)) != want {
			t.Errorf("%s: want %t", text, want)
		}
	}
}
