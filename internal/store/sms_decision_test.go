// SPDX-License-Identifier: AGPL-3.0-only
package store

import "testing"

func TestSMSForwardBatchIsolation(t *testing.T) {
	s, ctx, _ := libraryFixture(t)
	err := s.RecordForwardDecisions(ctx, []ForwardDecision{
		{1, "red", "nas"}, {2, "red", "node_gated"}, {3, "red", "otp_gated"},
		{4, "red", "nas"}, {1, "red", "node_gated"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		id   int64
		line string
	}{{1, "blue"}, {2, "red"}, {3, "red"}, {4, "red"}} {
		if err = s.MarkNoForwardChannel(ctx, x.id, x.line); err != nil {
			t.Fatal(err)
		}
	}
	gate := func(id int, expect string) {
		t.Helper()
		var actual string
		err := s.database.QueryRowContext(ctx, "SELECT COALESCE((SELECT gate FROM sms_dispatch_trace WHERE sms_id=?),'')", id).Scan(&actual)
		if err != nil || actual != expect {
			t.Fatalf("gate %d got %q, expected %q: %v", id, actual, expect, err)
		}
	}
	gate(1, "nas")
	gate(2, "node_gated")
	gate(3, "otp_gated")
	gate(4, "")
	if err := s.MarkNoForwardChannel(ctx, 1, "red"); err != nil {
		t.Fatal(err)
	}
	gate(1, "no_channel")
	if err = s.RecordForwardDecisions(ctx, []ForwardDecision{{5, "red", "nas"}, {6, "red", "invalid"}}); err == nil {
		t.Fatal("invalid gate accepted")
	}
	gate(5, "")
}
