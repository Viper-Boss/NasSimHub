// SPDX-License-Identifier: AGPL-3.0-only
package p2pprobe

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

const (
	maxPaths = 24
	// shortTTL gets a packet through one's own router and, usually, the
	// provider's NAT, but not as far as the other side.
	shortTTL  = 5
	normalTTL = 64
)

// Kind says what a working path proves.
type Kind string

const (
	IPv6 Kind = "ipv6"
	IPv4 Kind = "ipv4"
	// LAN paths work without crossing a router and prove nothing about one.
	LAN Kind = "lan"
)

// KindOf tells which network a path to address crosses.
func KindOf(address netip.Addr) Kind {
	v4shared := address.Is4() && address.As4()[0] == 100 && address.As4()[1]&0xc0 == 64
	switch {
	case address.IsPrivate(), address.IsLoopback(), address.IsLinkLocalUnicast(), v4shared:
		return LAN
	case address.Is4():
		return IPv4
	}
	return IPv6
}

type path struct {
	address    netip.AddrPort
	works      bool
	sent, back int
	rtts       []time.Duration
}

type sent struct {
	to       netip.AddrPort
	at       time.Time
	measured bool
}

// link exchanges authenticated pings with the other side over both sockets.
type link struct {
	keys   keys
	v4, v6 net.PacketConn

	v4write sync.Mutex // the TTL belongs to the whole socket

	mu       sync.Mutex
	paths    []*path
	pending  map[uint64]sent
	sequence uint64
	// asked is set once the other side pings too. It answers from the moment
	// it starts, but it is only ready to measure when it has found this side.
	asked bool
}

func (l *link) bothReady() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.asked
}

func (l *link) find(address netip.AddrPort) *path {
	for _, p := range l.paths {
		if p.address == address {
			return p
		}
	}
	return nil
}

func (l *link) add(address netip.AddrPort) {
	ip := address.Addr()
	if address.Port() == 0 || !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || ip.Zone() != "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.paths) < maxPaths && l.find(address) == nil {
		l.paths = append(l.paths, &path{address: address})
	}
}

func (l *link) write(packet []byte, to netip.AddrPort) {
	if to.Addr().Is6() {
		if l.v6 != nil {
			_, _ = l.v6.WriteTo(packet, net.UDPAddrFromAddrPort(to))
		}
		return
	}
	if l.v4 != nil {
		l.v4write.Lock()
		defer l.v4write.Unlock()
		_, _ = l.v4.WriteTo(packet, net.UDPAddrFromAddrPort(to))
	}
}

// prepare opens this side's router without reaching the other one. Some
// routers note a packet nobody asked for and then refuse to use the same port
// outwards, so the first packet to arrive must find the port already in use.
func (l *link) prepare(to netip.AddrPort) {
	l.v4write.Lock()
	defer l.v4write.Unlock()
	conn := ipv4.NewPacketConn(l.v4)
	if conn.SetTTL(shortTTL) != nil {
		return
	}
	_, _ = l.v4.WriteTo([]byte{0xff}, net.UDPAddrFromAddrPort(to))
	_ = conn.SetTTL(normalTTL)
}

// ping counts towards loss only while the path is being measured.
func (l *link) ping(to netip.AddrPort, measured bool) {
	l.mu.Lock()
	l.sequence++
	sequence := l.sequence
	l.pending[sequence] = sent{to, time.Now(), measured}
	delete(l.pending, sequence-2000)
	if p := l.find(to); p != nil && measured {
		p.sent++
	}
	l.mu.Unlock()
	l.write(l.keys.packet(kindPing, sequence), to)
}

func (l *link) receive(packet []byte, from netip.AddrPort) {
	kind, sequence, ok := l.keys.parse(packet)
	if !ok {
		return
	}
	// A router may have given the other side a port it could not know about.
	l.add(from)
	switch kind {
	case kindPing:
		l.mu.Lock()
		l.asked = true
		l.mu.Unlock()
		// Same size as the ping, so a copied ping gains an attacker nothing.
		l.write(l.keys.packet(kindPong, sequence), from)
	case kindPong:
		l.mu.Lock()
		defer l.mu.Unlock()
		asked, waiting := l.pending[sequence]
		p := l.find(from)
		if !waiting || p == nil || asked.to != from {
			return
		}
		delete(l.pending, sequence)
		p.works = true
		if asked.measured {
			p.back++
			p.rtts = append(p.rtts, time.Since(asked.at))
		}
	}
}

func (l *link) readV6() {
	buffer := make([]byte, 2048)
	for {
		n, from, err := l.v6.ReadFrom(buffer)
		if err != nil {
			if isClosed(err) {
				return
			}
			continue
		}
		if address, ok := from.(*net.UDPAddr); ok {
			l.receive(buffer[:n], address.AddrPort())
		}
	}
}

func (l *link) addresses() []netip.AddrPort {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]netip.AddrPort, 0, len(l.paths))
	for _, p := range l.paths {
		out = append(out, p.address)
	}
	return out
}

// working returns the first path of each kind that answered.
func (l *link) working() map[Kind]netip.AddrPort {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[Kind]netip.AddrPort{}
	for _, p := range l.paths {
		if _, have := out[KindOf(p.address.Addr())]; p.works && !have {
			out[KindOf(p.address.Addr())] = p.address
		}
	}
	return out
}

func (l *link) result(address netip.AddrPort) Path {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.find(address)
	out := Path{Kind: KindOf(address.Addr()), Sent: p.sent, Received: p.back}
	if len(p.rtts) > 0 {
		sorted := slices.Sorted(slices.Values(p.rtts))
		out.Median, out.Slow = sorted[len(sorted)/2], sorted[len(sorted)*95/100]
	}
	return out
}
