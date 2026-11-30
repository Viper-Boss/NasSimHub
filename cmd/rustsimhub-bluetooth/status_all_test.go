// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

func TestProbeStatusesOverlapsAndPreservesResults(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	probes := []statusProbe{
		{lineID: "line-a", read: func(ctx context.Context) (rustsimbt.LineStatus, error) {
			entered <- struct{}{}
			select {
			case <-release:
				return rustsimbt.LineStatus{Firmware: "fixture"}, nil
			case <-ctx.Done():
				return rustsimbt.LineStatus{}, ctx.Err()
			}
		}},
		{lineID: "line-b", read: func(context.Context) (rustsimbt.LineStatus, error) {
			entered <- struct{}{}
			return rustsimbt.LineStatus{}, rustsimbt.ErrDenied
		}},
	}
	done := make(chan []statusResult, 1)
	go func() { done <- probeStatuses(ctx, probes) }()
	for range probes {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("both probes must start before the first is released")
		}
	}
	close(release)
	results := <-done
	if len(results) != 2 || results[0].LineID != "line-a" || results[0].Status == nil ||
		results[0].Status.Firmware != "fixture" || results[1].LineID != "line-b" ||
		results[1].Status != nil || results[1].Error != "denied" {
		t.Fatalf("unexpected results: %+v", results)
	}
}
