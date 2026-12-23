// SPDX-License-Identifier: AGPL-3.0-only
package btlite

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	maxOutgoing = 12
	maxIncoming = 16
)

type Options struct {
	// Port accepts connections from other peers. If it is taken, or zero, any
	// free port is used.
	Port int
	// UploadBytes caps the total upload rate per second.
	UploadBytes int
	// Bootstrap replaces the public DHT routers.
	Bootstrap []string
	// Local allows private addresses, for tests on one host.
	Local bool
}

// Client owns one listener, one DHT socket and the torrents being shared.
type Client struct {
	options  Options
	id       Hash
	listener net.Listener
	dht      *dht
	ctx      context.Context
	cancel   context.CancelFunc
	incoming chan struct{}

	mu       sync.Mutex
	torrents map[Hash]*torrent
	peers    map[Hash]int
	uploaded int64

	rate sync.Mutex
	next time.Time
}

func New(options Options) (*Client, error) {
	if options.Bootstrap == nil {
		options.Bootstrap = defaultBootstrap
	}
	if options.UploadBytes <= 0 {
		options.UploadBytes = 1 << 20
	}
	node, err := newDHT(options.Bootstrap, options.Local)
	if err != nil {
		return nil, err
	}
	bind := func(port int) (net.Listener, error) { return net.ListenTCP("tcp4", &net.TCPAddr{Port: port}) }
	listener, err := bind(options.Port)
	if err != nil {
		listener, err = bind(0)
	}
	if err != nil {
		node.close()
		return nil, err
	}
	c := &Client{options: options, listener: listener, dht: node, torrents: map[Hash]*torrent{}, peers: map[Hash]int{},
		incoming: make(chan struct{}, maxIncoming)}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	_, _ = rand.Read(c.id[:])
	copy(c.id[:], "-NH0100-")
	go c.accept()
	go c.announce()
	return c, nil
}

func (c *Client) Close() { c.cancel(); _ = c.listener.Close(); c.dht.close() }

func (c *Client) Port() int { return c.listener.Addr().(*net.TCPAddr).Port }

// Stats reports connected peers and uploaded bytes across all torrents.
func (c *Client) Stats() (peers int, uploaded int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range c.peers {
		peers += n
	}
	return peers, c.uploaded
}

func (c *Client) throttle(size int, gone <-chan struct{}) bool {
	c.rate.Lock()
	now := time.Now()
	if c.next.Before(now) {
		c.next = now
	}
	wait := c.next.Sub(now)
	c.next = c.next.Add(time.Duration(size) * time.Second / time.Duration(c.options.UploadBytes))
	c.rate.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-gone:
		return false
	}
	c.mu.Lock()
	c.uploaded += int64(size)
	c.mu.Unlock()
	return true
}

func (c *Client) add(t *torrent) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.torrents[t.hash] != nil {
		return false
	}
	c.torrents[t.hash] = t
	return true
}

// Remove stops sharing a torrent. Its connections end on their next request.
func (c *Client) Remove(hash Hash) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.torrents, hash)
}

func (c *Client) lookup(hash Hash) *torrent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.torrents[hash]
}

type readOnly struct{ io.ReaderAt }

func (readOnly) WriteAt([]byte, int64) (int, error) { return 0, errors.ErrUnsupported }

// Seed shares a complete, already verified file.
func (c *Client) Seed(info *Info, file io.ReaderAt) {
	t := &torrent{hash: info.Hash(), limit: info.Length, info: info, file: readOnly{file}, have: make([]bool, len(info.Pieces)),
		claimed: make([]int, len(info.Pieces)), done: make(chan struct{})}
	for i := range t.have {
		t.have[i] = true
	}
	close(t.done)
	if c.add(t) {
		go c.announceOne(t.hash)
	}
}

func (c *Client) announceOne(hash Hash) {
	ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
	defer cancel()
	_, _ = c.dht.peers(ctx, hash, c.Port())
}

func (c *Client) announce() {
	tick := time.NewTicker(25 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-c.ctx.Done():
			return
		}
		c.mu.Lock()
		hashes := make([]Hash, 0, len(c.torrents))
		for hash := range c.torrents {
			hashes = append(hashes, hash)
		}
		c.mu.Unlock()
		for _, hash := range hashes {
			c.announceOne(hash)
		}
	}
}

// Feed finds the newest signed value for a key and stores it again.
func (c *Client) Feed(ctx context.Context, key [32]byte, salt string, held *Item) (*Item, error) {
	return c.dht.item(ctx, key, salt, held)
}

func (c *Client) accept() {
	for {
		conn, err := c.listener.Accept()
		if err != nil {
			if c.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(time.Second)
			continue
		}
		select {
		case c.incoming <- struct{}{}:
			go func() { defer func() { <-c.incoming }(); c.serve(conn) }()
		default:
			_ = conn.Close()
		}
	}
}

func (c *Client) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	reader := bufio.NewReaderSize(conn, 32<<10)
	hash, id, extended, err := readHandshake(reader)
	if err != nil || id == c.id {
		return
	}
	t := c.lookup(hash)
	if t == nil {
		return
	}
	if _, err = conn.Write(handshake(hash, c.id)); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	_ = c.run(c.ctx, t, conn, reader, extended)
}

func (c *Client) run(ctx context.Context, t *torrent, conn net.Conn, reader *bufio.Reader, extended bool) error {
	c.mu.Lock()
	c.peers[t.hash]++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.peers[t.hash]--; c.peers[t.hash] == 0 {
			delete(c.peers, t.hash)
		}
		c.mu.Unlock()
	}()
	s := &session{client: c, torrent: t, conn: conn, reader: reader, piece: -1,
		out: make(chan outgoing, 256), gone: make(chan struct{})}
	return s.run(ctx, extended)
}

func (c *Client) dial(ctx context.Context, t *torrent, to netip.AddrPort) error {
	dialer := net.Dialer{Timeout: 6 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", to.String())
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err = conn.Write(handshake(t.hash, c.id)); err != nil {
		return err
	}
	reader := bufio.NewReaderSize(conn, 32<<10)
	hash, id, extended, err := readHandshake(reader)
	if err != nil {
		return err
	}
	if hash != t.hash || id == c.id {
		return errPeer
	}
	_ = conn.SetDeadline(time.Time{})
	return c.run(ctx, t, conn, reader, extended)
}

// Download fetches a torrent of a known length into file. hints are extra peer
// addresses. The caller must still verify the result.
func (c *Client) Download(ctx context.Context, hash Hash, length int64, file storage, hints []netip.AddrPort, progress func(done, total int64)) error {
	if length <= 0 || length > MaxLength {
		return errTorrent
	}
	t := &torrent{hash: hash, limit: length, file: file, done: make(chan struct{}), progress: progress}
	if !c.add(t) {
		return errors.New("torrent is already active")
	}
	defer c.Remove(hash)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	found := make(chan []netip.AddrPort, 1)
	go func() {
		for wait := 20 * time.Second; ; wait = min(wait*2, 5*time.Minute) {
			look, stop := context.WithTimeout(ctx, time.Minute)
			peers, _ := c.dht.peers(look, hash, c.Port())
			stop()
			select {
			case found <- peers:
			case <-ctx.Done():
				return
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
		}
	}()
	type result struct {
		peer netip.AddrPort
		err  error
	}
	ended := make(chan result, maxOutgoing)
	waiting := append([]netip.AddrPort(nil), hints...)
	seen, banned, running := map[netip.AddrPort]bool{}, map[netip.AddrPort]bool{}, 0
	for _, hint := range hints {
		seen[hint] = true
	}
	defer func() {
		cancel()
		for ; running > 0; running-- {
			<-ended
		}
	}()
	for {
		for running < maxOutgoing && len(waiting) > 0 {
			next := waiting[0]
			waiting = waiting[1:]
			running++
			go func() { ended <- result{next, c.dial(ctx, t, next)} }()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.done:
			t.mu.Lock()
			defer t.mu.Unlock()
			return t.failure
		case r := <-ended:
			running--
			delete(seen, r.peer) // a later lookup may offer it again
			if errors.Is(r.err, errCorrupt) || errors.Is(r.err, errPeer) {
				banned[r.peer] = true
			}
		case peers := <-found:
			for _, peer := range append(peers, hints...) {
				if !seen[peer] && !banned[peer] && len(waiting) < 200 {
					seen[peer] = true
					waiting = append(waiting, peer)
				}
			}
		}
	}
}
