// SPDX-License-Identifier: AGPL-3.0-only
package btlite

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- DHT key derivation defined by BEP 44
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Well-known public routers, used only to find the first few nodes.
var defaultBootstrap = []string{
	"router.bittorrent.com:6881",
	"dht.transmissionbt.com:6881",
	"router.utorrent.com:6881",
	"dht.libtorrent.org:25401",
}

const (
	maxItemValue = 1000
	queryWait    = 2500 * time.Millisecond
	lookupWidth  = 8
	maxQueries   = 160
)

var errDHT = errors.New("DHT lookup failed")

// Item is a signed mutable DHT value (BEP 44). Any holder may store it again
// unchanged; only the release key can create one.
type Item struct {
	Key   [32]byte
	Salt  string
	Seq   int64
	Sig   [64]byte
	Value []byte
}

func (i *Item) signed() []byte {
	out := append([]byte("4:salt"), Encode(i.Salt)...)
	out = append(out, "3:seqi"+strconv.FormatInt(i.Seq, 10)+"e1:v"...)
	return append(out, i.Value...)
}

func itemTarget(key [32]byte, salt string) Hash {
	return sha1.Sum(append(key[:len(key):len(key)], salt...)) // #nosec G401
}

func (i *Item) Verify() bool {
	if i.Salt == "" || len(i.Salt) > 64 || i.Seq < 0 || len(i.Value) == 0 || len(i.Value) > maxItemValue {
		return false
	}
	if _, err := Decode(i.Value); err != nil {
		return false
	}
	return ed25519.Verify(i.Key[:], i.signed(), i.Sig[:])
}

// ParseItem reads the feed file published beside a release.
func ParseItem(data []byte, key [32]byte, salt string) (*Item, error) {
	value, err := Decode(data)
	if err != nil {
		return nil, err
	}
	k, a := field[string](value, "k")
	s, b := field[string](value, "salt")
	seq, c := field[int64](value, "seq")
	sig, d := field[string](value, "sig")
	v, e := field[string](value, "v")
	if !a || !b || !c || !d || !e || k != string(key[:]) || s != salt || len(sig) != 64 {
		return nil, errDHT
	}
	item := &Item{Key: key, Salt: salt, Seq: seq, Sig: [64]byte([]byte(sig)), Value: []byte(v)}
	if !item.Verify() {
		return nil, errDHT
	}
	return item, nil
}

type dhtNode struct {
	id   Hash
	addr netip.AddrPort
}

// dht is a read-only node (BEP 43): it asks and stores, but is never added to
// other nodes' tables and answers no queries.
type dht struct {
	conn      net.PacketConn
	id        Hash
	private   bool
	bootstrap []string

	mu      sync.Mutex
	pending map[string]chan reply
	known   []netip.AddrPort
	// observed is this socket's public address as each asked node reported it.
	observed map[netip.Addr]netip.AddrPort
	// other receives datagrams that are not DHT messages, from anyone.
	other func(packet []byte, from netip.AddrPort)
}

type reply struct {
	from netip.AddrPort
	body dict
}

func newDHT(bootstrap []string, private bool) (*dht, error) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	return newDHTOn(conn, bootstrap, private, nil), nil
}

func newDHTOn(conn net.PacketConn, bootstrap []string, private bool, other func([]byte, netip.AddrPort)) *dht {
	d := &dht{
		conn: conn, private: private, bootstrap: bootstrap, other: other,
		pending: map[string]chan reply{}, observed: map[netip.Addr]netip.AddrPort{},
	}
	_, _ = rand.Read(d.id[:])
	go d.read()
	return d
}

func (d *dht) close() { _ = d.conn.Close() }

func (d *dht) read() {
	buffer := make([]byte, 4096)
	for {
		n, from, err := d.conn.ReadFrom(buffer)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		address, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		source := address.AddrPort()
		source = netip.AddrPortFrom(source.Addr().Unmap(), source.Port())
		packet := append([]byte(nil), buffer[:n]...)
		value, err := Decode(packet)
		if err != nil {
			if d.other != nil {
				d.other(packet, source)
			}
			continue
		}
		tid, ok := field[string](value, "t")
		kind, _ := field[string](value, "y")
		if !ok || kind != "r" && kind != "e" {
			continue
		}
		d.mu.Lock()
		waiting := d.pending[tid+source.String()]
		delete(d.pending, tid+source.String())
		// BEP 42: only nodes this socket asked can say how they see it.
		if own, ok := field[string](value, "ip"); ok && waiting != nil && len(own) == 6 && len(d.observed) < 512 {
			d.observed[source.Addr()] = compact([]byte(own))
		}
		d.mu.Unlock()
		if waiting == nil {
			continue
		}
		body, _ := field[dict](value, "r")
		waiting <- reply{source, body}
	}
}

func (d *dht) query(ctx context.Context, to netip.AddrPort, method string, args dict) (dict, error) {
	if !usable(to, d.private) {
		return nil, errDHT
	}
	var tid [4]byte
	_, _ = rand.Read(tid[:])
	key := string(tid[:]) + to.String()
	answer := make(chan reply, 1)
	d.mu.Lock()
	d.pending[key] = answer
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.pending, key); d.mu.Unlock() }()
	full := dict{"id": d.id[:]}
	for k, v := range args {
		full[k] = v
	}
	packet := Encode(dict{"t": tid[:], "y": "q", "q": method, "ro": int64(1), "a": full})
	if _, err := d.conn.WriteTo(packet, net.UDPAddrFromAddrPort(to)); err != nil {
		return nil, err
	}
	timer := time.NewTimer(queryWait)
	defer timer.Stop()
	select {
	case r := <-answer:
		if r.body == nil {
			return nil, errDHT
		}
		return r.body, nil
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil, errDHT
}

// usable rejects destinations a stranger could use to aim this host at its own
// network. Private addresses are allowed only for explicitly local peers.
func usable(a netip.AddrPort, private bool) bool {
	ip := a.Addr()
	if !ip.Is4() || a.Port() == 0 || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if private {
		return true
	}
	b := ip.As4()
	return a.Port() >= 1024 && ip.IsGlobalUnicast() && !ip.IsPrivate() && b[0] != 0 && b[0] < 240 &&
		!(b[0] == 100 && b[1]&0xc0 == 64) && !(b[0] == 198 && b[1]&0xfe == 18)
}

func (d *dht) seeds(ctx context.Context) []netip.AddrPort {
	d.mu.Lock()
	known := append([]netip.AddrPort(nil), d.known...)
	d.mu.Unlock()
	if len(known) >= 8 {
		return known
	}
	for _, name := range d.bootstrap {
		host, port, err := net.SplitHostPort(name)
		if err != nil {
			continue
		}
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			continue
		}
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		found, _ := net.DefaultResolver.LookupNetIP(wait, "ip4", host)
		cancel()
		for _, ip := range found {
			known = append(known, netip.AddrPortFrom(ip.Unmap(), uint16(number)))
		}
	}
	return known
}

type answered struct {
	dhtNode
	body dict
}

func distance(a, b Hash) (out Hash) {
	for i := range a {
		out[i] = a[i] ^ b[i]
	}
	return
}

func closer(a, b, target Hash) bool {
	x, y := distance(a, target), distance(b, target)
	return string(x[:]) < string(y[:])
}

// lookup walks towards target and reports every answer. It returns the closest
// nodes that answered, for a following announce or put.
func (d *dht) lookup(ctx context.Context, target Hash, method string, args dict, each func(answered)) ([]answered, error) {
	type candidate struct {
		dhtNode
		asked bool
		named bool
	}
	seen := map[netip.AddrPort]bool{}
	queue := []*candidate{}
	add := func(n dhtNode, named bool) {
		if len(seen) < 2000 && !seen[n.addr] && usable(n.addr, d.private) {
			seen[n.addr] = true
			queue = append(queue, &candidate{dhtNode: n, named: named})
		}
	}
	for _, address := range d.seeds(ctx) {
		add(dhtNode{addr: address}, false)
	}
	var good []answered
	type outcome struct {
		body dict
		from netip.AddrPort
	}
	results := make(chan outcome, lookupWidth)
	running, asked := 0, 0
	for {
		sort.SliceStable(queue, func(i, j int) bool {
			if queue[i].named != queue[j].named {
				return !queue[i].named // bootstrap entries first
			}
			return closer(queue[i].id, queue[j].id, target)
		})
		for _, c := range queue {
			if running >= lookupWidth || asked >= maxQueries || ctx.Err() != nil {
				break
			}
			// Stop once the eight closest known nodes have all answered.
			if len(good) >= 8 && c.named && !closer(c.id, good[7].id, target) {
				break
			}
			if c.asked {
				continue
			}
			c.asked = true
			asked++
			running++
			go func(to netip.AddrPort) {
				body, _ := d.query(ctx, to, method, args)
				results <- outcome{body, to}
			}(c.addr)
		}
		if running == 0 {
			break
		}
		r := <-results
		running--
		if r.body == nil {
			continue
		}
		id, ok := field[string](r.body, "id")
		if !ok || len(id) != 20 {
			continue
		}
		found := answered{dhtNode{Hash([]byte(id)), r.from}, r.body}
		each(found)
		good = append(good, found)
		sort.Slice(good, func(i, j int) bool { return closer(good[i].id, good[j].id, target) })
		if len(good) > 16 {
			good = good[:16]
		}
		nodes, _ := field[string](r.body, "nodes")
		for i := 0; i+26 <= len(nodes) && i < 26*16; i += 26 {
			raw := []byte(nodes[i : i+26])
			add(dhtNode{Hash(raw[:20]), compact(raw[20:])}, true)
		}
	}
	if len(good) == 0 {
		return nil, errDHT
	}
	if len(good) > 8 {
		good = good[:8]
	}
	d.mu.Lock()
	for _, n := range good {
		d.known = append(d.known, n.addr)
	}
	if extra := len(d.known) - 32; extra > 0 {
		d.known = append([]netip.AddrPort(nil), d.known[extra:]...)
	}
	d.mu.Unlock()
	return good, nil
}

func compact(b []byte) netip.AddrPort {
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[:4])), binary.BigEndian.Uint16(b[4:6]))
}

// peers finds holders of a torrent and, with a port, announces this one.
func (d *dht) peers(ctx context.Context, hash Hash, port int) ([]netip.AddrPort, error) {
	found := map[netip.AddrPort]bool{}
	nearest, err := d.lookup(ctx, hash, "get_peers", dict{"info_hash": hash[:]}, func(a answered) {
		values, _ := field[[]any](a.body, "values")
		for _, v := range values {
			if text, ok := v.(string); ok && len(text) == 6 && len(found) < 200 {
				if address := compact([]byte(text)); usable(address, d.private) {
					found[address] = true
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if port > 0 {
		d.store(ctx, nearest, "announce_peer", dict{"info_hash": hash[:], "port": int64(port), "implied_port": int64(0)})
	}
	out := make([]netip.AddrPort, 0, len(found))
	for address := range found {
		out = append(out, address)
	}
	return out, nil
}

func (d *dht) store(ctx context.Context, nodes []answered, method string, args dict) int {
	var wait sync.WaitGroup
	var mu sync.Mutex
	stored := 0
	for _, n := range nodes {
		token, ok := field[string](n.body, "token")
		if !ok || len(token) > 128 {
			continue
		}
		full := dict{"token": token}
		for k, v := range args {
			full[k] = v
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := d.query(ctx, n.addr, method, full); err == nil {
				mu.Lock()
				stored++
				mu.Unlock()
			}
		}()
	}
	wait.Wait()
	return stored
}

// item finds the newest correctly signed value and, when held is newer or equal,
// stores held again so that the value outlives its original publisher.
func (d *dht) item(ctx context.Context, key [32]byte, salt string, held *Item) (*Item, error) {
	best, nearest, err := d.newest(ctx, key, salt, held)
	if err == nil && best != nil {
		d.put(ctx, nearest, best)
	}
	return best, err
}

func (d *dht) put(ctx context.Context, nodes []answered, i *Item) int {
	return d.store(ctx, nodes, "put", dict{"k": i.Key[:], "salt": i.Salt, "seq": i.Seq, "sig": i.Sig[:], "v": Raw(i.Value)})
}

func (d *dht) newest(ctx context.Context, key [32]byte, salt string, held *Item) (*Item, []answered, error) {
	target := itemTarget(key, salt)
	best := held
	nearest, err := d.lookup(ctx, target, "get", dict{"target": target[:]}, func(a answered) {
		k, x := field[string](a.body, "k")
		sig, y := field[string](a.body, "sig")
		seq, z := field[int64](a.body, "seq")
		v, present := a.body["v"]
		if !x || !y || !z || !present || k != string(key[:]) || len(sig) != 64 || best != nil && seq <= best.Seq {
			return
		}
		// Values are canonical in transit, so encoding them again restores the signed bytes.
		item := &Item{Key: key, Salt: salt, Seq: seq, Sig: [64]byte([]byte(sig)), Value: Encode(v)}
		if item.Verify() {
			best = item
		}
	})
	return best, nearest, err
}
