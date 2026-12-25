package database

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestWebPushTablesAreAddedToAnExistingDatabase(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "before-web-push.db")
	existing, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := existing.Exec(currentSchemaSQL); err != nil {
		t.Fatal(err)
	}
	if err := existing.Close(); err != nil {
		t.Fatal(err)
	}
	for attempt := range 2 {
		opened, err := Open(context.Background(), Config{TargetPath: path})
		if err != nil {
			t.Fatalf("open %d: %v", attempt, err)
		}
		if attempt == 0 {
			if _, err := opened.Exec(`INSERT INTO modemdeck_web_push_identity
				(singleton, public_key, private_key_nonce, private_key_ciphertext) VALUES (1, 'kept', x'01', x'01')`); err != nil {
				t.Fatal(err)
			}
		}
		var rows int
		if err := opened.QueryRow(`SELECT COUNT(*) FROM modemdeck_web_push_identity WHERE public_key = 'kept'`).Scan(&rows); err != nil || rows != 1 {
			t.Fatalf("open %d: rows = %d, %v", attempt, rows, err)
		}
		if err := opened.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
