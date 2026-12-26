// SPDX-License-Identifier: AGPL-3.0-only
package btlite

import (
	"context"
	"crypto/ed25519"
	"net"
	"net/netip"
)

// Node reads and stores signed items through a socket owned by the caller, who
// may use the same socket, and so the same public port, for its own datagrams.
type Node struct{ dht *dht }

// NewNode takes over reading from an IPv4 UDP socket. Datagrams that are not
// DHT messages go to other, from any sender and unverified. An empty bootstrap
// means the public routers; local also allows private node addresses.
func NewNode(conn net.PacketConn, bootstrap []string, local bool, other func(packet []byte, from netip.AddrPort)) *Node {
	if len(bootstrap) == 0 {
		bootstrap = defaultBootstrap
	}
	return &Node{newDHTOn(conn, bootstrap, local, other)}
}

// SignItem creates a signed mutable item. Value must be bencoded.
func SignItem(key ed25519.PrivateKey, salt string, seq int64, value []byte) *Item {
	item := &Item{Key: [32]byte(key.Public().(ed25519.PublicKey)), Salt: salt, Seq: seq, Value: value}
	item.Sig = [64]byte(ed25519.Sign(key, item.signed()))
	return item
}

// Get returns nil without an error when nodes answered but none had the item.
func (n *Node) Get(ctx context.Context, key [32]byte, salt string) (*Item, error) {
	item, _, err := n.dht.newest(ctx, key, salt, nil)
	return item, err
}

// Put reports how many nodes accepted the item.
func (n *Node) Put(ctx context.Context, item *Item) (int, error) {
	if !item.Verify() {
		return 0, errDHT
	}
	_, nearest, err := n.dht.newest(ctx, item.Key, item.Salt, item)
	if err != nil {
		return 0, err
	}
	return n.dht.put(ctx, nearest, item), nil
}

// Observed lists this socket's public address as seen by different nodes.
// Single answers can be wrong or malicious; only agreement means something.
func (n *Node) Observed() []netip.AddrPort {
	n.dht.mu.Lock()
	defer n.dht.mu.Unlock()
	out := make([]netip.AddrPort, 0, len(n.dht.observed))
	for _, address := range n.dht.observed {
		out = append(out, address)
	}
	return out
}

// Forget drops what other nodes said about this socket, for a caller about to
// ask again after the network may have changed.
func (n *Node) Forget() {
	n.dht.mu.Lock()
	defer n.dht.mu.Unlock()
	clear(n.dht.observed)
}
