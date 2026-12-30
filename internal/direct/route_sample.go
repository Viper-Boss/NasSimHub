// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"context"
	"net"
	"time"

	"github.com/human-agent65535/modemdeck/internal/p2pprobe"
	"github.com/quic-go/quic-go"
)

const kindProbe = "route_probe"

// Only a fixed, empty request to a paired peer is allowed.
func (r *Runtime) Probe(ctx context.Context, id string) error {
	if r.peer(id) == nil {
		return ErrInvalid
	}
	r.mu.Lock()
	if !r.settings.Enabled {
		r.mu.Unlock()
		return ErrDisabled
	}
	p := r.presence(id)
	if time.Now().Before(p.probeAfter) {
		r.mu.Unlock()
		return ErrProbeBusy
	}
	p.probeAfter = time.Now().Add(10 * time.Second)
	r.mu.Unlock()
	_, _, err := r.send(ctx, id, message{Kind: kindProbe})
	return err
}

// RouteSample is an immutable observation, not a promise of current reachability.
// Only established peers' authenticated replies count. No endpoint addresses,
// message contents or additional probes are needed.
type RouteSample struct {
	Path      string    `json:"path"`
	At        time.Time `json:"at"`
	Changed   time.Time `json:"changed"`
	Reason    string    `json:"reason"`
	RoundTrip *int64    `json:"round_trip_ms,omitempty"`
}

func directKind(conn *quic.Conn) string {
	if addr, ok := conn.RemoteAddr().(*net.UDPAddr); ok {
		return string(p2pprobe.KindOf(addr.AddrPort().Addr().Unmap()))
	}
	return "direct"
}
func (r *Runtime) routeResult(id, path string, start time.Time) {
	now := time.Now()
	sample := RouteSample{Path: path, At: now, Changed: now, Reason: "direct"}
	if !start.IsZero() {
		ms := max(int64(1), now.Sub(start).Milliseconds())
		sample.RoundTrip = &ms
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.presence(id)
	prev := state.route
	switch {
	case prev != nil && prev.Path == path:
		sample.Reason = prev.Reason
		sample.Changed = prev.Changed
	case path == "unreachable":
		sample.Reason = "waiting"
	case path == "nkn":
		sample.Reason = "direct_unavailable"
	case path == "peer":
		sample.Reason = "relay_unavailable"
	case prev != nil && (prev.Path == "nkn" || prev.Path == "peer" || prev.Path == "unreachable"):
		sample.Reason = "recovered"
	case path == "lan":
		sample.Reason = "lan"
	}
	state.route = &sample
}
