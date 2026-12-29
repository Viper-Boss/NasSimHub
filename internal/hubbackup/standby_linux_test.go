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
	"time"
)

func TestStandbyEncryptedRoundtrip(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	path := func(name string) string { return filepath.Join(root, name) }
	share, vault, work := path("source"), path("destination"), path("temp")
	for _, d := range []string{share, vault, work} {
		if e := os.Mkdir(d, 0700); e != nil {
			t.Fatal(e)
		}
	}
	key := path("offline.key")
	if _, e := (migration{action: "key", output: key}).run(ctx); e != nil {
		t.Fatal(e)
	}
	secret, e := migrationSecret(key)
	if e != nil {
		t.Fatal(e)
	}
	dbpath := path("snapshot.db")
	createSampleDB(t, dbpath)
	db, e := sql.Open("sqlite", dbpath)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(`INSERT INTO modemdeck_hardware_commands(request_id,operation,payload_digest,status) VALUES('sample','send',zeroblob(32),'pending')`); e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	settings := path("settings")
	audio := path("sample.ogg")
	if e = os.WriteFile(settings, []byte(`{"enabled":true,"destination":"do-not-copy"}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(audio, testOpusFile(), 0600); e != nil {
		t.Fatal(e)
	}
	build := func(name string, when time.Time) string {
		t.Helper()
		options := BuildOptions{ArchiveDir: root, SnapshotDBPath: dbpath, FinalName: name + ".tgz", Now: func() time.Time { return when }, SettingsFiles: map[string]string{"homesim/forwarders.json": settings}, IncludesRecordings: true, RecordingFiles: map[string]string{"recordings/2026/call-1.ogg": audio}}
		result, e := BuildAndVerify(ctx, options)
		if e != nil {
			t.Fatal(e)
		}
		if e = sealArchive(ctx, result.ArchivePath, path(name+".age"), secret); e != nil {
			t.Fatal(e)
		}
		return path(name + ".age")
	}
	run := func(want int, dir string, flags ...string) standbyStats {
		t.Helper()
		var out bytes.Buffer
		code := RunStandby(ctx, append(flags, "-vault", dir, "-work", work, "-key-file", key), &out)
		if code != want {
			t.Fatalf("action %s got %d want %d: %s", flags[0], code, want, out.String())
		}
		for _, sensitive := range []string{root, secret, "hello historical sms", "do-not-copy", "sample.ogg", "Test Contact"} {
			if strings.Contains(out.String(), sensitive) {
				t.Fatal("sensitive output")
			}
		}
		var stats standbyStats
		if code == 0 && json.Unmarshal(out.Bytes(), &stats) != nil {
			t.Fatal("invalid report")
		}
		return stats
	}
	now := time.Date(2026, 2, 3, 10, 0, 0, 0, time.UTC)
	first := run(0, share, "export", "-parent", "none", "-in", build("a", now))
	if first.Copied < 4 || !first.Verified || first.Counts.RecordingFilesIncluded != 1 || first.Counts.MissingRecordingFiles != 1 {
		t.Fatalf("bad report %+v", first)
	}
	for _, dir := range []string{share, vault} {
		entries, _ := os.ReadDir(dir)
		for _, item := range entries {
			if !standbyID.MatchString(item.Name()) {
				t.Fatal("unexpected metadata")
			}
			data, err := os.ReadFile(filepath.Join(dir, item.Name()))
			if err != nil || bytes.Contains(data, []byte("hello historical sms")) || bytes.Contains(data, []byte("do-not-copy")) {
				t.Fatal("plaintext in vault")
			}
		}
	}
	pulled := run(0, vault, "pull", "-share", share, "-id", first.ID)
	if pulled.Copied != first.Copied || pulled.Verified {
		t.Fatal("transport confused with data validation")
	}
	if head, _ := readStandbyHead(vault); head != "none" {
		t.Fatal("auto-adopted")
	}
	preview := run(0, vault, "preview", "-id", first.ID)
	if !preview.Verified || preview.Relation != "next" || preview.Counts.Contacts != 1 || preview.Counts.Messages != 1 || preview.Counts.Calls != 1 {
		t.Fatal("offline preview failed")
	}
	if head, _ := readStandbyHead(vault); head != "none" {
		t.Fatal("preview changed pointer")
	}
	run(0, vault, "accept", "-id", first.ID, "-expect", "none")
	second := run(0, share, "export", "-in", build("b", now.Add(time.Hour)), "-parent", first.ID)
	if second.Reused < 3 || second.Copied != 1 {
		t.Fatalf("changed manifest only, got %+v", second)
	}
	delta := run(0, vault, "pull", "-id", second.ID, "-share", share)
	if delta.Reused < 3 || delta.Copied != 1 {
		t.Fatalf("expected incremental transfer %+v", delta)
	}
	run(1, vault, "accept", "-id", second.ID, "-expect", "none")
	run(0, vault, "accept", "-id", second.ID, "-expect", first.ID)
	run(1, vault, "accept", "-id", first.ID, "-expect", second.ID, "-resolve-newer-branch")
	if head, _ := readStandbyHead(vault); head != second.ID {
		t.Fatal("replayed old snapshot")
	}
	packaged := filepath.Join(work, "staged.age")
	run(0, vault, "package", "-id", second.ID, "-out", packaged)
	target := path("isolated")
	if _, e = (migration{action: "restore", input: packaged, output: target, key: key, offline: true}).run(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(target, "homesim", "forwarders.json")); !os.IsNotExist(e) {
		t.Fatal("forwarders restored")
	}
	if data, e := os.ReadFile(filepath.Join(target, "recordings/2026/call-1.ogg")); e != nil || !bytes.Equal(data, testOpusFile()) {
		t.Fatal("audio changed")
	}
	for _, tc := range []struct{ path, want string }{{dbpath, "pending"}, {filepath.Join(target, DatabaseEntryName), "indeterminate"}} {
		db, e := sql.Open("sqlite", tc.path)
		if e != nil {
			t.Fatal(e)
		}
		var got string
		if e = db.QueryRow("SELECT status FROM modemdeck_hardware_commands WHERE request_id='sample'").Scan(&got); e != nil || got != tc.want {
			t.Fatal("command replay risk", got, e)
		}
		db.Close()
	}
	if files, e := os.ReadDir(work); e != nil || len(files) != 1 || files[0].Name() != "staged.age" {
		t.Fatal("temporary plaintext remained")
	}
}

func TestStandbyInterruptedTransferAndCorruptObject(t *testing.T) {
	share, vault := t.TempDir(), t.TempDir()
	ctx := t.Context()
	one, two := []byte("first encrypted test object"), []byte("second encrypted test object")
	a, b := objectID(one), objectID(two)
	if e := storeObject(ctx, share, a, one); e != nil {
		t.Fatal(e)
	}
	in := standbyIndex{Entries: []standbyEntry{{Blocks: []standbyBlock{{Object: a}, {Object: b}}}}}
	var stats standbyStats
	if e := pullStandby(ctx, share, vault, in, &stats); e == nil || stats.Copied != 1 {
		t.Fatal("missing block accepted")
	}
	if e := storeObject(ctx, share, b, two); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(share, a)); e != nil {
		t.Fatal(e)
	}
	stats = standbyStats{}
	if e := pullStandby(ctx, share, vault, in, &stats); e != nil || stats.Copied != 1 || stats.Reused != 1 {
		t.Fatal("did not resume", e)
	}
	if e := os.WriteFile(filepath.Join(vault, b), one, 0600); e != nil {
		t.Fatal(e)
	}
	stats = standbyStats{}
	if e := pullStandby(ctx, share, vault, in, &stats); e != nil || stats.Copied != 1 || stats.Reused != 1 {
		t.Fatal("corruption not repaired")
	}
	if e := os.WriteFile(filepath.Join(share, b), one, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(vault, b)); e != nil {
		t.Fatal(e)
	}
	if e := pullStandby(ctx, share, vault, in, &stats); !errors.Is(e, ErrChecksumMismatch) {
		t.Fatal("accepted changed source")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if e := setStandbyHead(cancelCtx, vault, "none", a); !errors.Is(e, context.Canceled) {
		t.Fatal("cancel published")
	}
	if e := os.Symlink(filepath.Join(vault, a), filepath.Join(vault, b)); e != nil {
		t.Fatal(e)
	}
	if e := storeObject(ctx, vault, b, two); e == nil {
		t.Fatal("wrote through link")
	}
	if e := setStandbyHead(ctx, vault, "none", a); e != nil {
		t.Fatal(e)
	}
	if e := setStandbyHead(ctx, vault, "none", b); !errors.Is(e, errStandbyConflict) {
		t.Fatal("stale CAS")
	}
	if e := setStandbyHead(ctx, vault, a, "../bad"); e == nil {
		t.Fatal("invalid ID")
	}
}

func TestStandbyRequiresNewerExplicitBranch(t *testing.T) {
	previous := standbyIndex{Created: time.Now()}
	next := standbyIndex{Created: previous.Created.Add(time.Second), Parent: "other"}
	stats := standbyStats{Current: "active", Relation: standbyRelation("active", "new", previous, next)}
	options := standbyOptions{expect: "active"}
	if stats.Relation != "branch" || options.acceptable(stats) {
		t.Fatal("silent branch replacement")
	}
	options.resolve = true
	if !options.acceptable(stats) {
		t.Fatal("explicit resolution blocked")
	}
	for _, relation := range []string{"current", "stale"} {
		stats.Relation = relation
		if options.acceptable(stats) {
			t.Fatal("replayed snapshot")
		}
	}
	if e := validateStandbyIndex(standbyIndex{Version: standbyFormat, Key: make([]byte, 32), Parent: "none", Created: time.Now(), Entries: []standbyEntry{{Name: ManifestEntryName}, {Name: "../unsafe"}}}); e == nil {
		t.Fatal("accepted traversal")
	}
	if code := RunStandby(t.Context(), []string{"restore", "-source-offline"}, &bytes.Buffer{}); code != 2 {
		t.Fatal("unexpected live restore")
	}
}
