// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
)

func answerFixture(t *testing.T, f *Fleet, s *simStick, id string) {
	t.Helper()
	ctx := context.Background()
	s.mu.Lock()
	s.active = &simStickCall{ID: id, Number: "10010", Direction: "incoming", State: "incoming"}
	s.mu.Unlock()
	if err := f.RefreshEndpoint(ctx, s.endpointID()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.CallAction(ctx, s.endpointID(), id, "answer", agentclient.CallActionRequest{RequestID: "ans-" + s.agentID}); err != nil {
		t.Fatal(err)
	}
	if err := f.RefreshEndpoint(ctx, s.endpointID()); err != nil {
		t.Fatal(err)
	}
}

func directFormat() callmedia.PCMFormat {
	return callmedia.PCMFormat{Encoding: callmedia.PCMEncodingS16LE, SampleRate: 8000, Channels: 1, FrameDuration: 20 * time.Millisecond}
}

func TestFourStickMediaDoesNotWaitForUnrelatedPeer(t *testing.T) {
	f, sticks, _ := buildFourStickFleet(t)
	blocked := f.peers[sticks[0].agentID]
	target := sticks[3]
	answerFixture(t, f, target, "incoming")
	blocked.mu.Lock()
	defer blocked.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		endpoint, err := f.OpenDirectMedia(context.Background(), target.endpointID(), "incoming", directFormat())
		if err == nil {
			endpoint.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("unrelated peer lock stalled answered call")
	}
}

func TestTransportWarmupDoesNotSendPCMAndFencesSIMChange(t *testing.T) {
	f, sticks, _ := buildFourStickFleet(t)
	s := sticks[0]
	answerFixture(t, f, s, "incoming")
	c := f.peers[s.agentID].client
	original := c.dial
	transport := make(chan net.Conn, 1)
	c.dial = func(ctx context.Context, ch byte) (net.Conn, error) {
		if ch == audioChannel {
			conn, other := net.Pipe()
			transport <- other
			return conn, nil
		}
		return original(ctx, ch)
	}
	e, err := f.OpenDirectMedia(context.Background(), s.endpointID(), "incoming", directFormat())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	select {
	case remote := <-transport:
		defer remote.Close()
		s.mu.Lock()
		s.epoch++
		s.mu.Unlock()
		if err = e.Start(context.Background()); !errors.Is(err, ErrDenied) {
			t.Fatalf("SIM changed: %v", err)
		}
		remote.SetReadDeadline(time.Now().Add(time.Second))
		if n, err := remote.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("preface sent before epoch validation or abandoned connection: %d %v", n, err)
		}
	case <-time.After(time.Second):
		t.Fatal("transport did not warm during negotiation")
	}
}

func TestInitialOpenAndTwoImmediateDropsRecoverWithoutReanswer(t *testing.T) {
	f, sticks, _ := buildFourStickFleet(t)
	s := sticks[1]
	answerFixture(t, f, s, "incoming")
	c := f.peers[s.agentID].client
	original := c.dial
	var attempts atomic.Int32
	c.dial = func(ctx context.Context, ch byte) (net.Conn, error) {
		if ch == audioChannel {
			switch attempts.Add(1) {
			case 1, 2:
				return nil, io.EOF // warmup and initial foreground transport
			case 3, 4:
				s.mu.Lock()
				s.dropPCMOnce = true
				s.mu.Unlock()
			}
		}
		return original(ctx, ch)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	endpoint, err := f.OpenDirectMedia(ctx, s.endpointID(), "incoming", directFormat())
	if err != nil {
		t.Fatal(err)
	}
	defer endpoint.Close()
	if err = endpoint.Start(ctx); err != nil {
		t.Fatal(err)
	}
	down := make([]byte, directFormat().FrameBytes())
	if err = endpoint.ReadPCM(ctx, down); err != nil || down[1] != 0x5A {
		t.Fatalf("downlink %v", err)
	}
	if err = endpoint.WritePCM(ctx, bytes.Repeat([]byte{42}, len(down))); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if attempts.Load() != 5 || s.answerCalls != 1 || s.dialCalls != 0 {
		t.Fatalf("opens %d answer %d dial %d", attempts.Load(), s.answerCalls, s.dialCalls)
	}
}
