// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"slices"
	"time"
)

// Per SIM generation, in memory only. Never include contact or message data.
type HealthPoint struct {
	At          time.Time `json:"at"`
	Temperature *float64  `json:"temperature"`
	CPU         *float64  `json:"cpu"`
	Signal      *int      `json:"signal"`
	RSRP        *int      `json:"rsrp"`
	Memory      *int      `json:"memory"`
	Free        *uint64   `json:"free"`
	Uptime      uint64    `json:"uptime"`
}
type Diagnostics struct {
	Layers         LineLayers    `json:"layers"`
	Incidents      []Incident    `json:"incidents,omitempty"`
	Availability   Availability  `json:"availability"`
	SystemHealth   *SystemHealth `json:"system_health,omitempty"`
	VoiceAt        *time.Time    `json:"voice_at,omitempty"`
	VoiceRoaming   bool          `json:"voice_roaming,omitempty"`
	OnlineSeconds  *uint64       `json:"online_seconds,omitempty"`
	onlineFrom     time.Time
	SIMState       string        `json:"sim_state,omitempty"`
	History        []HealthPoint `json:"history"`
	SMSReadFailed  bool          `json:"sms_read_failed"`
	SMSAckFailed   bool          `json:"sms_ack_failed"`
	ReadSyncFailed bool          `json:"read_sync_failed"`
	Pending        int           `json:"pending"`
	Voice          string        `json:"voice"`
	PCM            int           `json:"pcm"`
	Signal         *int          `json:"signal"`
	RSRP           *int          `json:"rsrp"`
	Switches       int           `json:"switches"`
	Restarts       int           `json:"restarts"`
	Alerts         []string      `json:"alerts"`
	lastPath       string
	lastErrors     uint64
	restartUntil   time.Time
	storageUntil   time.Time
}

// OnlineSeconds covers only the current observed transport session. A
// restart, SIM replacement, failed poll or gap breaks continuity.
func (d *Diagnostics) trackConnection(connected bool, previous, now time.Time, uptime uint64) {
	restarted := len(d.History) > 0 && uptime > 0 && d.History[len(d.History)-1].Uptime > uptime
	if !connected || restarted || d.onlineFrom.IsZero() || now.Before(previous) || now.Sub(previous) > time.Minute {
		d.onlineFrom = now
	}
	seconds := uint64(now.Sub(d.onlineFrom) / time.Second)
	d.OnlineSeconds = &seconds
}

func (d *Diagnostics) record(p *managedPeer, s LineStatus, now time.Time) {
	r := p.resources
	// Only the signed state from the Core is evidence of a SIM fault.
	// Older nodes omit it and redact identifiers even for registered SIMs.
	d.SIMState = ""
	switch s.SIMState {
	case "locked", "absent", "observing", "unavailable":
		if s.CellularState != "registered" {
			d.SIMState = s.SIMState
		}
	case "ready":
		d.SIMState = s.SIMState
	}
	d.Signal = nil
	if v := s.SignalPercent; v != nil && *v >= 0 && *v <= 100 && s.CellularState == "registered" {
		d.Signal = v
	}
	d.RSRP = nil
	if v := s.SignalRSRP; v != nil && *v >= -160 && *v <= -40 &&
		s.CellularState == "registered" && slices.Contains(s.AccessTechnologies, "lte") {
		d.RSRP = v
	}
	d.PCM = 0
	if s.CallsSupported && (s.PCMRate == 8000 || s.PCMRate == 16000) {
		d.PCM = s.PCMRate
	}
	if !s.SMSSupported || !p.profile.settings().Sync {
		d.SMSReadFailed = false
	}
	if len(p.ids) == 0 && !d.SMSReadFailed {
		d.SMSAckFailed = false
	}
	path := p.routes.Current()
	if d.lastPath != "" && path != "" && path != d.lastPath {
		d.Switches++
	}
	d.lastPath = path
	d.Alerts = nil
	if r.StorageErrors != nil {
		if *r.StorageErrors > d.lastErrors {
			d.storageUntil = now.Add(150 * time.Second)
		}
		d.lastErrors = *r.StorageErrors
	}
	if n := len(d.History); n > 0 {
		last := d.History[n-1]
		if r.Uptime > 0 && last.Uptime > r.Uptime {
			d.Restarts++
			d.restartUntil = now.Add(time.Minute)
		} else if now.Sub(last.At) < 15*time.Second {
			return
		}
	}
	var memory *int
	if r.Available != nil && r.Memory != 0 && *r.Available <= r.Memory {
		pct := int(100 * float64(r.Memory-*r.Available) / float64(r.Memory))
		memory = &pct
	}
	d.History = append(d.History, HealthPoint{
		At: now, Temperature: r.Temperature, CPU: r.CPU, Signal: d.Signal,
		RSRP: d.RSRP, Memory: memory, Free: r.AppFree, Uptime: r.Uptime,
	})
	if len(d.History) > 120 {
		d.History = d.History[1:]
	}
}

func (d Diagnostics) view(p *managedPeer) Diagnostics {
	d = d.serviceView(p)
	d.Layers = p.layers(d, time.Now())
	d.Incidents = slices.Clone(p.observed.changes)
	if !p.online && d.Layers.Management == "online" {
		d.Alerts = []string{"line_pending"}
	} else if p.online && d.Availability.State == "online" {
		if d.Layers.IMS == "unregistered" || d.Layers.IMS == "no_imsa" {
			d.Alerts = append(d.Alerts, "ims_pending")
		}
	}
	return d
}

func (d Diagnostics) serviceView(p *managedPeer) Diagnostics {
	d.History = append([]HealthPoint(nil), d.History...)
	d.Alerts = append([]string{}, d.Alerts...)
	d.Voice = "unknown"
	now := time.Now()
	d.Availability = d.Availability.snapshot(p, now)
	if d.Availability.State != "online" || !d.SystemHealth.valid() || p.last.IsZero() || now.Before(p.last) || now.Sub(p.last) > time.Duration(150-d.SystemHealth.Age)*time.Second {
		d.SystemHealth = nil
	} else {
		copyHealth := *d.SystemHealth
		copyHealth.Age += uint64(now.Sub(p.last) / time.Second)
		d.SystemHealth = &copyHealth
		d.Alerts = append(d.Alerts, d.SystemHealth.alerts()...)
		if r := d.SystemHealth.Radio; r != nil && r.Last != nil && p.resources.Uptime >= *r.Last && p.resources.Uptime-*r.Last <= 300 {
			d.Alerts = append(d.Alerts, "modem_reset")
		}
	}
	if d.Availability.State == "stale" {
		d.Alerts = append(d.Alerts, "stale_link")
	}
	if !p.online {
		d.OnlineSeconds = nil
		d.Alerts = []string{"offline"}
		d.SIMState = ""
		d.PCM = 0
		d.Signal = nil
		d.RSRP = nil
		return d
	}
	if time.Now().Before(d.restartUntil) {
		d.Alerts = append(d.Alerts, "restart")
	}
	if time.Now().Before(d.storageUntil) {
		d.Alerts = append(d.Alerts, "storage_error")
	}
	if p.line.State != "registered" {
		switch d.SIMState {
		case "locked", "absent":
			d.Alerts = append(d.Alerts, "sim_"+d.SIMState)
			d.PCM = 0
		default:
			d.Alerts = append(d.Alerts, "network")
		}
	} else if v := p.line.NodeVoice; v != nil && !v.CheckedAt.After(time.Now()) && time.Since(v.CheckedAt) <= 24*time.Hour {
		d.Voice = v.Result
		d.VoiceAt = &v.CheckedAt
		d.VoiceRoaming = v.Roaming
	} else if v := p.profile.VoiceCheck.forLine(p.epoch, time.Now()); v != nil {
		d.Voice = v.Result
		d.VoiceAt = &v.CheckedAt
	}
	if !p.profile.settings().Calls {
		d.PCM = 0
	}
	if p.profile.settings().Sync && d.SIMState != "locked" && d.SIMState != "absent" {
		d.Pending = len(p.ids)
		if d.SMSReadFailed || d.SMSAckFailed || d.ReadSyncFailed {
			d.Alerts = append(d.Alerts, "sms")
		}
	}
	r := p.resources
	if r.Temperature != nil && *r.Temperature >= 75 {
		d.Alerts = append(d.Alerts, "hot")
	}
	if r.AppFree != nil && r.AppTotal != nil && *r.AppTotal > 0 && *r.AppFree <= *r.AppTotal && *r.AppFree <= 32<<20 {
		d.Alerts = append(d.Alerts, "space")
	}
	if r.DataFree != nil && r.DataTotal != nil && *r.DataTotal > 0 && *r.DataFree <= *r.DataTotal/20 {
		d.Alerts = append(d.Alerts, "data")
	}
	return d
}

// AlertCounts never exports a device identifier, SIM, path or message.
func (f *Fleet) AlertCounts() map[string]int {
	counts, _ := f.AlertSummary()
	return counts
}

func (f *Fleet) AlertSummary() (map[string]int, []string) {
	counts := make(map[string]int)
	peers := f.all()
	if len(peers) == 0 {
		return counts, []string{}
	}
	verified := clearCandidates()
	for _, p := range peers {
		p.mu.Lock()
		d := p.diagnostics
		d.History = nil
		view := d.view(p)
		device := DeviceView{Diagnostics: view, Resources: p.resources, Policy: p.profile.settings(), Online: p.online, Registered: p.online && p.line.State == "registered"}
		verified = slices.DeleteFunc(verified, func(code string) bool { return !device.ConfirmedClear(code) })
		alerts := view.Alerts
		// Status stays immediately unavailable for call control. Suppress
		// notification noise during short retries and planned maintenance.
		if !p.online && (view.Availability.State == "retrying" || view.Availability.State == "updating") {
			alerts = nil
		}
		p.mu.Unlock()
		for _, code := range alerts {
			counts[code]++
		}
	}
	return counts, verified
}
