// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/human-agent65535/modemdeck/internal/autoupdate"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

// One explicit opt-in. No fleet wildcard or automatic promotion after a trial.
type stickPilot struct {
	ID      string `json:"id,omitempty"`
	Board   string `json:"board,omitempty"`
	State   string `json:"state"`
	Epoch   uint64 `json:"epoch,omitempty"`
	Pin     string `json:"pin,omitempty"`
	Checked int64  `json:"checked,omitempty"`
}

func (api *API) pilotPath() string {
	if api.hub.dir == "" {
		return ""
	}
	return filepath.Join(api.hub.dir, "updates", "stick-pilot.json")
}
func readPilot(path string) stickPilot {
	raw, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return stickPilot{State: "off"}
	}
	var p stickPilot
	if e != nil || json.Unmarshal(raw, &p) != nil {
		return stickPilot{State: "stopped"}
	}
	return p
}
func savePilot(path string, p stickPilot) error {
	data, e := json.Marshal(p)
	if e != nil {
		return e
	}
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".pilot-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func stickTarget(d rustsimbt.DeviceView) (rustsimbt.UpdateTarget, bool) {
	r := d.Paths.WiFi
	if r == nil || d.Transport == "usb" && d.Paths.USB != nil {
		r = d.Paths.USB
	}
	version := d.Resources.Version
	if version == 0 {
		version = d.Resources.Build
	}
	if r == nil || version == 0 || d.LineEpoch == 0 {
		return rustsimbt.UpdateTarget{}, false
	}
	return rustsimbt.UpdateTarget{Address: r.Address, Certificate: r.Certificate, Installed: version, LineEpoch: d.LineEpoch}, true
}
func pilotHealthy(d rustsimbt.DeviceView) bool {
	if !d.Online || !d.UpdateAuthorized || d.InCall || !d.Registered || time.Since(d.Seen) > 90*time.Second || d.Seen.After(time.Now().Add(time.Second)) {
		return false
	}
	for _, a := range d.Diagnostics.Alerts {
		switch a {
		case "hot", "space", "data", "storage_error", "offline":
			return false
		}
	}
	return true
}
func (api *API) pilotDevice(id string) rustsimbt.DeviceView {
	for _, d := range api.rustTransport.List() {
		if d.ID == id {
			return d
		}
	}
	return rustsimbt.DeviceView{}
}
func (api *API) configurePilot(w http.ResponseWriter, r *http.Request, id, board string, t rustsimbt.UpdateTarget) {
	if !secureManagementRequest(r) || !api.updateBusy.TryLock() {
		writeError(w, 409, "rsh_busy", "Update busy", "")
		return
	}
	defer api.updateBusy.Unlock()
	p := stickPilot{State: "off"}
	if id != "" {
		d := api.pilotDevice(id)
		target, ok := stickTarget(d)
		if !ok || target != t || !pilotHealthy(d) || !slices.Contains(autoupdate.Boards, board) {
			writeError(w, 409, "rsh_denied", "Check target and permissions", "")
			return
		}
		p = stickPilot{ID: id, Board: board, State: "armed", Pin: t.Certificate}
	}
	if savePilot(api.pilotPath(), p) != nil {
		writeError(w, 500, "rsh_unknown", "Cannot persist setting", "")
		return
	}
	writeJSON(w, 200, p)
}
func (api *API) runPilot(ctx context.Context, m *autoupdate.Manager) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if !api.updateBusy.TryLock() {
				continue
			}
			api.pilotTick(ctx, m)
			api.updateBusy.Unlock()
		}
	}
}
func (api *API) pilotTick(ctx context.Context, m *autoupdate.Manager) {
	path := api.pilotPath()
	p := readPilot(path)
	// A crash after arming the submit guard is ambiguous. Never resubmit.
	if p.State == "installing" {
		p.State = "stopped"
		_ = savePilot(path, p)
		return
	}
	if p.State != "armed" || p.ID == "" || p.Pin == "" || !slices.Contains(autoupdate.Boards, p.Board) || time.Now().Unix()-p.Checked < 21600 {
		return
	}
	d := api.pilotDevice(p.ID)
	t, ok := stickTarget(d)
	stop := func() { p.State = "stopped"; _ = savePilot(path, p) }
	if d.ID == "" || !d.UpdateAuthorized || ok && t.Certificate != p.Pin {
		stop()
		return
	}
	if !ok || !pilotHealthy(d) {
		return
	}
	lookup, cancel := context.WithTimeout(ctx, 3*time.Minute)
	pkg, epoch, manifest, e := m.StableStick(lookup, p.Board, t.Installed)
	cancel()
	p.Checked = time.Now().Unix()
	if errors.Is(e, autoupdate.ErrPilotSignature) {
		stop()
		return
	}
	if e != nil {
		p.Checked -= 19800
		_ = savePilot(path, p)
		return
	}
	if len(pkg) == 0 {
		_ = savePilot(path, p)
		return
	}
	d = api.pilotDevice(p.ID)
	live, ok := stickTarget(d)
	if !ok || !pilotHealthy(d) || live != t {
		return
	}
	if d.Resources.AppFree == nil || *d.Resources.AppFree < 2*uint64(len(pkg))+(32<<20) {
		return
	}
	p.Epoch = epoch
	p.State = "installing"
	if savePilot(path, p) != nil {
		return
	}
	caller := "pilot-" + rand.Text()
	send := func(hash string) (rustsimlan.UpdateReceipt, error) {
		attempt, end := context.WithTimeout(ctx, 60*time.Second)
		defer end()
		return api.rustTransport.SignedUpdate(attempt, caller, p.ID, "", "", pkg, hash, t)
	}
	preview, e := send("")
	if e != nil || !preview.Verified || preview.State != "preview" || preview.Manifest != manifest || preview.Epoch != epoch || epoch <= t.Installed || !pilotHealthy(api.pilotDevice(p.ID)) {
		stop()
		return
	}
	receipt, e := send(manifest)
	if e != nil || receipt.State != "received" || receipt.Request == "" || receipt.Manifest != manifest || receipt.Epoch != epoch {
		stop()
		return
	}
	if !api.watchPilot(ctx, p.ID, t, receipt) {
		stop()
		return
	}
	p.State = "armed"
	_ = savePilot(path, p)
}

func sameReceipt(a, b rustsimlan.UpdateReceipt) bool {
	return a.Request != "" && a.Request == b.Request && a.Epoch == b.Epoch && a.Manifest == b.Manifest
}
func (api *API) watchPilot(ctx context.Context, id string, initial rustsimbt.UpdateTarget, receipt rustsimlan.UpdateReceipt) bool {
	wait, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	timer := time.NewTicker(8 * time.Second)
	defer timer.Stop()
	seen := time.Now()
	n := 0
	switched := false
	for {
		select {
		case <-wait.Done():
			return false
		case <-timer.C:
			d := api.pilotDevice(id)
			if !d.Online {
				n = 0
				continue
			}
			if !d.Seen.After(seen) {
				continue
			}
			seen = d.Seen
			t, ok := stickTarget(d)
			if !ok || t.Certificate != initial.Certificate || t.Address != initial.Address || t.LineEpoch != initial.LineEpoch || !d.UpdateAuthorized {
				return false
			}
			if t.Installed == receipt.Epoch {
				switched = true
			} else if switched || t.Installed != initial.Installed {
				return false
			}
			if !pilotHealthy(d) {
				n = 0
				continue
			}
			probe, end := context.WithTimeout(wait, 12*time.Second)
			got, e := api.rustTransport.UpdateReceipt(probe, id, t)
			end()
			if e != nil {
				n = 0
				continue
			}
			if !sameReceipt(receipt, got) || got.Phase == "restored" {
				return false
			}
			if !switched || got.Phase != "confirmed" {
				n = 0
				continue
			}
			n++
			if n == 2 {
				return true
			}
		}
	}
}
