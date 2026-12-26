// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

// Legacy state is read only to retire the old unattended installation setting.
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

// Older releases used this file to arm unattended installs. Ignore it even
// if it is unreadable. Clear the opt-in for a possible software rollback.
func (api *API) retirePilot() {
	path := api.pilotPath()
	if path != "" && readPilot(path).State != "off" {
		if savePilot(path, stickPilot{State: "off"}) != nil {
			api.hub.event("warning", "旧版自动安装设置未能清除。当前版本不会沿用旧授权。")
		}
	}
}
