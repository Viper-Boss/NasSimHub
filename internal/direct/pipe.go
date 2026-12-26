// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"net"
	"net/netip"
	"os"
	"sync"
	"time"
)

type packet struct {
	data []byte
	from netip.AddrPort
}

// pipe is QUIC's view of the shared socket: it sees only datagrams from
// addresses that have proved to be a paired NAS.
type pipe struct {
	socket Socket
	queue  chan packet
	stop   chan struct{}
	once   sync.Once
}

func newPipe(socket Socket) *pipe {
	return &pipe{socket: socket, queue: make(chan packet, 512), stop: make(chan struct{})}
}

// push drops when full, as a socket would.
func (p *pipe) push(data []byte, from netip.AddrPort) {
	select {
	case p.queue <- packet{data, from}:
	default:
	}
}

func (p *pipe) ReadFrom(buffer []byte) (int, net.Addr, error) {
	select {
	case next := <-p.queue:
		return copy(buffer, next.data), net.UDPAddrFromAddrPort(next.from), nil
	case <-p.stop:
		return 0, nil, os.ErrDeadlineExceeded
	}
}

func (p *pipe) WriteTo(data []byte, to net.Addr) (int, error) { return p.socket.WriteTo(data, to) }
func (p *pipe) LocalAddr() net.Addr                           { return p.socket.LocalAddr() }
func (p *pipe) Close() error                                  { p.once.Do(func() { close(p.stop) }); return nil }

// SetReadDeadline is only how QUIC interrupts ReadFrom when it closes.
func (p *pipe) SetReadDeadline(at time.Time) error {
	if !at.IsZero() {
		return p.Close()
	}
	return nil
}
func (p *pipe) SetDeadline(at time.Time) error { return p.SetReadDeadline(at) }
func (*pipe) SetWriteDeadline(time.Time) error { return nil }
