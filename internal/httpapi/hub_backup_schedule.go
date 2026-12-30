package httpapi

import (
	"context"
	"path/filepath"
	"time"

	"github.com/human-agent65535/modemdeck/internal/hubbackup"
)

// The journal intentionally excludes recording paths, contact details and raw errors.
type backupDrillStatus struct {
	At         int64            `json:"at"`
	Name       string           `json:"name"`
	Auto       bool             `json:"auto"`
	Verified   bool             `json:"verified"`
	Counts     hubbackup.Counts `json:"counts"`
	Structural int64            `json:"structural"`
}

func (opt hubOptions) backupDue(now time.Time, j hubJournal) bool {
	if !opt.Backup || (j.LastBackupFailedAt > j.LastBackup && now.Sub(time.UnixMilli(j.LastBackupFailedAt)) < time.Hour) {
		return false
	}
	last := time.UnixMilli(j.LastBackup)
	if opt.BackupAt == "" {
		return now.Sub(last) >= 24*time.Hour
	}
	local := opt.local(now)
	// Compare wall-clock labels so DST changes never trigger a second run.
	if local.Format("15:04") < opt.BackupAt {
		return false
	}
	return j.LastBackup == 0 || opt.local(last).Format("2006-01-02 15:04") < local.Format("2006-01-02 ")+opt.BackupAt
}

func (api *API) watchBackupSchedule(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		api.runBackupSchedule(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (api *API) runBackupSchedule(ctx context.Context, now time.Time) {
	h := &api.hub
	h.mu.Lock()
	if !h.ready || h.busy || ctx.Err() != nil {
		h.mu.Unlock()
		return
	}
	opt := h.options
	run := opt.backupDue(now, h.journal)
	drill := opt.DrillDays > 0 && (h.journal.LastAutoDrill == 0 || now.Sub(time.UnixMilli(h.journal.LastAutoDrill)) >= time.Duration(opt.DrillDays)*24*time.Hour)
	h.busy = run || drill
	h.mu.Unlock()
	if run {
		_ = api.hubBackup(ctx)
		return
	}
	if !drill {
		return
	}
	defer func() { h.mu.Lock(); h.busy = false; h.mu.Unlock() }()
	list := h.archives()
	if len(list) == 0 {
		h.backupAlert(opt, "drill", true, "恢复演练等待可用备份")
		return
	}
	_, _ = api.runBackupDrill(ctx, list[0].Name, true)
}

func (h *hubRuntime) backupAlert(opt hubOptions, key string, failed bool, text string) {
	h.mu.Lock()
	if h.journal.Warnings == nil {
		h.journal.Warnings = map[string]bool{}
	}
	was := h.journal.Warnings[key]
	h.journal.Warnings[key] = failed
	h.mu.Unlock()
	if failed && !was {
		h.event("warning", text)
		if opt.Enabled {
			h.enqueueNotice(opt, []string{text}, time.Now())
		}
	}
}

// This drill is separate from verification during creation. Only the saved
// snapshot is read. VerifyArchiveWithSpace owns the isolated extraction root.
func (api *API) runBackupDrill(ctx context.Context, name string, auto bool) (hubbackup.DrillReport, error) {
	h := &api.hub
	report, err := hubbackup.VerifyArchiveWithSpace(ctx, filepath.Join(h.archiveDir(), name), hubSpace)
	now := time.Now().UnixMilli()
	ok := err == nil && report.Verified
	h.mu.Lock()
	h.journal.LastDrill = &backupDrillStatus{At: now, Name: name, Auto: auto, Verified: ok, Counts: report.Counts, Structural: report.StructuralAudioFiles}
	if auto {
		h.journal.LastAutoDrill = now
	}
	opt := h.options
	h.mu.Unlock()
	issue := "备份恢复演练未通过，请检查归档、存储和版本"
	if ok && report.Counts.MissingRecordingFiles > 0 {
		issue = "恢复演练通过，部分录音索引没有对应音频"
	}
	h.backupAlert(opt, "drill", !ok, issue)
	h.backupAlert(opt, "drill-audio", ok && report.Counts.MissingRecordingFiles > 0, issue)
	if ok && report.Counts.MissingRecordingFiles == 0 {
		h.event("ok", "已在隔离目录完成恢复演练")
	} else {
		h.persist()
	}
	return report, err
}
