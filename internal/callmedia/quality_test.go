// SPDX-License-Identifier: AGPL-3.0-only
package callmedia

import (
	"testing"
	"time"
)

func TestPCMFrameCadence(t *testing.T) {
	var p pcmCounters
	start := time.Now()
	const period = 20 * time.Millisecond
	frame := func(ms int) { p.frame(&p.capture, start.Add(time.Duration(ms)*time.Millisecond), period) }
	frame(0)
	frame(20)
	snap := func(ms int) PCMQuality { return p.snapshot(start.Add(time.Duration(ms)*time.Millisecond), period) }
	if got := snap(239); got.Capture.Gaps != 0 || got.Playback.Frames != 0 {
		t.Fatalf("jitter or startup counted as gap: %+v", got)
	}
	if got := snap(240); got.Capture.CurrentMS != 200 || got.Capture.Gaps != 1 {
		t.Fatalf("missing gap: %+v", got)
	}
	if got := snap(500); got.Capture.GapMS != 460 {
		t.Fatalf("double counted gap: %+v", got)
	}
	frame(600)
	frame(620)
	frame(900)
	got := snap(905)
	if got.Capture.GapMS != 820 || got.Capture.Gaps != 2 || got.Capture.CurrentMS != 0 || got.Capture.Frames != 5 || got.Playback.Gaps != 0 {
		t.Fatalf("unexpected cadence: %+v", got)
	}
}
