// SPDX-License-Identifier: AGPL-3.0-only
package store

import "testing"

func TestProtectedRecordingSurvivesFavoriteAndCallDeletion(t *testing.T) {
	s := newHardwareTestStore(t)
	ctx := t.Context()
	const call = "call-lock"
	applyRecordingTestCall(t, s, call, "", "incoming")
	if _, err := s.database.ExecContext(ctx, `UPDATE call_history SET phase='ended',ended_at=CURRENT_TIMESTAMP WHERE id=?`, call); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"part-a", "part-b"} {
		if _, err := s.database.ExecContext(ctx, `INSERT INTO modemdeck_call_recordings(id,call_id,segment_index,status) VALUES (?,?,?,'ready')`, id, call, i+1); err != nil {
			t.Fatal(err)
		}
	}
	items := []RecordingIdentity{{ID: "part-a", CallID: call}}
	if err := s.SetRecordingProtection(ctx, items, true); err != nil {
		t.Fatal(err)
	}
	if s.SetRecordingFavorites(ctx, items, false) != nil {
		t.Fatal("personal favorites")
	}
	rows, err := s.RecordingEntries(ctx, RecordingQuery{Limit: MaxQueryLimit})
	if err != nil || len(rows) != 2 {
		t.Fatal(len(rows), err)
	}
	for _, r := range rows {
		if r.Protected != (r.Segment.ID == "part-a") {
			t.Fatal(r.Segment.ID)
		}
	}
	if s.DeleteCall(ctx, call) == nil || s.DeleteRecordingSegment(ctx, call, "part-a") == nil || s.CheckRecordingDeletion(ctx, items) == nil {
		t.Fatal("deleted protected recording")
	}
	if err = s.DeleteRecordingSegment(ctx, call, "part-b"); err != nil {
		t.Fatal(err)
	}
	if s.SetRecordingProtection(ctx, append(items, RecordingIdentity{ID: "missing", CallID: call}), false) == nil || s.CheckRecordingDeletion(ctx, items) == nil {
		t.Fatal("partial unlock")
	}
	if s.SetRecordingProtection(ctx, items, false) != nil || s.DeleteCall(ctx, call) != nil {
		t.Fatal("locked after release")
	}
}
