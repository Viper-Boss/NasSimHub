// SPDX-License-Identifier: AGPL-3.0-only
package direct

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/quic-go/quic-go"

	"github.com/human-agent65535/modemdeck/internal/callevents"
	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/outbox"
	"github.com/human-agent65535/modemdeck/internal/p2pprobe"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
)

const (
	DefaultPort = 47820
	MaxPeers    = 8

	sweepInterval = 30 * time.Second
	socketRetry   = 15 * time.Second
	batchSize     = 50
	maxBody       = 16 << 10
	maxLabel      = 200
	// relayFresh: two slow attempts, each of which makes contact.
	relayFresh = 25 * time.Minute
)

var (
	identityAssociatedData = []byte("nassimhub-direct-identity-v1")

	ErrTooManyPeers = errors.New("已达到可配对数量上限")
	ErrDisabled     = errors.New("直连功能已关闭")
	ErrProbeBusy    = errors.New("route check already requested")
	ErrInvalid      = errors.New("设置无效")

	retryDelays = []time.Duration{15 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}
)

type Repository interface {
	DirectSettings(context.Context) (store.DirectSettings, bool, error)
	ReplaceDirectIdentity(context.Context, store.DirectSettings) error
	SaveDirectSettings(context.Context, store.DirectSettings) error
	DirectPeers(context.Context) ([]store.DirectPeer, error)
	AddDirectPeer(context.Context, store.DirectPeer) error
	SaveDirectPeer(context.Context, store.DirectPeer) error
	DeleteDirectPeer(context.Context, string) error
	EndDirectPeer(context.Context, string) error
	TouchDirectPeer(ctx context.Context, id, nknAddress string, at time.Time) error
	PendingDirectDeliveries(ctx context.Context, peerID string, now time.Time, limit int) ([]store.DirectDelivery, error)
	FinishDirectDelivery(ctx context.Context, eventKey, peerID, status, detail string, next time.Time) error
	HastenDirectDeliveries(ctx context.Context, peerID string, now time.Time) error
	SaveDirectMessage(context.Context, store.DirectMessage) (bool, error)
	DirectMessages(ctx context.Context, limit int) ([]store.DirectMessage, int, error)
	ReadDirectMessages(context.Context) error
	DeleteDirectMessages(ctx context.Context, peerID, messageID string) error
}

type Options struct {
	Logger *slog.Logger
	// Open gets a UDP port on the host network. Nil means there is none.
	Open func(ctx context.Context, port uint16) (Socket, error)
	// MayNotify applies the per-device forwarding and verification-code
	// policies that already govern every other way out of the gateway.
	MayNotify func(endpointLineID, endpointMessageID, content string) bool
	// Received is told about each new message once.
	Received func(store.DirectMessage)
	// Name is used until the administrator chooses one.
	Name string
}

type peer struct {
	store.DirectPeer
	channel channel
}

type presence struct {
	probeAfter time.Time
	route      *RouteSample
	heard      time.Time // by any path
	relayed    time.Time
	stored     time.Time
	busy       bool // a delivery round is running
	again      bool
}

type Runtime struct {
	repository Repository
	messages   messageevents.Source
	calls      callevents.Source
	open       func(context.Context, uint16) (Socket, error)
	mayNotify  func(string, string, string) bool
	received   func(store.DirectMessage)
	logger     *slog.Logger
	identity   *identity
	relay      Relay
	relayed    chan struct{}
	change     chan struct{}
	wake       chan struct{}

	timing    timing
	bootstrap []string // tests only
	local     bool     // tests only: private DHT nodes

	mu       sync.Mutex
	settings store.DirectSettings
	peers    []*peer
	present  map[string]*presence
	endpoint *endpoint
	trouble  string // why there is no endpoint
	pairing  *pairing
	waiting  map[string]chan envelope
}

func NewRuntime(
	ctx context.Context,
	repository Repository,
	secrets *secretbox.Box,
	messages messageevents.Source,
	calls callevents.Source,
	options Options,
) (*Runtime, error) {
	if repository == nil || secrets == nil || messages == nil || calls == nil || options.MayNotify == nil {
		return nil, errors.New("direct connection dependencies are required")
	}
	r := &Runtime{
		repository: repository, messages: messages, calls: calls,
		open: options.Open, mayNotify: options.MayNotify, received: options.Received, logger: options.Logger,
		relayed: make(chan struct{}, 8), change: make(chan struct{}, 1), wake: make(chan struct{}, 1),
		timing: normalTiming, present: map[string]*presence{}, waiting: map[string]chan envelope{},
	}
	if r.logger == nil {
		r.logger = slog.Default()
	}
	if err := r.load(ctx, secrets, options.Name); err != nil {
		return nil, err
	}
	return r, r.reload(ctx)
}

// SetRelay must be called before Run.
func (r *Runtime) SetRelay(relay Relay) { r.relay = relay }

// load opens this NAS's identity, creating it the first time. A database moved
// to a gateway with another settings key cannot open the old one.
func (r *Runtime) load(ctx context.Context, secrets *secretbox.Box, name string) error {
	settings, found, err := r.repository.DirectSettings(ctx)
	if err != nil {
		return err
	}
	if found {
		if encoded, err := secrets.Open(settings.IdentityNonce, settings.IdentityCiphertext, identityAssociatedData); err == nil {
			if r.identity, err = parseIdentity(encoded); err == nil {
				r.settings = settings
				return nil
			}
		}
		r.logger.Warn("direct connection identity cannot be opened; creating a new one, pair again")
	} else {
		settings = store.DirectSettings{Enabled: true, Name: cleanName(name), ListenPort: DefaultPort}
	}
	encoded, err := newIdentity()
	if err != nil {
		return fmt.Errorf("create direct identity: %w", err)
	}
	if r.identity, err = parseIdentity(encoded); err != nil {
		return fmt.Errorf("create direct identity: %w", err)
	}
	if settings.IdentityNonce, settings.IdentityCiphertext, err = secrets.Seal(encoded, identityAssociatedData); err != nil {
		return fmt.Errorf("seal direct identity: %w", err)
	}
	if err := r.repository.ReplaceDirectIdentity(ctx, settings); err != nil {
		return err
	}
	r.settings = settings
	return nil
}

func (r *Runtime) reload(ctx context.Context) error {
	stored, err := r.repository.DirectPeers(ctx)
	if err != nil {
		return err
	}
	peers := make([]*peer, 0, len(stored))
	for _, p := range stored {
		c, err := r.identity.channelTo(p.ID, p.ExchangeKey)
		if err != nil {
			r.logger.Warn("paired NAS has an unusable key", "error", err)
			continue
		}
		if !p.Ended {
			peers = append(peers, &peer{p, c})
		}
	}
	r.mu.Lock()
	r.peers = peers
	e := r.endpoint
	r.mu.Unlock()
	if e != nil {
		e.sync(peers)
	}
	return nil
}

func (r *Runtime) peer(id string) *peer {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.peers {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (r *Runtime) active() *endpoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.endpoint
}

func (r *Runtime) connection(id string) *quic.Conn {
	if e := r.active(); e != nil {
		if l := e.link(id); l != nil {
			return l.current()
		}
	}
	return nil
}

func nudge(to chan struct{}) {
	select {
	case to <- struct{}{}:
	default:
	}
}

func (r *Runtime) changed() { nudge(r.change) }

func (r *Runtime) Run(ctx context.Context) {
	var workers sync.WaitGroup
	workers.Go(func() { outbox.Follow(ctx, r.wake, r.messages.Subscribe) })
	workers.Go(func() { outbox.Follow(ctx, r.wake, r.calls.Subscribe) })
	workers.Go(func() { r.deliver(ctx) })
	for ctx.Err() == nil {
		if err := r.reload(ctx); err != nil && ctx.Err() == nil {
			r.logger.Warn("paired NAS could not be read", "error", err)
		}
		r.supervise(ctx)
	}
	if e := r.active(); e != nil {
		e.close()
	}
	workers.Wait()
}

// supervise brings the port in line with the settings and then waits for a
// reason to look again. Without a peer or a pairing there is no port at all.
func (r *Runtime) supervise(ctx context.Context) {
	r.mu.Lock()
	settings, e := r.settings, r.endpoint
	needed := settings.Enabled && (len(r.peers) > 0 || r.pairing != nil && r.pairing.state == PairingWaiting)
	peers := r.peers
	r.mu.Unlock()
	if e != nil && (!needed || e.ctx.Err() != nil) {
		e.close()
		r.mu.Lock()
		r.endpoint = nil
		r.mu.Unlock()
		e = nil
	}
	var retry <-chan time.Time
	if needed && e == nil {
		opened, err := r.start(ctx, settings.ListenPort)
		r.mu.Lock()
		r.endpoint, r.trouble = opened, ""
		if err != nil {
			r.trouble = err.Error()
			retry = time.After(socketRetry)
		}
		r.mu.Unlock()
		if e = opened; e != nil {
			e.sync(peers)
		}
	}
	var ended <-chan struct{}
	if e != nil {
		r.pair(e)
		ended = e.ctx.Done()
	}
	select {
	case <-ctx.Done():
	case <-r.change:
	case <-retry:
	case <-ended:
		// The agent has restarted or gone. Do not spin while it is away.
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (r *Runtime) start(ctx context.Context, port uint16) (*endpoint, error) {
	if r.open == nil {
		return nil, errors.New("硬件服务未提供 UDP 端口")
	}
	socket, err := r.open(ctx, port)
	if err != nil {
		return nil, err
	}
	return newEndpoint(ctx, r, socket)
}

// connected greets a peer and sends what has been waiting for it.
func (r *Runtime) connected(id string, conn *quic.Conn) {
	ctx, cancel := context.WithTimeout(conn.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := request(ctx, conn, message{Kind: kindHello, At: start.Unix(), NKN: r.relayAddress()}); err != nil {
		return
	}
	r.routeResult(id, directKind(conn), start)
	r.contacted(id, "", false)
	if err := r.repository.HastenDirectDeliveries(ctx, id, time.Now()); err != nil && ctx.Err() == nil {
		r.logger.Warn("waiting messages could not be resumed", "error", err)
	}
	nudge(r.wake)
}

func (r *Runtime) presence(id string) *presence {
	if r.present[id] == nil {
		r.present[id] = &presence{}
	}
	return r.present[id]
}

// contacted records proof that the peer is there. An address is stored only
// when it came with such proof.
func (r *Runtime) contacted(id, nknAddress string, relayed bool) {
	now := time.Now()
	if len(nknAddress) > maxNKNAddress {
		nknAddress = ""
	}
	known := r.peer(id)
	if known == nil {
		return
	}
	r.mu.Lock()
	p := r.presence(id)
	p.heard = now
	if relayed {
		p.relayed = now
	}
	news := nknAddress != "" && nknAddress != known.NKNAddress
	store := news || now.Sub(p.stored) > time.Minute
	if store {
		p.stored = now
	}
	r.mu.Unlock()
	if !store {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.repository.TouchDirectPeer(ctx, id, nknAddress, now); err != nil {
		r.logger.Warn("direct contact could not be recorded", "error", err)
	}
	if news {
		r.changed()
	}
}

// handle answers a message from an authenticated peer. Direct is false when
// somebody else carried it.
func (r *Runtime) handle(id string, m message, direct bool) answer {
	p := r.peer(id)
	if p == nil {
		return answer{Error: "unpaired"}
	}
	if direct {
		r.contacted(id, "", false)
	}
	switch {
	case m.Kind == kindProbe:
		return answer{OK: true}
	case m.Kind == kindHello && direct:
		r.contacted(id, m.NKN, false)
		return answer{OK: true}
	case m.Kind == kindAddress && !direct:
		e := r.active()
		if e == nil || m.Addresses == nil {
			return answer{Error: "off"}
		}
		l := e.link(id)
		if l == nil {
			return answer{Error: "off"}
		}
		l.learn(*m.Addresses)
		l.rouse()
		own := e.addresses()
		return answer{OK: true, Addresses: &own}
	case m.Kind == kindEvent && m.Event != nil:
		return r.take(p, *m.Event)
	case m.Kind == kindEnd:
		// An old goodbye must not end a pairing made since.
		if m.At < p.CreatedAt.Unix() {
			return answer{OK: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.repository.EndDirectPeer(ctx, id); err != nil {
			r.logger.Error("ended pairing could not be recorded", "error", err)
			return answer{Error: "storage"}
		}
		// Let the answer leave before the connection closes.
		time.AfterFunc(time.Second, r.changed)
		return answer{OK: true}
	case m.Kind == kindRelay && direct:
		return r.carry(m)
	case m.Kind == kindRelayed && direct:
		var e envelope
		if json.Unmarshal(m.Data, &e) != nil || e.Answer {
			return answer{Error: "invalid"}
		}
		data := r.handleEnvelope(e, "")
		return answer{OK: data != nil, Data: data}
	}
	return answer{Error: "unsupported"}
}

func (r *Runtime) take(p *peer, e event) answer {
	if e.Kind != store.NotificationIncomingSMS && e.Kind != store.NotificationMissedCall ||
		e.ID == "" || len(e.ID) > 64 || len(e.Body) > maxBody || len(e.Line) > maxLabel || len(e.Sender) > maxLabel ||
		!utf8.ValidString(e.Body+e.Line+e.Sender+e.ID) {
		return answer{Error: "invalid"}
	}
	received := store.DirectMessage{
		PeerID: p.ID, MessageID: e.ID, PeerName: p.Name, Kind: e.Kind, LineLabel: e.Line,
		Sender: e.Sender, Body: e.Body, OccurredAt: time.Unix(e.At, 0), ReceivedAt: time.Now(),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	added, err := r.repository.SaveDirectMessage(ctx, received)
	if err != nil {
		r.logger.Error("message from a paired NAS could not be stored", "error", err)
		return answer{Error: "storage"}
	}
	if added && r.received != nil {
		go r.received(received)
	}
	return answer{OK: true}
}

// deliver sends the outbox. Each peer has its own round, so that one that
// cannot be reached does not hold up the others.
func (r *Runtime) deliver(ctx context.Context) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	var rounds sync.WaitGroup
	defer rounds.Wait()
	for {
		r.mu.Lock()
		var ready []*peer
		for _, p := range r.peers {
			if state := r.presence(p.ID); !state.busy {
				state.busy = true
				ready = append(ready, p)
			} else {
				state.again = true
			}
		}
		if !r.settings.Enabled {
			for _, p := range ready {
				r.presence(p.ID).busy = false
			}
			ready = nil
		}
		r.mu.Unlock()
		for _, p := range ready {
			rounds.Go(func() {
				r.drain(ctx, p)
				r.mu.Lock()
				state := r.presence(p.ID)
				again := state.again
				state.busy, state.again = false, false
				r.mu.Unlock()
				if again {
					nudge(r.wake)
				}
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-ticker.C:
		}
	}
}

func (r *Runtime) drain(ctx context.Context, p *peer) {
	for ctx.Err() == nil {
		deliveries, err := r.repository.PendingDirectDeliveries(ctx, p.ID, time.Now(), batchSize)
		if err != nil {
			if ctx.Err() == nil {
				r.logger.Warn("direct outbox unavailable", "error", err)
			}
			return
		}
		for _, delivery := range deliveries {
			status, detail, next := r.attempt(ctx, p, delivery)
			if ctx.Err() != nil {
				return
			}
			if err := r.repository.FinishDirectDelivery(ctx, delivery.EventKey, p.ID, status, detail, next); err != nil {
				r.logger.Error("direct delivery could not be recorded", "error", err)
				return
			}
			if status == store.NotificationPending {
				return // The rest would meet the same obstacle.
			}
		}
		if len(deliveries) < batchSize {
			return
		}
	}
}

func (r *Runtime) attempt(ctx context.Context, p *peer, delivery store.DirectDelivery) (status, detail string, next time.Time) {
	now := time.Now()
	switch {
	case !delivery.ExpiresAt.After(now):
		return store.NotificationExpired, "expired", time.Time{}
	case !delivery.Eligible:
		return store.NotificationCancelled, "not_shared", time.Time{}
	case delivery.EventType == store.NotificationIncomingSMS &&
		!r.mayNotify(delivery.EndpointLineID, delivery.EndpointMessageID, delivery.Body):
		return store.NotificationCancelled, "policy", time.Time{}
	case len(delivery.Body) > maxBody:
		return store.NotificationFailed, "too_large", time.Time{}
	}
	digest := sha256.Sum256([]byte(delivery.EventKey))
	e := event{
		ID: hex.EncodeToString(digest[:16]), Kind: delivery.EventType, Line: shorten(delivery.LineLabel),
		Sender: shorten(delivery.Sender), At: delivery.OccurredAt.Unix(),
	}
	if delivery.EventType == store.NotificationIncomingSMS {
		e.Body = strings.ToValidUTF8(delivery.Body, "\uFFFD")
	}
	result, path, err := r.send(ctx, p.ID, message{Kind: kindEvent, Event: &e})
	switch {
	case err == nil && result.OK:
		return store.NotificationAccepted, path, time.Time{}
	case err == nil && (result.Error == "invalid" || result.Error == "unsupported"):
		return store.NotificationFailed, "refused_" + result.Error, time.Time{}
	}
	detail = "unreachable"
	if err == nil {
		detail = "refused"
	}
	return store.NotificationPending, detail, now.Add(retryDelays[min(delivery.AttemptCount, len(retryDelays)-1)])
}

// send uses the direct connection when there is one, and other ways when not.
func (r *Runtime) send(ctx context.Context, id string, m message) (answer, string, error) {
	ctx, cancel := context.WithTimeout(ctx, relayTimeout+20*time.Second)
	defer cancel()
	m.At = time.Now().Unix()
	if conn := r.connection(id); conn != nil {
		try, stop := context.WithTimeout(ctx, 10*time.Second)
		start := time.Now()
		result, err := request(try, conn, m)
		stop()
		if err == nil {
			r.routeResult(id, directKind(conn), start)
			return result, "direct", nil
		}
	}
	result, err := r.sendRelayed(ctx, id, m)
	if err != nil && ctx.Err() != context.Canceled {
		r.routeResult(id, "unreachable", time.Time{})
	}
	return result, "relayed", err
}

func shorten(text string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	for len(text) > maxLabel {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return text
}

// Settings are what the administrator chooses for this NAS.
type Settings struct {
	Enabled    bool   `json:"enabled"`
	Name       string `json:"name"`
	ListenPort uint16 `json:"listen_port"`
	Relay      bool   `json:"relay"`
}

func (r *Runtime) Configure(ctx context.Context, next Settings) error {
	name := cleanName(next.Name)
	if name == "" || next.ListenPort < 1024 {
		return ErrInvalid
	}
	r.mu.Lock()
	settings := r.settings
	r.mu.Unlock()
	moved := settings.ListenPort != next.ListenPort
	settings.Enabled, settings.Name, settings.ListenPort, settings.Relay = next.Enabled, name, next.ListenPort, next.Relay
	if err := r.repository.SaveDirectSettings(ctx, settings); err != nil {
		return err
	}
	r.mu.Lock()
	r.settings = settings
	e := r.endpoint
	if !next.Enabled && r.pairing != nil {
		r.pairing.cancel()
		r.pairing = nil
	}
	r.mu.Unlock()
	if moved && e != nil {
		e.cancel()
	}
	r.changed()
	nudge(r.wake)
	return nil
}

// StartPairing creates a code when code is empty and uses one otherwise.
func (r *Runtime) StartPairing(code string) error {
	p, err := newPairing(code)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.settings.Enabled {
		return ErrDisabled
	}
	if len(r.peers) >= MaxPeers {
		return ErrTooManyPeers
	}
	if r.pairing != nil {
		r.pairing.cancel()
	}
	r.pairing = p
	time.AfterFunc(pairingLifetime+time.Second, r.expirePairing)
	nudge(r.change)
	return nil
}

// expirePairing ends a pairing that never got a port to run on.
func (r *Runtime) expirePairing() {
	r.mu.Lock()
	if p := r.pairing; p != nil && p.state == PairingWaiting && !p.running && !time.Now().Before(p.expires) {
		p.state, p.reason = PairingFailed, PairingExpired
	}
	r.mu.Unlock()
	r.changed()
}

func (r *Runtime) CancelPairing() {
	r.mu.Lock()
	if r.pairing != nil {
		r.pairing.cancel()
		r.pairing = nil
	}
	r.mu.Unlock()
	r.changed()
}

func (r *Runtime) SavePeer(ctx context.Context, p store.DirectPeer) error {
	if p.Name = cleanName(p.Name); p.Name == "" || len(p.LineIDs) > 200 {
		return ErrInvalid
	}
	if err := r.repository.SaveDirectPeer(ctx, p); err != nil {
		return err
	}
	r.changed()
	return nil
}

// RemovePeer tells the peer if it can be reached, and forgets it either way.
func (r *Runtime) RemovePeer(ctx context.Context, id string) error {
	if r.peer(id) != nil {
		goodbye, cancel := context.WithTimeout(ctx, 8*time.Second)
		_, _, _ = r.send(goodbye, id, message{Kind: kindEnd})
		cancel()
	}
	if err := r.repository.DeleteDirectPeer(ctx, id); err != nil {
		return err
	}
	r.mu.Lock()
	delete(r.present, id)
	r.mu.Unlock()
	if err := r.reload(ctx); err != nil {
		return err
	}
	r.changed()
	return nil
}

// Messages are the newest messages received, and how many are unread.
func (r *Runtime) Messages(ctx context.Context, limit int) ([]store.DirectMessage, int, error) {
	return r.repository.DirectMessages(ctx, limit)
}

func (r *Runtime) ReadMessages(ctx context.Context) error {
	return r.repository.ReadDirectMessages(ctx)
}

// DeleteMessages deletes one message, or all with empty identifiers.
func (r *Runtime) DeleteMessages(ctx context.Context, peerID, messageID string) error {
	return r.repository.DeleteDirectMessages(ctx, peerID, messageID)
}

// Status is what the settings page shows. It says only what has been observed.
type Status struct {
	Settings Settings     `json:"settings"`
	Running  bool         `json:"running"`
	Error    string       `json:"error"`
	Network  Network      `json:"network"`
	Pairing  *PairingView `json:"pairing"`
	Peers    []PeerStatus `json:"peers"`
}

type Network struct {
	// DHT is unknown until it has been asked once.
	DHT       string       `json:"dht"`
	NAT       p2pprobe.NAT `json:"nat"`
	IPv6      bool         `json:"ipv6"`
	Port      uint16       `json:"port"`
	RelayUsed bool         `json:"nkn"`
}

type PairingView struct {
	Code      string       `json:"code"`
	State     PairingState `json:"state"`
	Reason    string       `json:"reason"`
	PeerID    string       `json:"peer_id"`
	ExpiresAt time.Time    `json:"expires_at"`
}

type PeerStatus struct {
	Route      *RouteSample  `json:"route,omitempty"`
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	CheckCode  string        `json:"check_code"`
	State      State         `json:"state"`
	Reason     Reason        `json:"reason"`
	Path       p2pprobe.Kind `json:"path"`
	Since      *time.Time    `json:"since"`
	LastSeen   *time.Time    `json:"last_seen"`
	Relayed    bool          `json:"relayed"`
	Ended      bool          `json:"ended"`
	Waiting    int           `json:"waiting"`
	ShareSMS   bool          `json:"share_sms"`
	ShareCalls bool          `json:"share_calls"`
	LineIDs    []string      `json:"line_ids"`
}

func (r *Runtime) Status(ctx context.Context) (Status, error) {
	stored, err := r.repository.DirectPeers(ctx)
	if err != nil {
		return Status{}, err
	}
	r.mu.Lock()
	settings, e, p := r.settings, r.endpoint, r.pairing
	status := Status{
		Settings: Settings{settings.Enabled, settings.Name, settings.ListenPort, settings.Relay},
		Running:  e != nil, Error: r.trouble, Peers: make([]PeerStatus, 0, len(stored)),
		Network: Network{DHT: "unknown", NAT: p2pprobe.NATUnknown},
	}
	if p != nil {
		status.Pairing = &PairingView{p.code, p.state, p.reason, p.peer, p.expires}
		if e == nil && p.state == PairingWaiting && r.trouble != "" {
			status.Pairing.Reason = PairingOffline
		}
	}
	seen := map[string]presence{}
	for id, state := range r.present {
		seen[id] = *state
	}
	r.mu.Unlock()
	status.Network.RelayUsed = r.relayAddress() != ""
	if e != nil {
		status.Network.IPv6, status.Network.Port = e.usesIPv6(), e.socket.Info().Port4
		e.mu.Lock()
		status.Network.NAT = e.nat
		if e.asked && e.reachable {
			status.Network.DHT = "ok"
		} else if e.asked {
			status.Network.DHT = "unreachable"
		}
		e.mu.Unlock()
	}
	for _, p := range stored {
		view := PeerStatus{
			ID: p.ID, Name: p.Name, CheckCode: checkCode(r.identity.id, p.ID), State: StateOff,
			Ended: p.Ended, Waiting: p.Waiting, ShareSMS: p.ShareSMS, ShareCalls: p.ShareCalls, LineIDs: p.LineIDs,
		}
		if e != nil {
			if l := e.link(p.ID); l != nil {
				now := l.view()
				view.State, view.Reason, view.Path = now.State, now.Reason, now.Path
				if now.State == StateConnected {
					view.Since = &now.Since
				}
			}
		}
		last := p.LastSeenAt
		if state := seen[p.ID]; state.heard.After(last) {
			last = state.heard
		}
		if !last.IsZero() {
			view.LastSeen = &last
		}
		view.Relayed = time.Since(seen[p.ID].relayed) < relayFresh
		if !p.Ended && settings.Enabled {
			view.Route = seen[p.ID].route
		}
		status.Peers = append(status.Peers, view)
	}
	return status, nil
}
