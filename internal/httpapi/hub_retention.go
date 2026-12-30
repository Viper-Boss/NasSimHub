// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type retentionStore interface {
	ExpiredRecordings(context.Context, int64) ([]store.ExpiredClip, int, error)
}
type retentionMedia interface {
	InspectExpired(store.ExpiredClip) (os.FileInfo, error)
	RemoveExpired(context.Context, store.ExpiredClip, int64, os.FileInfo) error
}

type spaceReport struct {
	Token       string `json:"token,omitempty"`
	Expires     int64  `json:"expires,omitempty"`
	ClipBefore  int64  `json:"clipBefore,omitempty"`
	LogBefore   int64  `json:"logBefore,omitempty"`
	Clips       int    `json:"clips"`
	Bytes       int64  `json:"bytes"`
	Logs        int    `json:"logs"`
	Protected   int    `json:"protected"`
	Unavailable int    `json:"unavailable"`
	More        bool   `json:"more"`
	Failed      int    `json:"failed"`
}
type spacePlan struct {
	report            spaceReport
	owner             string
	session           callLeaseSessionScope
	clipDays, logDays int
	events            []hubEvent
	clips             []store.ExpiredClip
	files             []os.FileInfo
}

func (api *API) spaceAction(w http.ResponseWriter, r *http.Request, action, token string, confirm bool) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	session, signed := r.Context().Value(callLeaseSessionScopeContextKey{}).(callLeaseSessionScope)
	if !ok || !signed || !p.IsAdmin() {
		writeError(w, 403, "permission_denied", "需要管理员会话", "")
		return
	}
	h := &api.hub
	h.mu.Lock()
	if !h.ready || h.busy {
		h.mu.Unlock()
		writeError(w, 409, "busy", "网关维护中或存储未就绪", "")
		return
	}
	opt := h.options
	now := time.Now()
	plan := h.spacePlan
	if action == "space-clean" {
		if !confirm || token == "" || plan == nil || token != plan.report.Token || p.UserID != plan.owner || session != plan.session ||
			now.UnixMilli() >= plan.report.Expires || opt.ClipDays != plan.clipDays || opt.LogDays != plan.logDays {
			h.mu.Unlock()
			writeError(w, 409, "preview_required", "请重新预览并确认清理范围", "")
			return
		}
	}
	h.spacePlan = nil
	h.busy = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.busy = false; h.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if action == "space-preview" {
		next, err := api.previewSpace(ctx, opt, now)
		if err != nil {
			writeError(w, 503, "preview_unavailable", "无法核对录音索引或文件", "")
			return
		}
		if next.report.Clips+next.report.Logs > 0 {
			next.owner, next.session = p.UserID, session
			next.report.Token = rand.Text()
			next.report.Expires = now.Add(5 * time.Minute).UnixMilli()
			h.mu.Lock()
			h.spacePlan = next
			h.mu.Unlock()
		}
		writeJSON(w, 200, next.report)
		return
	}
	// Never extend a preview with newly eligible rows or different files.
	result := spaceReport{}
	media, available := api.recordings.(retentionMedia)
	for i, c := range plan.clips {
		if !available || !p.CanAccessLine(c.Line) || ctx.Err() != nil || media.RemoveExpired(ctx, c, plan.report.ClipBefore/1000, plan.files[i]) != nil {
			result.Failed++
			continue
		}
		result.Clips++
		result.Bytes += c.Bytes
	}
	if len(plan.events) > 0 && ctx.Err() == nil {
		result.Logs = h.pruneEvents(plan.events)
	}
	result.Failed += len(plan.events) - result.Logs
	writeJSON(w, 200, result)
}

func (api *API) previewSpace(ctx context.Context, opt hubOptions, now time.Time) (*spacePlan, error) {
	plan := &spacePlan{clipDays: opt.ClipDays, logDays: opt.LogDays}
	if opt.LogDays > 0 {
		plan.report.LogBefore = now.AddDate(0, 0, -opt.LogDays).UnixMilli()
		api.hub.mu.Lock()
		for _, ev := range api.hub.journal.Events {
			if (ev.Level == "ok" || ev.Level == "info") && ev.At > 0 && ev.At < plan.report.LogBefore {
				plan.events = append(plan.events, ev)
			}
		}
		api.hub.mu.Unlock()
		plan.report.Logs = len(plan.events)
	}
	if opt.ClipDays > 0 {
		repo, ok := api.repository.(retentionStore)
		media, available := api.recordings.(retentionMedia)
		if !ok || !available {
			return nil, errors.New("retention unavailable")
		}
		before := now.UTC().AddDate(0, 0, -opt.ClipDays).Unix()
		plan.report.ClipBefore = before * 1000
		rows, protected, err := repo.ExpiredRecordings(ctx, before)
		if err != nil {
			return nil, err
		}
		plan.report.Protected = protected
		plan.report.More = len(rows) > 100
		for _, c := range rows[:min(100, len(rows))] {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !canAccessLine(ctx, c.Line) || c.Bytes <= 0 || c.Ended <= 0 || c.Ended >= before {
				continue
			}
			info, err := media.InspectExpired(c)
			if err != nil || info == nil || info.Size() != c.Bytes || !info.Mode().IsRegular() || info.ModTime().Unix() >= before {
				plan.report.Unavailable++
				continue
			}
			plan.clips = append(plan.clips, c)
			plan.files = append(plan.files, info)
			plan.report.Bytes += c.Bytes
		}
		plan.report.Clips = len(plan.clips)
	}
	return plan, nil
}

// Only the exact informational entries shown in the preview can be pruned.
// Keep warnings, health samples, pending notices and all security logs.
func (h *hubRuntime) pruneEvents(events []hubEvent) int {
	h.save.Lock()
	defer h.save.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	count := map[hubEvent]int{}
	for _, ev := range events {
		count[ev]++
	}
	j := h.journal
	j.Events = make([]hubEvent, 0, len(h.journal.Events))
	for _, ev := range h.journal.Events {
		if count[ev] > 0 {
			count[ev]--
			continue
		}
		j.Events = append(j.Events, ev)
	}
	removed := len(h.journal.Events) - len(j.Events)
	if removed == 0 || h.dir == "" || writeHomeSIMJSON(filepath.Join(h.dir, "hub-events.json"), j) != nil {
		return 0
	}
	h.journal.Events = j.Events
	return removed
}
