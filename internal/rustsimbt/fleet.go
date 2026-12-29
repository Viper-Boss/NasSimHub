// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

const fleetPrefix = "nsh:rsh-"
const messagePrefix = "rsh-message:"
const profileAAD = "rustsimhub-multipath/v1"

type ProfileSecrets interface {
	Seal([]byte, []byte) ([]byte, []byte, error)
	Open([]byte, []byte, []byte) ([]byte, error)
}
type Profile struct {
	UpdatePin    string          `json:"update_pin,omitempty"`
	RouteHistory []RouteSnapshot `json:"route_history,omitempty"`
	Backups      []PolicyBackup  `json:"backups,omitempty"`
	VoiceCheck   *VoiceCheck     `json:"voice_check,omitempty"`
	Policy       *Policy         `json:"policy,omitempty"`
	Credential   Credential
	Paths        Paths
}
type DeviceView struct {
	UpdateAuthorized bool           `json:"update_authorized"`
	RouteRevisions   []int64        `json:"route_revisions,omitempty"`
	Diagnostics      Diagnostics    `json:"diagnostics"`
	Backups          []PolicyBackup `json:"backups,omitempty"`
	Policy           Policy         `json:"policy"`
	Resources        Resources      `json:"resources"`
	Operator         string         `json:"operator"`
	Registered       bool           `json:"registered"`
	InCall           bool           `json:"in_call"`
	Seen             time.Time      `json:"last_seen"`
	ID               string         `json:"id"`
	Paths            Paths          `json:"paths"`
	Transport        string         `json:"transport"`
	Online           bool           `json:"online"`
	LineEpoch        uint64         `json:"line_epoch"`
}
type managedPeer struct {
	observed                          observation
	upload                            rustsimlan.UploadSession
	readSync                          bool
	afterSMS, afterCall, missedBefore int64
	diagnostics                       Diagnostics
	updating, readingReceipt          bool
	resources                         Resources
	device                            Device
	deviceTime                        time.Time
	mu                                sync.Mutex
	profile                           Profile
	client                            *Client
	routes                            *SelectedPaths
	line                              agentclient.Line
	messages                          []agentclient.Message
	ids                               map[string]string
	call                              []agentclient.Call
	codec                             string
	last                              time.Time
	nextProbe                         time.Time
	epoch                             uint64
	online                            bool
}
type Fleet struct {
	enrolling sync.Mutex
	mu        sync.RWMutex
	edit      sync.Mutex
	peers     map[string]*managedPeer
	path      string
	secrets   ProfileSecrets
	db        *sql.DB
}

func NewFleet(path string, secrets ProfileSecrets, db *sql.DB) (*Fleet, error) {
	if secrets == nil || db == nil {
		return nil, ErrInvalid
	}
	f := &Fleet{peers: map[string]*managedPeer{}, path: path, secrets: secrets, db: db}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	var env struct{ Nonce, Data []byte }
	if json.Unmarshal(raw, &env) != nil {
		return nil, ErrInvalid
	}
	plain, err := secrets.Open(env.Nonce, env.Data, []byte(profileAAD))
	if err != nil {
		return nil, err
	}
	var profiles []Profile
	if json.Unmarshal(plain, &profiles) != nil || len(profiles) > 16 {
		return nil, ErrInvalid
	}
	for _, p := range profiles {
		peer, err := buildPeer(p)
		if err != nil || f.peers[p.Credential.Agent] != nil {
			return nil, ErrInvalid
		}
		f.peers[p.Credential.Agent] = peer
	}
	return f, nil
}
func buildPeer(p Profile) (*managedPeer, error) {
	if len(p.Credential.Agent) < 12 || len(p.Credential.Agent) > 128 {
		return nil, ErrInvalid
	}
	for _, c := range p.Credential.Agent {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_", c) {
			return nil, ErrInvalid
		}
	}
	client, routes, err := NewMultipath(p.Paths, p.Credential)
	if err != nil {
		return nil, err
	}
	return &managedPeer{profile: p, client: client, routes: routes}, nil
}
func (f *Fleet) save(profiles []Profile) error {
	raw, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	nonce, data, err := f.secrets.Seal(raw, []byte(profileAAD))
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(f.path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(f.path), ".rsh-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err = json.NewEncoder(file).Encode(struct{ Nonce, Data []byte }{nonce, data}); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), f.path)
}
func (f *Fleet) all() []*managedPeer {
	f.mu.RLock()
	defer f.mu.RUnlock()
	peers := make([]*managedPeer, 0, len(f.peers))
	for _, p := range f.peers {
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].profile.Credential.Agent < peers[j].profile.Credential.Agent })
	return peers
}
func (f *Fleet) profiles(except string) []Profile {
	out := []Profile{}
	for _, p := range f.all() {
		if p.profile.Credential.Agent != except {
			p.mu.Lock()
			out = append(out, p.profile)
			p.mu.Unlock()
		}
	}
	return out
}
func (f *Fleet) Add(ctx context.Context, paths Paths, code string, existing *Credential) (DeviceView, error) {
	return f.AddWithPolicy(ctx, paths, code, existing, DefaultPolicy())
}
func (f *Fleet) AddWithPolicy(ctx context.Context, paths Paths, code string, existing *Credential, policy Policy) (DeviceView, error) {
	if !policy.valid() {
		return DeviceView{}, ErrInvalid
	}
	f.edit.Lock()
	defer f.edit.Unlock()
	return f.addLocked(ctx, paths, code, existing, policy)
}
func (f *Fleet) addLocked(ctx context.Context, paths Paths, code string, existing *Credential, policy Policy) (DeviceView, error) {
	if len(f.all()) >= 16 {
		return DeviceView{}, ErrAlreadyPaired
	}
	if err := validatePaths(paths); err != nil {
		return DeviceView{}, err
	}
	var credential Credential
	var err error
	if existing != nil {
		credential = *existing
	} else {
		route := paths.WiFi
		if paths.USB != nil {
			route = paths.USB
		}
		if route != nil {
			credential, err = PairNetwork(ctx, *route, code)
		} else {
			credential, err = Pair(ctx, paths.Bluetooth, code)
		}
		if err != nil {
			return DeviceView{}, err
		}
	}
	p := Profile{Credential: credential, Paths: paths, Policy: &policy}
	peer, err := buildPeer(p)
	if err != nil {
		return DeviceView{}, err
	}
	f.mu.RLock()
	old := f.peers[credential.Agent]
	f.mu.RUnlock()
	if old != nil {
		return DeviceView{}, ErrAlreadyPaired
	}
	if _, err = peer.client.Device(ctx); err != nil {
		return DeviceView{}, err
	}
	if existing != nil {
		active, _, err := peer.client.Calls(ctx)
		if err != nil {
			return DeviceView{}, err
		}
		if active != nil {
			return DeviceView{}, ErrDenied
		}
	}
	if err = f.save(append(f.profiles(""), p)); err != nil {
		return DeviceView{}, errors.Join(ErrUnknown, err)
	}
	f.mu.Lock()
	f.peers[credential.Agent] = peer
	f.mu.Unlock()
	_ = peer.poll(ctx)
	return peer.view(), nil
}
func (p *managedPeer) view() DeviceView {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.viewLocked()
}
func (p *managedPeer) viewLocked() DeviceView {
	return DeviceView{UpdateAuthorized: p.profile.UpdatePin != "" && ((p.profile.Paths.USB != nil && p.profile.Paths.USB.Certificate == p.profile.UpdatePin) || (p.profile.Paths.WiFi != nil && p.profile.Paths.WiFi.Certificate == p.profile.UpdatePin)), RouteRevisions: p.profile.routeRevisions(), Diagnostics: p.diagnostics.view(p), Backups: p.profile.Backups, ID: p.profile.Credential.Agent, Paths: p.profile.Paths, Transport: p.routes.Current(), Online: p.online, LineEpoch: p.epoch, Policy: p.profile.settings(), Resources: p.resources, Operator: p.line.OperatorName, Registered: p.online && p.line.State == "registered", InCall: len(p.call) > 0, Seen: p.last}
}
func (f *Fleet) List() []DeviceView {
	out := []DeviceView{}
	for _, p := range f.all() {
		out = append(out, p.view())
	}
	return out
}

func (f *Fleet) ManagesAgent(id string) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.peers[id] != nil
}
func (f *Fleet) Remove(id string) error {
	f.edit.Lock()
	defer f.edit.Unlock()
	f.mu.RLock()
	p := f.peers[id]
	f.mu.RUnlock()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.updating || p.readingReceipt || len(p.call) > 0 || p.client.OwnedCall() != "" {
		return ErrDenied
	}
	if err := f.save(f.profiles(id)); err != nil {
		return err
	}
	f.mu.Lock()
	delete(f.peers, id)
	f.mu.Unlock()
	return nil
}
func (f *Fleet) UpdatePaths(ctx context.Context, id string, paths Paths) (DeviceView, error) {
	return f.replacePaths(ctx, id, paths, 0)
}

func (f *Fleet) RestorePaths(ctx context.Context, id string, revision int64) (DeviceView, error) {
	if revision <= 0 {
		return DeviceView{}, ErrInvalid
	}
	return f.replacePaths(ctx, id, Paths{}, revision)
}

func (f *Fleet) replacePaths(ctx context.Context, id string, paths Paths, revision int64) (DeviceView, error) {
	f.edit.Lock()
	defer f.edit.Unlock()
	f.mu.RLock()
	p := f.peers[id]
	f.mu.RUnlock()
	if p == nil {
		return DeviceView{}, ErrInvalid
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.updating || p.readingReceipt || p.client.OwnedCall() != "" || len(p.call) > 0 {
		return DeviceView{}, ErrDenied
	}
	if revision != 0 {
		saved, ok := p.profile.previousPaths(revision)
		if !ok {
			return DeviceView{}, ErrInvalid
		}
		paths = saved
	}
	profile := p.profile.withPaths(paths, time.Now())
	replacement, e := buildPeer(profile)
	if e != nil {
		return DeviceView{}, e
	}
	if _, e = replacement.client.Device(ctx); e != nil {
		return DeviceView{}, e
	}
	if e = f.save(append(f.profiles(id), profile)); e != nil {
		return DeviceView{}, e
	}
	replacement.observed = p.observed
	replacement.observed.heartbeat = time.Time{}
	f.mu.Lock()
	f.peers[id] = replacement
	f.mu.Unlock()
	return replacement.view(), nil
}
func endpointID(agent string, epoch uint64) string {
	return fmt.Sprintf("%s%s:%d", fleetPrefix, agent, epoch)
}
func (f *Fleet) OwnsEndpoint(id string) bool  { return strings.HasPrefix(id, fleetPrefix) }
func (f *Fleet) OwnsMessageID(id string) bool { return strings.HasPrefix(id, messagePrefix) }
func (f *Fleet) owning(id string) (*managedPeer, error) {
	// Do not wait for unrelated devices stuck polling SMS or reconnecting.
	if i := strings.LastIndexByte(id, ':'); i > len(fleetPrefix) && strings.HasPrefix(id, fleetPrefix) {
		f.mu.RLock()
		p := f.peers[id[len(fleetPrefix):i]]
		f.mu.RUnlock()
		if p != nil {
			p.mu.Lock()
			match := id == endpointID(p.profile.Credential.Agent, p.epoch) && p.epoch > 0
			p.mu.Unlock()
			if match {
				return p, nil
			}
		}
	}
	return nil, &agentclient.OperationError{Code: "not_available", Message: "RustSimHub line is unavailable"}
}

// In order of the ModemManager access-technology bits used by agentclient.
var radioTechnologyNames = [...]string{
	"pots", "gsm", "gsm-compact", "gprs", "edge", "umts", "hsdpa", "hsupa",
	"hspa", "hspa+", "1xrtt", "evdo0", "evdoa", "evdob", "lte", "5gnr",
	"lte-cat-m", "lte-nb-iot",
}

func applyRadioStatus(line *agentclient.Line, status LineStatus) {
	if status.CellularState != "registered" {
		return
	}
	for bit, name := range radioTechnologyNames {
		if slices.Contains(status.AccessTechnologies, name) {
			line.AccessTechnologies |= 1 << bit
		}
	}
	line.AccessTechnologiesKnown = line.AccessTechnologies != 0
	if percent := status.SignalPercent; percent != nil && *percent >= 0 && *percent <= 100 {
		line.SignalQuality = uint32(*percent)
		line.SignalQualityKnown = true
		line.SignalQualityRecent = true
	}
	if status.SignalDBM != nil {
		dbm := float64(*status.SignalDBM)
		line.SignalDBM = &dbm
		line.SignalMetricsRecent = true
	}
	if rsrp := status.SignalRSRP; rsrp != nil && *rsrp >= -160 && *rsrp <= -40 &&
		slices.Contains(status.AccessTechnologies, "lte") {
		value := float64(*rsrp)
		line.SignalRSRP = &value
		line.SignalMetricsRecent = true
	}
}

func (p *managedPeer) poll(ctx context.Context) error {
	return p.pollScoped(ctx, false)
}

func (p *managedPeer) pollScoped(ctx context.Context, background bool) (pollErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// The update path performs its own authenticated status and call reads.
	// Don't contend for Core's auth lock or advance last_seen in the meantime.
	started := time.Now()
	if p.updating || (background && started.Before(p.nextProbe)) {
		return nil
	}
	stage := "status"
	var latest LineStatus
	defer func() {
		p.observed.observe(p, latest, stage, pollErr, time.Now())
		p.nextProbe = time.Time{}
		if pollErr != nil {
			p.nextProbe = p.retryAt(started)
		}
	}()
	status, err := p.client.Status(ctx)
	if err != nil || status.LineEpoch == 0 {
		p.observed.heartbeat = time.Time{}
		// The modem can be unavailable while the authenticated controller is
		// healthy. Probe the controller within the original poll deadline.
		if !errors.Is(err, ErrDenied) && ctx.Err() == nil {
			probe, cancel := context.WithTimeout(ctx, 650*time.Millisecond)
			_, identityErr := p.client.Device(probe)
			cancel()
			if identityErr == nil {
				p.observed.heartbeat = time.Now()
			} else if errors.Is(identityErr, ErrDenied) {
				err = identityErr
				stage = "identity"
			}
		}
		if err == nil {
			err = ErrInvalid
		}
		p.diagnostics.Availability.failed(classifyFailure(err), time.Now())
		p.online = false
		return errors.Join(ErrInvalid, err)
	}
	stage = "identity"
	if !p.online || p.epoch != status.LineEpoch || time.Since(p.deviceTime) > time.Minute {
		d, err := p.client.Device(ctx)
		if err != nil {
			p.diagnostics.Availability.failed(classifyFailure(err), time.Now())
			p.online = false
			return err
		}
		p.device = d
		p.deviceTime = time.Now()
	}
	p.observed.heartbeat = time.Now()
	d := p.device
	id := endpointID(p.profile.Credential.Agent, status.LineEpoch)
	if p.epoch != status.LineEpoch {
		p.afterSMS, p.afterCall, p.missedBefore = 0, 0, 0
		p.diagnostics = Diagnostics{}
		p.client.ForgetCall(p.client.OwnedCall())
		p.call = nil
		p.messages = nil
		p.ids = nil
	}
	p.epoch = status.LineEpoch
	policy := p.profile.settings()
	status.CallsSupported = status.CallsSupported && policy.Calls
	ready := status.CellularState == "registered"
	// During boot or roaming the signed control plane may already be up
	// while the modem has no call catalogue yet. A failed catalogue is
	// not evidence that an existing call ended. Keep observing known calls
	// and leases; otherwise publish only the fenced management snapshot.
	warming := (status.CellularState == "searching" || status.CellularState == "unregistered") &&
		len(p.call) == 0 && p.client.OwnedCall() == ""
	if warming {
		status.CallsSupported = false
		status.SMSSupported = false
	}
	media := status.CallsSupported && (status.PCMRate == 8000 || status.PCMRate == 16000)
	// The Rust controller exports an opaque line epoch rather than ICCID.
	// Keep identity namespaced to this device and epoch, never a fake phone number.
	caps := agentclient.LineCapabilities{ModemInterface: true, SIMInterface: ready, VoiceInterface: status.CallsSupported, MessagingInterface: status.SMSSupported,
		Dial: ready && media, AnswerCall: ready && media, HangupCall: status.CallsSupported, RejectCall: status.CallsSupported,
		SendDTMF: status.CallsSupported, SendMessage: policy.Send && ready && status.SMSSupported, Media: ready && media}
	line := agentclient.Line{ID: id, Manufacturer: d.Manufacturer, Model: d.Model, Revision: status.Firmware,
		DeviceIdentifier: p.profile.Credential.Agent, EquipmentIdentifier: p.profile.Credential.Agent, IdentityPersistent: true, IdentitySource: "rustsimhub",
		SIMPresent: ready, SIMIdentifier: fmt.Sprintf("rsh:%s:%d", p.profile.Credential.Agent, status.LineEpoch),
		State: "registered", StateCode: 8, OperatorName: status.Operator, Capabilities: caps}
	if !ready {
		line.State = "searching"
		line.StateCode = 7
		line.SIMPresent = status.SIMState == "observing" || status.SIMState == "locked"
	}
	if media {
		line.AudioPort = "rustsimhub:pcm"
	}
	var calls []agentclient.Call
	var codec string
	if status.CallsSupported {
		stage = "catalogue"
		active, _, callErr := p.client.Calls(ctx)
		if callErr != nil {
			p.diagnostics.Availability.failed(classifyFailure(callErr), time.Now())
			p.online = false
			return callErr
		}
		stage = "lease"
		owned := p.client.OwnedCall()
		if active == nil || active.ID != owned {
			p.client.ForgetCall(owned)
		} else if err = p.client.Keep(ctx, owned); err != nil {
			p.diagnostics.Availability.failed(classifyFailure(err), time.Now())
			p.online = false
			return err
		}
		if active != nil {
			state := active.State
			switch state {
			case "incoming", "waiting":
				state = "ringing-in"
			case "alerting":
				state = "ringing-out"
			}
			call := agentclient.Call{ID: active.ID, LineID: id, Number: active.Number, Direction: active.Direction, State: state}
			call.Bearer, codec = active.evidence()
			if media && state == "active" && owned == active.ID {
				call.MediaAvailable = true
				call.MediaConfigured = true
				call.MediaActive = true
				call.AudioPort = line.AudioPort
				call.AudioFormat = &agentclient.CallAudioFormat{Encoding: "pcm", Resolution: "s16le", Rate: uint32(status.PCMRate)}
			}
			calls = append(calls, call)
		}
	}
	var messages []agentclient.Message
	ids := map[string]string{}
	if status.SMSSupported && policy.Sync {
		// Reserve time for the final SIM fence. An inbox failure is not loss of voice.
		inbox, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		incoming, e := p.client.Messages(inbox)
		cancel()
		p.diagnostics.SMSReadFailed = e != nil
		if e != nil {
			incoming = nil
		}
		for _, m := range incoming {
			if m.ID == "" || m.Sender == "" || m.Content == "" {
				continue
			}
			if _, e = time.Parse(time.RFC3339Nano, m.Timestamp); e != nil {
				continue
			}
			hash := sha256.Sum256([]byte(p.profile.Credential.Agent + "\x00" + m.ID))
			endpoint := messagePrefix + hex.EncodeToString(hash[:])
			if _, seen := ids[endpoint]; seen {
				continue
			}
			ids[endpoint] = m.ID
			messages = append(messages, agentclient.Message{ID: endpoint, LineID: id, Number: m.Sender, Text: m.Content, Timestamp: m.Timestamp, Direction: "incoming", State: "received", StateCode: 3})
		}
	}
	// Verify SIM epoch again before exposing the combined snapshot.
	stage = "fence"
	var e error
	latest, e = p.client.Status(ctx)
	if e != nil || latest.LineEpoch != p.epoch {
		reason := "line_changed"
		if e != nil {
			reason = classifyFailure(e)
		}
		p.diagnostics.Availability.failed(reason, time.Now())
		p.online = false
		return errors.Join(ErrUnknown, e)
	}
	stage = "registration"
	if ready != (latest.CellularState == "registered") {
		p.diagnostics.Availability.failed("registration_changed", time.Now())
		p.online = false
		return ErrUnknown
	}
	applyRadioStatus(&line, latest)
	if ready {
		switch latest.Registration {
		case "home", "roaming", "home-sms-only", "roaming-sms-only", "home-csfb-not-preferred", "roaming-csfb-not-preferred":
			line.RegistrationStateKnown = true
			line.RegistrationState = latest.Registration
			line.RegistrationStateCode = map[string]uint32{"home": 1, "roaming": 5, "home-sms-only": 6, "roaming-sms-only": 7, "home-csfb-not-preferred": 9, "roaming-csfb-not-preferred": 10}[latest.Registration]
			line.Roaming = strings.HasPrefix(latest.Registration, "roaming")
			if strings.HasSuffix(latest.Registration, "sms-only") {
				line.Capabilities.Dial = false
				line.Capabilities.AnswerCall = false
				line.Capabilities.Media = false
			}
		}
	}
	p.readSync = ready && latest.ReadSync == 1
	if ready {
		if number := currentNumber(status, latest, d.Number); number != "" {
			line.OwnNumbers = []string{number}
		}
	}
	p.diagnostics.SystemHealth = nil
	if latest.SystemHealth.valid() {
		p.diagnostics.SystemHealth = latest.SystemHealth
	}
	restarted := p.resources.Uptime > 0 && status.Resources.Uptime > 0 && status.Resources.Uptime < p.resources.Uptime
	if !p.online || restarted {
		// Only rewind idempotent read receipts. Never queue commands for replay.
		p.afterSMS, p.afterCall, p.missedBefore = 0, 0, 0
	}
	p.diagnostics.Availability.restored(p.routes.Current(), restarted, time.Now())
	status.Resources.measure(p.resources)
	p.resources = status.Resources
	if ready {
		line.NodeVoice = p.profile.VoiceCheck.forLine(p.epoch, time.Now())
		if latest.IMS != nil {
			line.NodeVoice = latest.IMS.check(p.epoch, time.Now())
		}
	}
	p.codec = codec
	p.line, p.call, p.messages, p.ids = line, calls, messages, ids
	now := time.Now()
	p.diagnostics.trackConnection(p.online, p.last, now, p.resources.Uptime)
	p.online = true
	p.last = now
	p.diagnostics.record(p, status, p.last)
	return nil
}
func (f *Fleet) RefreshEndpoint(ctx context.Context, id string) error {
	p, e := f.owning(id)
	if e != nil {
		return e
	}
	return p.poll(ctx)
}
func (f *Fleet) NodeSnapshot() ([]agentclient.Line, []agentclient.Message, []agentclient.Call, string, int) {
	var lines []agentclient.Line
	var messages []agentclient.Message
	var calls []agentclient.Call
	peers := f.all()
	for _, p := range peers {
		p.mu.Lock()
		if p.online {
			lines = append(lines, p.line)
			messages = append(messages, p.messages...)
			calls = append(calls, p.call...)
		} else if time.Since(p.last) < 15*time.Second && len(p.call) > 0 {
			// A transient transport failure does not prove the call ended.
			stale := p.line
			stale.AccessTechnologies = 0
			stale.AccessTechnologiesKnown = false
			stale.SignalQualityKnown = false
			stale.SignalQualityRecent = false
			stale.SignalMetricsRecent = false
			stale.SignalDBM = nil
			stale.SignalRSRP = nil
			stale.Capabilities = agentclient.LineCapabilities{}
			lines = append(lines, stale)
			calls = append(calls, p.call...)
		}
		p.mu.Unlock()
	}
	raw, _ := json.Marshal([]any{lines, messages, calls})
	digest := sha256.Sum256(raw)
	return lines, messages, calls, hex.EncodeToString(digest[:12]), len(peers)
}
func (p *managedPeer) guard(ctx context.Context, id string, needRegistration bool, sms bool) error {
	policy := p.profile.settings()
	if p.updating || (sms && !policy.Send) || (!sms && !policy.Calls) {
		return ErrDenied
	}
	status, e := p.client.Status(ctx)
	if e != nil {
		return e
	}
	if id != endpointID(p.profile.Credential.Agent, status.LineEpoch) || (needRegistration && status.CellularState != "registered") {
		return &agentclient.OperationError{Code: "not_available", Message: "RustSimHub SIM or registration changed"}
	}
	if agentclient.NeedsHome(ctx) && !agentclient.ExplicitHome(status.Registration, sms) {
		return &agentclient.OperationError{Code: "not_available", Message: "home registration required by SIM policy"}
	}
	p.client.expectedEpoch.Store(status.LineEpoch)
	return nil
}
func (f *Fleet) SendMessage(ctx context.Context, r agentclient.SendMessageRequest) (agentclient.CommandReceipt, error) {
	p, e := f.owning(r.LineID)
	if e != nil {
		return agentclient.CommandReceipt{}, e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e = p.guard(ctx, r.LineID, true, true); e != nil {
		return agentclient.CommandReceipt{}, e
	}
	if e = p.client.SendSMS(ctx, r.Number, r.Text, r.RequestID); e != nil {
		return agentclient.CommandReceipt{}, e
	}
	return agentclient.CommandReceipt{RequestID: r.RequestID, ResourceID: "rsh-sent:" + r.RequestID, DeliveryReportUnsupported: r.DeliveryReportRequested}, nil
}
func (f *Fleet) StartCall(ctx context.Context, r agentclient.StartCallRequest) (agentclient.CommandReceipt, error) {
	p, e := f.owning(r.LineID)
	if e != nil {
		return agentclient.CommandReceipt{}, e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e = p.guard(ctx, r.LineID, true, false); e != nil {
		return agentclient.CommandReceipt{}, e
	}
	c, e := p.client.Dial(ctx, r.Number, r.RequestID)
	return agentclient.CommandReceipt{RequestID: r.RequestID, ResourceID: c.ID}, e
}
func (f *Fleet) CallAction(ctx context.Context, line, id, action string, r agentclient.CallActionRequest) (agentclient.CommandReceipt, error) {
	p, e := f.owning(line)
	if e != nil {
		return agentclient.CommandReceipt{}, e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e = p.guard(ctx, line, action != "hangup" && action != "reject", false); e != nil {
		return agentclient.CommandReceipt{}, e
	}
	e = p.client.Action(ctx, id, action, "")
	return agentclient.CommandReceipt{RequestID: r.RequestID, ResourceID: id}, e
}
func (f *Fleet) SendDTMF(ctx context.Context, line, id string, r agentclient.DTMFRequest) (agentclient.CommandReceipt, error) {
	p, e := f.owning(line)
	if e != nil {
		return agentclient.CommandReceipt{}, e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if e = p.guard(ctx, line, true, false); e != nil {
		return agentclient.CommandReceipt{}, e
	}
	for _, digit := range r.Digits {
		if e = p.client.Action(ctx, id, "dtmf", string(digit)); e != nil {
			return agentclient.CommandReceipt{}, e
		}
	}
	return agentclient.CommandReceipt{RequestID: r.RequestID, ResourceID: id}, nil
}

// Acknowledge only messages actually committed by the gateway. Repeated
// snapshots are idempotent. No remote deletion occurs.
func (f *Fleet) ack(ctx context.Context, p *managedPeer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.online {
		return
	}
	ids := []string{}
	for endpoint, remote := range p.ids {
		var exists int
		if f.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sms WHERE endpoint_line_id = ? AND endpoint_message_id = ?)", p.line.ID, endpoint).Scan(&exists) == nil && exists == 1 {
			ids = append(ids, remote)
		}
	}
	if len(ids) > 0 {
		p.diagnostics.SMSAckFailed = p.client.AckMessages(ctx, ids) != nil
	}
}

func (f *Fleet) synchronizeReads(ctx context.Context, p *managedPeer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.online && p.readSync && f.db != nil {
		// Import ACK and read propagation have separate time budgets.
		p.diagnostics.ReadSyncFailed = f.syncReads(ctx, p) != nil
	}
}
func (f *Fleet) reconnectAddresses(ctx context.Context) {
	if !f.edit.TryLock() {
		return
	}
	defer f.edit.Unlock()
	var offline []*managedPeer
	for _, p := range f.all() {
		p.mu.Lock()
		eligible := ((!p.online || p.routes.Current() == "bluetooth") && p.profile.Paths.WiFi != nil) || (p.profile.Paths.WiFi == nil && p.profile.Paths.USB != nil)
		p.mu.Unlock()
		if eligible {
			offline = append(offline, p)
		}
	}
	if len(offline) == 0 {
		return
	}
	scan, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	routes := DiscoverNetwork(scan)
	for _, p := range offline {
		p.mu.Lock()
		current := p.profile.Paths.WiFi
		if current == nil {
			current = p.profile.Paths.USB
		}
		for _, route := range routes {
			if !strings.EqualFold(route.Certificate, current.Certificate) || route.Address == current.Address || strings.HasPrefix(route.Address, "10.55.0.") {
				continue
			}
			dial, e := networkDial(route)
			if e != nil {
				continue
			}
			verify, stop := context.WithTimeout(ctx, 4*time.Second)
			_, e = newClient(dial, p.profile.Credential).Device(verify)
			stop()
			if e == nil {
				paths := p.profile.Paths
				paths.WiFi = &route
				updated := p.profile.withPaths(paths, time.Now())
				p.mu.Unlock()
				if f.save(append(f.profiles(updated.Credential.Agent), updated)) == nil {
					p.mu.Lock()
					p.profile.RouteHistory = updated.RouteHistory
					p.profile.Paths.WiFi = &route
					if p.routes.SetWiFi(route) == nil {
						p.nextProbe = time.Time{}
					}
					p.mu.Unlock()
				}
				p.mu.Lock()
				break
			}
		}
		p.mu.Unlock()
	}
}

func (f *Fleet) Run(ctx context.Context, refresh func(context.Context) error) {
	for _, p := range f.all() {
		f.restoreObservations(p)
	}
	// A paired listener admits 120 connections per minute. Four snapshot
	// requests every four seconds leave headroom for identity probes, ACKs,
	// live call renewal and user actions, even during an active call.
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	var previous string
	searchDone := make(chan struct{})
	go func() {
		defer close(searchDone)
		search := time.NewTicker(time.Minute)
		defer search.Stop()
		for ctx.Err() == nil {
			f.reconnectAddresses(ctx)
			select {
			case <-ctx.Done():
				return
			case <-search.C:
			}
		}
	}()
	defer func() { <-searchDone }()
	for ctx.Err() == nil {
		peers := f.all()
		var wg sync.WaitGroup
		for _, p := range peers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				limit, cancel := context.WithTimeout(ctx, 3800*time.Millisecond)
				defer cancel()
				_ = p.pollScoped(limit, true)
			}()
		}
		wg.Wait()
		_, _, _, revision, _ := f.NodeSnapshot()
		if previous != revision && ctx.Err() == nil {
			limit, cancel := context.WithTimeout(ctx, 25*time.Second)
			if refresh(limit) == nil {
				previous = revision
			}
			cancel()
		}
		// ACK is independently safe to retry: the SQL check proves the message
		// reached the NAS database, even if the previous acknowledgement failed.
		for _, p := range peers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				limit, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
				defer cancel()
				f.ack(limit, p)
				cancel()
				readCtx, cancelRead := context.WithTimeout(ctx, 1800*time.Millisecond)
				defer cancelRead()
				f.synchronizeReads(readCtx, p)
				journal, stop := context.WithTimeout(ctx, 150*time.Millisecond)
				f.persistObservations(journal, p, time.Now())
				stop()
			}()
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (f *Fleet) OpenDirectMedia(ctx context.Context, line, id string, format callmedia.PCMFormat) (callmedia.MediaEndpoint, error) {
	p, e := f.owning(line)
	if e != nil {
		return nil, e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if endpointID(p.profile.Credential.Agent, p.epoch) != line || !p.profile.settings().Calls || !p.online || len(p.call) != 1 || p.call[0].ID != id || p.call[0].State != "active" || p.client.OwnedCall() != id {
		return nil, callmedia.ErrEndpointUnavailable
	}
	if e = format.Validate(); e != nil {
		return nil, e
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Overlap route verification and transport setup with WebRTC negotiation.
	// There is no PCM preface, call control or audio until Start rechecks
	// ownership. The opener's context expires as soon as this method returns.
	warmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 1200*time.Millisecond)
	ready := make(chan net.Conn)
	go func() {
		defer close(ready)
		defer cancel()
		conn, err := p.client.connect(warmCtx, audioChannel)
		if err != nil {
			return
		}
		select {
		case ready <- conn:
		case <-warmCtx.Done():
			conn.Close()
		}
	}()
	return &directPCM{peer: p, id: id, epoch: p.epoch, format: format, warm: ready, cancelWarm: cancel}, nil
}

type directPCM struct {
	mu         sync.Mutex
	peer       *managedPeer
	epoch      uint64
	warm       <-chan net.Conn
	cancelWarm context.CancelFunc
	id         string
	format     callmedia.PCMFormat
	pcm        *PCM
	closed     bool
}

func (d *directPCM) Format() callmedia.PCMFormat { return d.format }
func (d *directPCM) stream(ctx context.Context) (*PCM, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, io.ErrClosedPipe
	}
	if d.pcm != nil {
		select {
		case <-d.pcm.Done():
		default:
			return d.pcm, nil
		}
	}
	// Retry only the media handshake. Never replay call control or audio.
	// The same mutex makes uplink and downlink share the replacement stream.
	var pcm *PCM
	var e error
	window, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-window.Done():
				return nil, window.Err()
			case <-time.After(time.Duration(attempt) * 150 * time.Millisecond):
			}
		}
		if window.Err() != nil {
			return nil, window.Err()
		}
		pcm, e = d.peer.client.openOwnedPCM(window, d.id, d.epoch, d.warm)
		d.warm = nil
		d.cancelWarm()
		if e == nil {
			break
		}
		if errors.Is(e, ErrInvalid) || errors.Is(e, ErrBluetoothDisabled) || (errors.Is(e, ErrDenied) && !errors.Is(e, errNoRoute)) {
			return nil, e
		}
	}
	if e != nil {
		return nil, e
	}
	if pcm.SampleRate() != d.format.SampleRate {
		pcm.Close()
		return nil, ErrInvalid
	}
	d.pcm = pcm
	return pcm, nil
}
func (d *directPCM) Start(ctx context.Context) error { _, e := d.stream(ctx); return e }
func (d *directPCM) ReadPCM(ctx context.Context, out []byte) error {
	if len(out) != d.format.FrameBytes() {
		return ErrInvalid
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		pcm, e := d.stream(ctx)
		if e != nil {
			return e
		}
		var data []byte
		data, err = pcm.ReadDownlink(ctx)
		if err == nil {
			copy(out, data)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return err
}
func (d *directPCM) WritePCM(ctx context.Context, frame []byte) error {
	pcm, e := d.stream(ctx)
	if e != nil {
		return e
	}
	if e = pcm.WriteUplink(ctx, frame); e != nil {
		if errors.Is(e, ErrInvalid) || ctx.Err() != nil {
			return e
		}
		// A partial or lost frame is dropped rather than delivered twice.
		_, e = d.stream(ctx)
	}
	return e
}
func (d *directPCM) Close() error {
	d.cancelWarm()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		d.closed = true
		if d.pcm != nil {
			d.pcm.Close()
		}
	}
	return nil
}
