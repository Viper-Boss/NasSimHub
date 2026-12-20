package rustsimbt

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/platform/database"
)

func TestReplugNumbers(t *testing.T) {
	s := LineStatus{LineEpoch: 5, ReadSync: 1, CellularState: "registered"}
	for raw, want := range map[string]string{
		"351910000000": "+351910000000", "85250000000": "+85250000000",
		"13000000000": "+8613000000000", "": "", "+invalid": "", "+": "",
	} {
		latest := s
		latest.PhoneNumber = raw
		if got := currentNumber(s, latest, "old"); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
		latest.LineEpoch++
		if currentNumber(s, latest, "old") != "" {
			t.Fatal("previous epoch leaked")
		}
	}
}

func TestReadSyncPreservesFailedSiblingAndDeletedCalls(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{TargetPath: filepath.Join(t.TempDir(), "sync.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	f := &Fleet{db: db}
	const endpoint = "nsh:rsh-demo:1"
	const key = "00000000-0000-4000-8000-000000000001"
	exec := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO sms(id,line_id,endpoint_line_id,endpoint_message_id,peer,type)
		VALUES(1,'line_demo','nsh:rsh-demo:1','rsh-message:a','peer',1),
		(2,'line_demo','nsh:rsh-demo:1','rsh-message:b','peer',1);
		INSERT INTO modemdeck_lines(line_id) VALUES('line_demo'); INSERT INTO sim_cards(iccid,line_id) VALUES('sim','line_demo');`)
	for i := 0; i < 2; i++ {
		if err := f.ConfirmSMS(ctx, 2, "line_demo"); err != nil {
			t.Fatal(err)
		}
	}
	sms := map[string]bool{}
	if _, err := readPage(ctx, db, smsPage, endpoint, 0, sms); err != nil || len(sms) != 2 || sms["rsh-message:a"] || !sms["rsh-message:b"] {
		t.Fatalf("per-SMS state %v: %v", sms, err)
	}
	reply := peerReads{SMS: sms, Missed: [][3]string{{key, "123", "2026-01-01T02:03:04Z"}}}
	apply := func(calls map[string]bool) {
		t.Helper()
		if err := f.applyReads(ctx, endpoint, "sim", sms, calls, reply); err != nil {
			t.Fatal(err)
		}
	}
	apply(nil)
	calls := map[string]bool{}
	if _, err := readPage(ctx, db, callPage, endpoint, 0, calls); err != nil || len(calls) != 1 || calls[key] {
		t.Fatalf("missed must remain unread: %v %v", calls, err)
	}
	reply.Calls = map[string]bool{key: true}
	apply(calls)
	if _, err := readPage(ctx, db, callPage, endpoint, 0, calls); err != nil || !calls[key] {
		t.Fatal("manual read not applied", err)
	}
	exec("DELETE FROM call_history")
	apply(nil)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM call_history").Scan(&count); err != nil || count != 0 {
		t.Fatal("deleted missed call reappeared", err)
	}
}

func TestMissedPagePositiveReceiptAndIdempotentDeletion(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{TargetPath: filepath.Join(t.TempDir(), "sync.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	f := &Fleet{db: db}
	const endpoint = "nsh:rsh-demo:1"
	const read = "00000000-0000-4000-8000-000000000001"
	const unread = "00000000-0000-4000-8000-000000000002"
	const other = "00000000-0000-4000-8000-000000000003"
	if _, err := db.Exec("INSERT INTO modemdeck_lines(line_id) VALUES('line_demo'); INSERT INTO sim_cards(iccid,line_id) VALUES('sim','line_demo');"); err != nil {
		t.Fatal(err)
	}
	reply := peerReads{Missed: [][3]string{
		{read, "123", "2026-01-01T02:03:04Z"},
		{unread, "456", "2026-01-01T02:03:05Z"},
	}, MissedReads: []string{read, other}}
	for i := 0; i < 3; i++ {
		if err := f.applyReads(ctx, endpoint, "sim", nil, nil, reply); err != nil {
			t.Fatal(err)
		}
	}
	reply.Missed[0][1] = "should not replace"
	reply.Missed[1][1] = "456"
	if _, err := db.Exec("UPDATE call_history SET remote_number='',reported_remote_number='' WHERE endpoint_call_id=?", unread); err != nil {
		t.Fatal(err)
	}
	if err := f.applyReads(ctx, endpoint, "sim", nil, nil, reply); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{read: "123", unread: "456"} {
		var got string
		if err := db.QueryRow("SELECT remote_number FROM call_history WHERE endpoint_call_id=?", key).Scan(&got); err != nil || got != want {
			t.Fatalf("caller number = %q, want %q: %v", got, want, err)
		}
	}
	got := map[string]bool{}
	if _, err := readPage(ctx, db, callPage, endpoint, 0, got); err != nil || len(got) != 2 || !got[read] || got[unread] {
		t.Fatalf("read scope not preserved: %v %v", got, err)
	}
	if _, err := db.Exec("DELETE FROM call_history WHERE endpoint_call_id=?", read); err != nil {
		t.Fatal(err)
	}
	if err := f.applyReads(ctx, endpoint, "sim", nil, nil, reply); err != nil {
		t.Fatal(err)
	}
	got = map[string]bool{}
	if _, err := readPage(ctx, db, callPage, endpoint, 0, got); err != nil || len(got) != 1 || got[unread] {
		t.Fatalf("deleted row was restored: %v %v", got, err)
	}
}
