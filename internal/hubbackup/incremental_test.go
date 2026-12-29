package hubbackup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestIncrementalSnapshotReuseRotationAndIsolation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "source.db")
	createSampleDB(t, db)
	cfg := filepath.Join(dir, "config.json")
	audio := filepath.Join(dir, "test.ogg")
	if err := os.WriteFile(cfg, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(audio, testOpusFile(), 0600); err != nil {
		t.Fatal(err)
	}
	const recording = "recordings/2026/call-1.ogg"
	opts := BuildOptions{Incremental: true, ArchiveDir: dir, SnapshotDBPath: db, FinalName: "first.inc",
		SettingsFiles: map[string]string{"homesim/forwarders.json": cfg}, RecordingFiles: map[string]string{recording: audio}, IncludesRecordings: true}
	first, err := BuildAndVerify(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.PreviousSnapshot = first.ArchivePath
	opts.FinalName = "second.inc"
	if err = os.WriteFile(cfg, []byte(`{"rev":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := BuildAndVerify(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Manifest.ReusedFiles != 2 || second.Manifest.Counts.MissingRecordingFiles != 1 {
		t.Fatal(second.Manifest)
	}
	audioKey := second.Manifest.SHA256[recording]
	old, err := os.Stat(filepath.Join(first.ArchivePath, audioKey))
	if err != nil {
		t.Fatal(err)
	}
	cur, err := os.Stat(filepath.Join(second.ArchivePath, audioKey))
	if err != nil {
		t.Fatal(err)
	}
	live, err := os.Stat(audio)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(old, cur) || os.SameFile(cur, live) {
		t.Fatal("expected cross-snapshot reuse only")
	}
	if err = RemoveSnapshot(first.ArchivePath); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	result, err := RestoreDrill(ctx, second.ArchivePath, target)
	if err != nil || !result.Verified || !result.RecordingIndexQueryable || result.StructuralAudioFiles != 1 || result.Counts.Messages != 1 {
		t.Fatal(err, result)
	}
	if err = os.WriteFile(filepath.Join(target, DatabaseEntryName), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyArchive(ctx, second.ArchivePath); err != nil {
		t.Fatal("drill mutated backup", err)
	}
	if _, err = VerifyArchiveWithSpace(ctx, second.ArchivePath, func(string, int64) bool { return false }); !errors.Is(err, ErrInsufficientSpace) {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(second.ArchivePath, "unrelated"), []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(RemoveSnapshot(second.ArchivePath), ErrUnsafeArchiveEntry) {
		t.Fatal("pruning accepted unrelated content")
	}
	damaged := testOpusFile()
	damaged[len(damaged)-1] ^= 1
	if err = os.WriteFile(filepath.Join(second.ArchivePath, audioKey), damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyArchive(ctx, second.ArchivePath); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatal("damaged audio accepted", err)
	}
	opts.PreviousSnapshot = second.ArchivePath
	opts.FinalName = "third.inc"
	repaired, err := BuildAndVerify(ctx, opts)
	if err != nil || repaired.Manifest.ReusedFiles != 2 {
		t.Fatal("reused a corrupt object", err)
	}
	if err = os.Remove(filepath.Join(repaired.ArchivePath, audioKey)); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(audio, filepath.Join(repaired.ArchivePath, audioKey)); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyArchive(ctx, repaired.ArchivePath); !errors.Is(err, ErrUnsafeArchiveEntry) {
		t.Fatal("symlink accepted", err)
	}
}
