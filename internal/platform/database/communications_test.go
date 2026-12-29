// SPDX-License-Identifier: AGPL-3.0-only
package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestFollowupsAdditiveUpgradeAndOwnership(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", sqliteDataSourceName(filepath.Join(t.TempDir(), "before-followups.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// Seed an existing base schema before any follow-up tables or indexes.
	exec(currentSchemaSQL)
	exec(`INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES ('viewer','member','!','member');
		INSERT INTO sms(id,line_id,peer,type,content) VALUES (7,'sample','123',1,'retained');
		INSERT INTO call_history(id,line_id,phase) VALUES ('dial','sample','ended')`)
	upgrade := func() {
		t.Helper()
		if created, err := InitializeSchema(ctx, db); err != nil || created {
			t.Fatalf("upgrade created=%v err=%v", created, err)
		}
	}
	upgrade()
	const insert = `INSERT INTO communication_followups(owner,kind,sms_id,call_id,done,due_ms,changed_ms,revision) VALUES `
	exec(insert + `('viewer','message',7,NULL,0,100,10,1),('viewer','call',NULL,'dial',1,0,20,2)`)
	for _, bad := range []string{
		`('viewer','failed',7,NULL,0,110,10,1)`, `('viewer','missed',NULL,'dial',0,110,10,1)`,
		`('viewer','message',NULL,'dial',0,110,10,1)`, `('viewer','call',NULL,NULL,0,110,10,1)`,
	} {
		if _, err := db.ExecContext(ctx, insert+bad); err == nil {
			t.Fatalf("accepted duplicate or invalid source %s", bad)
		}
	}
	upgrade()
	exec(`UPDATE modemdeck_users SET id='renamed' WHERE id='viewer'`)
	check := func(n int) {
		t.Helper()
		var got int
		var content string
		if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM communication_followups WHERE owner='renamed'),
			(SELECT content FROM sms WHERE id=7)`).Scan(&got, &content); err != nil || got != n || content != "retained" {
			t.Fatalf("reminders=%d content=%q err=%v", got, content, err)
		}
	}
	check(2)
	exec("DELETE FROM call_history WHERE id='dial'")
	check(1)
	exec("DELETE FROM modemdeck_users WHERE id='renamed'")
	check(0)
}
