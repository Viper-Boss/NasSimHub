// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"testing"
	"time"
)

func TestPerPeerRetryCadence(t *testing.T) {
	now := time.Now()
	p := &managedPeer{}
	a := &p.diagnostics.Availability
	for i, seconds := range []int{0, 0, 8, 16, 32, 32, 32} {
		a.failed("timeout", now)
		at := p.retryAt(now)
		if (seconds == 0 && !at.IsZero()) || (seconds > 0 && !at.Equal(now.Add(time.Duration(seconds)*time.Second))) {
			t.Fatalf("attempt %d scheduled at %v", i+1, at)
		}
	}
	a.failed("identity", now)
	if p.retryAt(now).Sub(now) != time.Minute {
		t.Fatal("repeated denied identity not throttled")
	}
	a.failed("timeout", now)
	p.observed.heartbeat = now
	if !p.retryAt(now).IsZero() {
		t.Fatal("responsive management plane must not delay modem recovery")
	}
}

func TestPollReconnectRestoresReadCursors(t *testing.T) {
	fleet, sticks, _ := buildFourStickFleet(t)
	s := sticks[0]
	p := fleet.peers[s.agentID]
	ctx := context.Background()
	p.afterSMS, p.afterCall, p.missedBefore = 60, 70, 80
	s.mu.Lock()
	s.online = false
	s.mu.Unlock()
	for i := 0; i < 3; i++ {
		if p.pollScoped(ctx, true) == nil {
			t.Fatal("offline probe succeeded")
		}
	}
	if p.diagnostics.Availability.snapshot(p, time.Now()).NextProbe == nil {
		t.Fatal("no planned probe")
	}
	s.mu.Lock()
	s.online = true
	s.mu.Unlock()
	if p.pollScoped(ctx, true) != nil || p.online || p.diagnostics.Availability.Failures != 3 {
		t.Fatal("background probe ignored backoff")
	}
	if err := p.poll(ctx); err != nil || !p.online || !p.nextProbe.IsZero() || p.diagnostics.Availability.LastRecovery == nil {
		t.Fatalf("manual recovery failed: %v", err)
	}
	if p.afterSMS != 0 || p.afterCall != 0 || p.missedBefore != 0 {
		t.Fatal("read cursors did not rewind")
	}
	p.afterSMS = 1
	if p.pollScoped(ctx, true) != nil || p.afterSMS != 1 {
		t.Fatal("healthy poll lost cursor")
	}
}
