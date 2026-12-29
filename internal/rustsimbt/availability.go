// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"syscall"
	"time"
)

// Only use facts from authenticated status or the connection itself. In
// particular a timeout cannot establish which component lost power.
type Availability struct {
	State         string     `json:"state"`
	Reason        string     `json:"reason,omitempty"`
	Since         *time.Time `json:"since,omitempty"`
	Failures      uint32     `json:"failures"`
	NextProbe     *time.Time `json:"next_probe,omitempty"`
	LastPath      string     `json:"last_path,omitempty"`
	LastRecovery  *time.Time `json:"last_recovery,omitempty"`
	OutageSeconds uint64     `json:"outage_seconds"`
	ReconnectedBy string     `json:"reconnected_by,omitempty"`
}

type routeOutage struct {
	reason string
	cause  error
}

func (e *routeOutage) Error() string { return e.cause.Error() }
func (e *routeOutage) Unwrap() error { return e.cause }

func classifyFailure(err error) string {
	var route *routeOutage
	var netErr net.Error
	switch {
	case errors.As(err, &route):
		return route.reason
	case errors.Is(err, errNoRoute):
		return "unreachable"
	case errors.Is(err, ErrDenied):
		return "identity"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "unreachable"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, ErrInvalid):
		return "protocol"
	}
	return "unknown"
}

func (a *Availability) failed(reason string, now time.Time) {
	if a.Since == nil {
		a.Since = &now
	}
	if a.Failures < 1<<31 {
		a.Failures++
	}
	a.Reason = reason
}
func (a *Availability) restored(path string, restarted bool, now time.Time) {
	if a.Since != nil {
		a.LastRecovery = &now
		a.OutageSeconds = uint64(max(0, now.Sub(*a.Since)/time.Second))
		a.ReconnectedBy = "reconnected"
		if restarted {
			a.ReconnectedBy = "restart"
		} else if path != "" && a.LastPath != "" && path != a.LastPath {
			a.ReconnectedBy = "route_change"
		}
	}
	a.Since = nil
	a.Failures = 0
	a.Reason = ""
	a.LastPath = path
}

// The regular 4 s cycle handles brief interruptions and modem registration.
// Space out sustained transport failures independently for each peer.
func (p *managedPeer) retryAt(start time.Time) time.Time {
	a := p.diagnostics.Availability
	if a.Failures < 3 || (len(p.call) > 0 && start.Sub(p.last) < 15*time.Second) {
		return time.Time{}
	}
	if a.Reason == "identity" {
		return start.Add(time.Minute)
	}
	if !p.observed.heartbeat.Before(start) || a.Reason == "registration_changed" || a.Reason == "line_changed" {
		return time.Time{}
	}
	return start.Add((8 * time.Second) << min(a.Failures-3, 2))
}

func (a Availability) snapshot(p *managedPeer, now time.Time) Availability {
	if next := p.nextProbe; !p.online && !p.updating && next.After(now) {
		a.NextProbe = &next
	}
	switch {
	case p.updating:
		a.State = "updating"
	case !p.online && a.Failures == 0:
		a.State = "waiting"
	case !p.online && a.Failures < 3 && a.Since != nil && now.Sub(*a.Since) < 15*time.Second:
		a.State = "retrying"
	case !p.online:
		a.State = "offline"
	case !p.last.IsZero() && now.Sub(p.last) > time.Minute:
		a.State = "stale"
	default:
		a.State = "online"
	}
	return a
}

type SystemHealth struct {
	Radio         *RadioBoot `json:"radio_boot,omitempty"`
	PreviousRadio *RadioBoot `json:"previous_radio_boot,omitempty"`
	Schema        int        `json:"schema"`
	Age           uint64     `json:"age_seconds"`
	Boot          string     `json:"boot"`
	Storage       string     `json:"storage"`
	LifeA         uint8      `json:"life_time_a"`
	LifeB         uint8      `json:"life_time_b"`
	PreEOL        uint8      `json:"pre_eol"`
	FreeMB        uint64     `json:"free_mb"`
	WriteMB       uint64     `json:"write_mb"`
	ReadOnly      bool       `json:"read_only"`
	IOErrors      uint32     `json:"io_errors"`
	Shutdown      string     `json:"last_shutdown"`
	Seconds       uint32     `json:"shutdown_seconds"`
	Unit          string     `json:"blocked_unit"`
	Recovery      string     `json:"recovery"`
	Attempts      uint8      `json:"attempts"`
}

var systemUnit = regexp.MustCompile("^(unknown|(serial-getty@ttyMSM0|ssh|cron|systemd-logind|systemd-random-seed|NetworkManager|ModemManager|user@0|rustsimhub-(core|edge|media|ab-storage|network-agent|carrier-voice|speech|web-update|forwarder))[.]service)$")

func (h *SystemHealth) valid() bool {
	if h == nil || h.Schema != 1 || h.Age > 150 || h.LifeA > 11 || h.LifeB > 11 || h.PreEOL > 3 || h.FreeMB > 1<<32-1 || h.WriteMB > 1<<52 || h.Seconds > 604800 || h.Attempts > 3 || !systemUnit.MatchString(h.Unit) {
		return false
	}
	switch h.Boot {
	case "ok", "degraded", "critical", "unknown":
	default:
		return false
	}
	switch h.Storage {
	case "ok", "warning", "critical", "unknown":
	default:
		return false
	}
	switch h.Shutdown {
	case "normal", "incomplete", "slow", "unknown":
	default:
		return false
	}
	switch h.Recovery {
	case "idle", "waiting", "service", "network", "blocked", "backoff":
		return true
	}
	return false
}
func (h *SystemHealth) alerts() []string {
	var out []string
	if !h.valid() {
		return out
	}
	if h.Boot == "critical" || h.Boot == "degraded" {
		out = append(out, "boot_fault")
	}
	if h.ReadOnly || h.IOErrors > 0 || h.Storage == "critical" || h.PreEOL >= 2 || h.LifeA >= 10 || h.LifeB >= 10 {
		out = append(out, "disk_risk")
	} else if h.Storage == "warning" {
		out = append(out, "disk_warning")
	}
	if h.Shutdown == "slow" || h.Shutdown == "incomplete" {
		out = append(out, "slow_stop")
	}
	if h.Recovery == "backoff" {
		out = append(out, "recovery_paused")
	}
	return out
}

func mergeFailure(previous string, err error) string {
	next := classifyFailure(err)
	if previous != "" && previous != next {
		return "mixed"
	}
	return next
}

// Telemetry is optional. Bad or partial observations must not interrupt calls
// or let missing fields silently default to successful zero measurements.
func (h *SystemHealth) UnmarshalJSON(data []byte) error {
	type report SystemHealth
	*h = SystemHealth{}
	if len(data) > 2048 {
		return nil
	}
	var candidate report
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &candidate) != nil || json.Unmarshal(data, &raw) != nil {
		return nil
	}
	for _, field := range []string{"schema", "age_seconds", "boot", "storage", "last_shutdown", "shutdown_seconds", "blocked_unit", "recovery", "attempts", "pre_eol", "life_time_a", "life_time_b", "free_mb", "write_mb", "read_only", "io_errors"} {
		if v := raw[field]; len(v) == 0 || string(v) == "null" {
			return nil
		}
	}
	if converted := SystemHealth(candidate); converted.valid() {
		*h = converted
	}
	return nil
}
