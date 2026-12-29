// SPDX-License-Identifier: AGPL-3.0-only
package recording

import (
	"os"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestRetentionRechecksPhysicalRecordingAndMetadata(t *testing.T) {
	f := newServiceFixture(t, nil)
	const id, part = "retention-call", "retention-part"
	applyServiceTestCall(t, f.repository, id, "", "incoming", false)
	path := createReadyRecordingFile(t, f, id, part)
	run := func(query string) {
		t.Helper()
		if _, err := f.database.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	run("UPDATE call_history SET phase='ended',ended_at=datetime('now','-40 days')")
	run("UPDATE modemdeck_call_recordings SET ended_at=datetime('now','-40 days')")
	line, err := f.repository.CallLineID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "admin", Role: auth.RoleAdmin, AllowedLineIDs: []string{line}})
	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	rows, _, err := f.repository.ExpiredRecordings(ctx, cutoff)
	if err != nil || len(rows) != 1 {
		t.Fatal(err, len(rows))
	}
	clip := rows[0]
	old := time.Now().Add(-40 * 24 * time.Hour)
	if err = os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	info, err := f.service.InspectExpired(clip)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, old, old.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if f.service.RemoveExpired(ctx, clip, cutoff, info) == nil {
		t.Fatal("changed file removed")
	}
	info, err = f.service.InspectExpired(clip)
	if err != nil {
		t.Fatal(err)
	}
	items := []store.RecordingIdentity{{ID: part, CallID: id}}
	if err = f.repository.SetRecordingProtection(ctx, items, true); err != nil {
		t.Fatal(err)
	}
	if f.service.RemoveExpired(ctx, clip, cutoff, info) == nil {
		t.Fatal("late lock ignored")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err = f.repository.SetRecordingProtection(ctx, items, false); err != nil {
		t.Fatal(err)
	}
	if err = f.service.RemoveExpired(ctx, clip, cutoff, info); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("file remains")
	}
	if _, err = f.repository.CallByID(ctx, id); err != nil {
		t.Fatal("call history lost")
	}
}
