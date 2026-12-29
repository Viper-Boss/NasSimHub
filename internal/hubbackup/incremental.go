// SPDX-License-Identifier: AGPL-3.0-only
package hubbackup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// An incremental snapshot is a flat, private directory. The manifest maps
// allowed logical paths to file digests. Hard links are only between backups,
// never to live data or to the writable database used by a restore drill.
func snapshotManifest(dir string) (Manifest, error) {
	var m Manifest
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return m, ErrUnsafeArchiveEntry
	}
	f, err := openRegular(filepath.Join(dir, ManifestEntryName))
	if err != nil {
		return m, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil || len(b) > 8<<20 || json.Unmarshal(b, &m) != nil || !m.Incremental ||
		m.SHA256[DatabaseEntryName] == "" || m.LogicalBytes < 0 || m.ReusedFiles < 0 || m.ReusedFiles > len(m.SHA256) {
		return m, ErrCorruptArchive
	}
	if !compatibleManifest(&m) {
		return m, ErrIncompatibleVersion
	}
	for name, sum := range m.SHA256 {
		if !allowedEntry(name) || name == ManifestEntryName || len(sum) != 64 || strings.ToLower(sum) != sum {
			return m, ErrUnsafeArchiveEntry
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return m, ErrUnsafeArchiveEntry
		}
	}
	return m, nil
}

func copyPrivate(ctx context.Context, src string, root *os.Root, dest string, space func(int64) bool) error {
	f, err := openRegular(src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if space != nil && !space(info.Size()) {
		return ErrInsufficientSpace
	}
	if err = root.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	out, err := root.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	for remain := info.Size(); remain > 0; {
		if err = ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(out, f, min(remain, 4<<20))
		if err != nil {
			return err
		}
		remain -= n
	}
	if err = out.Sync(); err != nil {
		return err
	}
	return out.Close()
}

func buildSnapshot(ctx context.Context, opts BuildOptions, temp string, m Manifest, files map[string]string) (BuildResult, error) {
	if !strings.HasSuffix(opts.FinalName, ".inc") {
		return BuildResult{}, ErrUnsafeArchiveEntry
	}
	stage := filepath.Join(temp, "new.inc")
	if err := os.Mkdir(stage, 0700); err != nil {
		return BuildResult{}, err
	}
	root, err := os.OpenRoot(stage)
	if err != nil {
		return BuildResult{}, err
	}
	defer root.Close()
	previous := opts.PreviousSnapshot
	var prior Manifest
	if filepath.Dir(previous) == filepath.Clean(opts.ArchiveDir) && strings.HasSuffix(previous, ".inc") {
		if old, err := snapshotManifest(previous); err == nil {
			prior = old
		}
	}
	written := map[string]bool{}
	for name, src := range files {
		if err := ctx.Err(); err != nil {
			return BuildResult{}, err
		}
		key := m.SHA256[name]
		if written[key] {
			continue
		}
		written[key] = true
		if prior.SHA256[name] == key {
			old := filepath.Join(previous, key)
			if info, e := os.Lstat(old); e == nil && info.Mode().IsRegular() && info.Mode().Perm()&0077 == 0 {
				if digest, e := fileSHA256(old); e == nil && digest == key && os.Link(old, filepath.Join(stage, key)) == nil {
					m.ReusedFiles++
					continue
				}
			}
		}
		if err = copyPrivate(ctx, src, root, key, nil); err != nil {
			return BuildResult{}, err
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return BuildResult{}, err
	}
	f, err := root.OpenFile(ManifestEntryName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return BuildResult{}, err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return BuildResult{}, err
	}
	if closeErr != nil {
		return BuildResult{}, closeErr
	}
	if err = root.Close(); err != nil {
		return BuildResult{}, err
	}
	report, err := VerifyArchiveWithSpace(ctx, stage, opts.SpaceCheck)
	if err != nil {
		return BuildResult{}, err
	}
	if !report.Verified {
		return BuildResult{}, ErrCorruptArchive
	}
	target := filepath.Join(opts.ArchiveDir, opts.FinalName)
	if err = os.Rename(stage, target); err != nil {
		return BuildResult{}, err
	}
	return BuildResult{ArchivePath: target, Size: m.LogicalBytes, Manifest: m}, nil
}

func restoreSnapshot(ctx context.Context, dir, target string, root *os.Root, space func(string, int64) bool) (DrillReport, error) {
	m, err := snapshotManifest(dir)
	if err != nil {
		return DrillReport{}, err
	}
	files := map[string]string{}
	var total int64
	for name, key := range m.SHA256 {
		dest := filepath.FromSlash(name)
		err = copyPrivate(ctx, filepath.Join(dir, key), root, dest, func(size int64) bool {
			if size > m.LogicalBytes-total {
				return false
			}
			total += size
			return space == nil || space(target, size)
		})
		if err != nil {
			return DrillReport{}, err
		}
		files[name] = filepath.Join(target, dest)
	}
	if total != m.LogicalBytes {
		return DrillReport{}, ErrCorruptArchive
	}
	return verifyExtracted(ctx, &m, files)
}

// Never recursively delete a directory identified only by its name. Skip
// unexpected content and refuse links or non-regular entries.
func RemoveSnapshot(dir string) error {
	if !strings.HasSuffix(dir, ".inc") {
		return ErrUnsafeArchiveEntry
	}
	m, err := snapshotManifest(dir)
	if err != nil {
		return err
	}
	expected := map[string]bool{ManifestEntryName: true}
	for _, key := range m.SHA256 {
		expected[key] = true
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != len(expected) {
		return ErrUnsafeArchiveEntry
	}
	for _, item := range entries {
		info, err := item.Info()
		if err != nil || !expected[item.Name()] || !info.Mode().IsRegular() {
			return ErrUnsafeArchiveEntry
		}
	}
	delete(expected, ManifestEntryName)
	for key := range expected {
		if err = root.Remove(key); err != nil {
			return err
		}
	}
	if err = root.Remove(ManifestEntryName); err != nil {
		return err
	}
	if err = root.Close(); err != nil {
		return err
	}
	return os.Remove(dir)
}
