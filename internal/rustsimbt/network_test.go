package rustsimbt

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/airsimproto"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
)

func TestSharedCallAndSMSAcrossThreeTransports(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	credential := Credential{Agent: "rustsimhub-fixture", Key: [32]byte{9, 8, 7}}
	set := &SelectedPaths{credential: credential}
	var usb, wifi, bluetooth, wrong, loseSMS, inboxFailure atomic.Bool
	usb.Store(true)
	wifi.Store(true)
	bluetooth.Store(true)
	var mu sync.Mutex
	active := false
	incoming := false
	sends := 0
	dials := 0
	makeDial := func(enabled *atomic.Bool, wrongIdentity bool) dialFunc {
		return func(_ context.Context, channel byte) (net.Conn, error) {
			if !enabled.Load() {
				return nil, errors.New("disconnected")
			}
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				reader := bufio.NewReader(server)
				if channel == audioChannel {
					line, e := reader.ReadString('\n')
					if e != nil {
						return
					}
					p, e := airsimproto.ParsePCMPreface(line)
					if e != nil || !airsimproto.VerifySignature(credential.Key[:], p.Signature, airsimproto.PCMCanonical(p)) {
						t.Error("invalid PCM authorization")
						return
					}
					_ = binary.Write(server, binary.BigEndian, uint32(8000))
					_, _ = io.WriteString(server, airsimproto.PCMReady)
					down := bytes.Repeat([]byte{0x27}, 320)
					if _, e = server.Write(down); e != nil {
						return
					}
					up := make([]byte, 320)
					if _, e = io.ReadFull(reader, up); e == nil && !bytes.Equal(up, bytes.Repeat([]byte{0x42}, 320)) {
						t.Error("uplink was corrupted")
					}
					return
				}
				if marker, e := reader.ReadByte(); e != nil || marker != 1 {
					return
				}
				req, e := http.ReadRequest(reader)
				if e != nil {
					return
				}
				raw, _ := io.ReadAll(req.Body)
				req.Body.Close()
				nonce := req.Header.Get(airsimproto.HeaderNonce)
				// The test uses a synthetic device. It validates the same request HMAC.
				var ts int64
				_, _ = fmt.Sscan(req.Header.Get(airsimproto.HeaderTimestamp), &ts)
				if !airsimproto.VerifySignature(credential.Key[:], req.Header.Get(airsimproto.HeaderSignature), airsimproto.Canonical(req.Method, req.URL.RequestURI(), raw, ts, nonce)) {
					t.Error("invalid command signature")
					return
				}
				response := any(map[string]any{})
				mu.Lock()
				switch req.URL.Path {
				case "/v1/health":
					agent := credential.Agent
					if wrongIdentity {
						agent = "another-device"
					}
					response = map[string]string{"agent_id": agent, "identity_proof": airsimproto.HealthProof(credential.Key[:], nonce, agent)}
				case "/api/status":
					response = map[string]any{"cellular_state": "registered", "line_epoch": 3, "sms_supported": true, "calls_supported": true, "pcm_rate": 8000}
				case "/api/sms":
					if inboxFailure.Load() {
						mu.Unlock()
						return
					}
					response = []map[string]string{{"delivery_id": "synthetic-1", "sender": "10010", "content": "fixture", "timestamp": "2026-12-19T12:00:00Z"}}
				case "/api/sms/send":
					sends++
					if loseSMS.Load() {
						mu.Unlock()
						return
					}
					response = map[string]bool{"sent": true}
				case "/api/calls/dial":
					dials++
					active = true
					var body map[string]any
					_ = json.Unmarshal(raw, &body)
					op, _ := body["operation_id"].(string)
					response = map[string]string{"call_id": "call-1", "operation_id": op, "android_id": "call-1", "backend_id": "call-1", "operation_proof": airsimproto.DialProof(credential.Key[:], nonce, op, "call-1", "call-1")}
				case "/api/calls/status":
					var call *Call
					if active {
						call = &Call{ID: "call-1", State: "active", Direction: "outgoing"}
					}
					if incoming {
						call = &Call{ID: "call-1", State: "incoming", Direction: "incoming", Number: "10010"}
					}
					response = map[string]any{"active": call, "history": []Call{}}
				case "/api/calls/answer":
					incoming = false
					active = true
				case "/api/calls/hangup":
					active = false
					incoming = false
				case "/api/calls/reject":
					incoming = false
				default:
					t.Errorf("unexpected route %s", req.URL.Path)
				}
				mu.Unlock()
				body, _ := json.Marshal(response)
				_, _ = fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
			}()
			return client, nil
		}
	}
	normal := []routeCandidate{{"usb", makeDial(&usb, false)}, {"wifi", makeDial(&wifi, false)}, {"bluetooth", makeDial(&bluetooth, false)}}
	c := newClient(func(ctx context.Context, channel byte) (net.Conn, error) {
		set.mu.Lock()
		defer set.mu.Unlock()
		routes := append([]routeCandidate(nil), normal...)
		if wrong.Load() {
			routes[0].dial = makeDial(&usb, true)
		}
		return set.selectDial(ctx, channel, routes)
	}, credential)
	if _, e := c.Device(ctx); e != nil || set.Current() != "usb" {
		t.Fatalf("USB: %v", e)
	}
	peer := &managedPeer{profile: Profile{Credential: credential}, client: c, routes: set}
	inboxFailure.Store(true)
	if e := peer.poll(ctx); e != nil || !peer.online || !peer.line.Capabilities.Dial || !peer.diagnostics.SMSReadFailed {
		t.Fatal("inbox fault affected voice", e)
	}
	inboxFailure.Store(false)
	if e := peer.poll(ctx); e != nil || len(peer.messages) != 1 || peer.diagnostics.SMSReadFailed {
		t.Fatal("inbox did not recover", e)
	}
	if e := c.SendSMS(ctx, "10010", "synthetic only", "request-0001"); e != nil {
		t.Fatal(e)
	}
	usb.Store(false)
	if messages, e := c.Messages(ctx); e != nil || len(messages) != 1 || set.Current() != "wifi" {
		t.Fatalf("Wi-Fi read: %v %v", messages, e)
	}
	call, e := c.Dial(ctx, "10010", "request-0002")
	if e != nil || call.ID != "call-1" {
		t.Fatal(e)
	}
	pcm, e := c.OpenPCM(ctx, call.ID)
	if e != nil {
		t.Fatal(e)
	}
	frame, e := pcm.ReadDownlink(ctx)
	if e != nil || !bytes.Equal(frame, bytes.Repeat([]byte{0x27}, 320)) {
		t.Fatalf("downlink %v", e)
	}
	if e = pcm.WriteUplink(ctx, bytes.Repeat([]byte{0x42}, 320)); e != nil {
		t.Fatal(e)
	}
	pcm.Close()
	wifi.Store(false)
	if e = c.Keep(ctx, call.ID); e != nil || set.Current() != "bluetooth" {
		t.Fatalf("Bluetooth keep: %v", e)
	}
	pcm, e = c.OpenPCM(ctx, call.ID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pcm.ReadDownlink(ctx); e != nil {
		t.Fatal(e)
	}
	if e = pcm.WriteUplink(ctx, bytes.Repeat([]byte{0x42}, 320)); e != nil {
		t.Fatal(e)
	}
	pcm.Close()
	if e = c.Action(ctx, call.ID, "hangup", ""); e != nil {
		t.Fatal(e)
	}
	// A returning USB endpoint with a different signed identity is denied.
	usb.Store(true)
	wrong.Store(true)
	set.mu.Lock()
	set.verifiedAt = time.Time{}
	set.mu.Unlock()
	if _, e = c.Device(ctx); e != nil || set.Current() != "bluetooth" {
		t.Fatalf("wrong identity accepted: %v", e)
	}
	wrong.Store(false)
	set.mu.Lock()
	set.verifiedAt = time.Time{}
	set.mu.Unlock()
	if _, e = c.Device(ctx); e != nil || set.Current() != "usb" {
		t.Fatalf("USB recovery: %v", e)
	}
	fleet := &Fleet{peers: map[string]*managedPeer{credential.Agent: peer}}
	if e = peer.poll(ctx); e != nil {
		t.Fatal(e)
	}
	lines, msgs, _, _, _ := fleet.NodeSnapshot()
	if len(lines) != 1 || len(msgs) != 1 || !lines[0].Capabilities.SendMessage {
		t.Fatalf("invalid gateway snapshot: %v %v", lines, msgs)
	}
	id := lines[0].ID
	mu.Lock()
	incoming = true
	mu.Unlock()
	if e = fleet.RefreshEndpoint(ctx, id); e != nil {
		t.Fatal(e)
	}
	_, _, calls, _, _ := fleet.NodeSnapshot()
	if len(calls) != 1 || calls[0].State != "ringing-in" {
		t.Fatalf("incoming call missing: %v", calls)
	}
	if _, e = fleet.CallAction(ctx, id, "call-1", "answer", agentclient.CallActionRequest{RequestID: "answer-1"}); e != nil {
		t.Fatal(e)
	}
	if e = fleet.RefreshEndpoint(ctx, id); e != nil {
		t.Fatal(e)
	}
	_, _, calls, _, _ = fleet.NodeSnapshot()
	if len(calls) != 1 || !calls[0].MediaAvailable {
		t.Fatalf("answered call without media: %v", calls)
	}
	media, e := fleet.OpenDirectMedia(ctx, id, "call-1", callmedia.PCMFormat{Encoding: callmedia.PCMEncodingS16LE, SampleRate: 8000, Channels: 1, FrameDuration: 20 * time.Millisecond})
	if e != nil {
		t.Fatal(e)
	}
	if e = media.Start(ctx); e != nil {
		t.Fatal(e)
	}
	received := make([]byte, 320)
	if e = media.ReadPCM(ctx, received); e != nil || !bytes.Equal(received, bytes.Repeat([]byte{0x27}, 320)) {
		t.Fatalf("media down: %v", e)
	}
	if e = media.WritePCM(ctx, bytes.Repeat([]byte{0x42}, 320)); e != nil {
		t.Fatal(e)
	}
	media.Close()
	if _, e = fleet.CallAction(ctx, id, "call-1", "hangup", agentclient.CallActionRequest{RequestID: "hangup-1"}); e != nil {
		t.Fatal(e)
	}
	loseSMS.Store(true)
	if e = c.SendSMS(ctx, "10010", "synthetic only", "request-0003"); !errors.Is(e, ErrUnknown) {
		t.Fatalf("lost result must stay unknown: %v", e)
	}
	mu.Lock()
	defer mu.Unlock()
	if sends != 2 || dials != 1 {
		t.Fatalf("duplicate mutation: sends=%d dials=%d", sends, dials)
	}
}

func TestPrivateAddressAndCertificateRequired(t *testing.T) {
	good := NetworkRoute{Address: "192.168.1.20", Certificate: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}
	if !good.valid() {
		t.Fatal("valid private path rejected")
	}
	for _, bad := range []string{"127.0.0.1", "169.254.169.254", "8.8.8.8", "https://192.168.1.20", "localhost", "[::1]"} {
		if (NetworkRoute{bad, good.Certificate}).valid() {
			t.Errorf("unsafe address %s accepted", bad)
		}
	}
	if (NetworkRoute{good.Address, ""}).valid() {
		t.Fatal("unpinned route accepted")
	}
}

func TestTLSRejectsChangedCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	pin := sha256.Sum256(server.Certificate().Raw)
	conn, _, err := tlsAddress(t.Context(), server.Listener.Addr().String(), pin[:])
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	pin[0] ^= 1
	if conn, _, err := tlsAddress(t.Context(), server.Listener.Addr().String(), pin[:]); err == nil {
		conn.Close()
		t.Fatal("changed certificate accepted")
	}
}
