package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/hubbackup"
)

type hubArchive struct {
	Name                   string `json:"name"`
	Size                   int64  `json:"size"`
	At                     int64  `json:"at"`
	HasManifest            bool   `json:"has_manifest"`
	FormatVersion          int    `json:"format_version,omitempty"`
	RecordingIndexCount    int64  `json:"recording_index_count,omitempty"`
	RecordingFilesIncluded int64  `json:"recording_files_included,omitempty"`
	MissingRecordingFiles  int64  `json:"missing_recording_files,omitempty"`
}

type hubBackupSummary struct {
	RetentionCount          int      `json:"retention_count"`
	ArchiveCount            int      `json:"archive_count"`
	TotalBytes              int64    `json:"total_bytes"`
	LastSuccessAt           int64    `json:"last_success_at"`
	LastFailedAt            int64    `json:"last_failed_at,omitempty"`
	LastError               string   `json:"last_error,omitempty"`
	ReauthorizationRequired []string `json:"reauthorization_required"`
}

type snapshotSource interface {
	SnapshotTo(context.Context, string) (int64, error)
}

var hubArchiveName = regexp.MustCompile(`^hub-[0-9]{8}-[0-9]{6}-[0-9]{9}\.tgz$`)

func (h *hubRuntime) archiveDir() string { return filepath.Join(filepath.Dir(h.dir), "backups", "hub") }

func (h *hubRuntime) archives() []hubArchive {
	list := []hubArchive{}
	if h.dir == "" {
		return list
	}
	dir := h.archiveDir()
	entries, _ := os.ReadDir(dir)
	for _, v := range entries {
		if !hubArchiveName.MatchString(v.Name()) {
			continue
		}
		if i, e := v.Info(); e == nil && i.Mode().IsRegular() {
			item := hubArchive{Name: v.Name(), Size: i.Size(), At: i.ModTime().UnixMilli()}
			if m, err := hubbackup.ReadManifest(filepath.Join(dir, v.Name())); err == nil {
				item.HasManifest = true
				item.FormatVersion = m.FormatVersion
				item.RecordingIndexCount = m.Counts.RecordingIndexCount
				item.RecordingFilesIncluded = m.Counts.RecordingFilesIncluded
				item.MissingRecordingFiles = m.Counts.MissingRecordingFiles
			}
			list = append(list, item)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name > list[j].Name })
	return list
}

func (h *hubRuntime) backupSummary(list []hubArchive) hubBackupSummary {
	var total int64
	for _, item := range list {
		total += item.Size
	}
	opt := h.config()
	h.mu.Lock()
	lastSuccess := h.journal.LastBackup
	lastFailed := h.journal.LastBackupFailedAt
	lastErr := h.journal.LastBackupError
	h.mu.Unlock()
	return hubBackupSummary{
		RetentionCount:          opt.Keep,
		ArchiveCount:            len(list),
		TotalBytes:              total,
		LastSuccessAt:           lastSuccess,
		LastFailedAt:            lastFailed,
		LastError:               lastErr,
		ReauthorizationRequired: hubbackup.DefaultReauthorizationItems(),
	}
}

var errHubSpace = errors.New("insufficient space")
var errHubBackupBusy = errors.New("backup task already running")

func (api *API) hubBackup(ctx context.Context) (err error) {
	h := &api.hub
	opt := h.config()
	defer func() {
		now := time.Now().UnixMilli()
		h.mu.Lock()
		h.busy = false
		if err == nil {
			h.journal.LastBackup = now
			h.journal.LastBackupError = ""
			h.journal.LastBackupFailedAt = 0
		} else {
			h.journal.LastBackupFailedAt = now
			if errors.Is(err, errHubSpace) || errors.Is(err, hubbackup.ErrInsufficientSpace) {
				h.journal.LastBackupError = "备份空间不足，已保留上一份有效备份"
			} else {
				h.journal.LastBackupError = "备份未完成或校验失败，已保留上一份有效备份"
			}
		}
		h.mu.Unlock()
		if errors.Is(err, errHubSpace) || errors.Is(err, hubbackup.ErrInsufficientSpace) {
			h.event("warning", "备份已取消，需额外预留空间，已保留上一份备份")
		} else if err != nil {
			h.event("warning", "备份未完成，已保留上一份备份")
		} else {
			h.event("ok", "已备份并校验通信数据库和配置"+map[bool]string{true: "及录音"}[opt.Recordings])
		}
	}()
	dir := h.archiveDir()
	src, ok := api.repository.(snapshotSource)
	if !ok || h.dir == "" {
		return errors.New("snapshot service unavailable")
	}
	if e := os.MkdirAll(dir, 0o700); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(dir, ".creating-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)

	settingsFiles := map[string]string{}
	var need int64
	// Never restore pending jobs or in-flight sends from a general backup.
	for _, name := range []string{"forwarders.json", "forwarder-policy-v2.json", "integration-draft.json", "line-quotas.json", "call-filter.json", "hub-sim-assets.json", "hub-ops.json", "bark.json", "hub-inbox.json"} {
		path := filepath.Join(h.dir, name)
		if i, e := os.Lstat(path); e == nil {
			if !i.Mode().IsRegular() {
				return errors.New("invalid source")
			}
			need += i.Size()
			settingsFiles["homesim/"+name] = path
		} else if !os.IsNotExist(e) {
			return e
		}
	}

	recordingFiles := map[string]string{}
	if opt.Recordings {
		if h.recordings == "" {
			return errors.New("no recording directory")
		}
		e = filepath.WalkDir(h.recordings, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".ogg") {
				return nil
			}
			rel, e := filepath.Rel(h.recordings, path)
			if e != nil {
				return e
			}
			i, e := d.Info()
			if e != nil {
				return e
			}
			if !i.Mode().IsRegular() {
				return errors.New("invalid source")
			}
			need += i.Size()
			recordingFiles["recordings/"+filepath.ToSlash(rel)] = path
			return nil
		})
		if e != nil {
			return e
		}
	}

	dbsize, e := src.SnapshotTo(ctx, "")
	if e != nil {
		return e
	}
	if !hubSpace(dir, need*2+dbsize*3+(16<<20)) {
		return errHubSpace
	}
	dbpath := filepath.Join(tmp, "modemdeck.db")
	if _, e = src.SnapshotTo(ctx, dbpath); e != nil {
		return e
	}
	// Drop active browser sessions from the isolated snapshot, not the live DB.
	// The restored user accounts require a fresh login.
	if e = hubbackup.ClearBrowserSessions(ctx, dbpath); e != nil {
		return e
	}
	finalName := "hub-" + strings.Replace(time.Now().UTC().Format("20060102-150405.000000000"), ".", "-", 1) + ".tgz"
	res, e := hubbackup.BuildAndVerify(ctx, hubbackup.BuildOptions{
		ArchiveDir:         dir,
		FinalName:          finalName,
		SnapshotDBPath:     dbpath,
		SettingsFiles:      settingsFiles,
		RecordingFiles:     recordingFiles,
		IncludesRecordings: opt.Recordings,
		SpaceCheck:         hubSpace,
	})
	if e != nil {
		if errors.Is(e, hubbackup.ErrInsufficientSpace) {
			return errHubSpace
		}
		return e
	}
	list := h.archives()
	for i := opt.Keep; i < len(list); i++ {
		if list[i].Name != filepath.Base(res.ArchivePath) {
			if e := os.Remove(filepath.Join(dir, list[i].Name)); e != nil {
				return e
			}
		}
	}
	return nil
}

func (api *API) hubVerifyBackup(ctx context.Context, name string) (hubbackup.DrillReport, error) {
	if !hubArchiveName.MatchString(name) {
		return hubbackup.DrillReport{}, hubbackup.ErrUnsafeArchiveEntry
	}
	h := &api.hub
	h.mu.Lock()
	if h.busy || !h.ready {
		h.mu.Unlock()
		return hubbackup.DrillReport{}, errHubBackupBusy
	}
	h.busy = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.busy = false; h.mu.Unlock() }()
	dir := h.archiveDir()
	path := filepath.Join(dir, name)
	return hubbackup.VerifyArchiveWithSpace(ctx, path, hubSpace)
}
