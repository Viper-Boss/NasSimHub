// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"strconv"
	"time"
)

// Monotonic sample age avoids assuming that the stick's RTC has synced.
type IMSSample struct {
	Epoch    uint64  `json:"line_epoch"`
	Result   string  `json:"result"`
	Age      *uint64 `json:"age_secs"`
	Roaming  bool    `json:"roaming"`
	Checking bool    `json:"checking"`
}

func (s *IMSSample) check(epoch uint64, now time.Time) *agentclient.NodeVoiceCheck {
	if s == nil || s.Epoch == 0 || s.Epoch != epoch || s.Age == nil || *s.Age > 360 {
		return nil
	}
	switch s.Result {
	case "volte", "vowifi", "registering", "unregistered", "checking", "error", "no_imsa", "unavailable":
	default:
		return nil
	}
	return &agentclient.NodeVoiceCheck{CheckedAt: now.Add(-time.Duration(*s.Age) * time.Second), Result: s.Result, Roaming: s.Roaming}
}

func (f *Fleet) RefreshIMS(ctx context.Context, id string, epoch uint64) error {
	f.mu.RLock()
	p := f.peers[id]
	f.mu.RUnlock()
	if p == nil || epoch == 0 {
		return ErrInvalid
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.online || p.epoch != epoch || p.updating || len(p.call) > 0 || p.line.State != "registered" {
		return ErrInvalid
	}
	var out LineStatus
	_, err := p.client.exchange(ctx, false, "GET", "/api/status?ims="+strconv.FormatUint(epoch, 10), nil, &out)
	if err != nil || out.LineEpoch != epoch || out.CellularState != "registered" || out.IMS.check(epoch, time.Now()) == nil {
		return ErrInvalid
	}
	p.line.NodeVoice = out.IMS.check(epoch, time.Now())
	return nil
}

type SpeechSample struct {
	At     int64  `json:"at"`
	Bearer string `json:"bearer"`
	Codec  string `json:"codec"`
}

func (c *Call) evidence() (string, string) {
	s := c.Speech
	if s == nil || c.State != "active" || c.ID == "" {
		return "", ""
	}
	start, err := time.Parse(time.RFC3339Nano, c.Started)
	if err != nil || s.At < start.UnixMilli() {
		return "", ""
	}
	switch s.Bearer {
	case "volte", "vowifi", "cs", "gsm":
	default:
		return "", ""
	}
	switch s.Codec {
	case "AMR-NB", "AMR-WB", "GSM-EFR", "GSM-FR", "GSM-HR", "EVRC", "EVRC-WB":
		return s.Bearer, s.Codec
	}
	return s.Bearer, ""
}

// No disk persistence. Match the live endpoint, SIM generation and call ID.
func (f *Fleet) LiveCodec(line, call string) string {
	if !f.OwnsEndpoint(line) || call == "" {
		return ""
	}
	for _, p := range f.all() {
		if !p.mu.TryLock() {
			continue
		}
		if p.online && time.Since(p.last) < 15*time.Second && len(p.call) == 1 && p.call[0].LineID == line && p.call[0].ID == call && p.call[0].State == "active" {
			c := p.codec
			p.mu.Unlock()
			return c
		}
		p.mu.Unlock()
	}
	return ""
}
