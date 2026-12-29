// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

func TestStandbyProofRequiresExplicitIsolationAndFreshDeviceCheck(t *testing.T) {
	now := time.Now()
	base := standbyTarget{"session-a", "takeover", rustsimbt.NetworkRoute{Address: "10.0.0.2", Certificate: strings.Repeat("ab", 32)}, rustsimbt.DefaultPolicy()}
	for _, change := range []string{"session", "direction", "pin", "address", "policy", "isolation", "revocation", "idle", "expiry", "old", "ticket", "forward"} {
		t.Run(change, func(t *testing.T) {
			var checks standbyChecks
			target := base
			proof := standbyConfirmation{"takeover", checks.issue(target, now), true, true, true}
			at := now
			switch change {
			case "session":
				target.Session = "session-b"
			case "direction":
				target.Direction = "failback"
				proof.Direction = target.Direction
			case "pin":
				target.Route.Certificate = strings.Repeat("cd", 32)
			case "address":
				target.Route.Address = "10.0.0.3"
			case "policy":
				target.Policy.Send = false
			case "isolation":
				proof.Isolated = false
			case "revocation":
				proof.Revoked = false
			case "idle":
				proof.Idle = false
			case "expiry":
				at = now.Add(5 * time.Minute)
			case "old":
				checks.issue(target, now)
			case "ticket":
				proof.Ticket = ""
			case "forward":
				target.Policy.Forward = true
			}
			if checks.consume(target, proof, at) {
				t.Fatal("unsafe change accepted")
			}
		})
	}
}
func TestStandbyCheckSingleSubmissionBothDirections(t *testing.T) {
	for _, direction := range []string{"takeover", "failback"} {
		var checks standbyChecks
		now := time.Now()
		target := standbyTarget{"session-a", direction, rustsimbt.NetworkRoute{Address: "10.0.0.2", Certificate: strings.Repeat("ab", 32)}, rustsimbt.DefaultPolicy()}
		proof := standbyConfirmation{direction, checks.issue(target, now), true, true, true}
		var count atomic.Int32
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() {
				if checks.consume(target, proof, now) {
					count.Add(1)
				}
			})
		}
		wg.Wait()
		if count.Load() != 1 {
			t.Fatal("concurrent takeover")
		}
	}
}
