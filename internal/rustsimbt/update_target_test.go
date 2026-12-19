// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"strings"
	"testing"
)

func TestUpdateTargetBoundToInstalledVersionAndApprovedPath(t *testing.T) {
	route := &NetworkRoute{Address: "10.55.0.2", Certificate: strings.Repeat("ab", 32)}
	paths := Paths{USB: route, WiFi: &NetworkRoute{Address: "10.0.0.5", Certificate: route.Certificate}}
	target := UpdateTarget{Address: route.Address, Certificate: route.Certificate, LineEpoch: 4, Installed: 198}
	if target.route(paths) != route || !target.matches(4, Resources{Version: 198, Build: 197}) || !target.matches(4, Resources{Build: 198}) {
		t.Fatal("valid target rejected")
	}
	if target.matches(5, Resources{Version: 198}) || target.matches(4, Resources{Version: 199, Build: 198}) || target.matches(4, Resources{}) || (UpdateTarget{}).matches(0, Resources{}) {
		t.Fatal("stale or unknown target accepted")
	}
	route.Address = "10.55.0.3"
	if target.route(paths) != nil {
		t.Fatal("unexpected route change")
	}
	route.Address = target.Address
	route.Certificate = strings.Repeat("ba", 32)
	if target.route(paths) != nil {
		t.Fatal("unexpected certificate change")
	}
}
