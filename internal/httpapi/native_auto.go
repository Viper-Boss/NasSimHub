// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/autoupdate"
)

type nativeView struct {
	Supported bool     `json:"supported"`
	Phase     string   `json:"phase"`
	Previous  []string `json:"previous"`
}

func (api *API) canAutoInstall() bool {
	return os.Getenv("NASSIMHUB_NATIVE_LAYOUT") == "fnos" && nativeSupported() &&
		regularFile(nativeKeyPath) && api.nativeWorkerUsesCache() &&
		regularFile("/etc/systemd/system/multi-user.target.wants/nassimhub-native.path") &&
		regularFile("/usr/local/lib/nassimhub/fnos_layout.py")
}

func (api *API) nativePending() bool {
	return api.hub.dir != "" && (regularFile(filepath.Join(api.hub.dir, "native-request.json")) ||
		regularFile(filepath.Join(nativeRoot(), "native-fnos-transaction.json")))
}

// Never follow a user-supplied path or infer rollback order from file dates.
func previousTags(root string) []string {
	tags := []string{}
	path, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
	releases := filepath.Join(root, "releases")
	for err == nil && filepath.Dir(path) == releases && len(tags) < 2 {
		prev, e := os.ReadFile(filepath.Join(path, "PREVIOUS"))
		if e != nil {
			break
		}
		next := strings.TrimSpace(string(prev))
		if filepath.Dir(next) != releases || filepath.Clean(next) != next || next == path {
			break
		}
		resolved, e := filepath.EvalSymlinks(next)
		if e != nil || resolved != next {
			break
		}
		data, e := os.ReadFile(filepath.Join(next, "NATIVE_VERSION"))
		tag := strings.TrimSpace(string(data))
		if e != nil || !nativeTag.MatchString(tag) || !strings.HasPrefix(filepath.Base(next), "native-"+tag+"-") || !regularFile(filepath.Join(next, "modemdeck")) || !regularFile(filepath.Join(next, "web/index.html")) {
			break
		}
		if len(tags) > 0 && !isForward(tags[len(tags)-1], tag) {
			break
		}
		tags = append(tags, tag)
		path = next
	}
	return tags
}

func (api *API) nativeAutoView() nativeView {
	v := nativeView{Supported: api.canAutoInstall(), Previous: previousTags(nativeRoot()), Phase: "watching"}
	if p := api.nativePhase.Load(); p != nil {
		v.Phase = *p
	}
	if api.nativePending() {
		v.Phase = "submitted"
	}
	return v
}

func (api *API) runNativeAuto(ctx context.Context, m *autoupdate.Manager) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			phase := api.nativeStep(ctx, m)
			api.nativePhase.Store(&phase)
			wait := 30 * time.Second
			if phase == "source" || phase == "backup" {
				wait = 5 * time.Minute
			}
			timer.Reset(wait)
		}
	}
}

// Only install the newest stable release still listed on GitHub. Neither an
// offline restore nor a signed peer feed alone is an unattended install order.
func autoCandidate(s autoupdate.Status, tag, current string, now time.Time) bool {
	if !s.Settings.InstallHub || !s.Settings.Auto || s.Settings.Channel != "stable" || s.Checking ||
		s.Checked.IsZero() || s.Checked.After(now) || now.Sub(s.Checked) > 6*time.Hour ||
		!nativeTag.MatchString(current) || !nativeTag.MatchString(tag) || strings.Contains(tag, "-") || !isForward(tag, current) {
		return false
	}
	for _, r := range s.Latest {
		if r.Kind == autoupdate.Hub && r.Tag == tag {
			return true
		}
	}
	return false
}

func (api *API) nativeStep(ctx context.Context, m *autoupdate.Manager) string {
	status := m.Status()
	if !status.Settings.InstallHub {
		return "watching"
	}
	if !api.canAutoInstall() {
		return "workerMissing"
	}
	if api.nativePending() {
		return "submitted"
	}
	tag, ok := m.HubReady()
	current := api.nativeCurrent()
	if !ok || !autoCandidate(status, tag, current, time.Now()) {
		return "watching"
	}
	if hold := api.automaticWorkHold(time.Now()); hold != "" {
		return hold
	}
	guard := filepath.Join(api.hub.dir, "updates", "native-attempt.json")
	if blockedNative(guard, tag, nativeRoot()) {
		return "held"
	}
	valid := func() bool {
		if api.automaticWorkHold(time.Now()) != "" {
			return false
		}
		ready, ok := m.HubReady()
		f := api.rollout.Load()
		if !ok || ready != tag || ctx.Err() != nil || api.nativePending() || api.nativeCurrent() != current ||
			f != nil && f.snapshot().active() || !autoCandidate(m.Status(), tag, current, time.Now()) {
			return false
		}
		if api.rustTransport != nil {
			for _, d := range api.rustTransport.List() {
				if d.InCall {
					return false
				}
			}
		}
		if api.communications == nil {
			return false
		}
		calls, e := api.communications.ActiveCalls(ctx)
		return e == nil && len(calls) == 0
	}
	if !valid() {
		return "waitingIdle"
	}
	item, err := lookupNative(ctx, "stable")
	if err != nil || item == nil || item.Tag != tag || !item.Packaged || item.Preview {
		return "source"
	}
	if !api.updateBusy.TryLock() {
		return "waitingIdle"
	}
	defer api.updateBusy.Unlock()
	if !valid() {
		return "waitingIdle"
	}
	if api.beforeHubUpdate(ctx) != nil {
		return "backup"
	}
	if !valid() {
		return "waitingIdle"
	}
	history := api.hub.upgrades.start("native", "", current, tag, 0)
	if err := submitOnce(guard, api.hub.dir, tag); err != nil {
		api.hub.upgrades.failure(history, "queue")
		return "held"
	}
	return "submitted"
}

// An interrupted submission or rollback must not create a reboot loop, even
// after the old API takes over. Manual recovery remains available.
func blockedNative(guard, tag, root string) bool {
	var attempted string
	if b, e := os.ReadFile(guard); e == nil {
		if json.Unmarshal(b, &attempted) != nil || !nativeTag.MatchString(attempted) || !isForward(tag, attempted) {
			return true
		}
	} else if !os.IsNotExist(e) {
		return true
	}
	var result installerStatus
	if b, e := os.ReadFile(filepath.Join(root, "native-status.json")); e == nil {
		if json.Unmarshal(b, &result) != nil || result.Status == "rollback_failed" || result.Status == "switching" || result.Status == "checking" || result.Tag == tag {
			return true
		}
	} else if !os.IsNotExist(e) {
		return true
	}
	return false
}

func submitOnce(guard, dir, tag string) error {
	if err := writeHomeSIMJSON(guard, tag); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(guard))
	if err != nil {
		return err
	}
	defer d.Close()
	if err = d.Sync(); err != nil {
		return err
	}
	return queueNative(dir, tag)
}
