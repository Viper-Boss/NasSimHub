// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"testing"
	"time"
)

func TestOnlineSpanIsNotUptime(t *testing.T) {
	var d Diagnostics
	now := time.Unix(1720000000, 0)
	check := func(connected bool, step time.Duration, uptime, want uint64) {
		d.trackConnection(connected, now, now.Add(step), uptime)
		now = now.Add(step)
		if d.OnlineSeconds == nil || *d.OnlineSeconds != want {
			t.Fatalf("want %d, got %+v", want, d)
		}
		d.History = []HealthPoint{{At: now, Uptime: uptime}}
	}
	check(false, time.Second, 24000, 0)
	check(true, 20*time.Second, 24020, 20)
	check(true, 2*time.Minute, 24140, 0)
	check(true, time.Second, 24141, 1)
	check(true, time.Second, 3, 0)
	if d.view(&managedPeer{}).OnlineSeconds != nil {
		t.Fatal("stale offline counter")
	}
	check(false, time.Second, 5, 0)
	d = Diagnostics{}
	check(true, time.Second, 6, 0)
}
