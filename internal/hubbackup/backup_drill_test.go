package hubbackup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func createSampleDB(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schemaBytes, err := os.ReadFile("../platform/database/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaBytes) + `
	INSERT INTO contacts (id,display_name) VALUES ('c1','Test Contact');
	INSERT INTO sms (id,content) VALUES (1,'hello historical sms');
	INSERT INTO call_history (id,remote_number) VALUES ('call-1','+15550001234');
	INSERT INTO modemdeck_call_recordings (id,call_id,segment_index,relative_path,status) VALUES
	('rec-1','call-1',1,'2026/call-1.ogg','ready'),
	('rec-2','call-1',2,'2026/missing-audio.ogg','ready'),
	('rec-3','call-1',3,'2026/pending.ogg','recording');
	INSERT INTO modemdeck_auth_sessions (session_token_digest,csrf_token_digest,created_at_unix,last_seen_at_unix)
	VALUES (zeroblob(32),zeroblob(32),1,1);
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
}

func TestBuildVerifyAndRestoreDrillDistinguishesMissingRecordings(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "snapshot.db")
	createSampleDB(t, dbPath)

	settingsPath := filepath.Join(root, "forwarders.json")
	if err := os.WriteFile(settingsPath, []byte(`{"revision":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	recDir := filepath.Join(root, "recordings", "2026")
	if err := os.MkdirAll(recDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oggPath := filepath.Join(recDir, "call-1.ogg")
	if err := os.WriteFile(oggPath, testOpusFile(), 0o600); err != nil {
		t.Fatal(err)
	}

	archiveDir := filepath.Join(root, "backups")
	res, err := BuildAndVerify(ctx, BuildOptions{
		ArchiveDir:         archiveDir,
		FinalName:          "hub-20261221-120000-000000001.tgz",
		SnapshotDBPath:     dbPath,
		SettingsFiles:      map[string]string{"homesim/forwarders.json": settingsPath},
		RecordingFiles:     map[string]string{"recordings/2026/call-1.ogg": oggPath},
		IncludesRecordings: true,
		AppVersion:         "v1.0.14",
		Now:                func() time.Time { return time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("BuildAndVerify: %v", err)
	}

	drillDir := filepath.Join(root, "drill")
	report, err := RestoreDrill(ctx, res.ArchivePath, drillDir)
	if err != nil {
		t.Fatalf("RestoreDrill: %v", err)
	}
	if !report.Verified || report.SQLiteIntegrity != "ok" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if !report.ContactsQueryable || !report.MessagesQueryable || !report.CallsQueryable {
		t.Fatalf("expected core tables queryable: %+v", report)
	}
	if report.Counts.Contacts != 1 || report.Counts.Messages != 1 || report.Counts.Calls != 1 {
		t.Fatalf("unexpected counts: %+v", report.Counts)
	}
	if report.Counts.RecordingIndexCount != 2 || report.Counts.RecordingFilesIncluded != 1 || report.Counts.MissingRecordingFiles != 1 {
		t.Fatalf("expected 2 index / 1 included / 1 missing, got %+v", report.Counts)
	}
	if report.StructuralAudioFiles != 1 || len(report.MissingRecordings) != 1 || report.MissingRecordings[0] != "2026/missing-audio.ogg" {
		t.Fatalf("unexpected audio report: %+v", report)
	}
	if len(report.Warnings) == 0 || len(report.ReauthorizationRequired) == 0 {
		t.Fatalf("expected missing-audio warning and reauthorization list: %+v", report)
	}

	// Verify restored SQLite DB actually returns contact and SMS rows.
	restoredDB, err := sql.Open("sqlite", filepath.Join(drillDir, DatabaseEntryName))
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	var contact, sms string
	if err := restoredDB.QueryRow("SELECT display_name FROM contacts WHERE id='c1'").Scan(&contact); err != nil || contact != "Test Contact" {
		t.Fatalf("restored contact = %q, err = %v", contact, err)
	}
	if err := restoredDB.QueryRow("SELECT content FROM sms WHERE id=1").Scan(&sms); err != nil || sms != "hello historical sms" {
		t.Fatalf("restored sms = %q, err = %v", sms, err)
	}
}

func TestNegativeBackupCasesPreservePreviousBackup(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "snapshot.db")
	createSampleDB(t, dbPath)
	archiveDir := filepath.Join(root, "backups")

	// Create valid baseline archive first.
	baseline, err := BuildAndVerify(ctx, BuildOptions{
		ArchiveDir:     archiveDir,
		FinalName:      "hub-20261221-120000-000000001.tgz",
		SnapshotDBPath: dbPath,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Insufficient disk space must fail cleanly and retain baseline.
	if _, err := BuildAndVerify(ctx, BuildOptions{
		ArchiveDir:     archiveDir,
		FinalName:      "hub-20261221-120001-000000002.tgz",
		SnapshotDBPath: dbPath,
		SpaceCheck:     func(string, int64) bool { return false },
	}); !errors.Is(err, ErrInsufficientSpace) {
		t.Fatalf("expected ErrInsufficientSpace, got %v", err)
	}
	if _, err := os.Stat(baseline.ArchivePath); err != nil {
		t.Fatalf("baseline archive was lost after space error: %v", err)
	}

	// 2. Corrupt gzip archive must be rejected.
	corruptPath := filepath.Join(root, "corrupt.tgz")
	_ = os.WriteFile(corruptPath, []byte("not a valid gzip"), 0o600)
	if _, err := VerifyArchive(ctx, corruptPath); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive, got %v", err)
	}

	// 3. Incompatible format version must be rejected.
	incompatPath := filepath.Join(root, "incompatible.tgz")
	writeCustomArchive(t, incompatPath, map[string][]byte{
		ManifestEntryName: mustJSON(t, Manifest{FormatVersion: 99, MinSupportedVersion: 99, SHA256: map[string]string{}}),
	})
	if _, err := VerifyArchive(ctx, incompatPath); !errors.Is(err, ErrIncompatibleVersion) {
		t.Fatalf("expected ErrIncompatibleVersion, got %v", err)
	}

	// 4. Tampered SHA-256 checksum must be rejected.
	tamperedPath := filepath.Join(root, "tampered.tgz")
	writeCustomArchive(t, tamperedPath, map[string][]byte{
		ManifestEntryName: mustJSON(t, Manifest{
			FormatVersion:       1,
			MinSupportedVersion: 1,
			SHA256:              map[string]string{DatabaseEntryName: "0000000000000000000000000000000000000000000000000000000000000000"},
		}),
		DatabaseEntryName: []byte("tampered"),
	})
	if _, err := VerifyArchive(ctx, tamperedPath); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeCustomArchive(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	if _, ok := files[ManifestEntryName]; ok {
		names = append(names, ManifestEntryName)
	}
	for name := range files {
		if name != ManifestEntryName {
			names = append(names, name)
		}
	}
	for _, name := range names {
		body := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(tw, bytes.NewReader(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

func testOpusFile() []byte {
	head := append([]byte("OpusHead"), []byte{1, 1, 0, 0, 0x80, 0xbb, 0, 0, 0, 0, 0}...)
	tags := append([]byte("OpusTags"), make([]byte, 8)...)
	packets := [][]byte{head, tags, {0xf8, 0xff, 0xfe}}
	var file []byte
	for i, packet := range packets {
		page := make([]byte, 28+len(packet))
		copy(page, "OggS")
		if i == 0 {
			page[5] = 2
		}
		if i == 2 {
			page[5] = 4
			binary.LittleEndian.PutUint64(page[6:14], 960)
		}
		binary.LittleEndian.PutUint32(page[14:18], 17)
		binary.LittleEndian.PutUint32(page[18:22], uint32(i))
		page[26], page[27] = 1, byte(len(packet))
		copy(page[28:], packet)
		var crc uint32
		for _, x := range page {
			crc = crc<<8 ^ oggTable[byte(crc>>24)^x]
		}
		binary.LittleEndian.PutUint32(page[22:26], crc)
		file = append(file, page...)
	}
	return file
}

func TestLegacyAndUncoveredArchive(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "sample.db")
	createSampleDB(t, dbPath)
	if err := ClearBrowserSessions(ctx, dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var sessions int
	err = db.QueryRow("SELECT COUNT(*) FROM modemdeck_auth_sessions").Scan(&sessions)
	db.Close()
	if err != nil || sessions != 0 {
		t.Fatalf("snapshot session clear failed: %d %v", sessions, err)
	}
	body, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, "legacy.tgz")
	writeCustomArchive(t, legacy, map[string][]byte{DatabaseEntryName: body})
	report, err := VerifyArchive(ctx, legacy)
	if err != nil || report.Verified || !report.ContactsQueryable || len(report.Warnings) == 0 {
		t.Fatalf("legacy verification: %+v %v", report, err)
	}
	digest, err := fileSHA256(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	m := Manifest{FormatVersion: 1, MinSupportedVersion: 1, SHA256: map[string]string{DatabaseEntryName: digest}}
	uncovered := filepath.Join(root, "uncovered.tgz")
	writeCustomArchive(t, uncovered, map[string][]byte{ManifestEntryName: mustJSON(t, m), DatabaseEntryName: body, "homesim/bark.json": []byte("{}")})
	if _, err := VerifyArchive(ctx, uncovered); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("uncovered file accepted: %v", err)
	}
	corrupt := filepath.Join(root, "corrupt-trailer.tgz")
	writeCustomArchive(t, corrupt, map[string][]byte{ManifestEntryName: mustJSON(t, m), DatabaseEntryName: body})
	raw, err := os.ReadFile(corrupt)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-8] ^= 1
	if err := os.WriteFile(corrupt, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyArchive(ctx, corrupt); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("bad gzip trailer accepted: %v", err)
	}
}

func TestAudioContainerChecksRejectBareMagicAndTruncation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sample.ogg")
	valid := testOpusFile()
	for i, item := range [][]byte{valid, []byte("OggS"), valid[:len(valid)-1], append(bytes.Clone(valid), 1)} {
		if err := os.WriteFile(file, item, 0600); err != nil {
			t.Fatal(err)
		}
		if got := isReadableOgg(file); got != (i == 0) {
			t.Fatalf("audio case %d: %v", i, got)
		}
	}
}
