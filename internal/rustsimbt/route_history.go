// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import "time"

// Snapshots stay inside the encrypted profile of the original peer. Replays
// use its current credential and must pass a fresh authenticated connection.
type RouteSnapshot struct {
	Revision int64 `json:"revision"`
	Paths    Paths `json:"paths"`
}

func (p Profile) routeRevisions() []int64 {
	out := make([]int64, 0, len(p.RouteHistory))
	for _, item := range p.RouteHistory {
		out = append(out, item.Revision)
	}
	return out
}
func (p Profile) previousPaths(revision int64) (Paths, bool) {
	for _, item := range p.RouteHistory {
		if item.Revision == revision && validatePaths(item.Paths) == nil {
			return item.Paths, true
		}
	}
	return Paths{}, false
}
func (p Profile) withPaths(paths Paths, now time.Time) Profile {
	same := func(a, b *NetworkRoute) bool { return a == b || a != nil && b != nil && *a == *b }
	if same(p.Paths.WiFi, paths.WiFi) && same(p.Paths.USB, paths.USB) && p.Paths.Bluetooth == paths.Bluetooth {
		return p
	}
	rev := now.UnixMilli()
	if len(p.RouteHistory) > 0 && rev <= p.RouteHistory[0].Revision {
		rev = p.RouteHistory[0].Revision + 1
	}
	p.RouteHistory = append([]RouteSnapshot{{rev, p.Paths}}, p.RouteHistory[:min(len(p.RouteHistory), 7)]...)
	p.Paths = paths
	return p
}
