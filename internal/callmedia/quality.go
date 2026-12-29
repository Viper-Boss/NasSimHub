// SPDX-License-Identifier: AGPL-3.0-only
package callmedia

import (
	"sync"
	"time"
)

// FrameCadence measures successful PCM I/O at the NAS boundary. It does
// not infer packet loss, audibility, or carrier latency from silent PCM.
type FrameCadence struct {
	Frames    uint64 `json:"frames"`
	Gaps      uint64 `json:"gaps"`
	GapMS     int64  `json:"gap_ms"`
	CurrentMS int64  `json:"current_ms"`
}

type PCMQuality struct {
	Capture     FrameCadence `json:"capture"`
	Playback    FrameCadence `json:"playback"`
	Dropped     uint64       `json:"dropped"`
	ThresholdMS int64        `json:"threshold_ms"`
}

type cadence struct {
	last   time.Time
	totals FrameCadence
}

func (c *cadence) at(now time.Time, period time.Duration) FrameCadence {
	totals := c.totals
	// Ignore startup and normal scheduling jitter. Count only excess time
	// beyond the expected frame period. A live gap is never accumulated twice.
	if gap := now.Sub(c.last) - period; !c.last.IsZero() && gap >= pcmPause {
		totals.Gaps++
		totals.CurrentMS = gap.Milliseconds()
		totals.GapMS += totals.CurrentMS
	}
	return totals
}

const pcmPause = 200 * time.Millisecond

type pcmCounters struct {
	mu                sync.Mutex
	capture, playback cadence
	dropped           uint64
}

func (p *pcmCounters) frame(c *cadence, now time.Time, period time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c.totals = c.at(now, period)
	c.totals.CurrentMS = 0
	c.totals.Frames++
	c.last = now
}

func (p *pcmCounters) snapshot(now time.Time, period time.Duration) PCMQuality {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PCMQuality{Capture: p.capture.at(now, period), Playback: p.playback.at(now, period), Dropped: p.dropped, ThresholdMS: pcmPause.Milliseconds()}
}

func (c *Core) PCMQuality(callID string) (PCMQuality, bool) {
	c.mu.Lock()
	entry := c.hubs[callID]
	if c.closed || entry == nil || entry.hub == nil || entry.hub.ctx.Err() != nil {
		c.mu.Unlock()
		return PCMQuality{}, false
	}
	h := entry.hub
	c.mu.Unlock()
	return h.counters.snapshot(time.Now(), h.format.FrameDuration), true
}
