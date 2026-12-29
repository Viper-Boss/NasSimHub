// SPDX-License-Identifier: AGPL-3.0-only
package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	platformdb "github.com/human-agent65535/modemdeck/internal/platform/database"
)

func followupFixture(t *testing.T) (*Store, context.Context, func(string, ...any)) {
	t.Helper()
	s := newHardwareTestStore(t)
	ctx := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "viewer", Role: auth.RoleMember, AllowedLineIDs: []string{"red"}})
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := s.database.ExecContext(ctx, q, a...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES('viewer','first','!','member'),('other','second','!','member')`)
	exec(`INSERT INTO sms(id,line_id,peer,type,delivery_status,timestamp) VALUES
 (1,'red','123',1,'','2026-01-01 00:00:00'),(2,'red','123',1,'','2026-01-02T00:00:00Z'),
 (3,'red','123',2,'failed',CURRENT_TIMESTAMP),(4,'red','123',2,'submitted',CURRENT_TIMESTAMP),
 (5,'blue','123',1,'',CURRENT_TIMESTAMP),(6,'blue','123',2,'failed',CURRENT_TIMESTAMP)`)
	exec(`INSERT INTO sms_contacts(line_id,imsi,peer,last_sms_id) VALUES ('red','','123',4),('blue','','123',6)`)
	exec(`INSERT INTO call_history(id,line_id,direction,remote_number,phase,end_reason,active_at,ended_at) VALUES
 ('miss','red','incoming','123','ended','',NULL,CURRENT_TIMESTAMP),
 ('active','red','incoming','123','ringing','',NULL,NULL),
 ('declined','red','incoming','123','ended','rejected',NULL,CURRENT_TIMESTAMP),
 ('talk','red','incoming','123','ended','',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('other','blue','incoming','123','ended','',NULL,CURRENT_TIMESTAMP)`)
	return s, ctx, exec
}

func TestFollowupsLifecycle(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	now := time.Now().Truncate(time.Millisecond)
	run := func(q FollowupRequest) FollowupResult {
		t.Helper()
		res, err := s.followupsAt(ctx, q, now)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	list := FollowupRequest{Action: "list"}
	res := run(list)
	if res.Total != 3 || len(res.Rows) != 3 || len(res.Counts) != 3 {
		t.Fatalf("bad rows %#v", res)
	}
	sms := run(FollowupRequest{Action: "list", Kind: "message"}).Rows[0]
	if sms.ID != "2" || sms.Unread != 2 || sms.TimestampMS != 1767312000000 {
		t.Fatalf("unexpected sms: %#v", sms)
	}
	later := FollowupRequest{Action: "later", DueMS: now.Add(time.Hour).UnixMilli(), Items: []FollowupRef{sms.FollowupRef}}
	if run(later).Updated != 1 {
		t.Fatal("snooze failed")
	}
	// Reading an SMS elsewhere must not cancel its reminder.
	exec(`INSERT INTO modemdeck_user_message_thread_state(user_id,line_id,peer,last_read_sms_id) VALUES ('viewer','red','123',4)`)
	if r := run(list); r.Total != 2 || r.NextMS != later.DueMS {
		t.Fatalf("snooze lost %#v", r)
	}
	if r := run(FollowupRequest{Action: "list", Bucket: "later"}); r.Total != 1 || r.Rows[0].Revision != 1 {
		t.Fatalf("snoozed %#v", r)
	}
	now = now.Add(time.Hour)
	due := run(list)
	if due.Total != 3 || due.NextMS != 0 || due.Rows[0].ID != "2" || due.Rows[0].Unread != 0 {
		t.Fatalf("due %#v", due)
	}
	done := FollowupRequest{Action: "done", Items: []FollowupRef{due.Rows[0].FollowupRef}}
	run(done)
	if _, err := s.Followups(ctx, done); !errors.Is(err, ErrFollowupChanged) {
		t.Fatalf("stale write %v", err)
	}
	// A delayed message must resurface even when sc.last_sms_id and the phone
	// timestamp did not move forward.
	exec(`INSERT INTO sms(id,line_id,peer,type,timestamp) VALUES(9,'red','123',1,'2025-12-01T01:00:00Z')`)
	if r := run(FollowupRequest{Action: "list", Kind: "message"}); r.Total != 1 || r.Rows[0].ID != "9" {
		t.Fatalf("new mail suppressed: %#v", r)
	}
	past := run(FollowupRequest{Action: "list", Bucket: "done"})
	if past.Total != 1 || past.Rows[0].ID != "2" {
		t.Fatalf("history %#v", past)
	}
	run(FollowupRequest{Action: "restore", Items: []FollowupRef{past.Rows[0].FollowupRef}})
	if r := run(list); r.Total != 4 {
		t.Fatalf("restore %#v", r)
	}
	exec(`UPDATE sms SET deleted_at=CURRENT_TIMESTAMP WHERE id=2`)
	if r := run(list); r.Total != 3 {
		t.Fatalf("deleted row leaked %#v", r)
	}
}

func TestFollowupsClockRespectsChanges(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	now := time.Unix(1800000000, 0)
	clock := func(view context.Context, want int, latest, next int64) {
		t.Helper()
		r, err := s.followupsAt(view, FollowupRequest{Action: "clock"}, now)
		if err != nil || r.DueCount != want || r.LatestMS != latest || r.NextMS != next || len(r.Rows)+len(r.Counts) != 0 {
			t.Fatalf("unexpected clock %#v %v", r, err)
		}
	}
	schedule := func(kind, id string, offset time.Duration) int64 {
		t.Helper()
		at := now.Add(offset).UnixMilli()
		_, err := s.followupsAt(ctx, FollowupRequest{Action: "later", Items: []FollowupRef{{Kind: kind, ID: id}}, DueMS: at}, now)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	first := schedule("message", "2", time.Minute)
	second := schedule("missed", "miss", 2*time.Minute)
	third := schedule("failed", "3", 3*time.Minute)
	clock(ctx, 0, 0, first)
	now = now.Add(time.Minute)
	clock(ctx, 1, first, second)
	for _, p := range []auth.Principal{
		{UserID: "other", Role: auth.RoleAdmin},
		{UserID: "viewer", Role: auth.RoleMember, AllowedLineIDs: []string{"blue"}},
		{UserID: "viewer", Role: auth.RoleMember},
	} {
		clock(auth.ContextWithPrincipal(ctx, p), 0, 0, 0)
	}
	now = now.Add(time.Minute)
	clock(ctx, 2, second, third)
	exec("UPDATE sms SET deleted_at=CURRENT_TIMESTAMP WHERE id=2")
	exec("UPDATE sms SET delivery_status='delivered' WHERE id=3")
	clock(ctx, 1, second, 0)
	exec("DELETE FROM call_history WHERE id='miss'")
	clock(ctx, 0, 0, 0)
}

func TestFollowupsAtomicAndScoped(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	miss := FollowupRef{Kind: "missed", ID: "miss"}
	foreign := FollowupRef{Kind: "missed", ID: "other"}
	for _, tc := range []struct {
		q   FollowupRequest
		err error
	}{
		{FollowupRequest{Action: "done", Items: []FollowupRef{miss, foreign}}, ErrFollowupChanged},
		{FollowupRequest{Action: "done", Items: []FollowupRef{miss, miss}}, ErrFollowupInput},
		{FollowupRequest{Action: "later", Items: []FollowupRef{miss}, DueMS: 1}, ErrFollowupInput},
		{FollowupRequest{Action: "later", Items: []FollowupRef{miss}, DueMS: time.Now().Add(32 * 24 * time.Hour).UnixMilli()}, ErrFollowupInput},
		{FollowupRequest{Action: "list", Line: "blue"}, ErrFollowupChanged},
		{FollowupRequest{Action: "done", Items: []FollowupRef{{Kind: "message", ID: "3"}}}, ErrFollowupChanged},
		{FollowupRequest{Action: "done", Items: []FollowupRef{{Kind: "missed", ID: "active"}}}, ErrFollowupChanged},
		{FollowupRequest{Action: "list", Bucket: "all"}, ErrFollowupInput},
	} {
		if _, err := s.Followups(ctx, tc.q); !errors.Is(err, tc.err) {
			t.Fatalf("want %v, got %v", tc.err, err)
		}
	}
	if _, err := s.Followups(t.Context(), FollowupRequest{Action: "summary"}); !errors.Is(err, ErrFollowupChanged) {
		t.Fatal("missing account accepted")
	}
	if r, err := s.Followups(ctx, FollowupRequest{Action: "done", Items: []FollowupRef{miss, {Kind: "failed", ID: "3"}}}); err != nil || r.Updated != 2 {
		t.Fatalf("not atomic %v %#v", err, r)
	}
	calls, err := s.Calls(ctx, CallQuery{Kind: CallKindMissed})
	if err != nil || len(calls) != 1 || calls[0].Read {
		t.Fatalf("read state changed %v %#v", err, calls)
	}
	for _, tc := range []struct {
		id    string
		lines []string
		want  int
	}{
		{"viewer", []string{"red"}, 1}, {"other", []string{"red"}, 3}, {"viewer", nil, 0}, {"other", []string{"blue"}, 3},
	} {
		other := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: tc.id, AllowedLineIDs: tc.lines})
		if r, err := s.Followups(other, FollowupRequest{Action: "list"}); err != nil || r.Total != tc.want {
			t.Fatalf("%+v got %#v %v", tc, r, err)
		}
	}
	exec("DELETE FROM call_history WHERE id='miss'")
	exec("DELETE FROM sms WHERE id=3")
	if r, err := s.Followups(ctx, FollowupRequest{Action: "list", Bucket: "done"}); err != nil || r.Total != 0 {
		t.Fatalf("deleted sources leaked %v %#v", err, r)
	}
}

func TestFollowupsPageAndReadReceipts(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	exec(`INSERT INTO rustsimhub_sms_reads(sms_id,synced) VALUES (1,1),(2,1)`)
	exec(`UPDATE call_history SET endpoint_line_id='nsh:rsh-one',read_at=CURRENT_TIMESTAMP WHERE id='miss'`)
	admin := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: "other", Role: auth.RoleAdmin, AllowedLineIDs: []string{"red"}})
	if r, err := s.Followups(admin, FollowupRequest{Action: "list"}); err != nil || r.Total != 1 || r.Rows[0].Kind != "failed" {
		t.Fatalf("shared receipts %v %#v", err, r)
	}
	exec(`INSERT INTO modemdeck_user_message_thread_state(user_id,line_id,peer,marked_unread) VALUES('other','red','123',1)`)
	if r, err := s.Followups(admin, FollowupRequest{Action: "list", Kind: "message"}); err != nil || r.Total != 1 || r.Rows[0].ID != "4" {
		t.Fatalf("manual mark %v %#v", err, r)
	}
	for i := 0; i < FollowupPageSize; i++ {
		exec(`INSERT INTO call_history(id,line_id,direction,remote_number,phase,ended_at) VALUES (?,'red','incoming','123','ended',CURRENT_TIMESTAMP)`, fmt.Sprintf("miss-%03d", i))
	}
	page := FollowupRequest{Action: "list", Line: "red", Kind: "missed", Search: "23", Page: 100}
	if r, err := s.Followups(ctx, page); err != nil || r.Page != 1 || len(r.Rows) != 1 || r.Total != FollowupPageSize+1 {
		t.Fatalf("page %v %#v", err, r)
	}
	page.Search = "%"
	if r, err := s.Followups(ctx, page); err != nil || r.Total != 0 || r.Page != 0 {
		t.Fatalf("wildcard %v %#v", err, r)
	}
}

func TestFollowupsThreadReadAndDelete(t *testing.T) {
	s, ctx, _ := followupFixture(t)
	other := auth.ContextWithPrincipal(ctx, auth.Principal{UserID: "other", Role: auth.RoleMember, AllowedLineIDs: []string{"red", "blue"}})
	now := time.Unix(1800000000, 0)
	run := func(view context.Context, req FollowupRequest) FollowupResult {
		t.Helper()
		r, err := s.followupsAt(view, req, now)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	due := now.Add(time.Hour).UnixMilli()
	items := []FollowupRef{{Kind: "message", ID: "2"}, {Kind: "failed", ID: "3"}}
	run(ctx, FollowupRequest{Action: "later", Items: append(items, FollowupRef{Kind: "missed", ID: "miss"}), DueMS: due})
	run(other, FollowupRequest{Action: "later", Items: append(items, FollowupRef{Kind: "message", ID: "5"}), DueMS: due})
	thread := MessageThreadIdentity{LineID: "red", Peer: "123"}
	if err := s.UpdateMessageThreads(ctx, []MessageThreadIdentity{thread}, MessageThreadMarkRead); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkMissedCallsReadByIDs(ctx, []string{"miss"}); err != nil {
		t.Fatal(err)
	}
	if r := run(ctx, FollowupRequest{Action: "list", Bucket: "later"}); r.Total != 3 || len(r.Rows) != 3 {
		t.Fatalf("reading the thread or call lost a reminder: %+v", r)
	}
	if err := s.UpdateMessageThreads(ctx, []MessageThreadIdentity{thread}, MessageThreadMarkUnread); err != nil {
		t.Fatal(err)
	}
	if r := run(ctx, FollowupRequest{Action: "list"}); r.Total != 1 || r.Rows[0].ID != "4" || r.Rows[0].Unread != 0 {
		t.Fatalf("manual unread should use the displayed last message: %+v", r)
	}
	if err := s.DeleteMessageThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	// The original records remain as replay tombstones. All users' reminders
	// for this conversation must be gone, including its failed deliveries.
	var deleted, saved int
	if err := s.database.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM sms WHERE line_id='red' AND deleted_at IS NOT NULL),
		(SELECT COUNT(*) FROM communication_followups)`).Scan(&deleted, &saved); err != nil || deleted != 4 || saved != 2 {
		t.Fatalf("deleted=%d saved=%d err=%v", deleted, saved, err)
	}
	now = now.Add(time.Hour)
	for _, tc := range []struct {
		view context.Context
		id   string
	}{{ctx, "miss"}, {other, "5"}} {
		if r := run(tc.view, FollowupRequest{Action: "clock"}); r.DueCount != 1 || r.LatestMS != due || r.NextMS != 0 {
			t.Fatalf("clock after deletion: %+v", r)
		}
		if r := run(tc.view, FollowupRequest{Action: "list"}); len(r.Rows) == 0 || r.Rows[0].ID != tc.id {
			t.Fatalf("unrelated reminder lost: %+v", r)
		}
	}
}

func TestFollowupsConcurrentBatchRevision(t *testing.T) {
	s, ctx, _ := followupFixture(t)
	now := time.Unix(1800000000, 0)
	for revision := int64(0); revision < 2; revision++ {
		items := []FollowupRef{{Kind: "message", ID: "2", Revision: revision}, {Kind: "missed", ID: "miss", Revision: revision}}
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, req := range []FollowupRequest{
			{Action: "done", Items: items},
			{Action: "later", Items: items, DueMS: now.Add(time.Hour).UnixMilli()},
		} {
			go func() {
				<-start
				_, err := s.followupsAt(ctx, req, now)
				results <- err
			}()
		}
		close(start)
		a, b := <-results, <-results
		if !((a == nil && errors.Is(b, ErrFollowupChanged)) || (b == nil && errors.Is(a, ErrFollowupChanged))) {
			t.Fatalf("revision %d: want one success and one conflict, got %v, %v", revision, a, b)
		}
		var n, states int
		if err := s.database.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT done)
			FROM communication_followups WHERE owner='viewer' AND revision=?`, revision+1).Scan(&n, &states); err != nil || n != 2 || states != 1 {
			t.Fatalf("partial batch: rows=%d states=%d err=%v", n, states, err)
		}
	}
}

func TestFollowupsNewSMSInvalidatesUnsavedSelection(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	selection := FollowupRequest{Action: "done", Items: []FollowupRef{{Kind: "missed", ID: "miss"}, {Kind: "message", ID: "2"}}}
	exec(`INSERT INTO sms(id,line_id,peer,type,timestamp) VALUES(7,'red','123',1,'2025-12-01 00:00:00')`)
	if _, err := s.Followups(ctx, selection); !errors.Is(err, ErrFollowupChanged) {
		t.Fatalf("stale selection: %v", err)
	}
	selection.Items[1].ID = "7"
	if r, err := s.Followups(ctx, selection); err != nil || r.Updated != 2 {
		t.Fatalf("selection was partially applied: %+v %v", r, err)
	}
}

func TestFollowupsFromDetails(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	exec(`INSERT INTO call_history(id,line_id,direction,remote_number,phase,ended_at)
		VALUES ('dial','red','outgoing','123','ended',CURRENT_TIMESTAMP)`)
	exec(`INSERT INTO contacts(id,owner_user_id,display_name) VALUES ('a','viewer','My name'),('b','other','Other name');
		INSERT INTO contact_phones(id,contact_id,canonical_e164) VALUES ('a1','a','123'),('b1','b','123')`)
	now := time.Unix(1800000000, 0)
	run := func(q FollowupRequest) FollowupResult {
		t.Helper()
		r, err := s.followupsAt(ctx, q, now)
		if err != nil || r.NowMS != now.UnixMilli() {
			t.Fatalf("request %+v: %+v %v", q, r, err)
		}
		return r
	}
	inspect := func(kind, id string) FollowupRow {
		t.Helper()
		r := run(FollowupRequest{Action: "inspect", Items: []FollowupRef{{Kind: kind, ID: id}}})
		if r.Total != 1 || len(r.Rows) != 1 || r.Rows[0].ID != id || r.Rows[0].Contact != "My name" {
			t.Fatalf("inspect %s/%s: %+v", kind, id, r)
		}
		return r.Rows[0]
	}
	if r := run(FollowupRequest{Action: "list", Kind: "call"}); r.Total != 0 {
		t.Fatalf("ordinary calls appeared without reminders: %+v", r)
	}
	if r := run(FollowupRequest{Action: "list", Search: "other name"}); r.Total != 0 {
		t.Fatal("another address book affected search")
	}
	due := now.Add(time.Hour).UnixMilli()
	for _, tc := range []struct{ source, id, kind string }{
		{"message", "1", "message"}, {"message", "3", "failed"}, {"message", "4", "message"},
		{"call", "miss", "missed"}, {"call", "talk", "call"}, {"call", "dial", "call"},
	} {
		r := inspect(tc.source, tc.id)
		if r.Kind != tc.kind || r.Bucket != "open" || r.Revision != 0 || r.DueMS != 0 {
			t.Fatalf("wrong detail: %+v", r)
		}
		// Opening details can acknowledge the original before the user picks a time.
		if tc.id == "1" {
			if err := s.UpdateMessageThreads(ctx, []MessageThreadIdentity{{LineID: "red", Peer: "123"}}, MessageThreadMarkRead); err != nil {
				t.Fatal(err)
			}
		} else if tc.kind == "missed" {
			if err := s.MarkMissedCallsReadByIDs(ctx, []string{tc.id}); err != nil {
				t.Fatal(err)
			}
		}
		q := FollowupRequest{Action: "schedule", Items: []FollowupRef{r.FollowupRef}, DueMS: due}
		if run(q).Updated != 1 {
			t.Fatal("schedule failed")
		}
		if _, err := s.followupsAt(ctx, q, now); !errors.Is(err, ErrFollowupChanged) {
			t.Fatalf("duplicate schedule: %v", err)
		}
		if saved := inspect(tc.source, tc.id); saved.Bucket != "later" || saved.DueMS != due || saved.Revision != 1 {
			t.Fatalf("scheduled detail: %+v", saved)
		}
	}
	if r := run(FollowupRequest{Action: "list", Bucket: "later", Search: "my name"}); r.Total != 6 || len(r.Rows) != 6 {
		t.Fatalf("missing or duplicate reminders: %+v", r)
	}
	calls := run(FollowupRequest{Action: "list", Bucket: "later", Kind: "call"})
	if calls.Total != 2 || calls.Rows[0].Bucket != "later" {
		t.Fatalf("ordinary call filter: %+v", calls)
	}
	now = now.Add(time.Hour)
	if r := run(FollowupRequest{Action: "clock"}); r.DueCount != 6 || r.LatestMS != due {
		t.Fatalf("clock: %+v", r)
	}
	done := FollowupRequest{Action: "done", Items: []FollowupRef{calls.Rows[0].FollowupRef}}
	run(done)
	completed := inspect("call", done.Items[0].ID)
	if completed.Bucket != "done" || completed.Revision != 2 || completed.DueMS != 0 {
		t.Fatalf("completed detail: %+v", completed)
	}
	next := now.Add(31 * 24 * time.Hour).UnixMilli()
	run(FollowupRequest{Action: "schedule", Items: []FollowupRef{completed.FollowupRef}, DueMS: next})
	if r := run(FollowupRequest{Action: "clock"}); r.DueCount != 5 || r.NextMS != next {
		t.Fatalf("reopened clock: %+v", r)
	}
	exec("DELETE FROM call_history WHERE id=?", completed.ID)
	if r := run(FollowupRequest{Action: "clock"}); r.DueCount != 5 || r.NextMS != 0 {
		t.Fatalf("deleted call remained scheduled: %+v", r)
	}
}

func TestFollowupsDetailRejectsInvalidOrChangedSources(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	now := time.Unix(1800000000, 0)
	due := now.Add(time.Hour).UnixMilli()
	exec("UPDATE sms SET deleted_at=CURRENT_TIMESTAMP WHERE id=1")
	for _, ref := range []FollowupRef{
		{Kind: "message", ID: "1"}, {Kind: "message", ID: "5"}, {Kind: "call", ID: "other"},
		{Kind: "call", ID: "active"}, {Kind: "call", ID: "missing"},
	} {
		for _, req := range []FollowupRequest{
			{Action: "inspect", Items: []FollowupRef{ref}},
			{Action: "schedule", Items: []FollowupRef{ref}, DueMS: due},
		} {
			if _, err := s.followupsAt(ctx, req, now); !errors.Is(err, ErrFollowupChanged) {
				t.Fatalf("unavailable source %+v: %v", req, err)
			}
		}
	}
	miss := FollowupRef{Kind: "missed", ID: "miss"}
	for _, req := range []FollowupRequest{
		{Action: "inspect", Items: []FollowupRef{miss}},
		{Action: "inspect", Items: []FollowupRef{{Kind: "message", ID: "02"}}},
		{Action: "schedule", Items: []FollowupRef{miss, {Kind: "call", ID: "talk"}}, DueMS: due},
		{Action: "schedule", Items: []FollowupRef{miss}, DueMS: now.UnixMilli()},
		{Action: "schedule", Items: []FollowupRef{miss}, DueMS: now.Add(31*24*time.Hour).UnixMilli() + 1},
	} {
		if _, err := s.followupsAt(ctx, req, now); !errors.Is(err, ErrFollowupInput) {
			t.Fatalf("invalid request %+v: %v", req, err)
		}
	}
	exec("UPDATE call_history SET active_at=CURRENT_TIMESTAMP WHERE id='miss'")
	for _, ref := range []FollowupRef{miss, {Kind: "message", ID: "3"}, {Kind: "failed", ID: "4"}} {
		if _, err := s.followupsAt(ctx, FollowupRequest{Action: "schedule", Items: []FollowupRef{ref}, DueMS: due}, now); !errors.Is(err, ErrFollowupChanged) {
			t.Fatalf("changed classification %+v: %v", ref, err)
		}
	}
}

func TestFollowupsReclassifyExistingSchedule(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	now := time.Unix(1800000000, 0)
	run := func(req FollowupRequest) FollowupResult {
		t.Helper()
		r, err := s.followupsAt(ctx, req, now)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	due := now.Add(time.Hour).UnixMilli()
	q := FollowupRequest{Action: "schedule", Items: []FollowupRef{{Kind: "message", ID: "4"}}, DueMS: due}
	run(q)
	// A delivery failure can arrive after the user set a reminder. Even
	// a manual unread mark must not create a second task for the same SMS.
	exec(`UPDATE sms SET delivery_status='failed' WHERE id=4;
		INSERT INTO modemdeck_user_message_thread_state(user_id,line_id,peer,last_read_sms_id,marked_unread)
		 VALUES('viewer','red','123',4,1)`)
	later := run(FollowupRequest{Action: "list", Bucket: "later"})
	if later.Total != 1 || later.Rows[0].Kind != "failed" || later.Rows[0].Revision != 1 || later.Rows[0].DueMS != due {
		t.Fatalf("delivery failure duplicated or lost the reminder: %+v", later)
	}
	q.Items[0] = later.Rows[0].FollowupRef
	q.DueMS++
	run(q)
	exec("UPDATE sms SET delivery_status='delivered' WHERE id=4")
	if r := run(FollowupRequest{Action: "clock"}); r.NextMS != 0 {
		t.Fatalf("resolved failure still rings: %+v", r)
	}
	detail := run(FollowupRequest{Action: "inspect", Items: []FollowupRef{{Kind: "message", ID: "4"}}}).Rows[0]
	if detail.Kind != "message" || detail.Bucket != "open" || detail.Revision != 2 || detail.DueMS != 0 {
		t.Fatalf("resolved detail: %+v", detail)
	}
	q.Items[0] = detail.FollowupRef
	run(q)
	if r := run(FollowupRequest{Action: "list", Bucket: "later"}); r.Total != 1 || r.Rows[0].Revision != 3 || r.Rows[0].Kind != "message" {
		t.Fatalf("reclassified reminder: %+v", r)
	}
}

func TestFollowupsManySavedConversations(t *testing.T) {
	s, ctx, exec := followupFixture(t)
	exec(`WITH RECURSIVE nums(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM nums WHERE n<2048)
		INSERT INTO sms(id,line_id,peer,type,timestamp)
		 SELECT n+100,'red','sample-'||n,1,'2026-01-01 00:00:00' FROM nums;
		INSERT INTO sms_contacts(line_id,imsi,peer,last_sms_id) SELECT line_id,'',peer,id FROM sms WHERE id>100;
		INSERT INTO communication_followups(owner,kind,sms_id,done,due_ms,changed_ms,revision)
		 SELECT 'viewer','message',id,id%2,CASE WHEN id%2=0 THEN 1800000000000 ELSE 0 END,100,1 FROM sms WHERE id>100;
		INSERT INTO modemdeck_user_message_thread_state(user_id,line_id,peer,last_read_sms_id)
		 SELECT 'viewer','red',peer,id FROM sms WHERE id>100 AND id%3=0`)
	now := time.Unix(1800000000, 0)
	for _, bucket := range []string{"open", "done"} {
		r, err := s.followupsAt(ctx, FollowupRequest{Action: "list", Kind: "message", Bucket: bucket, Search: "sample-", Page: 999}, now)
		if err != nil || r.Total != 1024 || r.Page != 31 || len(r.Rows) != FollowupPageSize {
			t.Fatalf("bucket %s: total=%d page=%d rows=%d err=%v", bucket, r.Total, r.Page, len(r.Rows), err)
		}
		for _, item := range r.Rows {
			var id int
			if _, err := fmt.Sscan(item.ID, &id); err != nil || item.Bucket != bucket || (item.Unread == 1) != (id%3 != 0) {
				t.Fatalf("wrong conversation state: %+v %v", item, err)
			}
		}
	}
	if r, err := s.followupsAt(ctx, FollowupRequest{Action: "clock"}, now); err != nil || r.DueCount != 1024 || r.LatestMS != now.UnixMilli() {
		t.Fatalf("wrong reminder count: %+v %v", r, err)
	}
}

// Benchmark a line with 50k historic texts across 2,500 conversations,
// 25k answered calls and three current tasks. Setup is outside the timings.
func BenchmarkFollowupsHistory(b *testing.B) {
	db, err := platformdb.Open(b.Context(), platformdb.Config{TargetPath: filepath.Join(b.TempDir(), "history.db")})
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	s, err := New(db)
	if err != nil {
		b.Fatal(err)
	}
	ctx := auth.ContextWithPrincipal(b.Context(), auth.Principal{UserID: "viewer", Role: auth.RoleMember, AllowedLineIDs: []string{"red"}})
	exec := func(q string) {
		b.Helper()
		if _, err := db.ExecContext(ctx, q); err != nil {
			b.Fatal(err)
		}
	}
	exec(`INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES('viewer','first','!','member');
		INSERT INTO sms(id,line_id,peer,type,delivery_status,timestamp) VALUES
		 (1,'red','123',1,'',CURRENT_TIMESTAMP),(2,'red','123',1,'',CURRENT_TIMESTAMP),
		 (3,'red','123',2,'failed',CURRENT_TIMESTAMP),(4,'red','123',2,'submitted',CURRENT_TIMESTAMP);
		INSERT INTO call_history(id,line_id,direction,remote_number,phase,ended_at)
		 VALUES ('miss','red','incoming','123','ended',CURRENT_TIMESTAMP);
		WITH RECURSIVE nums(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM nums WHERE n<50000)
		INSERT INTO sms(id,line_id,peer,type,timestamp)
		 SELECT n+100,'red','sms'||(n%2500),1,CURRENT_TIMESTAMP FROM nums;
		INSERT INTO sms_contacts(line_id,imsi,peer,last_sms_id)
		 SELECT 'red','',peer,MAX(id) FROM sms GROUP BY peer;
		INSERT INTO modemdeck_user_message_thread_state(user_id,line_id,peer,last_read_sms_id)
		 SELECT 'viewer','red',peer,last_sms_id FROM sms_contacts WHERE last_sms_id>=100;
		WITH RECURSIVE nums(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM nums WHERE n<25000)
		INSERT INTO call_history(id,line_id,direction,remote_number,phase,active_at,ended_at)
		 SELECT 'c'||n,'red','incoming','123','ended',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM nums`)
	for _, state := range []string{"read", "unread"} {
		total := 3
		if state == "unread" {
			exec("DELETE FROM modemdeck_user_message_thread_state; DELETE FROM communication_followups")
			total += 2500
		}
		for _, req := range []FollowupRequest{
			{Action: "summary"}, {Action: "list"}, {Action: "list", Search: "23"},
			{Action: "clock"}, {Action: "done", Items: []FollowupRef{{Kind: "message", ID: "2"}}},
		} {
			name := req.Action
			if req.Search != "" {
				name = "search"
			}
			b.Run(state+"/"+name, func(b *testing.B) {
				for b.Loop() {
					r, err := s.Followups(ctx, req)
					if err != nil {
						b.Fatal(err)
					}
					if req.Action == "done" {
						if r.Updated != 1 {
							b.Fatal("lost update")
						}
						req.Items[0].Revision++
					} else if (name == "list" || name == "summary") && r.Total != total {
						b.Fatalf("got %d tasks, want %d", r.Total, total)
					}
				}
			})
		}
	}
}
