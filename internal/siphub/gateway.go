package siphub

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

type Gateway struct {
	connectionCtx   context.Context
	config          Configuration
	backend         airsimgw.Backend
	ari             *ariClient
	logger          *slog.Logger
	mu              sync.Mutex
	busy            map[string]bool
	channels        map[string]*phoneLeg
	channelLines    map[string]string
	noAnswerBlocked map[string]map[string]bool
	paused          bool
	connected       atomic.Bool
}

type phoneLeg struct {
	answered   chan struct{}
	ended      chan struct{}
	dtmf       chan string
	answerOnce sync.Once
	endOnce    sync.Once
}

func newPhoneLeg() *phoneLeg {
	return &phoneLeg{answered: make(chan struct{}), ended: make(chan struct{}), dtmf: make(chan string, 16)}
}

func New(config Configuration, backend airsimgw.Backend, ariURL, username, password string, logger *slog.Logger) (*Gateway, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if backend == nil {
		return nil, errors.New("SIP needs NasSimHub call backend")
	}
	ari, err := newARI(ariURL, username, password)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Gateway{config: config.clone(), backend: backend, ari: ari, logger: logger,
		busy: make(map[string]bool), channels: make(map[string]*phoneLeg)}, nil
}

func (g *Gateway) register(id string) *phoneLeg {
	g.mu.Lock()
	defer g.mu.Unlock()
	leg := newPhoneLeg()
	g.channels[id] = leg
	return leg
}

func (g *Gateway) unregister(id string) {
	g.mu.Lock()
	delete(g.channels, id)
	delete(g.channelLines, id)
	g.mu.Unlock()
}

func (g *Gateway) signal(event ariEvent) {
	g.mu.Lock()
	leg := g.channels[event.Channel.ID]
	g.mu.Unlock()
	if leg == nil {
		return
	}
	switch event.Type {
	case "StasisStart":
		leg.answerOnce.Do(func() { close(leg.answered) })
	case "StasisEnd", "ChannelDestroyed":
		leg.endOnce.Do(func() { close(leg.ended) })
	case "ChannelDtmfReceived":
		select {
		case leg.dtmf <- event.Digit:
		default:
		}
	}
}

func (g *Gateway) reserve(line string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paused || g.busy[line] {
		return false
	}
	g.busy[line] = true
	return true
}

func (g *Gateway) pause() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.busy) != 0 {
		return false
	}
	g.paused = true
	return true
}

func (g *Gateway) resume() {
	g.mu.Lock()
	g.paused = false
	g.mu.Unlock()
}

func (g *Gateway) release(line string) {
	g.mu.Lock()
	delete(g.busy, line)
	g.mu.Unlock()
}

func (g *Gateway) identity(line string) airsimgw.Identity {
	return airsimgw.Identity{PairingID: "sip-" + uuid.NewString(), UserID: g.config.AdministratorID, LineID: line, LineIDs: []string{line}, Peer: "127.0.0.1"}
}

// Serve reconnects to Asterisk after failure. Sessions from the old event
// connection are cancelled and cleaned up before the next connection starts.
func (g *Gateway) Serve(ctx context.Context) error {
	if !g.config.Enabled {
		return nil
	}
	for ctx.Err() == nil {
		err := g.serveConnection(ctx)
		if ctx.Err() != nil {
			return nil
		}
		g.logger.Warn("SIP ARI connection interrupted", "error", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

func (g *Gateway) serveConnection(parent context.Context) error {
	conn, err := g.ari.events(parent)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	g.mu.Lock()
	g.connectionCtx = ctx
	g.mu.Unlock()
	g.connected.Store(true)
	defer g.connected.Store(false)
	var workers sync.WaitGroup
	defer func() { cancel(); _ = conn.Close(); workers.Wait() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	for _, route := range g.config.Lines {
		if len(route.Ring) == 0 {
			continue
		}
		workers.Add(1)
		go func(route LineRoute) { defer workers.Done(); g.watchLine(ctx, route) }(route)
	}
	for {
		var event ariEvent
		if err := conn.ReadJSON(&event); err != nil {
			return err
		}
		g.signal(event)
		if event.Type != "StasisStart" || len(event.Args) != 3 || event.Args[0] != "out" {
			continue
		}
		extension, dialed := event.Args[1], event.Args[2]
		// The dialplan gives us the authenticated endpoint. Cross-check its
		// PJSIP channel name to avoid routing an unrelated Stasis channel.
		if !strings.HasPrefix(event.Channel.Name, "PJSIP/"+extension+"-") {
			continue
		}
		line, number, err := g.config.ResolveOutbound(extension, dialed)
		if err != nil || !g.reserve(line) {
			workers.Add(1)
			go func(id string) {
				defer workers.Done()
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				g.ari.hangup(cleanup, id)
			}(event.Channel.ID)
			continue
		}
		leg := g.register(event.Channel.ID)
		workers.Add(1)
		go func(id, line, number string, leg *phoneLeg) {
			defer workers.Done()
			defer g.release(line)
			defer g.unregister(id)
			g.outbound(ctx, line, number, id, leg, extension)
		}(event.Channel.ID, line, number, leg)
	}
}

func (g *Gateway) outbound(parent context.Context, line, number, phoneID string, leg *phoneLeg, extension string) {
	g.trackLine(phoneID, line)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
		case <-leg.ended:
			cancel()
		}
	}()
	defer g.cleanupPhone(phoneID)
	identity := g.identity(line)
	if g.backend.Authorize(ctx, identity) != nil {
		return
	}
	if err := g.ari.channelAction(ctx, phoneID, "ring"); err != nil {
		return
	}
	call, err := g.backend.Dial(ctx, identity, number, uuid.NewString())
	if err != nil || call.ID == "" {
		return
	}
	var mediaErr error
	defer func() {
		if !errors.Is(mediaErr, errHandedOff) {
			g.cleanupCell(identity, call.ID)
		}
	}()
	if err = g.waitActive(ctx, identity, call.ID); err != nil {
		return
	}
	if err = g.ari.channelAction(ctx, phoneID, "answer"); err != nil {
		return
	}
	mediaErr = g.connectMedia(parent, identity, call.ID, phoneID, leg, extension)
}

func (g *Gateway) watchLine(ctx context.Context, route LineRoute) {
	identity := g.identity(route.LineID)
	seen := map[string]bool{}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		// Scope every read to the configured owner's line. A failed query
		// leaves the seen map intact so an outage cannot repeat ringing.
		poll, stop := context.WithTimeout(ctx, 5*time.Second)
		calls, _, err := g.backend.Calls(poll, identity, 0)
		stop()
		if err == nil {
			live := map[string]bool{}
			for _, call := range calls {
				if call.ID == "" || call.Direction != "incoming" || call.Phase != "ringing" {
					continue
				}
				live[call.ID] = true
				if seen[call.ID] || !g.reserve(route.LineID) {
					continue
				}
				seen[call.ID] = true
				// One modem may have one SIP session at once; another
				// line has an independent watcher and reservation.
				g.inbound(ctx, route, call)
				g.release(route.LineID)
			}
			for id := range seen {
				if !live[id] {
					delete(seen, id)
				}
			}
			g.mu.Lock()
			for id := range g.noAnswerBlocked[identity.LineID] {
				if !live[id] {
					delete(g.noAnswerBlocked[identity.LineID], id)
				}
			}
			g.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (g *Gateway) cleanupPhone(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	g.ari.hangup(ctx, id)
}

func (g *Gateway) cleanupCell(identity airsimgw.Identity, callID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// The existing backend refuses hangup if our lease is absent or
	// someone else owns the call.
	_ = g.backend.CallAction(ctx, identity, callID, "hangup", "", uuid.NewString())
}

type ringPhone struct {
	id        string
	extension string
	leg       *phoneLeg
}

func (g *Gateway) inbound(parent context.Context, route LineRoute, call airsimgw.Call) {
	identity := g.identity(route.LineID)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// hubCalls may answer only after SIP has exhausted the full plan. An
	// interrupted ring or failed authorization must not count as no answer.
	g.mu.Lock()
	if g.noAnswerBlocked == nil {
		g.noAnswerBlocked = map[string]map[string]bool{}
	}
	if g.noAnswerBlocked[route.LineID] == nil {
		g.noAnswerBlocked[route.LineID] = map[string]bool{}
	}
	g.noAnswerBlocked[route.LineID][call.ID] = true
	g.mu.Unlock()
	if g.backend.Authorize(ctx, identity) != nil {
		return
	}
	phone, unanswered := g.ringStagesOutcome(ctx, identity, route, call)
	if phone == nil {
		if unanswered && ctx.Err() == nil {
			g.mu.Lock()
			delete(g.noAnswerBlocked[route.LineID], call.ID)
			g.mu.Unlock()
		}
		return
	}
	defer g.dropPhone(phone)
	if err := g.backend.CallAction(ctx, identity, call.ID, "answer", "", uuid.NewString()); err != nil {
		return
	}
	var mediaErr error
	defer func() {
		if !errors.Is(mediaErr, errHandedOff) {
			g.cleanupCell(identity, call.ID)
		}
	}()
	go func() {
		select {
		case <-ctx.Done():
		case <-phone.leg.ended:
			cancel()
		}
	}()
	if err := g.waitActive(ctx, identity, call.ID); err != nil {
		return
	}
	mediaErr = g.connectMedia(parent, identity, call.ID, phone.id, phone.leg, phone.extension)
}

func (g *Gateway) firstAnswer(ctx context.Context, identity airsimgw.Identity, id string, phones []ringPhone) (*ringPhone, bool) {
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	nextCellPoll := time.Time{}
	for {
		if time.Now().After(nextCellPoll) {
			nextCellPoll = time.Now().Add(time.Second)
			call, err := g.findCall(ctx, identity, id)
			if err != nil || call.Phase != "ringing" {
				return nil, false
			}
		}
		allEnded := true
		for _, phone := range phones {
			select {
			case <-phone.leg.ended:
				continue
			default:
			}
			allEnded = false
			select {
			case <-phone.leg.answered:
				return &phone, false
			default:
			}
		}
		if allEnded {
			return nil, true
		}
		select {
		case <-ctx.Done():
			return nil, false
		case <-tick.C:
		}
	}
}

func (g *Gateway) findCall(ctx context.Context, identity airsimgw.Identity, id string) (airsimgw.Call, error) {
	poll, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	calls, _, err := g.backend.Calls(poll, identity, 0)
	if err != nil {
		return airsimgw.Call{}, err
	}
	for _, call := range calls {
		if call.ID == id {
			return call, nil
		}
	}
	return airsimgw.Call{}, airsimgw.ErrNotFound
}

func (g *Gateway) waitActive(ctx context.Context, identity airsimgw.Identity, id string) error {
	timeout := time.NewTimer(90 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	nextRenew := time.Now()
	for {
		if time.Now().After(nextRenew) {
			if err := g.backend.KeepCall(ctx, identity, id); err != nil {
				return err
			}
			nextRenew = time.Now().Add(4 * time.Second)
		}
		call, err := g.findCall(ctx, identity, id)
		if err != nil {
			return err
		}
		switch call.Phase {
		case "active":
			if call.MediaAvailable {
				return nil
			}
		case "ended", "failed", "ending":
			return airsimgw.ErrNotFound
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return errors.New("cellular answer timeout")
		case <-tick.C:
		}
	}
}

func (g *Gateway) connectMedia(ctx context.Context, identity airsimgw.Identity, callID, phoneID string, leg *phoneLeg, extension string) error {
	pcm, err := g.backend.AttachPCM(ctx, identity, callID)
	if err != nil {
		return err
	}
	defer pcm.Close()
	return g.connectBridge(ctx, identity, callID, phoneID, leg, extension, pcm, nil)
}

// For reverse calls the new SIP leg and its RTP endpoint must exist before
// the old browser peer gives up either call control or audio.
func (g *Gateway) connectBridge(ctx context.Context, identity airsimgw.Identity, callID, phoneID string, leg *phoneLeg, extension string, pcm airsimgw.PCMStream, take func() (airsimgw.PCMStream, error)) error {
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer socket.Close()
	mediaID := "nsh-media-" + uuid.NewString()
	bridgeID := "nsh-bridge-" + uuid.NewString()
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		g.ari.hangup(cleanup, mediaID)
		g.ari.deleteBridge(cleanup, bridgeID)
	}()
	if err = g.ari.bridge(ctx, bridgeID); err != nil {
		return err
	}
	if err = g.ari.externalMedia(ctx, mediaID, socket.LocalAddr().String()); err != nil {
		return err
	}
	ip, err := g.ari.channelVariable(ctx, mediaID, "UNICASTRTP_LOCAL_ADDRESS")
	if err != nil {
		return err
	}
	port, err := g.ari.channelVariable(ctx, mediaID, "UNICASTRTP_LOCAL_PORT")
	if err != nil {
		return err
	}
	remoteIP := net.ParseIP(ip)
	remotePort, err := strconv.Atoi(port)
	if err != nil || remoteIP == nil || !remoteIP.IsLoopback() || remotePort < 1 || remotePort > 65535 {
		return errors.New("Asterisk returned non-local RTP address")
	}
	if err = g.ari.addToBridge(ctx, bridgeID, phoneID, mediaID); err != nil {
		return err
	}
	if take != nil {
		pcm, err = take()
		if err != nil {
			return err
		}
		defer pcm.Close()
	}
	mediaCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	fail := make(chan error, 1)
	go func() {
		err := bridgeRTP(mediaCtx, socket, &net.UDPAddr{IP: remoteIP, Port: remotePort}, pcm)
		cancel() // Reject any pending handoff as soon as the SIP media path fails.
		fail <- err
	}()
	return g.serveBridge(mediaCtx, identity, callID, bridgeID, &ringPhone{id: phoneID, leg: leg, extension: extension}, fail)
}
