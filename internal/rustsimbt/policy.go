// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"strings"
	"time"
)

type Policy struct {
	Sync    bool `json:"sync_sms"`
	Forward bool `json:"forward_sms"`
	Calls   bool `json:"calls"`
	Send    bool `json:"send_sms"`
}

func DefaultPolicy() Policy  { return Policy{Sync: true, Calls: true, Send: true} }
func (p Policy) valid() bool { return p.Sync || !p.Forward }
func (p Profile) settings() Policy {
	if p.Policy == nil {
		return DefaultPolicy()
	}
	return *p.Policy
}

// Only publish incoming messages to NAS forwarding destinations when opted in.
// Importing a message and acknowledging its durable storage are separate.
func (f *Fleet) AllowForward(endpoint string) bool {
	if !f.OwnsEndpoint(endpoint) {
		return true
	}
	agent, _, ok := strings.Cut(strings.TrimPrefix(endpoint, fleetPrefix), ":")
	if !ok {
		return false
	}
	f.mu.RLock()
	p := f.peers[agent]
	f.mu.RUnlock()
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	policy := p.profile.settings()
	return policy.Sync && policy.Forward && p.epoch > 0 && endpoint == endpointID(agent, p.epoch)
}

func (f *Fleet) UpdatePolicy(id string, policy Policy) (DeviceView, error) {
	return f.changePolicy(id, policy, 0)
}

// Restore by revision, never by a mutable position in the list.
func (f *Fleet) RestorePolicy(id string, revision int64) (DeviceView, error) {
	if revision <= 0 {
		return DeviceView{}, ErrInvalid
	}
	return f.changePolicy(id, Policy{}, revision)
}

func (f *Fleet) changePolicy(id string, policy Policy, revision int64) (DeviceView, error) {
	if !policy.valid() {
		return DeviceView{}, ErrInvalid
	}
	f.edit.Lock()
	defer f.edit.Unlock()
	f.mu.RLock()
	p := f.peers[id]
	f.mu.RUnlock()
	if p == nil {
		return DeviceView{}, ErrInvalid
	}
	others := f.profiles(id)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.updating {
		return DeviceView{}, ErrDenied
	}
	if revision != 0 {
		found := false
		for _, saved := range p.profile.Backups {
			if saved.Revision == revision && saved.Policy.valid() {
				policy = saved.Policy
				found = true
				break
			}
		}
		if !found {
			return DeviceView{}, ErrInvalid
		}
	}
	if policy == p.profile.settings() {
		return p.viewLocked(), nil
	}
	if (revision != 0 || policy.Calls != p.profile.settings().Calls) && (len(p.call) > 0 || p.client.OwnedCall() != "") {
		return DeviceView{}, ErrDenied
	}
	profile := p.profile
	profile.Backups = profile.snapshot(time.Now())
	profile.Policy = &policy
	if e := f.save(append(others, profile)); e != nil {
		return DeviceView{}, e
	}
	p.installPolicy(profile)
	return p.viewLocked(), nil
}

func (p *managedPeer) installPolicy(profile Profile) {
	p.profile.Policy = profile.Policy
	p.profile.Backups = profile.Backups
	policy := profile.settings()
	if !policy.Sync {
		p.messages = nil
		p.ids = nil
	}
	caps := &p.line.Capabilities
	if !policy.Send {
		caps.SendMessage = false
	}
	if !policy.Calls {
		caps.Dial = false
		caps.AnswerCall = false
		caps.RejectCall = false
		caps.HangupCall = false
		caps.SendDTMF = false
		caps.VoiceInterface = false
		caps.Media = false
		p.line.AudioPort = ""
	}
}

type PolicyBackup struct {
	Revision int64  `json:"revision"`
	Policy   Policy `json:"policy"`
}

func (p Profile) snapshot(now time.Time) []PolicyBackup {
	n := now.UnixMilli()
	if len(p.Backups) > 0 && n <= p.Backups[0].Revision {
		n = p.Backups[0].Revision + 1
	}
	return append([]PolicyBackup{{n, p.settings()}}, p.Backups[:min(len(p.Backups), 7)]...)
}

type Resources struct {
	AppFree       *uint64  `json:"app_storage_free_bytes"`
	AppTotal      *uint64  `json:"app_storage_total_bytes"`
	DataFree      *uint64  `json:"data_storage_free_bytes"`
	DataTotal     *uint64  `json:"data_storage_total_bytes"`
	Reconnects    *uint64  `json:"observer_reconnects"`
	StorageErrors *uint64  `json:"observer_storage_errors"`
	Technologies  []string `json:"access_technologies,omitempty"`
	Version       uint64   `json:"firmware_epoch"`
	Build         uint64   `json:"build_epoch"`
	Temperature   *float64 `json:"temperature_c"`
	Busy          uint64   `json:"cpu_busy_ticks"`
	Total         uint64   `json:"cpu_total_ticks"`
	CPU           *float64 `json:"cpu_percent"`
	Memory        uint64   `json:"memory_total_bytes"`
	Available     *uint64  `json:"memory_available_bytes"`
	Uptime        uint64   `json:"uptime_seconds"`
	Storage       uint64   `json:"storage_total_bytes"`
	Free          *uint64  `json:"storage_free_bytes"`
}

func (r *Resources) measure(prev Resources) {
	r.CPU = nil
	if prev.Total > 0 && r.Total > prev.Total && r.Busy >= prev.Busy && r.Busy-prev.Busy <= r.Total-prev.Total {
		pct := 100 * float64(r.Busy-prev.Busy) / float64(r.Total-prev.Total)
		r.CPU = &pct
	}
}
