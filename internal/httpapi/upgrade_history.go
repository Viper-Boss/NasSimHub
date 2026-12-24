// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
	"github.com/human-agent65535/modemdeck/internal/updatecheck"
)

const historyLimit = 200

type upgradeSummary struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Device   string `json:"device,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
	Started  int64  `json:"started,omitempty"`
	Finished int64  `json:"finished,omitempty"`
}

// Only the embedded summary is returned to the administrator. Receipt binding
// survives a NAS restart; login material, phone numbers and raw errors do not.
type upgradeEntry struct {
	upgradeSummary
	Request  string `json:"request,omitempty"`
	Manifest string `json:"manifest,omitempty"`
	Line     uint64 `json:"line,omitempty"`
	Seen     int64  `json:"seen,omitempty"`
}

type upgradeLog struct {
	mu         sync.Mutex
	path       string
	entries    []upgradeEntry
	loadFailed bool
	dirty      bool
}

func (l *upgradeLog) open(dir string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path = filepath.Join(dir, "upgrade-history.json")
	data, err := os.ReadFile(l.path)
	if os.IsNotExist(err) {
		return
	}
	var records []upgradeEntry
	if err != nil || json.Unmarshal(data, &records) != nil || len(records) > historyLimit {
		l.loadFailed = true
		return
	}
	// A restart breaks the observation window. Keep the receipt binding,
	// but never count pre-restart samples toward a new healthy pair.
	for i := range records {
		if records[i].Finished == 0 && records[i].Request != "" {
			records[i].interrupt()
		}
	}
	l.entries = records
}

func (l *upgradeLog) saveLocked() {
	if l.path == "" || l.loadFailed {
		return
	}
	l.dirty = writeHomeSIMJSON(l.path, l.entries) != nil
}

func (l *upgradeLog) snapshot() ([]upgradeEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dirty {
		l.saveLocked()
	}
	return append([]upgradeEntry(nil), l.entries...), l.path != "" && !l.loadFailed && !l.dirty
}

func (l *upgradeLog) add(row upgradeEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.insertLocked(row)
}

func (l *upgradeLog) insertLocked(row upgradeEntry) {
	l.entries = append([]upgradeEntry{row}, l.entries...)
	sort.SliceStable(l.entries, func(i, j int) bool {
		a, b := l.entries[i], l.entries[j]
		return max(a.Started, a.Finished) > max(b.Started, b.Finished)
	})
	if len(l.entries) > historyLimit {
		// Prefer evicting completed history to losing a pending receipt.
		i := len(l.entries) - 1
		for i >= 0 && l.entries[i].Finished == 0 {
			i--
		}
		if i < 0 {
			i = len(l.entries) - 1
		}
		l.entries = append(l.entries[:i], l.entries[i+1:]...)
	}
	l.saveLocked()
}

func (l *upgradeLog) change(id string, apply func(*upgradeEntry)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, row := range l.entries {
		if row.ID != id {
			continue
		}
		apply(&l.entries[i])
		if row != l.entries[i] {
			l.saveLocked()
		}
		return
	}
}

func (row *upgradeEntry) finish(status, reason string, at int64) {
	row.Status, row.Reason, row.Finished = status, reason, max(at, row.Started)
}

func (api *API) showUpgradeHistory(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	entries, ok := api.hub.upgrades.snapshot()
	rows := make([]upgradeSummary, 0, len(entries))
	for _, entry := range entries {
		summary := entry.upgradeSummary
		if len(summary.Device) > 8 {
			summary.Device = summary.Device[len(summary.Device)-8:]
		}
		rows = append(rows, summary)
	}
	writeJSON(w, 200, map[string]any{"items": rows, "persistent": ok})
}

func (l *upgradeLog) start(source, device, from, to string, line uint64) string {
	id := uuid.NewString()
	l.add(upgradeEntry{upgradeSummary: upgradeSummary{ID: id, Source: source, Device: device, From: from, To: to, Status: "pending", Started: time.Now().UnixMilli()}, Line: line})
	return id
}

func (l *upgradeLog) failure(id, reason string) {
	l.change(id, func(row *upgradeEntry) { row.finish("failed", reason, time.Now().UnixMilli()) })
}

// A requested version is only a display hint. No authorization or success
// decision is based on the caller's package header.
func requestedEpoch(pkg []byte) string {
	if len(pkg) < 76 || string(pkg[:8]) != "RSHAPP01" {
		return ""
	}
	n := int(binary.BigEndian.Uint32(pkg[8:12]))
	var m struct{ Epoch uint64 }
	if n <= 0 || n > 8192 || n > len(pkg)-76 || json.Unmarshal(pkg[12:12+n], &m) != nil || m.Epoch == 0 {
		return ""
	}
	return strconv.FormatUint(m.Epoch, 10)
}

func (api *API) submitStick(ctx context.Context, source, caller, id, user, password string, pkg []byte, manifest string, target rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error) {
	log := &api.hub.upgrades
	key := ""
	if manifest != "" && api.rustTransport.ManagesAgent(id) {
		key = log.start(source, id, strconv.FormatUint(target.Installed, 10), requestedEpoch(pkg), target.LineEpoch)
	}
	receipt, err := api.rustTransport.SignedUpdate(ctx, caller, id, user, password, pkg, manifest, target)
	if key != "" {
		log.change(key, func(row *upgradeEntry) { row.submitted(receipt, err, time.Now().UnixMilli()) })
	}
	return receipt, err
}

func (row *upgradeEntry) submitted(reply rustsimlan.UpdateReceipt, err error, now int64) {
	if err == nil && reply.State == "received" && reply.Request != "" && reply.Manifest != "" && reply.Epoch > 0 {
		row.Request, row.Manifest = reply.Request, reply.Manifest
		row.To = strconv.FormatUint(reply.Epoch, 10)
		row.Status = "received"
		return
	}
	var stage rustsimlan.UpdateError
	switch {
	case errors.Is(err, rustsimlan.ErrWrongPackage):
		row.finish("failed", "package", now)
	case errors.As(err, &stage) && stage != "transfer":
		switch stage {
		case "login", "status", "denied", "pending", "busy", "space", "preview_required", "target", "grant", "device", "line", "calls":
			row.finish("failed", string(stage), now)
		default:
			row.finish("unknown", "submission", now)
		}
	case errors.Is(err, rustsimlan.ErrInvalid):
		row.finish("failed", "target", now)
	default:
		row.finish("unknown", "submission", now)
	}
}

func (l *upgradeLog) receipt(device string, receipt rustsimlan.UpdateReceipt) {
	if receipt.Request == "" || receipt.Manifest == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.entries {
		row := &l.entries[i]
		if row.Device != device || row.Request != receipt.Request || row.Manifest != receipt.Manifest || row.To != strconv.FormatUint(receipt.Epoch, 10) {
			continue
		}
		if row.Status == "confirmed" || (row.Status == "rollback" && row.Reason != "reverted") {
			return
		}
		switch receipt.Phase {
		case "confirmed":
			row.finish("confirmed", "", time.Now().UnixMilli())
		case "restored":
			row.finish("rollback", "trial", time.Now().UnixMilli())
		default:
			return
		}
		l.saveLocked()
		return
	}
}

func (row *upgradeEntry) observe(d rustsimbt.DeviceView) {
	if row.Finished != 0 || row.Request == "" {
		return
	}
	if d.ID != row.Device || d.LineEpoch != row.Line || !d.Online || !d.Registered {
		row.interrupt()
		return
	}
	if d.Seen.UnixMilli() <= max(row.Started, row.Seen) {
		return
	}
	version := d.Resources.Version
	if version == 0 {
		version = d.Resources.Build
	}
	if version == 0 {
		row.interrupt()
		return
	}
	actual := strconv.FormatUint(version, 10)
	if actual == row.From && row.Seen != 0 && row.From != row.To {
		row.finish("rollback", "reverted", d.Seen.UnixMilli())
	} else if actual == row.To {
		if row.Seen == 0 {
			row.Seen = d.Seen.UnixMilli()
		} else if row.Status != "running" {
			row.Status = "running"
			// Stay observable through the trial even on a one-off owner login.
			// A subsequent return to the previous version is still significant.
			row.Seen = d.Seen.UnixMilli()
		}
	} else {
		row.interrupt()
	}
}

func (row *upgradeEntry) interrupt() {
	row.Seen = 0
	if row.Status == "running" {
		row.Status = "received"
	}
}

type installerStatus struct {
	Tag    string
	Status string
	At     int64
}

func (l *upgradeLog) native(s installerStatus) {
	if !nativeTag.MatchString(s.Tag) || s.At <= 0 {
		return
	}
	reason := ""
	switch s.Status {
	case "success":
	case "rollback":
		reason = "trial"
	case "rollback_failed":
		reason = "restore"
	case "failed":
		reason = "install"
	default:
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, old := range l.entries {
		if old.Source == "native" && old.To == s.Tag && old.Finished/1000 == s.At && old.Status == s.Status {
			return
		}
	}
	for i := range l.entries {
		row := &l.entries[i]
		if row.Source != "native" || row.To != s.Tag {
			continue
		}
		if row.Started/1000 > s.At {
			return
		}
		if row.Finished == 0 || row.Status == "unknown" {
			row.finish(s.Status, reason, s.At*1000)
			l.saveLocked()
			return
		}
	}
	// A pre-existing worker receipt has no reliable start time.
	row := upgradeEntry{upgradeSummary: upgradeSummary{ID: uuid.NewString(), Source: "native", To: s.Tag}}
	row.finish(s.Status, reason, s.At*1000)
	l.insertLocked(row)
}

func (l *upgradeLog) managed(op updatecheck.Operation, from string) {
	if op.ID == "" {
		return
	}
	start, err := time.Parse(time.RFC3339, op.StartedAt)
	if err != nil {
		return
	}
	id := "managed-" + op.ID
	l.mu.Lock()
	defer l.mu.Unlock()
	row := upgradeEntry{upgradeSummary: upgradeSummary{ID: id, Source: "managed", From: from, To: op.TargetVersion, Status: "pending", Started: start.UnixMilli()}}
	index := -1
	for i, old := range l.entries {
		if old.ID == id {
			if old.Finished != 0 && (old.Status != "unknown" || op.State == updatecheck.OperationRunning) {
				return
			}
			index = i
			row = old
			break
		}
	}
	at, err := time.Parse(time.RFC3339, op.FinishedAt)
	if err != nil {
		at = time.Now()
	}
	switch op.State {
	case updatecheck.OperationRunning:
	case updatecheck.OperationSucceeded:
		row.finish("success", "", at.UnixMilli())
	case updatecheck.OperationFailed:
		if op.ErrorCode == "apply_and_rollback_failed" {
			row.finish("rollback_failed", "restore", at.UnixMilli())
			break
		}
		row.finish("failed", "install", at.UnixMilli())
		for _, c := range op.Components {
			if c.State == updatecheck.OperationComponentRolledBack {
				row.finish("rollback", "trial", at.UnixMilli())
			}
		}
	default:
		return
	}
	if index < 0 {
		l.insertLocked(row)
		return
	} else {
		if row == l.entries[index] {
			return
		}
		l.entries[index] = row
	}
	l.saveLocked()
}

func (l *upgradeLog) expire(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	for i := range l.entries {
		row := &l.entries[i]
		if row.Finished != 0 || now.UnixMilli()-row.Started < (15*time.Minute).Milliseconds() {
			continue
		}
		if row.Status == "running" {
			row.finish("running", "unverified", row.Seen)
		} else {
			row.finish("unknown", "timeout", now.UnixMilli())
		}
		changed = true
	}
	if changed {
		l.saveLocked()
	}
}

// Only read observations and receipts. Never re-submit an interrupted install.
func (api *API) watchUpgrades(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for tick := 0; ctx.Err() == nil; tick++ {
		api.refreshUpgrades(ctx, tick%6 == 0)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (api *API) refreshUpgrades(ctx context.Context, periodic bool) {
	log := &api.hub.upgrades
	native, managed := periodic, periodic
	pending := map[string]upgradeEntry{}
	log.mu.Lock()
	for _, row := range log.entries {
		if row.Finished != 0 {
			continue
		}
		switch row.Source {
		case "native":
			native = true
		case "managed":
			managed = true
		default:
			if _, ok := pending[row.Device]; !ok && row.Request != "" {
				pending[row.Device] = row
			}
		}
	}
	log.mu.Unlock()
	if native {
		var s installerStatus
		if b, err := os.ReadFile(filepath.Join(nativeRoot(), "native-status.json")); err == nil && json.Unmarshal(b, &s) == nil {
			log.native(s)
		}
	}
	if managed && api.updateManager != nil {
		limit, cancel := context.WithTimeout(ctx, 3*time.Second)
		op, err := api.updateManager.Status(limit)
		cancel()
		if err == nil {
			log.managed(op, "")
		}
	}
	// Background observation only consumes existing fleet snapshots. It must
	// not open extra device sessions or contend with an installation.
	if len(pending) > 0 && api.rustTransport != nil {
		views := make(map[string]rustsimbt.DeviceView)
		for _, d := range api.rustTransport.List() {
			views[d.ID] = d
		}
		for id, row := range pending {
			log.change(row.ID, func(current *upgradeEntry) { current.observe(views[id]) })
		}
	}
	log.expire(time.Now())
}
