// SPDX-License-Identifier: AGPL-3.0-only
package hubbackup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/platform/database"
)

func TestMigrationRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := func(s string) string { return filepath.Join(dir, s) }
	dbfile := path("snapshot.db")
	createSampleDB(t, dbfile)
	db, err := sql.Open("sqlite", dbfile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.InitializeSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`
 INSERT INTO nassimhub_nodes(node_id,public_key,certificate,pair_state,wifi_endpoint) VALUES('fake',zeroblob(32),zeroblob(64),'paired','private-host');
 INSERT INTO modemdeck_users(id,username,password_hash,role) VALUES('demo_member','demo_member','!','member');
 INSERT INTO communication_followups(owner,kind,sms_id,done,due_ms,changed_ms,revision) VALUES('demo_member','message',1,0,1800000000000,1000,1);
 INSERT INTO modemdeck_ios_pairing_credentials(id,user_id,token_digest) VALUES('demo','user_admin',zeroblob(32));
 INSERT INTO modemdeck_direct_settings(singleton,listen_port,identity_nonce,identity_ciphertext) VALUES(1,47820,X'11',X'11');
 INSERT INTO modemdeck_direct_peers(id,name,certificate,exchange_key,created_at_unix) VALUES('demo','demo',X'11',X'11',1);
 INSERT INTO modemdeck_telegram_units(id,enabled,bot_token_ciphertext) VALUES('demo',1,X'11');
 `); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	settings := path("settings")
	if err = os.WriteFile(settings, []byte(`{"revision":1,"forwarders":[{"name":"fake-do-not-print","enabled":true}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	tgz := path("hub-20261225-000000-000000001.tgz")
	if _, err = BuildAndVerify(ctx, BuildOptions{ArchiveDir: dir, FinalName: filepath.Base(tgz), SnapshotDBPath: dbfile, SettingsFiles: map[string]string{"homesim/forwarders.json": settings}}); err != nil {
		t.Fatal(err)
	}
	key := path("key")
	encrypted := path("private.age")
	data := path("restored")
	var output bytes.Buffer
	run := func(want int, args ...string) {
		t.Helper()
		output.Reset()
		if status := RunMigration(ctx, args, &output); status != want {
			t.Fatalf("status = %d, want %d: %s", status, want, output.String())
		}
		for _, secret := range []string{dir, "fake-do-not-print", "private-host", "hello historical sms", "missing-audio.ogg"} {
			if strings.Contains(output.String(), secret) {
				t.Fatal("private log")
			}
		}
	}
	run(0, "key", "-out", key)
	run(1, "key", "-out", key)
	run(0, "seal", "-key-file", key, "-in", dir, "-out", encrypted)
	run(1, "seal", "-key-file", key, "-in", dir, "-out", encrypted)
	raw, err := os.ReadFile(encrypted)
	if err != nil || !bytes.HasPrefix(raw, []byte("age-encryption.org/v1")) {
		t.Fatal("expected age ciphertext")
	}
	if info, err := os.Stat(encrypted); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("archive permissions")
	}
	run(0, "drill", "-key-file", key, "-in", encrypted, "-work", dir)
	var report struct {
		Verified bool
		Counts   Counts
	}
	if err = json.Unmarshal(output.Bytes(), &report); err != nil || !report.Verified || report.Counts.MissingRecordingFiles != 2 || report.Counts.Messages != 1 {
		t.Fatal(output.String())
	}
	run(2, "restore", "-key-file", key, "-in", encrypted, "-out", data)
	run(1, "restore", "-source-offline", "-key-file", key, "-in", encrypted, "-out", dir)
	run(0, "restore", "-source-offline", "-key-file", key, "-in", encrypted, "-out", data)
	run(1, "restore", "-source-offline", "-key-file", key, "-in", encrypted, "-out", data)
	restored, err := os.ReadFile(filepath.Join(data, "homesim", "forwarders.json"))
	if err != nil || !bytes.Contains(restored, []byte(`"enabled":false`)) || !bytes.Contains(restored, []byte("fake-do-not-print")) {
		t.Fatalf("channels not paused: %v", err)
	}
	for file, want := range map[string]int{dbfile: 1, filepath.Join(data, DatabaseEntryName): 0} {
		db, err = sql.Open("sqlite", file)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		for _, q := range []string{"modemdeck_auth_sessions", "modemdeck_ios_pairing_credentials", "modemdeck_direct_settings", "modemdeck_direct_peers", "nassimhub_nodes WHERE pair_state='paired' OR certificate IS NOT NULL", "modemdeck_telegram_units WHERE enabled OR length(bot_token_ciphertext)>0"} {
			var count int
			if err = db.QueryRow("SELECT count(*) FROM " + q).Scan(&count); err != nil || count != want {
				t.Fatalf("%s: %d, expected %d, %v", q, count, want, err)
			}
		}
		var sms string
		if err = db.QueryRow("SELECT content FROM sms WHERE id=1").Scan(&sms); err != nil || sms != "hello historical sms" {
			t.Fatal("sms lost")
		}
		var reminders int
		if err = db.QueryRow("SELECT count(*) FROM communication_followups WHERE sms_id=1 AND revision=1").Scan(&reminders); err != nil || reminders != 1 {
			t.Fatalf("reminder lost: %v", err)
		}
		if want == 0 {
			if _, err = db.Exec("UPDATE sms SET deleted_at=CURRENT_TIMESTAMP WHERE id=1"); err != nil {
				t.Fatal(err)
			}
			if err = db.QueryRow("SELECT count(*) FROM communication_followups").Scan(&reminders); err != nil || reminders != 0 {
				t.Fatalf("restored reminder cleanup missing: %v", err)
			}
		}
	}
	bad := path("bad")
	run(0, "key", "-out", bad)
	run(1, "restore", "-source-offline", "-key-file", bad, "-in", encrypted, "-out", path("wrong-key"))
	raw[len(raw)-1] ^= 1
	if err = os.WriteFile(encrypted, raw, 0600); err != nil {
		t.Fatal(err)
	}
	run(1, "restore", "-source-offline", "-key-file", key, "-in", encrypted, "-out", path("tampered"))
	for _, name := range []string{"wrong-key", "tampered"} {
		if _, err = os.Lstat(path(name)); !os.IsNotExist(err) {
			t.Fatal("unexpected promotion")
		}
	}
	if paths, _ := filepath.Glob(path(".hub-migrate-*")); len(paths) != 0 {
		t.Fatal("plaintext staging leaked")
	}
}

func TestMigrationRejectsUnsafeInputs(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte("fake recovery material for test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := migrationSecret(key); err == nil {
		t.Fatal("public key accepted")
	}
	if err := os.Symlink(key, key+".link"); err != nil {
		t.Fatal(err)
	}
	if _, err := migrationSecret(key + ".link"); err == nil {
		t.Fatal("link accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "hub-ops.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareSettings(dir); !errors.Is(err, ErrCorruptArchive) {
		t.Fatal("broken settings accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := publish(ctx, key, key+".other"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled operation published")
	}
}
