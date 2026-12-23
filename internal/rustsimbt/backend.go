// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

const MaxPeers = 7

var (
	ErrAlreadyPaired     = errors.New("RustSimHub Bluetooth: the stick or line is already bound")
	ErrCandidateChanged  = errors.New("RustSimHub Bluetooth: discovery details changed; scan again")
	ErrEnrollmentBusy    = errors.New("RustSimHub Bluetooth: profile storage is busy")
	ErrBluetoothDisabled = errors.New("RustSimHub Bluetooth: disabled")
)

// SetEnabled fences call admission while the setting is saved. An active call
// keeps its Bluetooth transport until the gateway has released it.
func SetEnabled(current airsimgw.Backend, enabled bool, save func() error) error {
	var locked []*backend
	defer func() {
		for _, node := range locked {
			node.mu.Unlock()
		}
	}()
	for node, ok := current.(*backend); ok; node, ok = node.Backend.(*backend) {
		if !node.mu.TryLock() {
			return ErrEnrollmentBusy
		}
		locked = append(locked, node)
		if !enabled && node.call != "" {
			return ErrEnrollmentBusy
		}
	}
	if err := save(); err != nil {
		return err
	}
	for _, node := range locked {
		node.client.disabled.Store(!enabled)
	}
	return nil
}

type Config struct {
	SocketDirectory string     `json:"socket_directory,omitempty"`
	Peer            string     `json:"peer"`
	LineID          string     `json:"line_id"`
	Credential      Credential `json:"credential"`
}

func WithBluetooth(fallback airsimgw.Backend, config Config) (airsimgw.Backend, error) {
	if fallback == nil || !validLine(config.LineID) {
		return nil, ErrInvalid
	}
	client, err := config.NewClient()
	if err != nil {
		return nil, err
	}
	return &backend{Backend: fallback, line: config.LineID, client: client, callState: &callState{}}, nil
}

// WithUpdatedBluetooth replaces only the selected line. Unaffected lines keep
// their existing clients and active call state, including during table swaps.
func WithUpdatedBluetooth(current airsimgw.Backend, config Config) (airsimgw.Backend, error) {
	var before []*backend
	for node, ok := current.(*backend); ok; node, ok = node.Backend.(*backend) {
		if node.line == config.LineID {
			replacement, err := WithBluetooth(node.Backend, config)
			if err != nil {
				return nil, err
			}
			replacement.(*backend).managed = node.managed
			for i := len(before) - 1; i >= 0; i-- {
				prior := before[i]
				replacement = &backend{Backend: replacement, line: prior.line, client: prior.client, callState: prior.callState, managed: prior.managed}
			}
			return replacement, nil
		}
		before = append(before, node)
	}
	replacement, err := WithBluetooth(current, config)
	if err == nil && len(before) > 0 {
		replacement.(*backend).managed = before[0].managed
	}
	return replacement, err
}

// Use one controller for a migrated credential. Install before exposing a new
// backend chain to the gateway, without mutating an existing shared chain.
func WithManagedAgentFilter(current airsimgw.Backend, managed func(string) bool) airsimgw.Backend {
	node, ok := current.(*backend)
	if !ok {
		return current
	}
	return &backend{Backend: WithManagedAgentFilter(node.Backend, managed), line: node.line, client: node.client, callState: node.callState, managed: managed}
}

// WithBluetoothPeers keeps each stick's call ownership and credentials separate.
// All other lines still use the existing NasSimHub backend.
func WithBluetoothPeers(fallback airsimgw.Backend, configs []Config) (airsimgw.Backend, error) {
	if fallback == nil || len(configs) > MaxPeers {
		return nil, ErrInvalid
	}
	peers := make(map[string]bool, len(configs))
	lines := make(map[string]bool, len(configs))
	sockets := make(map[string]bool, len(configs))
	for _, config := range configs {
		mac, err := net.ParseMAC(config.Peer)
		if err != nil || len(mac) != 6 || mac.String() == "00:00:00:00:00:00" ||
			mac.String() == "ff:ff:ff:ff:ff:ff" || peers[mac.String()] || lines[config.LineID] ||
			(config.SocketDirectory != "" && sockets[config.SocketDirectory]) {
			return nil, ErrInvalid
		}
		config.Peer = mac.String()
		peers[config.Peer], lines[config.LineID], sockets[config.SocketDirectory] = true, true, true
		fallback, err = WithBluetooth(fallback, config)
		if err != nil {
			return nil, err
		}
	}
	return fallback, nil
}

// NewClient uses the same transport for the gateway and a read-only status check.
func (config Config) NewClient() (*Client, error) {
	if config.SocketDirectory != "" {
		return newViaHost(config.SocketDirectory, config.Credential)
	}
	return New(config.Peer, config.Credential)
}

func validLine(value string) bool {
	return len(value) >= 1 && len(value) <= 128 && !strings.ContainsAny(value, "\r\n\x00")
}

// The existing gateway still owns downstream account checks. There is one
// upstream NAS credential; keep each active call scoped to its downstream
// pairing so another signed-in phone cannot control, renew, or hear it.
type backend struct {
	airsimgw.Backend
	line    string
	client  *Client
	managed func(string) bool
	*callState
}

func (b *backend) Authorize(ctx context.Context, id airsimgw.Identity) error {
	if id.LineID == b.line && b.managed != nil && b.managed(b.client.credential.Agent) {
		// Only this route is closed. ErrForbidden would mean that the account
		// is gone, and the gateway would drop all of its pairings.
		return &airsimgw.BackendError{Kind: airsimgw.ErrLineLost, Message: "line_managed_elsewhere"}
	}
	return b.Backend.Authorize(ctx, id)
}

type callState struct {
	mu           sync.Mutex
	call, holder string
}

func (b *backend) Line(ctx context.Context, id airsimgw.Identity) (airsimgw.Line, error) {
	if id.LineID != b.line {
		return b.Backend.Line(ctx, id)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return airsimgw.Line{}, err
	}
	device, err := b.client.Device(ctx)
	if err != nil {
		return airsimgw.Line{}, mapped(err)
	}
	status, err := b.client.Status(ctx)
	if err != nil {
		return airsimgw.Line{}, mapped(err)
	}
	return airsimgw.Line{
		DeviceName: device.Name, Manufacturer: device.Manufacturer, Model: device.Model,
		PhoneNumber: device.Number, Firmware: status.Firmware, Operator: status.Operator,
		SignalDBM: status.SignalDBM, Registered: status.CellularState == "registered",
		Searching: status.CellularState == "searching",
	}, nil
}

func callTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}

func callView(c Call, media bool) airsimgw.Call {
	phase := c.State
	if phase == "incoming" || phase == "waiting" {
		phase = "ringing"
	}
	if phase == "alerting" {
		phase = "connecting"
	}
	return airsimgw.Call{
		ID: c.ID, Direction: c.Direction, Phase: phase, Number: c.Number,
		CreatedAt: callTime(c.Started), UpdatedAt: callTime(c.Updated), EndedAt: callTime(c.Ended),
		Missed: c.Missed, MediaAvailable: media && phase == "active",
	}
}

func (b *backend) Calls(ctx context.Context, id airsimgw.Identity, limit int) ([]airsimgw.Call, []airsimgw.Call, error) {
	if id.LineID != b.line {
		return b.Backend.Calls(ctx, id, limit)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return nil, nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	active, history, err := b.client.Calls(ctx)
	if err != nil {
		return nil, nil, mapped(err)
	}
	var live []airsimgw.Call
	if active != nil {
		live = append(live, callView(*active, b.owns(id, active.ID)))
	}
	if active == nil || active.ID != b.call {
		b.client.release(b.call)
		b.call, b.holder = "", ""
	}
	var ended []airsimgw.Call
	if limit > len(history) {
		limit = len(history)
	}
	for i := 0; i < limit; i++ {
		ended = append(ended, callView(history[i], false))
	}
	return live, ended, nil
}

func (b *backend) owns(id airsimgw.Identity, call string) bool {
	return call != "" && id.PairingID != "" && b.call == call && b.holder == id.PairingID
}

func (b *backend) Dial(ctx context.Context, id airsimgw.Identity, number, request string) (airsimgw.Call, error) {
	if id.LineID != b.line {
		return b.Backend.Dial(ctx, id, number, request)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return airsimgw.Call{}, err
	}
	if id.PairingID == "" {
		return airsimgw.Call{}, airsimgw.ErrForbidden
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c, err := b.client.Dial(ctx, number, request)
	if err != nil {
		return airsimgw.Call{}, mapped(err)
	}
	b.call, b.holder = c.ID, id.PairingID
	return callView(c, true), nil
}

func (b *backend) CallAction(ctx context.Context, id airsimgw.Identity, call, action, digits, request string) error {
	if id.LineID != b.line {
		return b.Backend.CallAction(ctx, id, call, action, digits, request)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return err
	}
	if id.PairingID == "" {
		return airsimgw.ErrForbidden
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch action {
	case "answer", "reject":
		if b.call != "" {
			return airsimgw.ErrConflict
		}
		active, _, err := b.client.Calls(ctx)
		if err != nil {
			return mapped(err)
		}
		if active == nil || active.ID != call || active.Direction != "incoming" || (active.State != "incoming" && active.State != "waiting") {
			return airsimgw.ErrConflict
		}
	case "hangup", "dtmf":
		if !b.owns(id, call) {
			return airsimgw.ErrForbidden
		}
	default:
		return airsimgw.ErrConflict
	}
	if err := b.client.Action(ctx, call, action, digits); err != nil {
		return mapped(err)
	}
	if action == "answer" {
		b.call, b.holder = call, id.PairingID
	}
	if action == "hangup" {
		b.call, b.holder = "", ""
	}
	return nil
}

func (b *backend) KeepCall(ctx context.Context, id airsimgw.Identity, call string) error {
	if id.LineID != b.line {
		return b.Backend.KeepCall(ctx, id, call)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.owns(id, call) {
		return airsimgw.ErrForbidden
	}
	return mapped(b.client.Keep(ctx, call))
}

func (b *backend) AttachPCM(ctx context.Context, id airsimgw.Identity, call string) (airsimgw.PCMStream, error) {
	if id.LineID != b.line {
		return b.Backend.AttachPCM(ctx, id, call)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.owns(id, call) {
		return nil, airsimgw.ErrForbidden
	}
	pcm, err := b.client.OpenPCM(ctx, call)
	if err != nil {
		return nil, mapped(err)
	}
	return pcm, nil
}

func (b *backend) Messages(ctx context.Context, id airsimgw.Identity, since time.Time, limit int) ([]airsimgw.Message, error) {
	if id.LineID != b.line {
		return b.Backend.Messages(ctx, id, since, limit)
	}
	if err := b.Authorize(ctx, id); err != nil {
		return nil, err
	}
	messages, err := b.client.Messages(ctx)
	if err != nil {
		return nil, mapped(err)
	}
	var out []airsimgw.Message
	for _, m := range messages {
		if len(out) >= limit {
			break
		}
		at := callTime(m.Timestamp)
		if m.ID == "" || at.IsZero() || at.Before(since) {
			continue
		}
		out = append(out, airsimgw.Message{DeliveryID: m.ID, Sender: m.Sender, Content: m.Content, Timestamp: at})
	}
	return out, nil
}

func (b *backend) SendMessage(ctx context.Context, id airsimgw.Identity, to, content, request string) error {
	if id.LineID != b.line {
		return b.Backend.SendMessage(ctx, id, to, content, request)
	}
	return airsimgw.ErrForbidden
}

func mapped(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrUnknown):
		return &airsimgw.BackendError{Kind: airsimgw.ErrUnavailable, Message: "RustSimHub operation outcome unknown. Check the call before retrying."}
	case errors.Is(err, ErrDenied):
		return airsimgw.ErrConflict
	default:
		return airsimgw.ErrUnavailable
	}
}

var _ airsimgw.Backend = (*backend)(nil)
