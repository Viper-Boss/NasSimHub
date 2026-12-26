// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/human-agent65535/modemdeck/internal/btlite"
	"github.com/human-agent65535/modemdeck/internal/p2pprobe"
)

// SocketInfo is the host's side of the shared UDP port.
type SocketInfo struct {
	Port4, Port6 uint16
	IPv4, IPv6   netip.Addr
}

// Socket is one UDP port on the host network. ReadFrom returns net.ErrClosed
// when it has ended for good.
type Socket interface {
	net.PacketConn
	// WriteNear sends a datagram that is dropped after a few routers.
	WriteNear(payload []byte, to net.Addr, hops uint8) error
	Info() SocketInfo
}

// timing is fixed in production. Both sides must agree on fast and slow, whose
// multiples of the clock are the moments at which both open their routers.
type timing struct {
	fast, slow time.Duration
	fastTries  int
	lead       time.Duration // looking up before such a moment
	punch      time.Duration
	prepare    time.Duration // of punch, opening one's own IPv4 router only
	interval   time.Duration
	settle     time.Duration // for a better path after the first
	republish  time.Duration
	pairPoll   time.Duration
}

var normalTiming = timing{
	fast: 2 * time.Minute, slow: 10 * time.Minute, fastTries: 15,
	lead: time.Minute, punch: 45 * time.Second, prepare: 12 * time.Second,
	interval: 300 * time.Millisecond, settle: time.Second,
	republish: 40 * time.Minute, pairPoll: 3 * time.Second,
}

const (
	nearHops        = 5
	pathLifetime    = 10 * time.Minute
	maxAllowed      = 256
	observeLifetime = time.Minute
	lookupTimeout   = 40 * time.Second
)

func quicConfig() *quic.Config {
	return &quic.Config{
		HandshakeIdleTimeout:    5 * time.Second,
		MaxIdleTimeout:          45 * time.Second,
		KeepAlivePeriod:         15 * time.Second,
		MaxIncomingStreams:      16,
		MaxIncomingUniStreams:   -1,
		InitialPacketSize:       1200,
		DisablePathMTUDiscovery: true,
	}
}

// endpoint is everything that lives as long as one socket.
type endpoint struct {
	runtime  *Runtime
	timing   timing
	socket   Socket
	node     *btlite.Node
	pipe     *pipe
	quic     *quic.Transport
	listener *quic.Listener
	lookups  chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc

	mu        sync.Mutex
	links     map[string]*link
	allowed   map[netip.AddrPort]time.Time
	nat       p2pprobe.NAT
	public    netip.AddrPort
	observers int
	observed  time.Time // of nat and public
	forgotten time.Time
	reachable bool // the DHT answered last time
	asked     bool // the DHT has been asked at all
}

// watched reports the end of the socket to its endpoint.
type watched struct {
	Socket
	ended func()
}

func (w watched) ReadFrom(buffer []byte) (int, net.Addr, error) {
	n, from, err := w.Socket.ReadFrom(buffer)
	if errors.Is(err, net.ErrClosed) {
		w.ended()
	}
	return n, from, err
}

func newEndpoint(ctx context.Context, runtime *Runtime, socket Socket) (*endpoint, error) {
	ctx, cancel := context.WithCancel(ctx)
	e := &endpoint{
		runtime: runtime, timing: runtime.timing, socket: socket, pipe: newPipe(socket),
		lookups: make(chan struct{}, 2), ctx: ctx, cancel: cancel,
		links: map[string]*link{}, allowed: map[netip.AddrPort]time.Time{}, nat: p2pprobe.NATUnknown,
	}
	e.quic = &quic.Transport{Conn: e.pipe}
	listener, err := e.quic.Listen(e.serverTLS(), quicConfig())
	if err != nil {
		cancel()
		_ = socket.Close()
		return nil, err
	}
	e.listener = listener
	// One socket for everything: the public port that the DHT nodes report is
	// only worth telling a peer if it is the one that is used.
	e.node = btlite.NewNode(watched{socket, cancel}, runtime.bootstrap, runtime.local, e.receive)
	go e.accept()
	return e, nil
}

func (e *endpoint) close() {
	e.cancel()
	_ = e.listener.Close()
	_ = e.quic.Close()
	_ = e.pipe.Close()
	_ = e.socket.Close()
}

func (e *endpoint) serverTLS() *tls.Config {
	config := &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{e.runtime.identity.certificate},
		NextProtos:             []string{protocolLabel},
		ClientAuth:             tls.RequireAndVerifyClientCert,
		SessionTicketsDisabled: true,
	}
	base := config.Clone()
	config.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		current := base.Clone()
		current.ClientCAs = x509.NewCertPool()
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, l := range e.links {
			current.ClientCAs.AddCert(l.leaf)
		}
		return current, nil
	}
	return config
}

func (e *endpoint) clientTLS(peer *x509.Certificate) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(peer)
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{e.runtime.identity.certificate},
		NextProtos:             []string{protocolLabel},
		RootCAs:                roots,
		ServerName:             serverName,
		SessionTicketsDisabled: true,
	}
}

func presented(conn *quic.Conn, leaf *x509.Certificate) bool {
	certificates := conn.ConnectionState().TLS.PeerCertificates
	return len(certificates) == 1 && bytes.Equal(certificates[0].Raw, leaf.Raw)
}

func (e *endpoint) accept() {
	for {
		conn, err := e.listener.Accept(e.ctx)
		if err != nil {
			return
		}
		e.mu.Lock()
		var owner *link
		for _, l := range e.links {
			if presented(conn, l.leaf) {
				owner = l
			}
		}
		e.mu.Unlock()
		if owner == nil {
			_ = conn.CloseWithError(1, "not paired")
			continue
		}
		owner.attach(conn)
	}
}

// receive gets every datagram that is not a DHT answer, from anyone.
func (e *endpoint) receive(data []byte, from netip.AddrPort) {
	if isPing(data) {
		e.mu.Lock()
		links := make([]*link, 0, len(e.links))
		for _, l := range e.links {
			links = append(links, l)
		}
		e.mu.Unlock()
		for _, l := range links {
			if kind, sequence, ok := l.channel.parsePing(data); ok {
				l.pinged(kind, sequence, from)
				return
			}
		}
		return
	}
	e.mu.Lock()
	_, ok := e.allowed[from]
	if ok {
		e.allowed[from] = time.Now()
	}
	e.mu.Unlock()
	if ok {
		e.pipe.push(data, from)
	}
}

// allow lets QUIC see an address that has proved to be a paired NAS. Everyone
// else gets no answer at all from this port.
func (e *endpoint) allow(address netip.AddrPort) {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.allowed) >= maxAllowed {
		for known, at := range e.allowed {
			if now.Sub(at) > pathLifetime {
				delete(e.allowed, known)
			}
		}
		if len(e.allowed) >= maxAllowed {
			return
		}
	}
	e.allowed[address] = now
}

func (e *endpoint) write(data []byte, to netip.AddrPort) {
	_, _ = e.socket.WriteTo(data, net.UDPAddrFromAddrPort(to))
}

// sync starts and ends links so that they match the paired NAS.
func (e *endpoint) sync(peers []*peer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	wanted := map[string]bool{}
	for _, p := range peers {
		wanted[p.ID] = true
		if e.links[p.ID] != nil {
			continue
		}
		leaf, err := x509.ParseCertificate(p.Certificate)
		if err != nil {
			continue
		}
		l := newLink(e, p.ID, p.channel, leaf)
		e.links[p.ID] = l
		go l.run()
	}
	for id, l := range e.links {
		if !wanted[id] {
			delete(e.links, id)
			l.end()
		}
	}
}

func (e *endpoint) link(id string) *link {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.links[id]
}

// lookup limits how many DHT walks run at once.
func (e *endpoint) lookup(ctx context.Context, walk func(context.Context) error) error {
	select {
	case e.lookups <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-e.lookups }()
	e.mu.Lock()
	stale := time.Since(e.forgotten) > observeLifetime
	if stale {
		e.forgotten = time.Now()
	}
	e.mu.Unlock()
	if stale {
		e.node.Forget()
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	err := walk(ctx)
	if ctx.Err() == nil || err == nil {
		e.mu.Lock()
		e.asked, e.reachable = true, err == nil
		e.mu.Unlock()
	}
	return err
}

// addresses is how this NAS can currently be reached.
func (e *endpoint) addresses() addresses {
	info := e.socket.Info()
	nat, public := p2pprobe.Classify(e.node.Observed(), info.IPv4)
	e.mu.Lock()
	e.observers = len(e.node.Observed())
	// Too few answers say nothing new; keep what a better round found.
	if nat != p2pprobe.NATUnknown || time.Since(e.observed) > pathLifetime {
		e.nat, e.public, e.observed = nat, public, time.Now()
	}
	nat, public = e.nat, e.public
	e.mu.Unlock()
	out := addresses{Issued: time.Now().Unix(), NAT: nat, NKN: e.runtime.relayAddress()}
	add := func(ip netip.Addr, port uint16) {
		address := netip.AddrPortFrom(ip, port)
		if !ip.IsValid() || port == 0 {
			return
		}
		for _, known := range out.Candidates {
			if known == address {
				return
			}
		}
		out.Candidates = append(out.Candidates, address)
	}
	add(public.Addr(), public.Port())
	// Right when the router keeps ports or the owner forwards this one.
	add(public.Addr(), info.Port4)
	if e.usesIPv6() {
		add(info.IPv6, info.Port6)
	}
	add(info.IPv4, info.Port4)
	return out
}

func (e *endpoint) usesIPv6() bool {
	info := e.socket.Info()
	return info.Port6 != 0 && info.IPv6.Is6() && p2pprobe.KindOf(info.IPv6) == p2pprobe.IPv6
}
