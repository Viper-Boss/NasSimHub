// SPDX-License-Identifier: AGPL-3.0-only

// Package datagram lends the api container one UDP port on the host network.
//
// Direct NAS-to-NAS connections need the host's own IPv6 address and a public
// port that is not rewritten by the container bridge. The api runs without
// host networking, and this process runs with every privilege, so the work is
// split: this side moves opaque datagrams and understands none of them, and
// everything that parses what strangers send stays in the unprivileged api.
package datagram

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	// Protocol names the byte stream after the HTTP upgrade.
	Protocol = "nassimhub-datagram-1"

	// A frame is length(2) hops(1) address(16) port(2) payload. An address of
	// all zeros marks Info as JSON, sent only towards the api.
	headerSize = 21
	maxPayload = 2048

	normalHops    = 64
	addressPeriod = 30 * time.Second
)

// Info is what the api cannot see from inside its own network.
type Info struct {
	Port4 uint16     `json:"port4"`
	Port6 uint16     `json:"port6"`
	IPv4  netip.Addr `json:"ipv4"`
	IPv6  netip.Addr `json:"ipv6"`
}

// Relay is one open pair of sockets with the same port where possible.
type Relay struct {
	v4, v6 *net.UDPConn
	hops   *ipv4.PacketConn
	write  sync.Mutex
	stream sync.Mutex
}

// Open binds port, or any free port when it is taken.
func Open(port uint16) (*Relay, error) {
	v4, err := net.ListenUDP("udp4", &net.UDPAddr{Port: int(port)})
	if err != nil && port != 0 {
		v4, err = net.ListenUDP("udp4", nil)
	}
	if err != nil {
		return nil, fmt.Errorf("open UDP port: %w", err)
	}
	relay := &Relay{v4: v4, hops: ipv4.NewPacketConn(v4)}
	// A host without IPv6 still works over IPv4.
	own := v4.LocalAddr().(*net.UDPAddr).Port
	if relay.v6, err = net.ListenUDP("udp6", &net.UDPAddr{Port: own}); err != nil {
		relay.v6, _ = net.ListenUDP("udp6", nil)
	}
	return relay, nil
}

func (r *Relay) Close() {
	_ = r.v4.Close()
	if r.v6 != nil {
		_ = r.v6.Close()
	}
}

// allowed keeps the lent socket from reaching services that trust the host
// itself. Private addresses stay allowed: two NAS may share a LAN.
func allowed(to netip.AddrPort) bool {
	ip := to.Addr()
	return to.Port() != 0 && ip.IsValid() && !ip.IsUnspecified() && !ip.IsLoopback() &&
		!ip.IsMulticast() && !ip.IsLinkLocalUnicast() && ip != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// Serve moves datagrams until either side closes, then closes both.
func (r *Relay) Serve(stream io.ReadWriteCloser, buffered *bufio.Reader) {
	done := make(chan struct{})
	var readers sync.WaitGroup
	stop := sync.OnceFunc(func() {
		close(done)
		r.Close()
		_ = stream.Close()
	})
	defer readers.Wait()
	defer stop()
	for _, conn := range []*net.UDPConn{r.v4, r.v6} {
		if conn != nil {
			readers.Go(func() { defer stop(); r.receive(stream, conn) })
		}
	}
	readers.Go(func() { defer stop(); r.announce(stream, done) })
	for {
		hops, to, payload, err := readFrame(buffered)
		if err != nil {
			return
		}
		if !allowed(to) {
			continue
		}
		r.send(hops, to, payload)
	}
}

func (r *Relay) send(hops byte, to netip.AddrPort, payload []byte) {
	if to.Addr().Is6() {
		if r.v6 != nil {
			_, _ = r.v6.WriteToUDPAddrPort(payload, to)
		}
		return
	}
	r.write.Lock()
	defer r.write.Unlock()
	if hops != 0 {
		// The limit belongs to the socket. Without it the packet would reach
		// the other side's router too early, so it is better not sent.
		if r.hops.SetTTL(int(hops)) != nil {
			return
		}
		defer func() { _ = r.hops.SetTTL(normalHops) }()
	}
	_, _ = r.v4.WriteToUDPAddrPort(payload, to)
}

func (r *Relay) receive(stream io.Writer, conn *net.UDPConn) {
	buffer := make([]byte, maxPayload+1)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buffer)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		if n == 0 || n > maxPayload {
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap().WithZone(""), from.Port())
		if r.frame(stream, from, buffer[:n]) != nil {
			return
		}
	}
}

func (r *Relay) announce(stream io.Writer, done <-chan struct{}) {
	var last Info
	ticker := time.NewTicker(addressPeriod)
	defer ticker.Stop()
	for {
		info := Info{Port4: port(r.v4), IPv4: source("udp4", "192.0.2.1:9")}
		if r.v6 != nil {
			info.Port6, info.IPv6 = port(r.v6), source("udp6", "[2001:db8::1]:9")
		}
		if info != last {
			encoded, err := json.Marshal(info)
			if err != nil || r.frame(stream, netip.AddrPortFrom(netip.IPv6Unspecified(), 0), encoded) != nil {
				return
			}
			last = info
		}
		select {
		case <-done:
			return
		case <-ticker.C:
		}
	}
}

func (r *Relay) frame(stream io.Writer, address netip.AddrPort, payload []byte) error {
	frame := make([]byte, headerSize, headerSize+maxPayload)
	binary.BigEndian.PutUint16(frame, uint16(len(payload)))
	ip := address.Addr().As16()
	copy(frame[3:], ip[:])
	binary.BigEndian.PutUint16(frame[19:], address.Port())
	frame = append(frame, payload...)
	r.stream.Lock()
	defer r.stream.Unlock()
	_, err := stream.Write(frame)
	return err
}

func readFrame(reader io.Reader) (hops byte, address netip.AddrPort, payload []byte, err error) {
	var header [headerSize]byte
	if _, err = io.ReadFull(reader, header[:]); err != nil {
		return
	}
	size := binary.BigEndian.Uint16(header[:])
	if size > maxPayload {
		return 0, address, nil, errors.New("datagram too large")
	}
	payload = make([]byte, size)
	if _, err = io.ReadFull(reader, payload); err != nil {
		return
	}
	address = netip.AddrPortFrom(netip.AddrFrom16([16]byte(header[3:19])).Unmap(), binary.BigEndian.Uint16(header[19:]))
	return header[2], address, payload, nil
}

func port(conn *net.UDPConn) uint16 { return conn.LocalAddr().(*net.UDPAddr).AddrPort().Port() }

// source finds the address the system would use. Connecting UDP sends nothing.
func source(network, destination string) netip.Addr {
	conn, err := net.Dial(network, destination)
	if err != nil {
		return netip.Addr{}
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap().WithZone("")
}
