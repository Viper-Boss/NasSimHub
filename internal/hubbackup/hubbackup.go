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
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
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
	Incremental             bool              `json:"incremental,omitempty"`
	ReusedFiles             int               `json:"reused_files,omitempty"`
	LogicalBytes            int64             `json:"logical_bytes,omitempty"`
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
	Incremental        bool
	PreviousSnapshot   string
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
	StructuralAudioFiles    int64    `json:"structural_audio_files"`
	UnreadableAudioFiles    []string `json:"unreadable_audio_files,omitempty"`
	ContactsQueryable       bool     `json:"contacts_queryable"`
	MessagesQueryable       bool     `json:"messages_queryable"`
	CallsQueryable          bool     `json:"calls_queryable"`
	RecordingIndexQueryable bool     `json:"recording_index_queryable"`
	ReauthorizationRequired []string `json:"reauthorization_required"`
	Warnings                []string `json:"warnings,omitempty"`
}

// BuildAndVerify creates a temporary archive containing manifest.json, the
// consistent SQLite snapshot, settings JSONs, and optional .ogg recordings.
// It runs full verification before atomically renaming to the final path.
func BuildAndVerify(ctx context.Context, opts BuildOptions) (BuildResult, error) {
	if opts.ArchiveDir == "" || opts.FinalName == "" || opts.SnapshotDBPath == "" || filepath.Base(opts.FinalName) != opts.FinalName || opts.FinalName == "." || opts.FinalName == ".." {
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
		clean := entryName
		if !allowedEntry(clean) || clean == ManifestEntryName || entries[clean] != "" {
			return ErrUnsafeArchiveEntry
		}
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("backup source %s is not a regular file", clean)
		}
		if info.Size() < 0 || totalBytes > (1<<62)-info.Size() {
			return ErrInsufficientSpace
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
	ready, err := readyRecordingPaths(ctx, opts.SnapshotDBPath)
	if err != nil {
		return BuildResult{}, err
	}
	recordings := make(map[string]string)
	for name, source := range opts.RecordingFiles {
		if !ready[name] || !opts.IncludesRecordings {
			continue
		}
		if err := addEntry(name, source); err != nil {
			return BuildResult{}, err
		}
		recordings[name] = source
	}

	if opts.SpaceCheck != nil && !opts.SpaceCheck(opts.ArchiveDir, totalBytes*2+(16<<20)) {
		return BuildResult{}, ErrInsufficientSpace
	}

	counts, missing, err := inspectDatabaseCounts(ctx, opts.SnapshotDBPath, recordings)
	if err != nil {
		return BuildResult{}, err
	}
	counts.SettingsFiles = int64(len(opts.SettingsFiles))
	counts.RecordingFilesIncluded = int64(len(recordings))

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
	if opts.Incremental {
		manifest.Incremental = true
		manifest.LogicalBytes = totalBytes
		return buildSnapshot(ctx, opts, tmpDir, manifest, entries)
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
	report, err := VerifyArchiveWithSpace(ctx, tmpArchive, opts.SpaceCheck)
	if err != nil {
		return BuildResult{}, err
	}
	if !report.Verified {
		return BuildResult{}, ErrCorruptArchive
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
	f, err := openRegular(srcPath)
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
	return VerifyArchiveWithSpace(ctx, archivePath, nil)
}

// Drill on the same filesystem as the archive. The optional space check
// reserves operating headroom before each extraction.
func VerifyArchiveWithSpace(ctx context.Context, archivePath string, spaceCheck func(string, int64) bool) (DrillReport, error) {
	tmpDir, err := os.MkdirTemp(filepath.Dir(archivePath), ".verify-drill-*")
	if err != nil {
		return DrillReport{}, err
	}
	defer os.RemoveAll(tmpDir)
	return restoreDrill(ctx, archivePath, tmpDir, spaceCheck)
}

// ReadManifest reads only manifest.json from an archive without extracting DB/audio.
func ReadManifest(archivePath string) (Manifest, error) {
	if strings.HasSuffix(archivePath, ".inc") {
		return snapshotManifest(archivePath)
	}
	f, err := openRegular(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return Manifest{}, ErrCorruptArchive
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != ManifestEntryName || (hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA) {
		// Legacy archives do not contain a manifest. Do not decompress every
		// recording during routine status polling to look for one.
		return Manifest{}, ErrCorruptArchive
	}
	if hdr.Size <= 0 || hdr.Size > 8<<20 {
		return Manifest{}, ErrCorruptArchive
	}
	var m Manifest
	raw, err := io.ReadAll(tr)
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return Manifest{}, ErrCorruptArchive
	}
	if !compatibleManifest(&m) {
		return Manifest{}, ErrIncompatibleVersion
	}
	return m, nil
}

func compatibleManifest(m *Manifest) bool {
	return m.FormatVersion >= MinSupportedFormatVersion && m.FormatVersion <= CurrentFormatVersion &&
		m.MinSupportedVersion >= MinSupportedFormatVersion && m.MinSupportedVersion <= m.FormatVersion &&
		m.MinSupportedVersion <= CurrentFormatVersion
}

func allowedEntry(name string) bool {
	if name == "" || path.Clean(name) != name || strings.HasPrefix(name, "/") ||
		strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	if name == ManifestEntryName || name == DatabaseEntryName {
		return true
	}
	switch name {
	case "homesim/forwarders.json", "homesim/forwarder-policy-v2.json", "homesim/integration-draft.json",
		"homesim/line-quotas.json", "homesim/call-filter.json", "homesim/hub-sim-assets.json",
		"homesim/hub-ops.json", "homesim/bark.json", "homesim/hub-inbox.json":
		return true
	}
	return strings.HasPrefix(name, "recordings/") && strings.HasSuffix(strings.ToLower(name), ".ogg")
}

func openRegular(name string) (*os.File, error) {
	before, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, ErrUnsafeArchiveEntry
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	current, err := file.Stat()
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) {
		file.Close()
		return nil, ErrUnsafeArchiveEntry
	}
	return file, nil
}

// RestoreDrill extracts archivePath into targetDir, verifies manifest version
// compatibility, SHA-256 checksums, SQLite integrity, queryable tables, and
// Ogg audio readability.
func RestoreDrill(ctx context.Context, archivePath, targetDir string) (DrillReport, error) {
	return restoreDrill(ctx, archivePath, targetDir, nil)
}

func restoreDrill(ctx context.Context, archivePath, targetDir string, spaceCheck func(string, int64) bool) (DrillReport, error) {
	report := DrillReport{
		ReauthorizationRequired: DefaultReauthorizationItems(),
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return report, err
	}
	items, err := os.ReadDir(targetDir)
	if err != nil {
		return report, err
	}
	if len(items) != 0 {
		return report, ErrUnsafeArchiveEntry
	}
	if err := os.Chmod(targetDir, 0o700); err != nil {
		return report, err
	}
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return report, err
	}
	defer root.Close()
	if strings.HasSuffix(archivePath, ".inc") {
		return restoreSnapshot(ctx, archivePath, targetDir, root, spaceCheck)
	}
	f, err := openRegular(archivePath)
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
	seen := map[string]bool{}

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
		if !allowedEntry(hdr.Name) || seen[hdr.Name] {
			return report, ErrUnsafeArchiveEntry
		}
		seen[hdr.Name] = true
		rel := filepath.FromSlash(hdr.Name)
		if spaceCheck != nil && !spaceCheck(targetDir, hdr.Size) {
			return report, ErrInsufficientSpace
		}
		if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
			return report, err
		}
		if hdr.Name == ManifestEntryName {
			if len(seen) != 1 || hdr.Size <= 0 || hdr.Size > 8<<20 {
				return report, ErrCorruptArchive
			}
			raw, err := io.ReadAll(tr)
			var m Manifest
			if err != nil || json.Unmarshal(raw, &m) != nil {
				return report, ErrCorruptArchive
			}
			if !compatibleManifest(&m) {
				return report, ErrIncompatibleVersion
			}
			manifest = &m
			// A drill never consumes the manifest as a filesystem entry.
			continue
		}
		out, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return report, err
		}
		for remaining := hdr.Size; remaining > 0; {
			if err := ctx.Err(); err != nil {
				out.Close()
				return report, err
			}
			n, err := io.CopyN(out, tr, min(remaining, 4<<20))
			if err != nil {
				out.Close()
				return report, ErrCorruptArchive
			}
			remaining -= n
		}
		if err := out.Close(); err != nil {
			return report, err
		}
		extracted[hdr.Name] = filepath.Join(targetDir, rel)
	}

	// tar.Reader stops at its end marker; gzip must be drained as well so
	// the trailer checksum cannot be skipped for a complete-looking tar.
	buf := make([]byte, 8192)
	for {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		n, err := gz.Read(buf)
		for _, value := range buf[:n] {
			if value != 0 {
				return report, ErrCorruptArchive
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return report, ErrCorruptArchive
		}
	}

	return verifyExtracted(ctx, manifest, extracted)
}

func verifyExtracted(ctx context.Context, manifest *Manifest, extracted map[string]string) (DrillReport, error) {
	report := DrillReport{ReauthorizationRequired: DefaultReauthorizationItems()}
	if manifest == nil {
		report.Warnings = append(report.Warnings, "旧版备份没有校验清单，仅完成结构与数据库演练，无法逐文件验证摘要")
	} else {
		report.FormatVersion = manifest.FormatVersion
		report.CreatedAt = manifest.CreatedAt
		if len(manifest.SHA256) != len(extracted) {
			return report, ErrChecksumMismatch
		}
		for name, file := range extracted {
			expected, ok := manifest.SHA256[name]
			if !ok {
				return report, ErrChecksumMismatch
			}
			actual, err := fileSHA256(file)
			if err != nil {
				return report, err
			}
			if actual != expected {
				return report, ErrChecksumMismatch
			}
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
	for name := range extracted {
		if strings.HasPrefix(name, "homesim/") {
			counts.SettingsFiles++
		}
	}
	counts.RecordingFilesIncluded = int64(len(recordingFiles))
	report.Counts = counts
	if manifest != nil && (counts != manifest.Counts || !slices.Equal(missing, manifest.MissingRecordings)) {
		return report, ErrCorruptArchive
	}
	report.MissingRecordings = missing
	report.ContactsQueryable = tableExists(ctx, db, "contacts")
	report.MessagesQueryable = tableExists(ctx, db, "sms")
	report.CallsQueryable = tableExists(ctx, db, "call_history")
	report.RecordingIndexQueryable = tableExists(ctx, db, "modemdeck_call_recordings")
	if !report.RecordingIndexQueryable && manifest != nil {
		return report, ErrCorruptArchive
	}
	if !report.ContactsQueryable || !report.MessagesQueryable || !report.CallsQueryable {
		return report, fmt.Errorf("%w: required communication tables absent", ErrCorruptArchive)
	}

	for name, path := range recordingFiles {
		if isReadableOgg(path) {
			report.StructuralAudioFiles++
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
			fmt.Sprintf("有 %d 个归档音频文件无法通过 Ogg Opus 容器完整性检查", len(report.UnreadableAudioFiles)))
	}
	sort.Strings(report.MissingRecordings)
	sort.Strings(report.UnreadableAudioFiles)
	report.Verified = manifest != nil && len(report.UnreadableAudioFiles) == 0
	return report, nil
}

// Validate Ogg framing and checksums and ensure an Opus stream contains audio
// and a final page. This structural check does not decode or play the audio.
func isReadableOgg(name string) bool {
	f, err := openRegular(name)
	if err != nil {
		return false
	}
	defer f.Close()
	var seq, serial uint32
	var pages, headers int
	for {
		header := make([]byte, 27)
		_, err := io.ReadFull(f, header)
		if err != nil || !bytes.Equal(header[:4], []byte("OggS")) || header[4] != 0 {
			return false
		}
		if pages == 0 {
			if header[5] != 2 {
				return false
			}
			seq, serial = binary.LittleEndian.Uint32(header[18:22]), binary.LittleEndian.Uint32(header[14:18])
		} else if header[5]&2 != 0 || binary.LittleEndian.Uint32(header[18:22]) != seq+1 || binary.LittleEndian.Uint32(header[14:18]) != serial {
			return false
		} else {
			seq++
		}
		lacing := make([]byte, int(header[26]))
		if len(lacing) == 0 {
			return false
		}
		if _, err := io.ReadFull(f, lacing); err != nil {
			return false
		}
		size := 0
		for _, n := range lacing {
			size += int(n)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(f, data); err != nil {
			return false
		}
		want := binary.LittleEndian.Uint32(header[22:26])
		clear(header[22:26])
		crc := uint32(0)
		for _, segment := range [][]byte{header, lacing, data} {
			for _, value := range segment {
				crc = crc<<8 ^ oggTable[byte(crc>>24)^value]
			}
		}
		if want != crc {
			return false
		}
		if headers < 2 {
			magic := []byte("OpusHead")
			if headers == 1 {
				magic = []byte("OpusTags")
			}
			if !bytes.HasPrefix(data, magic) || (headers == 0 && len(data) < 19) || (headers == 1 && len(data) < 16) {
				return false
			}
			headers++
		}
		pages++
		if header[5]&4 != 0 {
			var extra [1]byte
			_, err = f.Read(extra[:])
			return pages >= 3 && headers == 2 && size > 0 && err == io.EOF
		}
	}
}

var oggTable = func() [256]uint32 {
	var table [256]uint32
	for n := range table {
		v := uint32(n) << 24
		for bit := 0; bit < 8; bit++ {
			if v&0x80000000 != 0 {
				v = v<<1 ^ 0x04c11db7
			} else {
				v <<= 1
			}
		}
		table[n] = v
	}
	return table
}()

// ClearBrowserSessions operates only on the caller's isolated SQLite copy.
// Persisted password hashes and account ownership remain available for login.
func ClearBrowserSessions(ctx context.Context, dbPath string) error {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if !tableExists(ctx, db, "modemdeck_auth_sessions") {
		return ErrCorruptArchive
	}
	if _, err := db.ExecContext(ctx, "PRAGMA secure_delete=ON"); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "DELETE FROM modemdeck_auth_sessions")
	return err
}

func tableExists(ctx context.Context, db *sql.DB, table string) bool {
	var name string
	err := db.QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&name)
	return err == nil && name == table
}

func readyRecordingPaths(ctx context.Context, dbPath string) (map[string]bool, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	out := make(map[string]bool)
	if !tableExists(ctx, db, "modemdeck_call_recordings") {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT relative_path FROM modemdeck_call_recordings WHERE status = 'ready'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rel string
		if err := rows.Scan(&rel); err != nil {
			return nil, err
		}
		name := "recordings/" + rel
		if allowedEntry(name) {
			out[name] = true
		}
	}
	return out, rows.Err()
}

func inspectDatabaseCounts(ctx context.Context, dbPath string, recordingFiles map[string]string) (Counts, []string, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return Counts{}, nil, fmt.Errorf("%w: %v", ErrCorruptArchive, err)
	}
	defer db.Close()

	var counts Counts
	for table, target := range map[string]*int64{"contacts": &counts.Contacts, "sms": &counts.Messages, "call_history": &counts.Calls} {
		if !tableExists(ctx, db, table) || db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(target) != nil {
			return Counts{}, nil, ErrCorruptArchive
		}
	}
	var missing []string
	if tableExists(ctx, db, "modemdeck_call_recordings") {
		rows, err := db.QueryContext(ctx, "SELECT relative_path FROM modemdeck_call_recordings WHERE status = 'ready'")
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
			if rel == "" || !allowedEntry("recordings/"+rel) {
				missing = append(missing, "录音索引缺少有效文件路径")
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
	sort.Strings(missing)
	counts.MissingRecordingFiles = int64(len(missing))
	return counts, missing, nil
}

func fileSHA256(path string) (string, error) {
	f, err := openRegular(path)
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
