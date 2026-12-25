// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/human-agent65535/modemdeck/internal/p2pprobe"
)

const maxPaths = 24

// State of the direct connection to one peer.
type State string

const (
	StateConnected State = "connected"
	StateSearching State = "searching"
	StatePunching  State = "punching"
	StateWaiting   State = "waiting" // for the next attempt
	StateOff       State = "off"
)

// Reason the last attempt did not lead to a direct connection.
type Reason string

const (
	ReasonNoDHT    Reason = "no_dht"
	ReasonNotFound Reason = "not_found"
	// ReasonNAT: both routers' behaviour rules out a direct path.
	ReasonNAT    Reason = "nat"
	ReasonNoPath Reason = "no_path"
)

// link keeps one peer connected.
type link struct {
	endpoint *endpoint
	id       string
	channel  channel
	leaf     *x509.Certificate
	ctx      context.Context
	end      context.CancelFunc
	wake     chan struct{}

	mu       sync.Mutex
	conn     *quic.Conn
	since    time.Time
	state    State
	reason   Reason
	known    addresses // as the peer last told
	paths    []netip.AddrPort
	works    map[netip.AddrPort]time.Time
	pending  map[uint64]netip.AddrPort
	sequence uint64
	heard    time.Time // the peer's own ping
	sent     addresses // as last published
	sentAt   time.Time
	sentIn   []int64
	version  int64
}

func newLink(e *endpoint, id string, c channel, leaf *x509.Certificate) *link {
	ctx, cancel := context.WithCancel(e.ctx)
	return &link{
		endpoint: e, id: id, channel: c, leaf: leaf, ctx: ctx, end: cancel,
		wake: make(chan struct{}, 1), state: StateSearching,
		works: map[netip.AddrPort]time.Time{}, pending: map[uint64]netip.AddrPort{},
	}
}

func (l *link) current() *quic.Conn {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.conn
}

func (l *link) set(state State, reason Reason) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		l.state, l.reason = state, reason
	}
}

func (l *link) rouse() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// attach makes conn the connection to this peer. A newer one wins: the peer
// may have restarted while this side still believes in the old one.
func (l *link) attach(conn *quic.Conn) {
	l.mu.Lock()
	old := l.conn
	l.conn, l.since, l.state, l.reason = conn, time.Now(), StateConnected, ""
	ended := l.ctx.Err() != nil
	l.mu.Unlock()
	if old != nil {
		_ = old.CloseWithError(0, "replaced")
	}
	if ended {
		_ = conn.CloseWithError(0, "unpaired")
		return
	}
	go func() {
		for {
			stream, err := conn.AcceptStream(conn.Context())
			if err != nil {
				return
			}
			go respond(stream, func(m message) answer { return l.endpoint.runtime.handle(l.id, m, true) })
		}
	}()
	l.rouse()
	go l.endpoint.runtime.connected(l.id, conn)
}

func (l *link) run() {
	defer func() {
		if conn := l.current(); conn != nil {
			_ = conn.CloseWithError(0, "closed")
		}
	}()
	t := l.endpoint.timing
	tries, first := 0, true
	for l.ctx.Err() == nil {
		if conn := l.current(); conn != nil {
			select {
			case <-conn.Context().Done():
			case <-l.ctx.Done():
				return
			}
			l.mu.Lock()
			if l.conn == conn {
				l.conn, l.state, l.since = nil, StateSearching, time.Time{}
			}
			l.mu.Unlock()
			tries, first = 0, true
			continue
		}
		every := t.fast
		if tries >= t.fastTries {
			every = t.slow
		}
		moment := time.Now().Truncate(every).Add(every)
		woken := !first && l.pause(moment.Add(-t.lead))
		first = false
		if !woken {
			l.find()
			// Asked over another path, the peer opens its router right now.
			go func() {
				if l.signal() {
					l.rouse()
				}
			}()
			woken = l.pause(moment)
		}
		if l.current() == nil && (woken || l.hasPaths()) {
			l.punch()
			tries++
		}
	}
}

// pause reports true when the peer became active before the time was up.
func (l *link) pause(until time.Time) bool {
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	select {
	case <-l.wake:
		return true
	case <-timer.C:
	case <-l.ctx.Done():
	}
	return false
}

func (l *link) hasPaths() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.paths) > 0
}

// find reads the peer's addresses and publishes this side's.
func (l *link) find() {
	e := l.endpoint
	l.set(StateSearching, l.view().Reason)
	reason := ReasonNoDHT
	days := periods(time.Now())
	// Reading comes first: the answers also tell how this router looks from
	// outside, which is what has to be published.
	for _, day := range days {
		key, salt := l.channel.place(l.channel.other, day)
		err := e.lookup(l.ctx, func(ctx context.Context) error {
			item, err := e.node.Get(ctx, [32]byte(key.Public().(ed25519.PublicKey)), salt)
			if err != nil {
				return err
			}
			if reason == ReasonNoDHT {
				reason = ReasonNotFound
			}
			var told addresses
			if item != nil && l.channel.read(item, &told) == nil {
				l.learn(told)
				reason = ""
			}
			return nil
		})
		if err != nil && l.ctx.Err() != nil {
			return
		}
	}
	if reason != ReasonNoDHT {
		l.publish(days)
	}
	if last := l.view().Reason; reason == "" && (last == ReasonNAT || last == ReasonNoPath) {
		reason = last // Still true until an attempt shows otherwise.
	}
	l.set(StateWaiting, reason)
}

func (l *link) publish(days []int64) {
	e := l.endpoint
	own := e.addresses()
	l.mu.Lock()
	fresh := time.Since(l.sentAt) < e.timing.republish && own.NAT == l.sent.NAT && own.NKN == l.sent.NKN &&
		slices.Equal(own.Candidates, l.sent.Candidates) && slices.Equal(days, l.sentIn)
	l.version = max(l.version+1, own.Issued)
	version := l.version
	l.mu.Unlock()
	if fresh || len(own.Candidates) == 0 {
		return
	}
	stored := true
	for _, day := range days {
		item, err := l.channel.item(own, day, version)
		if err != nil {
			return
		}
		err = e.lookup(l.ctx, func(ctx context.Context) error {
			count, err := e.node.Put(ctx, item)
			if err == nil && count == 0 {
				return errors.New("no node stored the record")
			}
			return err
		})
		stored = stored && err == nil
	}
	if stored {
		l.mu.Lock()
		l.sent, l.sentAt, l.sentIn = own, time.Now(), days
		l.mu.Unlock()
	}
}

// signal exchanges addresses with the peer over NKN or a common peer.
func (l *link) signal() bool {
	ctx, cancel := context.WithTimeout(l.ctx, relayTimeout+5*time.Second)
	defer cancel()
	own := l.endpoint.addresses()
	result, err := l.endpoint.runtime.sendRelayed(ctx, l.id, message{Kind: kindAddress, Addresses: &own})
	if err != nil || result.Addresses == nil {
		return false
	}
	l.learn(*result.Addresses)
	return true
}

// learn keeps the newest addresses the peer has told by any way.
func (l *link) learn(told addresses) {
	if len(told.Candidates) > maxCandidates {
		told.Candidates = told.Candidates[:maxCandidates]
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if told.Issued < l.known.Issued {
		return
	}
	if !slices.Equal(told.Candidates, l.known.Candidates) {
		l.paths = nil
	}
	l.known = told
	for _, address := range told.Candidates {
		l.add(address)
	}
}

func (l *link) add(address netip.AddrPort) {
	ip := address.Addr()
	if address.Port() == 0 || !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || ip.Zone() != "" ||
		ip.Is4In6() || ip.Is6() && !l.endpoint.usesIPv6() || slices.Contains(l.paths, address) {
		return
	}
	if len(l.paths) >= maxPaths {
		l.paths = slices.Delete(l.paths, maxCandidates, maxCandidates+1)
	}
	l.paths = append(l.paths, address)
}

func (l *link) pinged(kind byte, sequence uint64, from netip.AddrPort) {
	l.endpoint.allow(from)
	l.mu.Lock()
	// A router may have given the peer a port it could not know about.
	l.add(from)
	idle := l.conn == nil
	switch kind {
	case pingKind:
		l.heard = time.Now()
	case pongKind:
		if to, ok := l.pending[sequence]; ok && to == from {
			delete(l.pending, sequence)
			l.works[from] = time.Now()
		}
	}
	l.mu.Unlock()
	if kind == pingKind {
		// Same size as the ping, so a copied ping gains an attacker nothing.
		l.endpoint.write(l.channel.ping(pongKind, sequence), from)
		if idle {
			l.rouse()
		}
	}
}

// dials tells which of the two sides opens the QUIC connection.
func (l *link) dials() bool { return l.channel.own < l.channel.other }

func (l *link) punch() {
	t := l.endpoint.timing
	l.set(StatePunching, l.view().Reason)
	l.mu.Lock()
	clear(l.works)
	clear(l.pending)
	l.mu.Unlock()
	start := time.Now()
	var found time.Time
	for time.Since(start) < t.punch && l.ctx.Err() == nil && l.current() == nil {
		l.mu.Lock()
		paths := slices.Clone(l.paths)
		heard := !l.heard.IsZero() && time.Since(l.heard) < t.punch
		l.mu.Unlock()
		for _, address := range paths {
			if !heard && time.Since(start) < t.prepare && p2pprobe.KindOf(address.Addr()) == p2pprobe.IPv4 {
				// Some routers note a packet nobody asked for and then refuse to
				// use the same port outwards. So first open this side without
				// reaching the other one.
				_ = l.endpoint.socket.WriteNear([]byte{0xff}, net.UDPAddrFromAddrPort(address), nearHops)
				continue
			}
			l.ping(address)
		}
		if best := l.best(); best.IsValid() && l.dials() {
			if found.IsZero() {
				found = time.Now()
			}
			if time.Since(found) >= t.settle {
				if l.dial(best) {
					break
				}
				l.mu.Lock()
				delete(l.works, best)
				l.mu.Unlock()
				found = time.Time{}
			}
		}
		timer := time.NewTimer(t.interval)
		select {
		case <-timer.C:
		case <-l.ctx.Done():
		}
		timer.Stop()
	}
	// What woke this attempt must not start another one.
	select {
	case <-l.wake:
	default:
	}
	l.set(StateWaiting, l.verdict())
}

func (l *link) ping(to netip.AddrPort) {
	l.mu.Lock()
	l.sequence++
	sequence := l.sequence
	l.pending[sequence] = to
	delete(l.pending, sequence-2000)
	l.mu.Unlock()
	l.endpoint.write(l.channel.ping(pingKind, sequence), to)
}

// best prefers paths that cross fewer routers.
func (l *link) best() netip.AddrPort {
	rank := map[p2pprobe.Kind]int{p2pprobe.LAN: 0, p2pprobe.IPv6: 1, p2pprobe.IPv4: 2}
	l.mu.Lock()
	defer l.mu.Unlock()
	var best netip.AddrPort
	for address := range l.works {
		if !best.IsValid() || rank[p2pprobe.KindOf(address.Addr())] < rank[p2pprobe.KindOf(best.Addr())] {
			best = address
		}
	}
	return best
}

func (l *link) dial(to netip.AddrPort) bool {
	ctx, cancel := context.WithTimeout(l.ctx, 6*time.Second)
	defer cancel()
	conn, err := l.endpoint.quic.Dial(ctx, net.UDPAddrFromAddrPort(to), l.endpoint.clientTLS(l.leaf), quicConfig())
	if err != nil {
		return false
	}
	if !presented(conn, l.leaf) {
		_ = conn.CloseWithError(1, "not paired")
		return false
	}
	l.attach(conn)
	return true
}

func (l *link) verdict() Reason {
	own := l.endpoint.addresses()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.known.Candidates) == 0 {
		return ReasonNotFound
	}
	both6 := l.endpoint.usesIPv6() && slices.ContainsFunc(l.known.Candidates, func(a netip.AddrPort) bool { return a.Addr().Is6() })
	open := own.NAT == p2pprobe.NATOpen || l.known.NAT == p2pprobe.NATOpen
	if !both6 && !open && (own.NAT == p2pprobe.NATChanging || l.known.NAT == p2pprobe.NATChanging) {
		return ReasonNAT
	}
	return ReasonNoPath
}

type linkView struct {
	State  State
	Reason Reason
	Since  time.Time
	Path   p2pprobe.Kind
	NAT    p2pprobe.NAT
}

func (l *link) view() linkView {
	l.mu.Lock()
	defer l.mu.Unlock()
	view := linkView{State: l.state, Reason: l.reason, Since: l.since, NAT: l.known.NAT}
	if l.conn != nil {
		if address, ok := l.conn.RemoteAddr().(*net.UDPAddr); ok {
			view.Path = p2pprobe.KindOf(address.AddrPort().Addr().Unmap())
		}
	}
	return view
}
