package siphub

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/pion/rtp"
)

type testPCM struct {
	down, up chan []byte
	done     chan struct{}
}

func (p *testPCM) SampleRate() int { return 16000 }
func (p *testPCM) FrameBytes() int { return 640 }
func (p *testPCM) ReadDownlink(ctx context.Context) ([]byte, error) {
	select {
	case b := <-p.down:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (p *testPCM) WriteUplink(ctx context.Context, b []byte) error {
	select {
	case p.up <- b:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *testPCM) Close()                { close(p.done) }
func (p *testPCM) Done() <-chan struct{} { return p.done }

func TestRTPBridgeBothDirections(t *testing.T) {
	host, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	phone, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	pcm := &testPCM{down: make(chan []byte, 1), up: make(chan []byte, 1), done: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- bridgeRTP(ctx, host, phone.LocalAddr().(*net.UDPAddr), pcm) }()
	input := make([]byte, 640)
	for i := 0; i < len(input); i += 2 {
		binary.LittleEndian.PutUint16(input[i:], 1200)
	}
	pcm.down <- input
	buf := make([]byte, 2048)
	_ = phone.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err := phone.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	var packet rtp.Packet
	if err = packet.Unmarshal(buf[:n]); err != nil || packet.PayloadType != 0 || len(packet.Payload) != 160 {
		t.Fatalf("downlink RTP: %v", err)
	}
	if v := decodeMuLaw(packet.Payload[0]); v < 1100 || v > 1300 {
		t.Fatalf("downlink audio %d", v)
	}
	negative := int16(-2100)
	uplink := rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: 42}, Payload: bytes.Repeat([]byte{encodeMuLaw(negative)}, 160)}
	wire, err := uplink.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = phone.WriteToUDP(wire, host.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-pcm.up:
		if len(got) != 640 {
			t.Fatal("uplink frame size")
		}
		value := int16(binary.LittleEndian.Uint16(got))
		if value > -1900 || value < -2300 {
			t.Fatalf("uplink audio %d", value)
		}
	case <-ctx.Done():
		t.Fatal("uplink timed out")
	}
	cancel()
	select {
	case <-result:
	case <-time.After(time.Second):
		t.Fatal(io.ErrNoProgress)
	}
}

func TestMuLawSilenceAndFormat(t *testing.T) {
	if encodeMuLaw(0) != 0xff || decodeMuLaw(0xff) != 0 {
		t.Fatal("G.711 silence")
	}
	if _, err := pcmRatio(16000, 300); err == nil {
		t.Fatal("accepted wrong frame size")
	}
	if ratio, err := pcmRatio(16000, 320); err != nil || ratio != 2 {
		t.Fatal(ratio, err)
	}
	if ratio, err := pcmRatio(48000, 1920); err != nil || ratio != 6 {
		t.Fatal(ratio, err)
	}
}
