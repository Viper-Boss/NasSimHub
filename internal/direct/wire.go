// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/human-agent65535/modemdeck/internal/p2pprobe"
)

const (
	// The first byte cannot begin a DHT message, and the rest is not the
	// version field that would follow it in a QUIC packet.
	magic         = "\xffNS1"
	pingSize      = len(magic) + 12 + 9 + 16
	maxCandidates = 6
	maxMessage    = 64 << 10

	pingKind byte = 1
	pongKind byte = 2
)

// addresses is what a paired NAS needs to know to reach this one.
type addresses struct {
	Issued     int64            `json:"t"`
	NAT        p2pprobe.NAT     `json:"n"`
	Candidates []netip.AddrPort `json:"c"`
	NKN        string           `json:"k,omitempty"`
}

const (
	kindHello   = "hello"
	kindAddress = "address"
	kindEvent   = "event"
	kindEnd     = "end"
	kindRelay   = "relay"
	kindRelayed = "relayed"
)

type event struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Line   string `json:"line"`
	Sender string `json:"sender"`
	Body   string `json:"body,omitempty"`
	At     int64  `json:"at"`
}

type message struct {
	Kind      string     `json:"kind"`
	At        int64      `json:"at"`
	NKN       string     `json:"nkn,omitempty"`
	Addresses *addresses `json:"addresses,omitempty"`
	Event     *event     `json:"event,omitempty"`
	// Relay: the peer to pass Data to. Relayed: the peer it came from. Data is
	// sealed for the final receiver.
	Peer string `json:"peer,omitempty"`
	Data []byte `json:"data,omitempty"`
}

type answer struct {
	OK        bool       `json:"ok"`
	Error     string     `json:"error,omitempty"`
	Addresses *addresses `json:"addresses,omitempty"`
	Data      []byte     `json:"data,omitempty"`
}

func (c channel) ping(kind byte, sequence uint64) []byte {
	plain := binary.BigEndian.AppendUint64([]byte{kind}, sequence)
	return append([]byte(magic), c.seal(plain, "ping")...)
}

func (c channel) parsePing(packet []byte) (kind byte, sequence uint64, ok bool) {
	plain, err := c.open(packet[len(magic):], "ping")
	if err != nil || len(plain) != 9 {
		return 0, 0, false
	}
	return plain[0], binary.BigEndian.Uint64(plain[1:]), true
}

func isPing(packet []byte) bool {
	return len(packet) == pingSize && string(packet[:len(magic)]) == magic
}

// request sends one message on its own stream and waits for the answer.
func request(ctx context.Context, conn *quic.Conn, value message) (answer, error) {
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return answer{}, err
	}
	defer stream.CancelRead(0)
	stop := context.AfterFunc(ctx, func() { stream.CancelRead(0); stream.CancelWrite(0) })
	defer stop()
	encoded, err := json.Marshal(value)
	if err != nil {
		stream.CancelWrite(0)
		return answer{}, err
	}
	if _, err := stream.Write(encoded); err != nil {
		return answer{}, err
	}
	if err := stream.Close(); err != nil {
		return answer{}, err
	}
	var result answer
	err = readJSON(stream, &result)
	return result, err
}

func readJSON(reader io.Reader, value any) error {
	encoded, err := io.ReadAll(io.LimitReader(reader, maxMessage+1))
	if err != nil {
		return err
	}
	if len(encoded) > maxMessage {
		return errors.New("message too large")
	}
	return json.Unmarshal(encoded, value)
}

// respond answers one stream opened by a peer.
func respond(stream *quic.Stream, handle func(message) answer) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(time.Minute))
	var value message
	if readJSON(stream, &value) != nil {
		stream.CancelRead(0)
		return
	}
	if encoded, err := json.Marshal(handle(value)); err == nil {
		_, _ = stream.Write(encoded)
	}
}
