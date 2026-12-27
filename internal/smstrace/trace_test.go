// SPDX-License-Identifier: AGPL-3.0-only
package smstrace

import "testing"

func TestReceiptProjection(t *testing.T) {
	var got Timeline
	got.SetNode([]byte(`{"confirmed":1,"channel":"bark","rule":2,"first_queued":12,"last_requeued":16,"last_confirmed":17}`), 18000)
	if got.Node == nil || got.Node.Rule != 2 || got.Node.Channel != "bark" || got.Node.LastConfirmed != 17 {
		t.Fatal(got)
	}
	for _, s := range []string{
		`{"confirmed":2,"channel":"bark"}`, `{"confirmed":1,"channel":"https://example.invalid"}`,
		`{"failed":1,"last_confirmed":12}`, `{"queued":1,"first_queued":-1}`, `{"confirmed":1,"rule":-1}`,
		`{"in_flight":9999999}`, `{}`,
	} {
		var bad Timeline
		bad.SetNode([]byte(s), 15)
		if bad.Node != nil {
			t.Fatal("bad projection accepted", s)
		}
	}
}
