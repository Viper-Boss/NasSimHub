// SPDX-License-Identifier: AGPL-3.0-only
package rustsimlan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUpdateObservationSeparatesInstalledVersionFromRequest(t *testing.T) {
	hash := strings.Repeat("b", 64)
	sample := `{"available":true,"can_submit":true,"nas_update":true,"receipt":null,
       "retention":{"format":1,"current":{"epoch":219,"manifest_sha256":"` + hash + `"},
       "backups":[{"epoch":218,"manifest_sha256":"` + strings.Repeat("a", 64) + `"}]}}`
	var status uploadStatus
	if err := json.Unmarshal([]byte(sample), &status); err != nil {
		t.Fatal(err)
	}
	got, err := status.observation(219)
	if err != nil || got != (UpdateReceipt{State: "installed", Epoch: 219, Manifest: hash}) {
		t.Fatalf("invalid installation observation: %+v %v", got, err)
	}
	wire, err := json.Marshal(got)
	if err != nil || strings.Contains(string(wire), "request_id") || strings.Contains(string(wire), "phase") {
		t.Fatal("created a synthetic receipt")
	}
	for _, live := range []uint64{0, 218, 220} {
		if result, err := status.observation(live); err == nil || result != (UpdateReceipt{}) {
			t.Fatal("accepted stale ledger or unknown running version")
		}
	}
	for _, change := range []func(*uploadStatus){
		func(s *uploadStatus) { s.Available = false }, func(s *uploadStatus) { s.Submit = false },
		func(s *uploadStatus) { s.Delegation = false }, func(s *uploadStatus) { s.Retention.Format = 2 },
		func(s *uploadStatus) { s.Retention.Current.Manifest = strings.Repeat("x", 64) },
		func(s *uploadStatus) { s.Retention.Current.Manifest = "" }, func(s *uploadStatus) { s.Receipt = &UpdateReceipt{} },
	} {
		copy := status
		change(&copy)
		if result, err := copy.observation(219); err == nil || result != (UpdateReceipt{}) {
			t.Fatal("accepted malformed or unauthorized status")
		}
	}
	for _, phase := range []string{"", "restored", "confirmed"} {
		own := UpdateReceipt{Request: "example", State: "received", Epoch: 220, Manifest: strings.Repeat("c", 64), Phase: phase}
		status.Receipt = &own
		if result, err := status.observation(219); err != nil || result != own {
			t.Fatal("hid or rewrote a real receipt")
		}
	}
}
