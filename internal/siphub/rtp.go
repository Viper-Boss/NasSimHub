package siphub

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/pion/rtp"
)

// G.711 mu-law is used on the private ARI leg; PJSIP transcodes A-law phones.
// The existing media owner supplies signed little-endian mono PCM.
func encodeMuLaw(sample int16) byte {
	v := int(sample)
	sign := 0
	if v < 0 {
		sign = 0x80
		v = -v
	}
	if v > 32635 {
		v = 32635
	}
	v += 132
	exponent := 7
	for mask := 0x4000; exponent > 0 && v&mask == 0; mask >>= 1 {
		exponent--
	}
	mantissa := (v >> (exponent + 3)) & 0x0f
	return byte(^(sign | exponent<<4 | mantissa))
}

func decodeMuLaw(code byte) int16 {
	v := ^code
	sample := ((int(v&0xf) << 3) + 132) << ((v >> 4) & 7)
	sample -= 132
	if v&0x80 != 0 {
		sample = -sample
	}
	return int16(sample)
}

// 10ms and 20ms frames are supported by NasSimHub's media core. An integer ratio
// supports 8,16,24,32 and 48 kHz without hiding a mismatched audio format.
func pcmRatio(rate, frameBytes int) (int, error) {
	if rate < 8000 || rate > 48000 || rate%8000 != 0 ||
		(frameBytes != rate*2/50 && frameBytes != rate*2/100) {
		return 0, fmt.Errorf("unsupported PCM format: %d Hz, %d bytes", rate, frameBytes)
	}
	return rate / 8000, nil
}

func pcmToMuLaw(pcm []byte, ratio int) []byte {
	output := make([]byte, len(pcm)/(ratio*2))
	for i := range output {
		var total int
		for j := 0; j < ratio; j++ {
			total += int(int16(binary.LittleEndian.Uint16(pcm[(i*ratio+j)*2:])))
		}
		output[i] = encodeMuLaw(int16(total / ratio))
	}
	return output
}

func muLawToPCM(payload []byte, ratio int) []byte {
	output := make([]byte, len(payload)*ratio*2)
	for i, code := range payload {
		current := int(decodeMuLaw(code))
		next := current
		if i+1 < len(payload) {
			next = int(decodeMuLaw(payload[i+1]))
		}
		for j := 0; j < ratio; j++ {
			sample := int16(current + (next-current)*j/ratio)
			binary.LittleEndian.PutUint16(output[(i*ratio+j)*2:], uint16(sample))
		}
	}
	return output
}

func bridgeRTP(ctx context.Context, conn *net.UDPConn, remote *net.UDPAddr, pcm airsimgw.PCMStream) error {
	ratio, err := pcmRatio(pcm.SampleRate(), pcm.FrameBytes())
	if err != nil {
		return err
	}
	frameSamples := pcm.FrameBytes() / (ratio * 2)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 2)
	go func() {
		var seq uint16
		var timestamp uint32
		// The socket belongs to exactly one bridge, so its SSRC is unique
		// across contemporaneous loopback RTP legs.
		ssrc := uint32(time.Now().UnixNano())
		for {
			frame, err := pcm.ReadDownlink(ctx)
			if err != nil {
				done <- err
				return
			}
			if len(frame) != pcm.FrameBytes() {
				done <- errors.New("unexpected PCM frame size")
				return
			}
			packet := rtp.Packet{Header: rtp.Header{
				Version: 2, PayloadType: 0, SequenceNumber: seq, Timestamp: timestamp, SSRC: ssrc,
			}, Payload: pcmToMuLaw(frame, ratio)}
			data, err := packet.Marshal()
			if err == nil {
				_, err = conn.WriteToUDP(data, remote)
			}
			if err != nil {
				done <- err
				return
			}
			seq++
			timestamp += uint32(frameSamples)
		}
	}()
	go func() {
		buffer := make([]byte, 2048)
		var pending []byte
		var haveSeq bool
		var lastSeq uint16
		for {
			_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
			size, peer, err := conn.ReadFromUDP(buffer)
			if err != nil {
				if ctx.Err() != nil {
					done <- ctx.Err()
					return
				}
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					continue
				}
				done <- err
				return
			}
			if !peer.IP.Equal(remote.IP) || peer.Port != remote.Port {
				continue
			}
			var packet rtp.Packet
			if packet.Unmarshal(buffer[:size]) != nil || packet.PayloadType != 0 || len(packet.Payload) == 0 || len(packet.Payload) > 480 {
				continue
			}
			if haveSeq {
				delta := int16(packet.SequenceNumber - lastSeq)
				if delta <= 0 {
					continue
				} // duplicate or reordered old packet
				if delta != 1 {
					pending = nil
				}
			}
			haveSeq, lastSeq = true, packet.SequenceNumber
			pending = append(pending, packet.Payload...)
			for len(pending) >= frameSamples {
				if err := pcm.WriteUplink(ctx, muLawToPCM(pending[:frameSamples], ratio)); err != nil && !errors.Is(err, airsimgw.ErrUplinkDropped) {
					done <- err
					return
				}
				pending = pending[frameSamples:]
			}
		}
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-pcm.Done():
		return errors.New("cellular media closed")
	case err := <-done:
		return err
	}
}
