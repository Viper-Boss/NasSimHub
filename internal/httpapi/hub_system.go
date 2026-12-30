// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"time"
)

// Only fixed reason codes reach the journal. A driver error may contain
// local paths, device identifiers, or connection details.
func probeIssue(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "failed"
}

func (api *API) measureSystem(ctx context.Context, s *hubSample) {
	host := readHostSample(api.hub.dir)
	if host != nil {
		s.CPU, s.Temp, s.RAM, s.Disk = host.CPU, host.Temp, host.RAM, host.Disk
		if host.Disk != nil {
			s.Free = &host.Available
		}
	}
	if api.hub.recordings != "" {
		if clips := hostResources(api.hub.recordings); clips != nil && clips.Disk != nil {
			s.ClipDisk, s.ClipFree = clips.Disk, &clips.Available
		}
	} else {
		s.Issues["clipDisk"] = "unconfigured"
	}
	opt := api.hub.config()
	for _, m := range []struct {
		key    string
		value  *float64
		limit  int
		reason string
	}{
		{"temp", s.Temp, opt.Temp, "sensor"},
		{"ram", s.RAM, opt.RAM, "memory"},
		{"disk", s.Disk, opt.Disk, "filesystem"},
		{"clipDisk", s.ClipDisk, opt.Disk, "filesystem"},
		{"cpu", s.CPU, 95, "counter"},
	} {
		if m.value == nil && s.Issues[m.key] == "" {
			s.Issues[m.key] = m.reason
		}
		if m.value != nil && m.limit > 0 && *m.value >= float64(m.limit) {
			s.Issues[m.key] = "high"
		}
	}
	if api.repository == nil {
		s.Issues["databaseMs"] = "unconfigured"
		return
	}
	probe, stop := context.WithTimeout(ctx, readinessTimeout)
	defer stop()
	start := time.Now()
	check := api.repository.Ping
	if db, ok := api.repository.(interface{ ProbeDatabase(context.Context) error }); ok {
		check = db.ProbeDatabase
	}
	if err := check(probe); err != nil {
		s.Issues["databaseMs"] = probeIssue(err)
		return
	}
	elapsed := float64(time.Since(start)) / float64(time.Millisecond)
	s.DBMS = &elapsed
	if elapsed >= 500 {
		s.Issues["databaseMs"] = "slow"
	}
}
