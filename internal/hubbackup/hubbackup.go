// SPDX-License-Identifier: AGPL-3.0-only
// Package hubbackup builds, verifies, and restore-drills NasSimHub backup
// archives using consistent SQLite snapshots, per-file SHA-256 checksums,
// explicit recording-index vs. audio-file accounting, and isolated temp-dir
// integrity checks.
package hubbackup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	// CurrentFormatVersion is the archive manifest format written by this build.
	CurrentFormatVersion = 1
	// MinSupportedFormatVersion is the oldest manifest format accepted by restore.
	MinSupportedFormatVersion = 1
	ManifestEntryName         = "manifest.json"
	DatabaseEntryName         = "modemdeck.db"
)

var (
	ErrInsufficientSpace   = errors.New("insufficient backup disk space")
	ErrCorruptArchive      = errors.New("corrupt backup archive")
	ErrIncompatibleVersion = errors.New("incompatible backup format version")
	ErrChecksumMismatch    = errors.New("backup checksum mismatch")
	ErrUnsafeArchiveEntry  = errors.New("unsafe archive entry path")
)

// DefaultReauthorizationItems lists auth/pairing material that requires
// re-authorization or explicit key transfer after restoring onto a new NAS.
func DefaultReauthorizationItems() []string {
	return []string{
		"管理员登录会话与浏览器 Cookie（需重新登录）",
		"iOS/移动端配对凭据（若未迁移 secretbox 主密钥，需重新扫码配对）",
		"RustSimHub 棒子蓝牙/LAN 配对凭据（若未迁移主密钥，需在设备侧重新授权配对）",
		"Telegram Bot Token 与推送密钥（若未迁移主密钥，需在设置页重新填写）",
		"NKN 钱包 / DHT 节点私钥（独立加密文件，未纳入通用通信备份时需单独迁移）",
	}
}

// Counts records both DB index counts and actual archived file counts.
type Counts struct {
	Contacts               int64 `json:"contacts"`
	Messages               int64 `json:"messages"`
	Calls                  int64 `json:"calls"`
	RecordingIndexCount    int64 `json:"recording_index_count"`
	RecordingFilesIncluded int64 `json:"recording_files_included"`
	MissingRecordingFiles  int64 `json:"missing_recording_files"`
	SettingsFiles          int64 `json:"settings_files"`
}

// Manifest is stored at manifest.json inside every hub backup archive.
type Manifest struct {
	FormatVersion           int               `json:"format_version"`
	MinSupportedVersion     int               `json:"min_supported_version"`
	AppVersion              string            `json:"app_version,omitempty"`
	CreatedAt               string            `json:"created_at"`
	IncludesRecordings      bool              `json:"includes_recordings"`
	Counts                  Counts            `json:"counts"`
	MissingRecordings       []string          `json:"missing_recordings,omitempty"`
	SHA256                  map[string]string `json:"sha256"`
	ReauthorizationRequired []string          `json:"reauthorization_required"`
}

// BuildOptions controls a single atomic backup archive creation.
type BuildOptions struct {
	ArchiveDir         string
	FinalName          string
	SnapshotDBPath     string
	SettingsFiles      map[string]string // archive entry -> absolute source path
	RecordingFiles     map[string]string // archive entry (recordings/...) -> absolute source path
	IncludesRecordings bool
	AppVersion         string
	Now                func() time.Time
	SpaceCheck         func(dir string, requiredBytes int64) bool
}

// BuildResult summarizes a verified backup promoted to its final path.
type BuildResult struct {
	ArchivePath string
	Size        int64
	Manifest    Manifest
}

// DrillReport summarizes an isolated temporary-directory restore drill.
type DrillReport struct {
	Verified                bool     `json:"verified"`
	FormatVersion           int      `json:"format_version"`
	CreatedAt               string   `json:"created_at"`
	SQLiteIntegrity         string   `json:"sqlite_integrity"`
	Counts                  Counts   `json:"counts"`
	MissingRecordings       []string `json:"missing_recordings,omitempty"`
	PlayableAudioFiles      int64    `json:"playable_audio_files"`
	UnreadableAudioFiles    []string `json:"unreadable_audio_files,omitempty"`
	ContactsQueryable       bool     `json:"contacts_queryable"`
	MessagesQueryable       bool     `json:"messages_queryable"`
	CallsQueryable          bool     `json:"calls_queryable"`
	ReauthorizationRequired []string `json:"reauthorization_required"`
	Warnings                []string `json:"warnings,omitempty"`
}

// BuildAndVerify creates a temporary archive containing manifest.json, the
// consistent SQLite snapshot, settings JSONs, and optional .ogg recordings.
// It runs full verification before atomically renaming to the final path.
func BuildAndVerify(ctx context.Context, opts BuildOptions) (BuildResult, error) {
	if opts.ArchiveDir == "" || opts.FinalName == "" || opts.SnapshotDBPath == "" {
		return BuildResult{}, errors.New("backup options require archive dir, final name, and snapshot path")
	}
	if err := os.MkdirAll(opts.ArchiveDir, 0o700); err != nil {
		return BuildResult{}, err
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	tmpDir, err := os.MkdirTemp(opts.ArchiveDir, ".verify-")
	if err != nil {
		return BuildResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	entries := make(map[string]string, len(opts.SettingsFiles)+len(opts.RecordingFiles)+1)
	var totalBytes int64
	addEntry := func(entryName, srcPath string) error {
		clean := filepath.ToSlash(filepath.Clean(entryName))
		if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || clean == ".." {
			return ErrUnsafeArchiveEntry
		}
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("backup source %s is not a regular file", clean)
		}
		totalBytes += info.Size()
		entries[clean] = srcPath
		return nil
	}
	if err := addEntry(DatabaseEntryName, opts.SnapshotDBPath); err != nil {
		return BuildResult{}, err
	}
	for name, path := range opts.SettingsFiles {
		if err := addEntry(name, path); err != nil {
			return BuildResult{}, err
		}
	}
	for name, path := range opts.RecordingFiles {
		if err := addEntry(name, path); err != nil {
			return BuildResult{}, err
		}
	}

	if opts.SpaceCheck != nil && !opts.SpaceCheck(opts.ArchiveDir, totalBytes+16<<20) {
		return BuildResult{}, ErrInsufficientSpace
	}

	counts, missing, err := inspectDatabaseCounts(ctx, opts.SnapshotDBPath, opts.RecordingFiles)
	if err != nil {
		return BuildResult{}, err
	}
	counts.SettingsFiles = int64(len(opts.SettingsFiles))
	counts.RecordingFilesIncluded = int64(len(opts.RecordingFiles))

	checksums := make(map[string]string, len(entries))
	for name, src := range entries {
		sum, err := fileSHA256(src)
		if err != nil {
			return BuildResult{}, err
		}
		checksums[name] = sum
	}

	manifest := Manifest{
		FormatVersion:           CurrentFormatVersion,
		MinSupportedVersion:     MinSupportedFormatVersion,
		AppVersion:              opts.AppVersion,
		CreatedAt:               opts.Now().UTC().Format(time.RFC3339),
		IncludesRecordings:      opts.IncludesRecordings,
		Counts:                  counts,
		MissingRecordings:       missing,
		SHA256:                  checksums,
		ReauthorizationRequired: DefaultReauthorizationItems(),
	}
	manifestRaw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BuildResult{}, err
	}

	tmpArchive := filepath.Join(tmpDir, "archive.tgz")
	file, err := os.OpenFile(tmpArchive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return BuildResult{}, err
	}
	gz, _ := gzip.NewWriterLevel(file, gzip.BestSpeed)
	tw := tar.NewWriter(gz)

	if err := tw.WriteHeader(&tar.Header{
		Name:    ManifestEntryName,
		Mode:    0o600,
		Size:    int64(len(manifestRaw)),
		ModTime: opts.Now().UTC(),
	}); err != nil {
		_ = file.Close()
		return BuildResult{}, err
	}
	if _, err := tw.Write(manifestRaw); err != nil {
		_ = file.Close()
		return BuildResult{}, err
	}
	for name, src := range entries {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return BuildResult{}, err
		}
		if err := writeArchiveFile(ctx, tw, name, src); err != nil {
			_ = file.Close()
			return BuildResult{}, err
		}
	}
	if err := tw.Close(); err != nil {
		_ = file.Close()
		return BuildResult{}, err
	}
	if err := gz.Close(); err != nil {
		_ = file.Close()
		return BuildResult{}, err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return BuildResult{}, err
	}
	if err := file.Close(); err != nil {
		return BuildResult{}, err
	}

	// Verify the temporary archive completely before promoting it.
	if _, err := VerifyArchive(ctx, tmpArchive); err != nil {
		return BuildResult{}, err
	}
	info, err := os.Stat(tmpArchive)
	if err != nil {
		return BuildResult{}, err
	}
	finalPath := filepath.Join(opts.ArchiveDir, opts.FinalName)
	if err := os.Rename(tmpArchive, finalPath); err != nil {
		return BuildResult{}, err
	}
	return BuildResult{ArchivePath: finalPath, Size: info.Size(), Manifest: manifest}, nil
}

func writeArchiveFile(ctx context.Context, tw *tar.Writer, name, srcPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrUnsafeArchiveEntry
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:    name,
		Mode:    0o600,
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}); err != nil {
		return err
	}
	for remaining := info.Size(); remaining > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(tw, f, min(remaining, 4<<20))
		if err != nil {
			return err
		}
		remaining -= n
	}
	return nil
}

// VerifyArchive performs an isolated read-only integrity drill in a temp dir.
func VerifyArchive(ctx context.Context, archivePath string) (DrillReport, error) {
	tmpDir, err := os.MkdirTemp("", "nassimhub-backup-verify-*")
	if err != nil {
		return DrillReport{}, err
	}
	defer os.RemoveAll(tmpDir)
	return RestoreDrill(ctx, archivePath, tmpDir)
}

// ReadManifest reads only manifest.json from an archive without extracting DB/audio.
func ReadManifest(archivePath string) (Manifest, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return Manifest{}, fmt.Errorf("%w: missing manifest.json", ErrCorruptArchive)
		}
		if err != nil {
			return Manifest{}, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
		}
		if hdr.Name == ManifestEntryName {
			if hdr.Size <= 0 || hdr.Size > 8<<20 {
				return Manifest{}, fmt.Errorf("%w: invalid manifest size", ErrCorruptArchive)
			}
			var m Manifest
			if err := json.NewDecoder(io.LimitReader(tr, hdr.Size)).Decode(&m); err != nil {
				return Manifest{}, fmt.Errorf("%w: invalid manifest JSON", ErrCorruptArchive)
			}
			return m, nil
		}
	}
}

// RestoreDrill extracts archivePath into targetDir, verifies manifest version
// compatibility, SHA-256 checksums, SQLite integrity, queryable tables, and
// Ogg audio readability.
func RestoreDrill(ctx context.Context, archivePath, targetDir string) (DrillReport, error) {
	report := DrillReport{
		ReauthorizationRequired: DefaultReauthorizationItems(),
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return report, err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return report, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return report, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var manifest *Manifest
	extracted := map[string]string{}
	baseClean := filepath.Clean(targetDir)

	for {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return report, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return report, fmt.Errorf("%w: non-regular entry %q", ErrUnsafeArchiveEntry, hdr.Name)
		}
		rel := filepath.Clean(filepath.FromSlash(hdr.Name))
		if filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return report, fmt.Errorf("%w: %q", ErrUnsafeArchiveEntry, hdr.Name)
		}
		dst := filepath.Join(baseClean, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return report, err
		}
		if hdr.Name == ManifestEntryName {
			raw, err := io.ReadAll(io.LimitReader(tr, 8<<20+1))
			if err != nil || len(raw) > 8<<20 {
				return report, fmt.Errorf("%w: invalid manifest", ErrCorruptArchive)
			}
			var m Manifest
			if err := json.Unmarshal(raw, &m); err != nil {
				return report, fmt.Errorf("%w: malformed manifest JSON", ErrCorruptArchive)
			}
			manifest = &m
			if err := os.WriteFile(dst, raw, 0o600); err != nil {
				return report, err
			}
			continue
		}
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return report, err
		}
		if _, err := io.Copy(out, tr); err != nil {
			_ = out.Close()
			return report, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
		}
		if err := out.Close(); err != nil {
			return report, err
		}
		extracted[filepath.ToSlash(rel)] = dst
	}

	if manifest == nil {
		return report, fmt.Errorf("%w: missing manifest.json", ErrCorruptArchive)
	}
	if manifest.FormatVersion > CurrentFormatVersion || manifest.FormatVersion < MinSupportedFormatVersion {
		return report, fmt.Errorf("%w: format_version=%d (supported %d-%d)",
			ErrIncompatibleVersion, manifest.FormatVersion, MinSupportedFormatVersion, CurrentFormatVersion)
	}
	report.FormatVersion = manifest.FormatVersion
	report.CreatedAt = manifest.CreatedAt
	if len(manifest.ReauthorizationRequired) > 0 {
		report.ReauthorizationRequired = manifest.ReauthorizationRequired
	}

	for name, expectedSum := range manifest.SHA256 {
		path, ok := extracted[name]
		if !ok {
			return report, fmt.Errorf("%w: missing archived file %s", ErrCorruptArchive, name)
		}
		actual, err := fileSHA256(path)
		if err != nil {
			return report, err
		}
		if actual != expectedSum {
			return report, fmt.Errorf("%w: %s", ErrChecksumMismatch, name)
		}
	}

	dbPath, ok := extracted[DatabaseEntryName]
	if !ok {
		return report, fmt.Errorf("%w: missing %s", ErrCorruptArchive, DatabaseEntryName)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return report, fmt.Errorf("%w: open sqlite: %v", ErrCorruptArchive, err)
	}
	defer db.Close()

	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return report, fmt.Errorf("%w: integrity_check: %v", ErrCorruptArchive, err)
	}
	report.SQLiteIntegrity = integrity
	if !strings.EqualFold(integrity, "ok") {
		return report, fmt.Errorf("%w: sqlite integrity_check=%s", ErrCorruptArchive, integrity)
	}

	// Verify contacts, SMS, calls, and recording index are queryable.
	recordingFiles := map[string]string{}
	for name, path := range extracted {
		if strings.HasPrefix(name, "recordings/") && strings.HasSuffix(strings.ToLower(name), ".ogg") {
			recordingFiles[name] = path
		}
	}
	counts, missing, err := inspectDatabaseCounts(ctx, dbPath, recordingFiles)
	if err != nil {
		return report, err
	}
	counts.SettingsFiles = manifest.Counts.SettingsFiles
	counts.RecordingFilesIncluded = int64(len(recordingFiles))
	report.Counts = counts
	report.MissingRecordings = missing
	report.ContactsQueryable = tableExists(ctx, db, "contacts")
	report.MessagesQueryable = tableExists(ctx, db, "sms")
	report.CallsQueryable = tableExists(ctx, db, "call_history")

	for name, path := range recordingFiles {
		if isReadableOgg(path) {
			report.PlayableAudioFiles++
		} else {
			report.UnreadableAudioFiles = append(report.UnreadableAudioFiles, name)
		}
	}
	if len(missing) > 0 {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("数据库包含 %d 条录音索引，但归档中缺少 %d 个音频文件", counts.RecordingIndexCount, len(missing)))
	}
	if len(report.UnreadableAudioFiles) > 0 {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf("有 %d 个归档音频文件无法通过 Ogg 文件头校验", len(report.UnreadableAudioFiles)))
	}
	report.Verified = true
	return report, nil
}

func isReadableOgg(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	header := make([]byte, 4)
	n, err := io.ReadFull(f, header)
	return err == nil && n == 4 && bytes.Equal(header, []byte("OggS"))
}

func tableExists(ctx context.Context, db *sql.DB, table string) bool {
	var name string
	err := db.QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name)
	return err == nil && name == table
}

func countTable(ctx context.Context, db *sql.DB, table string) int64 {
	if !tableExists(ctx, db, table) {
		return 0
	}
	var count int64
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count)
	return count
}

func inspectDatabaseCounts(ctx context.Context, dbPath string, recordingFiles map[string]string) (Counts, []string, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return Counts{}, nil, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
	}
	defer db.Close()

	counts := Counts{
		Contacts: countTable(ctx, db, "contacts"),
		Messages: countTable(ctx, db, "sms"),
		Calls:    countTable(ctx, db, "call_history"),
	}
	var missing []string
	if tableExists(ctx, db, "modemdeck_call_recordings") {
		rows, err := db.QueryContext(ctx, "SELECT relative_path FROM modemdeck_call_recordings WHERE status <> 'deleted'")
		if err != nil {
			return counts, nil, err
		}
		defer rows.Close()
		for rows.Next() {
			counts.RecordingIndexCount++
			var rel string
			if err := rows.Scan(&rel); err != nil {
				return counts, nil, err
			}
			rel = filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(rel), "/"))
			if rel == "" {
				continue
			}
			if _, ok := recordingFiles["recordings/"+rel]; !ok {
				missing = append(missing, rel)
			}
		}
		if err := rows.Err(); err != nil {
			return counts, nil, err
		}
	}
	counts.MissingRecordingFiles = int64(len(missing))
	return counts, missing, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CollectRecordingFiles walks recordingsDir and maps regular .ogg files into archive entries.
func CollectRecordingFiles(recordingsDir string) (map[string]string, error) {
	out := map[string]string{}
	if recordingsDir == "" {
		return out, errors.New("no recording directory")
	}
	err := filepath.WalkDir(recordingsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".ogg") {
			return nil
		}
		rel, err := filepath.Rel(recordingsDir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("recording source is not a regular file")
		}
		out["recordings/"+filepath.ToSlash(rel)] = path
		return nil
	})
	return out, err
}
