// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
)

func TestFourStickConcurrentDuplexWithDuplicateDeviceCallIDs(t *testing.T) {
	f, sticks, _ := buildFourStickFleet(t)
	const id = "local-1"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i, s := range sticks {
		// Each stick's simulator encodes its epoch in its downlink.
		s.mu.Lock()
		s.epoch = uint64(i + 1)
		s.mu.Unlock()
		if err := f.peers[s.agentID].poll(ctx); err != nil {
			t.Fatal(err)
		}
		answerFixture(t, f, s, id)
	}
	format := directFormat()
	ready := make(chan error, 4)
	release := make(chan struct{})
	for i, s := range sticks {
		go func() {
			endpoint, err := f.OpenDirectMedia(ctx, s.endpointID(), id, format)
			if err != nil {
				ready <- err
				return
			}
			defer endpoint.Close()
			if err = endpoint.Start(ctx); err != nil {
				ready <- err
				return
			}
			ready <- nil
			select {
			case <-ctx.Done():
				return
			case <-release:
			}
			down := make([]byte, format.FrameBytes())
			if err = endpoint.ReadPCM(ctx, down); err != nil || down[0] != byte(i+1) || down[1] != 0x5A {
				ready <- fmt.Errorf("downlink %d: %x, %v", i, down[:2], err)
				return
			}
			ready <- endpoint.WritePCM(ctx, bytes.Repeat([]byte{byte(0xA0 + i)}, len(down)))
		}()
	}
	wait := func() {
		t.Helper()
		for range 4 {
			select {
			case err := <-ready:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	wait()
	close(release)
	wait()
	for i, s := range sticks {
		for {
			s.mu.Lock()
			frames := bytes.Clone(s.observedPCM[id])
			s.mu.Unlock()
			if len(frames) == 2*format.FrameBytes() {
				if !bytes.Equal(frames[format.FrameBytes():], bytes.Repeat([]byte{byte(0xA0 + i)}, format.FrameBytes())) {
					t.Fatalf("crossed uplink on %d", i)
				}
				break
			}
			select {
			case <-ctx.Done():
				t.Fatalf("missing frames on %d", i)
			case <-time.After(time.Millisecond):
			}
		}
	}
	if _, err := f.CallAction(ctx, sticks[1].endpointID(), id, "hangup", agentclient.CallActionRequest{RequestID: "hangup-one"}); err != nil {
		t.Fatal(err)
	}
	for i, s := range sticks {
		if owned := f.peers[s.agentID].client.OwnedCall(); (i == 1 && owned != "") || (i != 1 && owned != id) {
			t.Fatalf("hanging up one call affected peer %d: %q", i, owned)
		}
	}
}
