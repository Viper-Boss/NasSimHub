// SPDX-License-Identifier: AGPL-3.0-only
//go:build cgo

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/mediaapp"
	"github.com/human-agent65535/modemdeck/internal/store"
)

// The cellular endpoint is simulated. The media hub, SIP PCM link, Pion
// peers, Opus codecs, browser session/CSRF checks and call leases are real.
type handoffEndpoint struct {
	down  chan []byte
	up    chan []byte
	opens atomic.Int32
}

func (e *handoffEndpoint) Open(context.Context, callmedia.ActiveCall) (callmedia.MediaEndpoint, error) {
	e.opens.Add(1)
	return e, nil
}
func (*handoffEndpoint) Refresh(context.Context) (communication.Status, error) {
	return communication.Status{}, nil
}
func (*handoffEndpoint) Format() callmedia.PCMFormat {
	return callmedia.PCMFormat{Encoding: callmedia.PCMEncodingS16LE, SampleRate: 8000, Channels: 1, FrameDuration: 20 * time.Millisecond}
}
func (*handoffEndpoint) Start(context.Context) error { return nil }
func (*handoffEndpoint) Close() error                { return nil }
func (e *handoffEndpoint) ReadPCM(ctx context.Context, dst []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case frame := <-e.down:
		copy(dst, frame)
		return nil
	}
}
func (e *handoffEndpoint) WritePCM(ctx context.Context, src []byte) error {
	// Ignore idle frames and codec rounding near silence.
	if handoffSignal(src) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e.up <- bytes.Clone(src):
		default:
		}
	}
	return nil
}

func handoffSignal(pcm []byte) bool {
	for len(pcm) >= 2 {
		v := int16(binary.LittleEndian.Uint16(pcm))
		if v > 256 || v < -256 {
			return true
		}
		pcm = pcm[2:]
	}
	return false
}

func TestSIPHandoffHTTPWebRTC(t *testing.T) {
	for _, mode := range []string{"hold-resume", "return-to-desk", "second-browser", "cancel-after-ICE"} {
		t.Run(mode, func(t *testing.T) { testDeskWebRTC(t, mode) })
	}
}

func testDeskWebRTC(t *testing.T, mode string) {
	cancelAfterICE := mode == "cancel-after-ICE"
	const id, line = "desk-call", "sim-a"
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	source := airsimgw.Identity{PairingID: "sip-test", UserID: "sip-admin", LineID: line}
	calls := &sipOwnershipFixture{call: store.Call{ID: id, LineID: line, Phase: "ringing", Direction: "incoming"}}
	leases, err := calllease.New(calls, calls, calllease.Options{})
	check(err)
	check(leases.ReconcileAuthoritativeCalls(ctx, nil))
	owner := calllease.Owner{HolderID: callLeaseHolderForScope(airsimLeaseScope(source.PairingID)), SubjectID: source.UserID}
	_, err = leases.ClaimFor(ctx, id, owner)
	check(err)
	calls.call.Phase, calls.call.MediaAvailable = "active", true
	check(leases.ReconcileAuthoritativeCalls(ctx, []store.Call{calls.call}))

	endpoint := &handoffEndpoint{down: make(chan []byte, 1), up: make(chan []byte, 1)}
	core, err := callmedia.New(callmedia.Options{
		EndpointOpener: endpoint,
		OnOwnerStateChange: func(call string, connected bool) {
			if connected {
				leases.MediaConnected(call)
			} else {
				leases.MediaDisconnected(call)
			}
		},
	})
	check(err)
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if err := core.Close(cleanup); err != nil {
			t.Error(err)
		}
	}()
	service, err := mediaapp.New(endpoint, calls, core)
	check(err)
	check(service.ReconcileAuthoritativeCalls(ctx, []store.Call{calls.call}))
	session, csrf := opaqueTestToken(58), opaqueTestToken(59)
	users, authService := newEventStreamTestAuthenticator(t)
	users.principal = auth.Principal{UserID: "client", Role: auth.RoleMember, AllowedLineIDs: []string{line}}
	users.session.CSRFTokenDigest = sha256.Sum256([]byte(csrf))
	repo := &fakeUserRepository{
		fakeRepository: &fakeRepository{callLineID: line},
		users:          []store.User{{ID: source.UserID, Role: auth.RoleAdmin, Enabled: true, LineIDs: []string{line}}},
	}
	api, err := New(repo, Options{CallMedia: service, CallLeases: leases, Authenticator: authService})
	check(err)
	b := airsimBackend{api: api}
	phone, err := b.AttachPCM(ctx, source, id)
	check(err)
	defer phone.Close()
	rec, err := core.SubscribeDuplex(ctx, callmedia.ActiveCall{ID: id, State: callmedia.CallStateActive})
	check(err)
	defer rec.Close()
	check(rec.Start(ctx))
	assertRecorded := func(payload []byte) {
		t.Helper()
		for {
			f, e := rec.Next(ctx)
			check(e)
			if bytes.Equal(f.DownlinkPCM, payload) {
				return
			}
		}
	}
	unregister := b.SIPHandoffReady(source, id)
	defer func() {
		if unregister != nil {
			unregister()
		}
	}()

	post := func(token, path string, input, output any, want int) {
		t.Helper()
		data, err := json.Marshal(input)
		check(err)
		r := authorizedAPIRequest(http.MethodPost, "https://localhost/api/v1/calls/"+id+"/"+path, bytes.NewReader(data), token, csrf)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r.WithContext(ctx))
		if w.Code != want {
			t.Fatalf("POST %s returned %d, want %d", path, w.Code, want)
		}
		if output != nil {
			check(json.Unmarshal(w.Body.Bytes(), output))
		}
	}
	var ticket deskReply
	post(session, "handoff", map[string]string{"action": "create"}, &ticket, 200)
	if ticket.State != "waiting" || len(ticket.Code) != 6 || ticket.Ticket == "" {
		t.Fatal("missing invitation")
	}
	h, err := b.BeginSIPHandoff(ctx, source, id, ticket.Code)
	check(err)
	ice := map[string]string{"handoff_ticket": ticket.Ticket}
	post(opaqueTestToken(60), "media/ice", ice, nil, 409)
	post(session, "media/ice", ice, nil, 200)
	status := func(ready bool) string {
		t.Helper()
		var reply deskReply
		post(session, "handoff", map[string]any{"action": "status", "ticket": ticket.Ticket, "ready": ready}, &reply, 200)
		return reply.State
	}
	if got := status(false); got != "invited" {
		t.Fatal(got)
	}

	peer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	check(err)
	defer peer.Close()
	mic, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "mic", "browser")
	check(err)
	_, err = peer.AddTrack(mic)
	check(err)
	remote := make(chan *webrtc.TrackRemote, 1)
	peer.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { remote <- track })
	offer, err := peer.CreateOffer(nil)
	check(err)
	gathered := webrtc.GatheringCompletePromise(peer)
	check(peer.SetLocalDescription(offer))
	select {
	case <-gathered:
	case <-ctx.Done():
		t.Fatal("ICE gathering timed out")
	}
	var answer callMediaResponse
	request := callMediaRequest{HandoffTicket: ticket.Ticket, OwnerToken: "browser-media", OfferSDP: peer.LocalDescription().SDP}
	post(opaqueTestToken(60), "media", request, nil, 409)
	post(session, "media", request, &answer, 200)
	if got := status(true); got != "connecting" {
		t.Fatal("accepted before ICE", got)
	}
	check(peer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.AnswerSDP}))
	format := endpoint.Format()
	codecs, err := callmedia.NewProductionOpusFactory()
	check(err)
	codec, err := codecs.New(format)
	check(err)
	defer codec.Close()
	frame := bytes.Repeat([]byte{0, 16, 0, 8, 0, 240, 0, 248}, format.FrameBytes()/8)
	// Pre-commit packets prove the microphone track is live but contain
	// silence. Only post-commit packets can satisfy the uplink assertion.
	microphone := make([]byte, format.FrameBytes())
	tick := time.NewTicker(format.FrameDuration)
	defer tick.Stop()
	step := func() {
		t.Helper()
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for WebRTC audio")
		case <-tick.C:
		}
		payload, err := codec.Encode(microphone)
		check(err)
		check(mic.WriteSample(media.Sample{Data: payload, Duration: format.FrameDuration}))
	}
	for peer.ConnectionState() != webrtc.PeerConnectionStateConnected {
		step()
	}
	for range 5 {
		step()
	}
	if got := status(false); got != "connecting" || h.Committed() {
		t.Fatal("accepted without explicit readiness", got)
	}
	if cancelAfterICE {
		var reply deskReply
		post(session, "handoff", map[string]string{"action": "cancel", "ticket": ticket.Ticket}, &reply, 200)
		if reply.State != "cancelled" || status(true) != "cancelled" || h.Committed() {
			t.Fatal("cancelled handoff could still commit")
		}
	}
	check(leases.Require(ctx, id, owner.HolderID))
	endpoint.down <- frame
	got, err := phone.ReadDownlink(ctx)
	check(err)
	assertRecorded(frame)
	if !bytes.Equal(got, frame) || len(remote) != 0 || len(endpoint.up) != 0 {
		t.Fatal("media leaked before acceptance")
	}
	check(phone.WriteUplink(ctx, frame))
	select {
	case got = <-endpoint.up:
		if !bytes.Equal(got, frame) {
			t.Fatal("wrong SIP uplink")
		}
	case <-ctx.Done():
		t.Fatal("lost SIP uplink")
	}
	if cancelAfterICE {
		return
	}

	for {
		step()
		state := status(true)
		if state == "accepted" {
			break
		}
		if state != "connecting" {
			t.Fatal("handoff failed", state)
		}
	}
	unregister()
	unregister = nil
	if !h.Committed() || status(false) != "accepted" {
		t.Fatal("handoff lost on SIP cleanup")
	}
	if !errors.Is(leases.Require(ctx, id, owner.HolderID), calllease.ErrNotOwner) {
		t.Fatal("SIP still holds call")
	}
	check(leases.Require(ctx, id, callLeaseHolderForSessionToken(auth.SessionToken(session))))
	if phone.WriteUplink(ctx, frame) == nil {
		t.Fatal("old PCM link still writes")
	}
	select {
	case <-phone.Done():
	case <-ctx.Done():
		t.Fatal("SIP PCM link still open")
	}

	// Keep sending post-commit RTP until both directions cross the same hub.
	microphone = frame
	for len(endpoint.up) == 0 || len(remote) == 0 {
		step()
		select {
		case endpoint.down <- frame:
		default:
		}
	}
	track := <-remote
	deadline, _ := ctx.Deadline()
	check(track.SetReadDeadline(deadline))
	packet, _, err := track.ReadRTP()
	check(err)
	decoded, err := codec.Decode(packet.Payload)
	check(err)
	if !handoffSignal(decoded.PCM) || endpoint.opens.Load() != 1 {
		t.Fatal("missing downlink audio or reopened cellular endpoint")
	}
	assertRecorded(frame)
	token := service.WebSource(id)
	if token == "" {
		t.Fatal("no live WebRTC owner")
	}
	action := func(action, target string, want int) {
		t.Helper()
		post(session, "handoff", map[string]string{"action": action, "target": target}, nil, want)
	}
	action("offer", "", 200)
	offered := api.deskFor(id)
	if offered == nil || !api.liveHandoffSource(ctx, offered) {
		t.Fatal("missing live source authorization")
	}
	users.mu.Lock()
	users.principal.AllowedLineIDs = []string{"another-line"}
	users.mu.Unlock()
	if api.liveHandoffSource(ctx, offered) {
		t.Fatal("revoked line still authorized")
	}
	users.mu.Lock()
	users.principal.AllowedLineIDs = []string{line}
	users.mu.Unlock()
	action("invite", "123456", 409)
	if mode == "second-browser" {
		// Keep the original caller speaking during the second ICE negotiation.
		// Otherwise the real RTP gap watchdog correctly retires the first peer.
		audio, err := codec.Encode(frame)
		check(err)
		keep, stop := context.WithCancel(ctx)
		finished := make(chan struct{})
		defer func() { stop(); <-finished }()
		go func() {
			defer close(finished)
			clock := time.NewTicker(format.FrameDuration)
			defer clock.Stop()
			for {
				select {
				case <-keep.Done():
					return
				case <-clock.C:
					if mic.WriteSample(media.Sample{Data: audio, Duration: format.FrameDuration}) != nil {
						return
					}
				}
			}
		}()
		next := opaqueTestToken(61)
		var dest deskReply
		post(next, "handoff", map[string]string{"action": "create"}, &dest, 200)
		action("invite", dest.Code, 200)
		destPeer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		check(err)
		defer destPeer.Close()
		destMic, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "mic", "second")
		check(err)
		_, err = destPeer.AddTrack(destMic)
		check(err)
		destOffer, err := destPeer.CreateOffer(nil)
		check(err)
		ready := webrtc.GatheringCompletePromise(destPeer)
		check(destPeer.SetLocalDescription(destOffer))
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("second peer ICE timeout")
		}
		var res callMediaResponse
		post(next, "media", callMediaRequest{HandoffTicket: dest.Ticket, OwnerToken: "second-media", OfferSDP: destPeer.LocalDescription().SDP}, &res, 200)
		check(destPeer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: res.AnswerSDP}))
		for {
			select {
			case <-tick.C:
			case <-ctx.Done():
				t.Fatal("second web client timeout")
			}
			check(destMic.WriteSample(media.Sample{Data: []byte{0xf8, 0xff, 0xfe}, Duration: format.FrameDuration}))
			var progress deskReply
			post(next, "handoff", map[string]any{"action": "status", "ticket": dest.Ticket, "ready": true}, &progress, 200)
			if progress.State == "accepted" {
				break
			}
			if progress.State != "connecting" {
				t.Fatal("second web client transfer", progress.State)
			}
		}
		check(leases.Require(ctx, id, callLeaseHolderForSessionToken(auth.SessionToken(next))))
		action("hold", "", 409)
		if endpoint.opens.Load() != 1 || api.deskFor(id) != nil {
			t.Fatal("browser transfer reopened endpoint or left offer live")
		}
		return
	}
	action("withdraw", "", 200)
	if api.deskFor(id) != nil || service.WebSource(id) != token {
		t.Fatal("cancel changed media owner")
	}
	if mode == "hold-resume" {
		action("hold", "", 200)
		action("hold", "", 409)
		action("offer", "", 409)
		if service.WebSource(id) != "" {
			t.Fatal("parked media still active")
		}
		if _, e := service.AttachPCM(ctx, id, airsimOwnerToken(source.PairingID)); e == nil {
			t.Fatal("parked call admitted PCM")
		}
		action("resume", "", 200)
		check(leases.Require(ctx, id, callLeaseHolderForSessionToken(auth.SessionToken(session))))
		action("resume", "", 409)
		return
	}
	link, err := service.MoveToPCM(id, token, airsimOwnerToken(source.PairingID), func(commit func() error) error {
		return leases.Transfer(ctx, id, callLeaseHolderForSessionToken(auth.SessionToken(session)), owner, commit)
	})
	check(err)
	defer link.Close()
	check(leases.Require(ctx, id, owner.HolderID))
	action("hold", "", 409)
	_, err = link.WriteUplink(frame)
	check(err)
	select {
	case endpoint.down <- frame:
	case <-ctx.Done():
		t.Fatal("media endpoint stalled")
	}
	pcm, err := link.ReadDownlink(ctx)
	check(err)
	assertRecorded(frame)
	if !handoffSignal(pcm) || endpoint.opens.Load() != 1 || service.WebSource(id) != "" {
		t.Fatal("reverse transfer broke the media path")
	}
}
