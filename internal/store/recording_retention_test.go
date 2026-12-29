// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
)

func TestExpiredRecordingsRespectConsentScopeAndNewLocks(t *testing.T) {
	s := newHardwareTestStore(t)
	if err := s.ProbeDatabase(t.Context()); err != nil {
		t.Fatal(err)
	}
	const call = "call-retain"
	applyRecordingTestCall(t, s, call, "", "incoming")
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := s.database.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	run(`UPDATE call_history SET phase='ended',ended_at=datetime('now','-60 days') WHERE id=?`, call)
	for i, id := range []string{"old", "locked", "recent", "live"} {
		run(`INSERT INTO modemdeck_call_recordings(id,call_id,status,segment_index,relative_path,ended_at,size_bytes)
		VALUES(?,?,'ready',?,?,datetime('now','-45 days'),1984)`, id, call, i+1, call+"/"+id+".ogg")
	}
	run("UPDATE modemdeck_call_recordings SET ended_at=CURRENT_TIMESTAMP WHERE id='recent'")
	run("UPDATE modemdeck_call_recordings SET status='recording' WHERE id='live'")
	before := time.Now().Add(-30 * 24 * time.Hour).Unix()
	line, err := s.CallLineID(t.Context(), call)
	if err != nil || line == "" {
		t.Fatal("missing line", err)
	}
	p := auth.Principal{UserID: "admin", Role: auth.RoleAdmin, AllowedLineIDs: []string{line}}
	ctx := auth.ContextWithPrincipal(t.Context(), p)
	if rows, _, err := s.ExpiredRecordings(ctx, before); err != nil || len(rows) != 0 {
		t.Fatal("active sibling", err)
	}
	run("UPDATE modemdeck_call_recordings SET status='failed' WHERE id='live'")
	run("INSERT INTO recording_protection(segment) VALUES('locked')")
	if _, _, err := s.ExpiredRecordings(t.Context(), before); err == nil {
		t.Fatal("missing principal")
	}
	p.AllowedLineIDs = []string{"other"}
	outsider := auth.ContextWithPrincipal(t.Context(), p)
	if rows, n, err := s.ExpiredRecordings(outsider, before); len(rows) != 0 || n != 0 || err != nil {
		t.Fatal("cross-line preview")
	}
	rows, protected, err := s.ExpiredRecordings(ctx, before)
	if err != nil || len(rows) != 1 || rows[0].ID != "old" || protected != 1 {
		t.Fatal(err, len(rows), protected)
	}
	if s.DeleteExpiredSegment(outsider, rows[0], before) == nil {
		t.Fatal("cross-line deletion")
	}
	run("UPDATE call_history SET is_favorite=1 WHERE id=?", call)
	if s.DeleteExpiredSegment(ctx, rows[0], before) == nil {
		t.Fatal("favorite lost")
	}
	run("UPDATE call_history SET is_favorite=0 WHERE id=?", call)
	run("INSERT INTO recording_protection(segment) VALUES('old')")
	if s.DeleteExpiredSegment(ctx, rows[0], before) == nil {
		t.Fatal("lock ignored")
	}
	run("DELETE FROM recording_protection WHERE segment='old'")
	if err = s.DeleteExpiredSegment(ctx, rows[0], before); err != nil {
		t.Fatal(err)
	}
	if rows, n, err := s.ExpiredRecordings(ctx, before); err != nil || len(rows) != 0 || n != 1 {
		t.Fatal("retention selection")
	}
	if _, err := s.CallByID(ctx, call); err != nil {
		t.Fatal("lost call history")
	}
}
