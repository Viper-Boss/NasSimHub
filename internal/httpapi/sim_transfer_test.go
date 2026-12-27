// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"testing"
)

func TestTransferConfirmationAndForwardingIsolation(t *testing.T) {
	m := simTransfer{Source: "line:a", Target: "line:b"}
	cur := hubDocument{Value: json.RawMessage(`{"cards":[{"id":"line:a"}]}`)}
	next := hubDocument{Value: json.RawMessage(`{"cards":[{"id":"line:b"}]}`)}
	if m.matches(cur, next) {
		t.Fatal("missing confirmation")
	}
	m.Confirmed = true
	if !m.matches(cur, next) || m.matches(next, cur) {
		t.Fatal("inconsistent transfer")
	}
	old := forwardPolicy{Revision: 1, Rules: []forwardRule{{LineID: "a", Target: "red"}, {LineID: "c", Target: "z"}, {Target: "all"}}}
	moved, err := m.rebind(old)
	if err != nil || moved.Revision != 2 || moved.Rules[0].LineID != "b" || old.Rules[0].LineID != "a" || old.Rules[1] != moved.Rules[1] || old.Rules[2] != moved.Rules[2] {
		t.Fatal(moved, err)
	}
	if _, err = m.rebind(moved); err == nil {
		t.Fatal("conflicting rules")
	}
}
