package agentclient

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"testing"
	"time"
)

func TestDatagramPortOverTheAgentSocket(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "agent.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	frame := func(from netip.AddrPort, payload string) []byte {
		out := make([]byte, datagramHeaderSize)
		binary.BigEndian.PutUint16(out, uint16(len(payload)))
		ip := from.Addr().As16()
		copy(out[3:], ip[:])
		binary.BigEndian.PutUint16(out[19:], from.Port())
		return append(out, payload...)
	}
	peer := netip.MustParseAddrPort("198.51.100.7:4000")
	busy := true
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/datagram" || r.URL.Query().Get("port") != "47820" || r.Header.Get("Upgrade") != datagramProtocol {
			t.Errorf("request = %s %v", r.URL, r.Header)
		}
		if busy {
			busy = false
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"in use"}}`))
			return
		}
		conn, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + datagramProtocol + "\r\n\r\n"))
		_, _ = conn.Write(frame(netip.AddrPortFrom(netip.IPv6Unspecified(), 0), `{"port4":47820,"port6":0,"ipv4":"192.0.2.5","ipv6":""}`))
		// Echo the payload with the hop limit it asked for.
		header := make([]byte, datagramHeaderSize)
		for {
			if _, err := io.ReadFull(buffered, header); err != nil {
				return
			}
			payload := make([]byte, binary.BigEndian.Uint16(header))
			if _, err := io.ReadFull(buffered, payload); err != nil {
				return
			}
			_, _ = conn.Write(frame(peer, string(payload)+string('0'+rune(header[2]))))
		}
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	client, err := New(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := client.OpenDatagram(ctx, 47820); err == nil {
		t.Fatal("opened a port that is in use")
	}
	conn, err := client.OpenDatagram(ctx, 47820)
	if err != nil {
		t.Fatal(err)
	}
	cancel() // Ends the opening only.
	defer conn.Close()
	buffer := make([]byte, 100)
	for hops, want := range map[uint8]string{0: "hi0", 5: "hi5"} {
		if hops == 0 {
			_, err = conn.WriteTo([]byte("hi"), net.UDPAddrFromAddrPort(peer))
		} else {
			err = conn.WriteNear([]byte("hi"), net.UDPAddrFromAddrPort(peer), hops)
		}
		if err != nil {
			t.Fatal(err)
		}
		n, from, err := conn.ReadFrom(buffer)
		if err != nil || string(buffer[:n]) != want || from.String() != peer.String() {
			t.Fatalf("read %q from %v, %v", buffer[:n], from, err)
		}
	}
	if info := conn.Info(); info.Port4 != 47820 || info.IPv4 != netip.MustParseAddr("192.0.2.5") || info.IPv6.IsValid() {
		t.Fatalf("info = %+v", info)
	}
	_ = conn.Close()
	if _, _, err := conn.ReadFrom(buffer); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("read after close: %v", err)
	}
}
