// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"
)

// Old firmware can omit these observations. Invalid optional telemetry must
// never turn a successful control request into a failed poll.
type RadioBoot struct {
	WiFi     *uint64 `json:"wifi"`
	Modem    *uint64 `json:"modem"`
	Resets   *uint64 `json:"resets"`
	Last     *uint64 `json:"last"`
	Reason   string  `json:"reason"`
	Recovery *uint64 `json:"recovery"`
}

func (r *RadioBoot) UnmarshalJSON(b []byte) error {
	type wire RadioBoot
	var h wire
	*r = RadioBoot{}
	if len(b) > 384 || json.Unmarshal(b, &h) != nil {
		return nil
	}
	switch h.Reason {
	case "intentional", "fatal", "watchdog", "none":
	default:
		return nil
	}
	reset := h.Resets != nil && *h.Resets > 0
	if reset != (h.Last != nil) || reset != (h.Reason != "none") || (!reset && h.Recovery != nil) {
		return nil
	}
	for _, v := range []*uint64{h.WiFi, h.Modem, h.Resets, h.Last, h.Recovery} {
		if v != nil && *v > 315360000 {
			return nil
		}
	}
	*r = RadioBoot(h)
	return nil
}

type BootStages struct {
	SIM        *uint64 `json:"sim"`
	Registered *uint64 `json:"registered"`
	IMS        *uint64 `json:"ims"`
}

func (b *BootStages) UnmarshalJSON(raw []byte) error {
	type wire BootStages
	var v wire
	*b = BootStages{}
	if len(raw) <= 180 && json.Unmarshal(raw, &v) == nil {
		*b = BootStages(v)
	}
	return nil
}

type Stage struct {
	Name    string `json:"name"`
	Seconds uint64 `json:"seconds"`
}
type Deduction struct {
	Code   string `json:"code"`
	Points int    `json:"points"`
}
type LineLayers struct {
	DataRoamingPolicy string      `json:"data_roaming_policy,omitempty"`
	Management        string      `json:"management"`
	SIM               string      `json:"sim"`
	Network           string      `json:"network"`
	SMS               string      `json:"sms"`
	Voice             string      `json:"voice"`
	IMS               string      `json:"ims"`
	Bearer            string      `json:"bearer,omitempty"`
	Registration      string      `json:"registration,omitempty"`
	FailureAt         string      `json:"failure_at,omitempty"`
	Heartbeat         *time.Time  `json:"heartbeat,omitempty"`
	Timeline          []Stage     `json:"timeline,omitempty"`
	Score             *int        `json:"score"`
	Deductions        []Deduction `json:"deductions,omitempty"`
}

// History is scoped to the device, not a SIM. No identifiers, destinations,
// error text, transcripts or journal lines in a record.
type Incident struct {
	At      time.Time `json:"at"`
	Uptime  uint64    `json:"uptime,omitempty"`
	Stage   string    `json:"stage"`
	Reason  string    `json:"reason,omitempty"`
	Network string    `json:"network"`
	Voice   string    `json:"ims"`
	Signal  *int      `json:"signal,omitempty"`
	Temp    *float64  `json:"temp,omitempty"`
}
type observation struct {
	dataRoamingPolicy string
	heartbeat         time.Time
	stage             string
	registration      string
	stages            BootStages
	lastSample        Incident
	changes           []Incident
	revision, saved   uint64
	lastSave          time.Time
}

func (o *observation) observe(p *managedPeer, s LineStatus, stage string, err error, now time.Time) {
	// Only mark the peer reachable after a nonce-verified identity. An
	// intermediate success never authorizes voice, SMS or a firmware update.
	o.stage = stage
	if errors.Is(err, ErrDenied) || stage == "identity" {
		o.heartbeat = time.Time{}
	}
	if err == nil {
		o.stage = ""
		o.registration = ""
		switch s.Registration {
		case "home", "roaming", "home-sms-only", "roaming-sms-only", "home-csfb-not-preferred", "roaming-csfb-not-preferred":
			o.registration = s.Registration
		}
		o.dataRoamingPolicy = ""
		if o.registration != "" && (s.DataRoamingPolicy == "home_only" || s.DataRoamingPolicy == "allowed") {
			o.dataRoamingPolicy = s.DataRoamingPolicy
		}
		o.stages = s.Stages
	}
	entry := Incident{At: now.UTC(), Stage: stage, Network: "unknown", Voice: "unknown"}
	if err != nil {
		entry.Reason = p.diagnostics.Availability.Reason
	} else {
		entry.Uptime = p.resources.Uptime
		entry.Signal = p.diagnostics.Signal
		entry.Temp = p.resources.Temperature
		entry.Network = p.line.State
		entry.Stage = "snapshot"
		if v := p.line.NodeVoice; v != nil {
			entry.Voice = v.Result
		}
		if p.diagnostics.SMSReadFailed {
			entry.Reason = "sms"
		}
		if entry.Temp != nil && *entry.Temp >= 75 {
			entry.Reason = "hot"
		}
	}
	var previous Incident
	if n := len(o.changes); n > 0 {
		previous = o.changes[n-1]
		if entry.Uptime != 0 && previous.Uptime > entry.Uptime {
			entry.Reason = "restart"
		}
	}
	if err == nil {
		if h := p.diagnostics.SystemHealth; h != nil && h.Radio != nil && h.Radio.Last != nil && *h.Radio.Last <= entry.Uptime {
			last := *h.Radio.Last
			if entry.Uptime-last <= 180 {
				entry.Reason = h.Radio.Reason
			}
		}
	}
	before := o.lastSample
	o.lastSample = entry
	if previous.Stage == entry.Stage && previous.Network == entry.Network && previous.Voice == entry.Voice && previous.Reason == entry.Reason {
		return
	}
	if before.Stage == "snapshot" && before.At.After(previous.At) && entry.At.Sub(before.At) >= time.Second {
		before.Stage = "before"
		o.changes = append(o.changes, before)
	}
	o.changes = append(o.changes, entry)
	if len(o.changes) > 64 {
		o.changes = o.changes[len(o.changes)-64:]
	}
	o.revision++
}

func (p *managedPeer) layers(d Diagnostics, now time.Time) LineLayers {
	o := &p.observed
	l := LineLayers{Management: d.Availability.State, SIM: "unknown", Network: "unknown", Voice: "unknown", SMS: "unknown", IMS: "unknown", FailureAt: o.stage}
	if !o.heartbeat.IsZero() && !now.Before(o.heartbeat) && now.Sub(o.heartbeat) <= time.Minute && !p.updating {
		seen := o.heartbeat
		l.Heartbeat = &seen
		l.Management = "online"
	}
	if !p.online || l.Management != "online" || d.Availability.State != "online" {
		if l.Management == "online" {
			l.Network = "checking"
			l.SMS = "waiting"
			l.Voice = "waiting"
		}
		return l
	}
	l.Registration = o.registration
	l.SIM = d.SIMState
	if l.SIM == "" {
		l.SIM = "unknown"
	}
	l.Network = p.line.State
	l.SMS, l.Voice = "waiting", "waiting"
	if l.Network == "registered" {
		if !p.last.IsZero() && !now.Before(p.last) && now.Sub(p.last) <= 15*time.Second {
			l.DataRoamingPolicy = o.dataRoamingPolicy
		}
		l.SIM = "ready"
		l.IMS = d.Voice
		if d.VoiceAt == nil || now.Sub(*d.VoiceAt) > 360*time.Second || d.VoiceAt.After(now) {
			l.IMS = "unknown"
		}
		policy := p.profile.settings()
		switch {
		case !policy.Sync && !policy.Send:
			l.SMS = "disabled"
		case d.SMSReadFailed || d.SMSAckFailed || d.ReadSyncFailed:
			l.SMS = "degraded"
		case !p.line.Capabilities.MessagingInterface:
			l.SMS = "unavailable"
		case !policy.Send:
			l.SMS = "receive"
		case !policy.Sync:
			l.SMS = "send"
		default:
			l.SMS = "ready"
		}
		switch {
		case !policy.Calls:
			l.Voice = "disabled"
		case !p.line.Capabilities.Media:
			l.Voice = "unavailable"
		default:
			l.Voice = "ready"
		}
		for _, c := range p.call {
			if c.State == "active" {
				switch c.Bearer {
				case "volte", "vowifi", "gsm", "umts", "lte", "cs", "ims", "csfb":
					l.Bearer = c.Bearer
				}
			}
		}
	}
	up := p.resources.Uptime
	mark := func(name string, value *uint64) {
		if value != nil && up != 0 && *value <= up {
			l.Timeline = append(l.Timeline, Stage{name, *value})
		}
	}
	if up > 0 {
		l.Timeline = append(l.Timeline, Stage{"boot", 0})
	}
	if h := d.SystemHealth; h != nil && h.Radio != nil {
		r := h.Radio
		mark("wifi", r.WiFi)
		mark("modem", r.Modem)
		mark("reset", r.Last)
		if r.Last != nil && r.Recovery != nil {
			t := *r.Last + *r.Recovery
			mark("recovered", &t)
		}
	}
	mark("sim", o.stages.SIM)
	mark("network", o.stages.Registered)
	mark("ims", o.stages.IMS)
	sort.SliceStable(l.Timeline, func(i, j int) bool { return l.Timeline[i].Seconds < l.Timeline[j].Seconds })
	// Service health is a deduction ledger, never an uptime guarantee.
	score := 100
	minus := func(code string, n int) { l.Deductions = append(l.Deductions, Deduction{code, n}); score -= n }
	if l.Network != "registered" {
		minus("network", 30)
	}
	if l.SMS == "degraded" || l.SMS == "unavailable" {
		minus("sms", 15)
	}
	if l.Voice == "unavailable" {
		minus("voice", 15)
	}
	if d.Signal != nil && *d.Signal < 20 || d.RSRP != nil && *d.RSRP < -115 {
		minus("weak", 10)
	}
	if slices.Contains(d.Alerts, "hot") {
		minus("hot", 15)
	}
	if slices.Contains(d.Alerts, "disk_risk") || slices.Contains(d.Alerts, "space") || slices.Contains(d.Alerts, "storage_error") {
		minus("disk", 20)
	}
	if slices.Contains(d.Alerts, "modem_reset") {
		minus("reset", 15)
	}
	outages := 0
	for _, e := range o.changes {
		if now.Sub(e.At) >= 0 && now.Sub(e.At) < time.Hour && (e.Stage == "status" || e.Stage == "identity") {
			outages++
		}
	}
	if outages > 0 {
		minus("link", min(20, outages*5))
	}
	score = max(0, score)
	l.Score = &score
	return l
}

func incidentKey(id string) [32]byte { return sha256.Sum256([]byte("nas-radio-events-v1\x00" + id)) }
func (f *Fleet) restoreObservations(p *managedPeer) {
	if f.db == nil {
		return
	}
	key := incidentKey(p.profile.Credential.Agent)
	var raw []byte
	var rows []Incident
	if f.db.QueryRow("SELECT samples FROM node_incidents WHERE peer=?", key[:]).Scan(&raw) == nil && len(raw) <= 32768 && json.Unmarshal(raw, &rows) == nil && len(rows) <= 64 {
		p.mu.Lock()
		if p.observed.revision == 0 {
			p.observed.changes = rows
		}
		p.mu.Unlock()
	}
}

// Persist only transitions. DB contention cannot delay a call lease or block
// a peer lock. An interrupted write can be retried on the next pass.
func (f *Fleet) persistObservations(ctx context.Context, p *managedPeer, now time.Time) {
	if f.db == nil {
		return
	}
	p.mu.Lock()
	key := incidentKey(p.profile.Credential.Agent)
	rev := p.observed.revision
	if rev == p.observed.saved || now.Sub(p.observed.lastSave) < 15*time.Second && !now.Before(p.observed.lastSave) {
		p.mu.Unlock()
		return
	}
	rows := slices.Clone(p.observed.changes)
	p.mu.Unlock()
	raw, e := json.Marshal(rows)
	if e != nil {
		return
	}
	_, e = f.db.ExecContext(ctx, "INSERT INTO node_incidents(peer,samples) VALUES(?,?) ON CONFLICT(peer) DO UPDATE SET samples=excluded.samples", key[:], raw)
	if e == nil {
		p.mu.Lock()
		p.observed.saved = rev
		p.observed.lastSave = now
		p.mu.Unlock()
	}
}
