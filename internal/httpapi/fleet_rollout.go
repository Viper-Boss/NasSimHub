// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/autoupdate"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

type rolloutChange struct {
	Revision    uint64   `json:"revision"`
	IDs         []string `json:"ids"`
	Acknowledge bool     `json:"acknowledge"`
}

type rolloutView struct {
	Queue         []string `json:"queue,omitempty"`
	Revision      uint64   `json:"revision"`
	IDs           []string `json:"ids"`
	Stage         string   `json:"stage"`
	Reason        string   `json:"reason,omitempty"`
	Epoch         uint64   `json:"epoch,omitempty"`
	Index         int      `json:"index"`
	Next          int64    `json:"next,omitempty"`
	Since         int64    `json:"since,omitempty"`
	StableSeconds int64    `json:"stable_seconds,omitempty"`
}
type rolloutPin struct {
	Certificate string
	Line, From  uint64
}
type rolloutState struct {
	rolloutView
	Pins              map[string]rolloutPin
	Tag               string
	Digests           map[string]string
	Request, Manifest string
	Started           int64
}

func (s rolloutState) active() bool {
	return s.Stage == "submit" || s.Stage == "observe" || s.Stage == "next"
}
func (s *rolloutState) stop(reason string) {
	s.Stage = "paused"
	s.Reason = reason
	s.Next = 0
	s.Since = 0
	s.StableSeconds = 0
}
func (s rolloutState) valid() bool {
	if s.Stage == "off" {
		return len(s.IDs) == 0
	}
	if len(s.IDs) == 0 || len(s.IDs) > 32 || s.Index < 0 || s.Index > len(s.IDs) || len(s.Pins) != len(s.IDs) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range s.IDs {
		p := s.Pins[id]
		if id == "" || seen[id] || p.Certificate == "" || p.Line == 0 || p.From == 0 {
			return false
		}
		seen[id] = true
	}
	if s.Stage == "paused" || s.Stage == "waiting" || s.Stage == "done" {
		return true
	}
	for _, id := range s.Queue {
		if !seen[id] {
			return false
		}
		delete(seen, id)
	}
	return s.active() && s.Index < len(s.Queue) && s.Epoch > 0 && len(s.Digests) > 0 && s.Tag != "" && (s.Stage != "observe" || (s.Manifest != "" && s.Request != ""))
}

// Controls are deliberately independent of legacy pilot settings and download
// preferences. No device password, transport credential or session is persisted.
type fleetRollout struct {
	mu     sync.Mutex
	state  rolloutState
	path   string
	wake   chan struct{}
	list   func() []rustsimbt.DeviceView
	source interface {
		StableSet(context.Context, uint64) (autoupdate.StableSet, error)
		StableFile(context.Context, autoupdate.StableSet, string) ([]byte, uint64, string, error)
		Learn(string, string)
	}
	busy          *sync.Mutex
	history       *upgradeLog
	send          func(context.Context, string, []byte, string, rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error)
	receipt       func(context.Context, string, rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error)
	maintenance   func(time.Time) string
	nativePending func() bool
	lastSeen      time.Time
}

func newFleetRollout(api *API, m *autoupdate.Manager, path string) *fleetRollout {
	f := &fleetRollout{maintenance: api.automaticWorkHold, nativePending: api.nativePending, path: path, wake: make(chan struct{}, 1), list: api.rustTransport.List, source: m, busy: &api.updateBusy, history: &api.hub.upgrades,
		receipt: api.rustTransport.UpdateReceipt, send: func(ctx context.Context, id string, pkg []byte, manifest string, t rustsimbt.UpdateTarget) (rustsimlan.UpdateReceipt, error) {
			return api.submitStick(ctx, "background", "fleet-rollout-v1", id, "", "", pkg, manifest, t)
		}}
	f.load()
	return f
}
func (f *fleetRollout) load() {
	data, err := os.ReadFile(f.path)
	var s rolloutState
	switch {
	case os.IsNotExist(err):
		s.Stage = "off"
	case err != nil || json.Unmarshal(data, &s) != nil || !s.valid():
		s = rolloutState{}
		s.stop("storage")
	case s.Stage == "submit":
		s.stop("unknown")
	case s.Stage == "observe":
		s.Since = 0
		s.StableSeconds = 0
	}
	f.state = s
}
func (f *fleetRollout) snapshot() rolloutState { f.mu.Lock(); defer f.mu.Unlock(); return f.state }

// The intent must reach disk before the first byte of a real submission.
// A restart in that interval requires review, never a second upload.
func (f *fleetRollout) save(s rolloutState) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s.Revision != f.state.Revision || !s.valid() {
		return false
	}
	return f.persistLocked(s)
}

func (f *fleetRollout) persistLocked(s rolloutState) bool {
	if writeHomeSIMJSON(f.path, s) == nil {
		if d, err := os.Open(filepath.Dir(f.path)); err == nil {
			err = d.Sync()
			_ = d.Close()
			if err == nil {
				f.state = s
				return true
			}
		}
	}
	f.state.stop("storage")
	return false
}
func (api *API) blockManualRollout(w http.ResponseWriter) bool {
	f := api.rollout.Load()
	if api.nativePending() || f != nil && f.snapshot().active() {
		writeError(w, 409, "rsh_busy", "后台正在分批升级，请等待本轮结束", "")
		return true
	}
	return false
}
func (api *API) manageRollout(w http.ResponseWriter, r *http.Request, action string, in *rolloutChange) {
	f := api.rollout.Load()
	if f == nil || !secureManagementRequest(r) {
		writeError(w, 409, "not_ready", "需要 HTTPS 和已就绪的升级服务", "")
		return
	}
	if action != "rollout_status" {
		if in == nil || action != "rollout_pause" && !api.updateBusy.TryLock() {
			writeError(w, 409, "rsh_busy", "升级中，请稍后重试", "")
			return
		}
		if action != "rollout_pause" {
			defer api.updateBusy.Unlock()
		}
		if !f.change(action, *in) {
			writeError(w, 409, "rsh_changed", "设备、权限或升级状态已变化，请刷新", "")
			return
		}
	}
	writeJSON(w, 200, f.snapshot().rolloutView)
}
func (f *fleetRollout) change(action string, in rolloutChange) bool {
	s := f.snapshot()
	if s.Revision != in.Revision {
		return false
	}
	switch action {
	case "rollout_pause":
		if len(s.IDs) == 0 || s.Stage == "paused" {
			return false
		}
		s.stop("operator")
	case "rollout_check":
		if s.Stage != "waiting" && s.Stage != "done" {
			return false
		}
		s.Next = 0
	case "rollout_save":
		if len(in.IDs) > 32 || s.active() || s.Stage == "paused" && len(in.IDs) > 0 && !in.Acknowledge {
			return false
		}
		s = rolloutState{rolloutView: rolloutView{Revision: s.Revision, Stage: "off", IDs: slices.Clone(in.IDs)}, Pins: map[string]rolloutPin{}}
		devices := f.list()
		for _, id := range in.IDs {
			d, ok := findDevice(devices, id)
			t, valid := stickTarget(d)
			if !ok || !valid || !d.Online || !d.UpdateAuthorized || t.Certificate == "" || s.Pins[id].Line != 0 {
				return false
			}
			s.Pins[id] = rolloutPin{t.Certificate, t.LineEpoch, t.Installed}
			s.Stage = "waiting"
		}
	default:
		return false
	}
	s.Revision++
	// Optimistic revision for operator changes, while ticks cannot overwrite
	// settings saved during a release lookup.
	return f.applyChange(s, in.Revision)
}
func (f *fleetRollout) applyChange(s rolloutState, previous uint64) bool {
	if !s.valid() {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if previous != f.state.Revision || !f.persistLocked(s) {
		return false
	}
	select {
	case f.wake <- struct{}{}:
	default:
	}
	return true
}
func findDevice(ds []rustsimbt.DeviceView, id string) (rustsimbt.DeviceView, bool) {
	for _, d := range ds {
		if d.ID == id {
			return d, true
		}
	}
	return rustsimbt.DeviceView{}, false
}
func (f *fleetRollout) run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-f.wake:
		}
		f.tick(ctx, time.Now())
	}
}
func (s rolloutState) matches(release autoupdate.StableSet) bool {
	return s.Tag == release.Tag && s.Epoch == release.Epoch && maps.Equal(s.Digests, release.Digests)
}
func (s rolloutState) target(ds []rustsimbt.DeviceView, i int, now time.Time) (rustsimbt.DeviceView, rustsimbt.UpdateTarget, string) {
	id := s.IDs[i]
	if len(s.Queue) > 0 {
		id = s.Queue[i]
	}
	d, ok := findDevice(ds, id)
	p := s.Pins[id]
	t, valid := stickTarget(d)
	switch {
	case !ok:
		return d, t, "changed"
	case !d.Online || !valid || now.Sub(d.Seen) > 60*time.Second || d.Seen.After(now.Add(time.Second)):
		return d, t, "offline"
	case t.LineEpoch != p.Line || t.Certificate != p.Certificate:
		return d, t, "changed"
	case !d.UpdateAuthorized:
		return d, t, "grant"
	case d.InCall:
		return d, t, "call"
	case !d.Registered:
		return d, t, "registration"
	case slices.ContainsFunc(d.Diagnostics.Alerts, func(alert string) bool {
		switch alert {
		case "boot_fault", "disk_risk", "stale_link", "recovery_paused", "hot", "space", "data", "storage_error":
			return true
		}
		return false
	}):
		return d, t, "system_health"
	}
	return d, t, ""
}
func (f *fleetRollout) tick(parent context.Context, now time.Time) {
	s := f.snapshot()
	if s.Stage == "off" || s.Stage == "paused" || s.Next > now.Unix() || parent.Err() != nil {
		return
	}
	if s.Stage == "observe" {
		if !f.busy.TryLock() {
			return
		}
		defer f.busy.Unlock()
		if f.snapshot().Revision != s.Revision {
			return
		}
		ctx, cancel := context.WithTimeout(parent, 20*time.Second)
		defer cancel()
		f.observe(ctx, &s, now)
		// Report only fresh, authenticated samples, never elapsed browser time.
		s.StableSeconds = 0
		if s.Stage == "observe" && s.Since > 0 {
			s.StableSeconds = max(0, f.lastSeen.Unix()-s.Since)
		}
		f.save(s)
		return
	}
	if s.Stage == "submit" {
		s.stop("unknown")
		f.save(s)
		return
	}
	if f.deferAutomatic(&s, now) {
		// A long wait does not consume the in-window device timeout.
		if f.snapshot().Reason != s.Reason {
			f.save(s)
		}
		return
	}
	// Do not block the settings page while fetching a release listing.
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	devices := f.list()
	if s.Stage != "next" {
		s.Index = 0
		s.Stage = "waiting"
		s.Epoch = 0
		s.Digests = nil
		s.Tag = ""
		s.Pins = maps.Clone(s.Pins)
		s.Queue = nil
		for i, id := range s.IDs {
			_, t, why := s.target(devices, i, now)
			if why == "changed" || why == "grant" {
				s.stop(why)
				f.save(s)
				return
			}
			if why == "" || why == "call" || why == "registration" || why == "system_health" {
				p := s.Pins[id]
				p.From = t.Installed
				s.Pins[id] = p
			}
		}
	}
	minVersion := s.Pins[s.IDs[0]].From
	for _, p := range s.Pins {
		minVersion = min(minVersion, p.From)
	}
	release, err := f.source.StableSet(ctx, minVersion)
	if err != nil {
		if s.Stage == "next" {
			s.stop("source")
		} else {
			s.Reason = "source"
			s.Next = now.Add(30 * time.Minute).Unix()
		}
		f.save(s)
		return
	}
	if s.Stage == "next" {
		if !s.matches(release) {
			s.stop("changed")
			f.save(s)
			return
		}
	} else {
		if release.Epoch == 0 {
			s.Reason = "current"
			s.Next = now.Add(6 * time.Hour).Unix()
			f.save(s)
			return
		}
		s.Tag = release.Tag
		for _, id := range s.IDs {
			if s.Pins[id].From < release.Epoch {
				s.Queue = append(s.Queue, id)
			}
		}
		if len(s.Queue) == 0 {
			return
		}
		s.Epoch = release.Epoch
		s.Digests = release.Digests
		s.Stage = "next"
		s.Started = now.Unix()
	}
	s.Next = 0
	if !f.busy.TryLock() {
		return
	}
	defer f.busy.Unlock()
	if f.snapshot().Revision != s.Revision || f.nativePending != nil && f.nativePending() {
		return
	}
	if !f.ready(&s, time.Now()) {
		f.save(s)
		return
	}
	s.Reason = ""
	if !f.save(s) {
		return
	}
	f.install(ctx, &s, release)
	f.save(s)
}

func (f *fleetRollout) ready(s *rolloutState, now time.Time) bool {
	if f.deferAutomatic(s, now) {
		return false
	}
	devices := f.list()
	for i := 0; i <= s.Index; i++ {
		_, t, why := s.target(devices, i, now)
		if why != "" {
			if why == "changed" || why == "grant" || (i < s.Index && why != "call") || now.Unix()-s.Started > 3600 {
				s.stop(why)
			} else {
				s.Reason = why
				s.Next = now.Add(time.Minute).Unix()
			}
			return false
		}
		if i < s.Index && t.Installed != s.Epoch || i == s.Index && (t.Installed != s.Pins[s.Queue[i]].From || t.Installed >= s.Epoch) {
			s.stop("changed")
			return false
		}
	}
	return true
}
func (f *fleetRollout) install(ctx context.Context, s *rolloutState, set autoupdate.StableSet) {
	id := s.Queue[s.Index]
	for _, board := range autoupdate.Boards {
		if f.snapshot().Revision != s.Revision {
			return
		}
		pkg, epoch, manifest, err := f.source.StableFile(ctx, set, board)
		if err != nil || epoch != s.Epoch || manifest == "" {
			s.stop("signature")
			return
		}
		if f.snapshot().Revision != s.Revision || !f.ready(s, time.Now()) {
			return
		}
		_, target, problem := s.target(f.list(), s.Index, time.Now())
		if problem != "" || target.Installed != s.Pins[id].From {
			s.stop("changed")
			return
		}
		preview, err := f.send(ctx, id, pkg, "", target)
		if errors.Is(err, rustsimlan.ErrWrongPackage) {
			continue
		}
		if err != nil || !preview.Verified || preview.State != "preview" || preview.Manifest != manifest || preview.Epoch != epoch {
			s.stop("preview")
			return
		}
		space := preview.Space
		if space == nil || space.Upload > space.Free || space.Trial == nil || *space.Trial > space.Free || len(space.Protected) == 0 || space.Protected[0] != target.Installed {
			s.stop("space")
			return
		}
		f.source.Learn(id, board)
		if !f.ready(s, time.Now()) {
			return
		}
		s.Manifest = manifest
		s.Request = ""
		s.Stage = "submit"
		s.Started = time.Now().Unix()
		if !f.save(*s) || ctx.Err() != nil {
			s.stop("unknown")
			return
		}
		receipt, err := f.send(ctx, id, pkg, manifest, target)
		if err != nil || receipt.State != "received" || receipt.Request == "" || receipt.Manifest != manifest || receipt.Epoch != epoch {
			s.stop("unknown")
			return
		}
		s.Request = receipt.Request
		s.Stage = "observe"
		s.Since = 0
		f.lastSeen = time.Time{}
		return
	}
	s.stop("preview")
}

func (f *fleetRollout) observe(ctx context.Context, s *rolloutState, now time.Time) {
	if now.Unix()-s.Started > 1200 || now.Unix() < s.Started {
		s.stop("timeout")
		return
	}
	d, target, why := s.target(f.list(), s.Index, now)
	if why != "" {
		s.Since = 0
		s.Reason = why
		if why == "changed" || why == "grant" {
			s.stop(why)
		}
		return
	}
	id := s.Queue[s.Index]
	if target.Installed != s.Epoch && target.Installed != s.Pins[id].From {
		s.stop("changed")
		return
	}
	r, err := f.receipt(ctx, id, target)
	if err != nil {
		s.Since = 0
		s.Reason = "receipt"
		return
	}
	if r.Request != s.Request || r.Manifest != s.Manifest || r.Epoch != s.Epoch {
		s.stop("receipt")
		return
	}
	if f.history != nil {
		f.history.receipt(id, r)
	}
	if r.Phase == "restored" {
		s.stop("rollback")
		return
	}
	if target.Installed != s.Epoch || r.Phase != "confirmed" || r.State != "received" {
		if s.Since != 0 {
			s.stop("rollback")
			return
		}
		s.Since = 0
		s.Reason = "receipt"
		return
	}
	s.Reason = ""
	if !d.Seen.After(f.lastSeen) {
		return
	}
	if s.Since == 0 || d.Seen.Sub(f.lastSeen) > 45*time.Second {
		s.Since = d.Seen.Unix()
	}
	f.lastSeen = d.Seen
	wait := int64(45)
	if s.Index == 0 {
		wait = 120
	}
	if d.Seen.Unix()-s.Since < wait {
		return
	}
	s.Index++
	s.Since = 0
	s.Request = ""
	s.Manifest = ""
	s.Started = now.Unix()
	if s.Index == len(s.Queue) {
		s.Stage = "done"
		s.Next = now.Add(6 * time.Hour).Unix()
	} else {
		s.Stage = "next"
	}
}
