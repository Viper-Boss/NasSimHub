// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/callmedia"
)

type memoryMailbox struct {
	t        *testing.T
	frame    int
	greeting []byte
	rejected bool
	reads    int
}

func (m *memoryMailbox) ReadDownlink(ctx context.Context) ([]byte, error) {
	m.reads++
	if m.reads > 400 {
		m.t.Fatal("did not stop at sample budget")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		m.t.Fatal("unbounded read")
	}
	sample := byte(7)
	if len(m.greeting) > 0 {
		sample = 99
	} else if time.Until(deadline) > time.Second {
		m.t.Fatal("no separate message cap")
	}
	return bytes.Repeat([]byte{sample}, m.frame), nil
}
func (m *memoryMailbox) WriteUplink(p []byte) (bool, error) {
	if len(p) != m.frame || len(m.greeting) == 0 {
		m.t.Fatal("invalid frame")
	}
	if !m.rejected {
		m.rejected = true
		return false, nil
	}
	n := min(m.frame, len(m.greeting))
	if !bytes.Equal(m.greeting[:n], p[:n]) || !bytes.Equal(p[n:], make([]byte, len(p)-n)) {
		m.t.Fatal("prompt duplicated or truncated")
	}
	m.greeting = m.greeting[n:]
	return true, nil
}
func TestGreetingExcludedFromRecordingAfterBackpressure(t *testing.T) {
	for _, rate := range []int{8000, 16000} {
		for _, dur := range []time.Duration{10 * time.Millisecond, 20 * time.Millisecond} {
			format := callmedia.PCMFormat{Channels: 1, Encoding: callmedia.PCMEncodingS16LE, SampleRate: rate, FrameDuration: dur}
			speech := append(bytes.Repeat([]byte{1}, format.FrameBytes()), 22, 44)
			m := &memoryMailbox{t: t, frame: format.FrameBytes(), greeting: speech}
			api := &API{}
			if api.recordAfterGreeting(t.Context(), m, format, speech, 1, func(context.Context) bool { return false }) != nil || m.reads != 0 {
				t.Fatal("recorded without a lease")
			}
			audio := api.recordAfterGreeting(t.Context(), m, format, speech, 1, func(context.Context) bool { return true })
			if len(m.greeting) != 0 || !m.rejected || m.reads != 3+int(time.Second/dur) || !bytes.Equal(audio, bytes.Repeat([]byte{7}, rate*2)) {
				t.Fatalf("rate %d, period %v, samples %d reads %d", rate, dur, len(audio)/2, m.reads)
			}
		}
	}
}
