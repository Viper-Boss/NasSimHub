package agentclient

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"
)

// The frame format is documented in agent/internal/datagram/relay.go.
const (
	datagramProtocol   = "nassimhub-datagram-1"
	datagramHeaderSize = 21
	datagramMaxPayload = 2048
)

// DatagramInfo describes the host's side of the port. An invalid address or
// a zero port means the host has none.
type DatagramInfo struct {
	Port4 uint16     `json:"port4"`
	Port6 uint16     `json:"port6"`
	IPv4  netip.Addr `json:"ipv4"`
	IPv6  netip.Addr `json:"ipv6"`
}

// DatagramConn is one UDP port on the host network. Closing it closes the
// port. ReadFrom must have a single caller.
type DatagramConn struct {
	stream io.ReadWriteCloser
	reader *bufio.Reader
	write  sync.Mutex
	close  func()

	mu   sync.Mutex
	info DatagramInfo
}

// OpenDatagram asks the agent for port, or any free port if it is taken.
func (client *Client) OpenDatagram(ctx context.Context, port uint16) (*DatagramConn, error) {
	// The connection outlives this call, so ctx may only end the opening.
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	opened := context.AfterFunc(ctx, cancel)
	timeout := time.AfterFunc(client.requestTimeout, cancel)
	defer timeout.Stop()
	defer opened()
	request, err := http.NewRequestWithContext(life, http.MethodGet,
		"http://modemdeck-agent/v1/datagram?port="+strconv.Itoa(int(port)), nil)
	if err != nil {
		cancel()
		return nil, err
	}
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", datagramProtocol)
	response, err := client.httpClient.Do(request)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open host datagram port: %w", err)
	}
	stream, ok := response.Body.(io.ReadWriteCloser)
	if response.StatusCode != http.StatusSwitchingProtocols || !ok {
		defer cancel()
		defer response.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		return nil, decodeOperationError(response.StatusCode, body)
	}
	return &DatagramConn{
		stream: stream,
		reader: bufio.NewReaderSize(stream, 64<<10),
		close:  sync.OnceFunc(func() { _ = stream.Close(); cancel() }),
	}, nil
}

func (conn *DatagramConn) Close() error { conn.close(); return nil }

// Info is empty until ReadFrom has seen the first report.
func (conn *DatagramConn) Info() DatagramInfo {
	conn.mu.Lock()
	defer conn.mu.Unlock()
	return conn.info
}

// ReadFrom returns net.ErrClosed for every failure: the stream cannot recover.
func (conn *DatagramConn) ReadFrom(buffer []byte) (int, net.Addr, error) {
	for {
		var header [datagramHeaderSize]byte
		if _, err := io.ReadFull(conn.reader, header[:]); err != nil {
			return 0, nil, conn.fail()
		}
		size := int(binary.BigEndian.Uint16(header[:]))
		if size > datagramMaxPayload {
			return 0, nil, conn.fail()
		}
		from := netip.AddrPortFrom(netip.AddrFrom16([16]byte(header[3:19])).Unmap(), binary.BigEndian.Uint16(header[19:]))
		if from.Port() != 0 && size <= len(buffer) {
			if _, err := io.ReadFull(conn.reader, buffer[:size]); err != nil {
				return 0, nil, conn.fail()
			}
			return size, net.UDPAddrFromAddrPort(from), nil
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(conn.reader, payload); err != nil {
			return 0, nil, conn.fail()
		}
		var info DatagramInfo
		if from.Port() == 0 && json.Unmarshal(payload, &info) == nil {
			conn.mu.Lock()
			conn.info = info
			conn.mu.Unlock()
		}
	}
}

func (conn *DatagramConn) fail() error {
	conn.close()
	return net.ErrClosed
}

func (conn *DatagramConn) WriteTo(payload []byte, to net.Addr) (int, error) {
	return conn.send(payload, to, 0)
}

// WriteNear sends a datagram that is dropped after a few routers.
func (conn *DatagramConn) WriteNear(payload []byte, to net.Addr, hops uint8) error {
	_, err := conn.send(payload, to, hops)
	return err
}

func (conn *DatagramConn) send(payload []byte, to net.Addr, hops uint8) (int, error) {
	address, ok := to.(*net.UDPAddr)
	if !ok || len(payload) > datagramMaxPayload {
		return 0, errors.New("unsupported datagram")
	}
	frame := make([]byte, datagramHeaderSize, datagramHeaderSize+datagramMaxPayload)
	binary.BigEndian.PutUint16(frame, uint16(len(payload)))
	frame[2] = hops
	ip := address.AddrPort().Addr().As16()
	copy(frame[3:], ip[:])
	binary.BigEndian.PutUint16(frame[19:], address.AddrPort().Port())
	frame = append(frame, payload...)
	conn.write.Lock()
	defer conn.write.Unlock()
	if _, err := conn.stream.Write(frame); err != nil {
		return 0, conn.fail()
	}
	return len(payload), nil
}

func (conn *DatagramConn) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4zero, Port: int(conn.Info().Port4)}
}

func (*DatagramConn) SetDeadline(time.Time) error      { return os.ErrNoDeadline }
func (*DatagramConn) SetReadDeadline(time.Time) error  { return os.ErrNoDeadline }
func (*DatagramConn) SetWriteDeadline(time.Time) error { return os.ErrNoDeadline }
