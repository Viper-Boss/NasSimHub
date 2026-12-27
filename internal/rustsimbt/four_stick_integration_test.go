// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/human-agent65535/modemdeck/internal/smstrace"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/airsimproto"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	_ "modernc.org/sqlite"
)

type simStickSMS struct {
	ID        string
	Sender    string
	Content   string
	Timestamp string
	Read      bool
	Acked     bool
}

type simStickCall struct {
	ID        string
	Number    string
	Direction string
	State     string // incoming, active, ended, rejected
	Owned     bool
}

type simStick struct {
	mu           sync.Mutex
	agentID      string
	key          [32]byte
	epoch        uint64
	registered   bool
	registration string
	online       bool
	operator     string
	pcmRate      int
	active       *simStickCall
	lastCall     *simStickCall
	sms          []*simStickSMS
	smsSent      map[string]int // request_id -> count
	timeoutNext  map[string]bool
	receiptCount map[string]int
	observedPCM  map[string][]byte // call_id -> raw s16le pcm bytes
	missedReads  map[string]bool
	dropPCMOnce  bool
	probeCounts  map[string]int
	dialCalls    int
	answerCalls  int
}

func newSimStick(idx int, keySeed byte, operator string) *simStick {
	var key [32]byte
	for i := range key {
		key[i] = keySeed + byte(i)
	}
	return &simStick{
		agentID:      fmt.Sprintf("sim-stick-%02d-fixture", idx),
		key:          key,
		epoch:        1,
		registered:   true,
		online:       true,
		operator:     operator,
		pcmRate:      8000,
		smsSent:      map[string]int{},
		timeoutNext:  map[string]bool{},
		receiptCount: map[string]int{},
		observedPCM:  map[string][]byte{},
		missedReads:  map[string]bool{},
	}
}

func (s *simStick) endpointID() string {
	return endpointID(s.agentID, s.epoch)
}

func (s *simStick) dialFunc() dialFunc {
	return func(ctx context.Context, channel byte) (net.Conn, error) {
		s.mu.Lock()
		online := s.online
		s.mu.Unlock()
		if !online {
			return nil, errors.New("stick offline")
		}
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			if channel == audioChannel {
				s.serveAudio(server)
				return
			}
			if channel != controlChannel {
				return
			}
			s.serveControl(server)
		}()
		return client, nil
	}
}

func (s *simStick) serveAudio(conn net.Conn) {
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil {
		return
	}
	preface, err := airsimproto.ParsePCMPreface(line)
	if err != nil || !airsimproto.VerifySignature(s.key[:], preface.Signature, airsimproto.PCMCanonical(preface)) {
		return
	}
	s.mu.Lock()
	active := s.active
	dropOnce := s.dropPCMOnce
	if dropOnce {
		s.dropPCMOnce = false
	}
	rate := s.pcmRate
	callID := ""
	if active != nil && active.State == "active" {
		callID = active.ID
	}
	s.mu.Unlock()
	if callID == "" {
		return
	}
	if err := binary.Write(conn, binary.BigEndian, uint32(rate)); err != nil {
		return
	}
	if _, err := io.WriteString(conn, airsimproto.PCMReady); err != nil {
		return
	}
	if dropOnce {
		return
	}
	downlink := make([]byte, 320)
	downlink[0] = byte(s.epoch)
	downlink[1] = 0x5A
	if _, err := conn.Write(downlink); err != nil {
		return
	}
	s.mu.Lock()
	s.observedPCM[callID] = append(s.observedPCM[callID], downlink...)
	s.mu.Unlock()

	uplink := make([]byte, 320)
	if _, err := io.ReadFull(reader, uplink); err == nil {
		s.mu.Lock()
		s.observedPCM[callID] = append(s.observedPCM[callID], uplink...)
		s.mu.Unlock()
	}
}

func (s *simStick) serveControl(conn net.Conn) {
	reader := bufio.NewReader(conn)
	selector, err := reader.ReadByte()
	if err != nil || selector != 1 {
		return
	}
	req, err := http.ReadRequest(reader)
	if err != nil {
		return
	}
	defer req.Body.Close()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return
	}
	path := req.URL.RequestURI()
	nonce := req.Header.Get(airsimproto.HeaderNonce)
	ts, err := strconv.ParseInt(req.Header.Get(airsimproto.HeaderTimestamp), 10, 64)
	if err != nil || !airsimproto.VerifySignature(s.key[:], req.Header.Get(airsimproto.HeaderSignature), airsimproto.Canonical(req.Method, path, body, ts, nonce)) {
		writePipeJSON(conn, http.StatusUnauthorized, map[string]string{"error": "bad_signature"})
		return
	}

	s.mu.Lock()
	if s.probeCounts != nil {
		s.probeCounts[path]++
	}
	if s.timeoutNext[path] {
		delete(s.timeoutNext, path)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	switch {
	case req.Method == http.MethodGet && path == "/v1/health":
		s.mu.Lock()
		id := s.agentID
		key := s.key
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, map[string]string{
			"agent_id":       id,
			"identity_proof": airsimproto.HealthProof(key[:], nonce, id),
			"device_name":    "Simulated Stick " + id,
			"manufacturer":   "SimVendor",
			"model":          "UFI003-SIM",
		})
	case req.Method == http.MethodGet && path == "/api/status":
		s.mu.Lock()
		state := "registered"
		if !s.registered {
			state = "searching"
		}
		resp := map[string]any{
			"sim_state":       map[bool]string{true: "ready", false: "observing"}[s.registered],
			"cellular_state":  state,
			"registration":    s.registration,
			"operator":        s.operator,
			"line_epoch":      s.epoch,
			"calls_supported": true,
			"sms_supported":   true,
			"pcm_rate":        s.pcmRate,
			"read_sync":       1,
		}
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, resp)
	case req.Method == http.MethodGet && (path == "/api/calls/status?observe=1&history=1" || len(path) > 22 && path[:22] == "/api/calls/status?obse"):
		s.mu.Lock()
		var active any
		if s.active != nil {
			active = map[string]string{
				"id":        s.active.ID,
				"number":    s.active.Number,
				"direction": s.active.Direction,
				"state":     s.active.State,
			}
		}
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, map[string]any{"active": active, "history": []any{}})
	case req.Method == http.MethodGet && path == "/api/sms":
		s.mu.Lock()
		out := make([]map[string]string, 0, len(s.sms))
		for _, m := range s.sms {
			out = append(out, map[string]string{
				"delivery_id": m.ID,
				"sender":      m.Sender,
				"content":     m.Content,
				"timestamp":   m.Timestamp,
			})
		}
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, out)
	case req.Method == http.MethodPost && path == "/api/sms/ack":
		var payload struct {
			IDs []string `json:"ids"`
		}
		_ = json.Unmarshal(body, &payload)
		s.mu.Lock()
		for _, id := range payload.IDs {
			for _, m := range s.sms {
				if m.ID == id {
					m.Acked = true
				}
			}
		}
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, map[string]bool{"ok": true})
	case req.Method == http.MethodPost && path == "/api/sms/send":
		var payload struct {
			ExpectedLineEpoch uint64 `json:"expected_line_epoch"`
			RequestID         string `json:"request_id"`
			OperationID       string `json:"operation_id"`
		}
		_ = json.Unmarshal(body, &payload)
		reqID := payload.RequestID
		if reqID == "" {
			reqID = payload.OperationID
		}
		s.mu.Lock()
		if payload.ExpectedLineEpoch != 0 && payload.ExpectedLineEpoch != s.epoch {
			s.mu.Unlock()
			writePipeJSON(conn, http.StatusConflict, map[string]string{"error": "epoch_mismatch"})
			return
		}
		s.smsSent[reqID]++
		s.receiptCount[reqID]++
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, map[string]any{"sent": true, "segments": 1})
	case req.Method == http.MethodPost && path == "/api/read-sync":
		var payload struct {
			ExpectedLineEpoch uint64          `json:"expected_line_epoch"`
			SMS               map[string]bool `json:"sms"`
			Calls             map[string]bool `json:"calls"`
			IncludeDelivery   bool            `json:"include_delivery"`
			IncludeMissed     bool            `json:"include_missed"`
			MissedBefore      int64           `json:"missed_before"`
		}
		_ = json.Unmarshal(body, &payload)
		s.mu.Lock()
		if payload.ExpectedLineEpoch != s.epoch {
			s.mu.Unlock()
			writePipeJSON(conn, http.StatusConflict, map[string]string{"error": "epoch_mismatch"})
			return
		}
		smsReply := map[string]bool{}
		for key, nasRead := range payload.SMS {
			for _, m := range s.sms {
				hash := sha256.Sum256([]byte(s.agentID + "\x00" + m.ID))
				endpoint := messagePrefix + hex.EncodeToString(hash[:])
				if endpoint == key {
					if nasRead {
						m.Read = true
					}
					smsReply[key] = m.Read
				}
			}
		}
		delivery := map[string]smstrace.Delivery{}
		if payload.IncludeDelivery {
			for alias := range smsReply {
				delivery[alias] = smstrace.Delivery{Confirmed: 1}
			}
		}
		replyRaw, _ := json.Marshal(peerReads{
			Delivery:     delivery,
			Epoch:        s.epoch,
			SMS:          smsReply,
			Calls:        map[string]bool{},
			Missed:       [][3]string{},
			MissedBefore: 0,
			MissedReads:  []string{},
		})
		proof := airsimproto.Sign(s.key[:], "read-sync-v1\n"+nonce+"\n"+string(replyRaw))
		s.mu.Unlock()
		writePipeJSON(conn, http.StatusOK, map[string]string{
			"payload": string(replyRaw),
			"proof":   proof,
		})
	case req.Method == http.MethodPost && path == "/api/calls/answer":
		s.handleCallMutation(conn, body, "answer")
	case req.Method == http.MethodPost && path == "/api/calls/reject":
		s.handleCallMutation(conn, body, "reject")
	case req.Method == http.MethodPost && path == "/api/calls/hangup":
		s.handleCallMutation(conn, body, "hangup")
	case req.Method == http.MethodPost && path == "/api/calls/keep":
		s.handleCallMutation(conn, body, "keep")
	case req.Method == http.MethodPost && path == "/api/calls/dial":
		s.mu.Lock()
		s.dialCalls++
		id := fmt.Sprintf("out-%s-%d", s.agentID, s.dialCalls)
		s.active = &simStickCall{ID: id, Number: "10010", Direction: "outgoing", State: "active", Owned: true}
		key := s.key
		s.mu.Unlock()
		var payload struct {
			OperationID string `json:"operation_id"`
			RequestID   string `json:"request_id"`
		}
		_ = json.Unmarshal(body, &payload)
		opID := payload.OperationID
		if opID == "" {
			opID = payload.RequestID
		}
		writePipeJSON(conn, http.StatusOK, map[string]string{
			"call_id":         id,
			"operation_id":    opID,
			"android_id":      id,
			"backend_id":      id,
			"operation_proof": airsimproto.DialProof(key[:], nonce, opID, id, id),
		})
	default:
		writePipeJSON(conn, http.StatusNotFound, map[string]string{"error": "not_found"})
	}
}

func (s *simStick) handleCallMutation(conn net.Conn, body []byte, action string) {
	var payload struct {
		ExpectedLineEpoch uint64 `json:"expected_line_epoch"`
		CallID            string `json:"call_id"`
		ID                string `json:"id"`
	}
	_ = json.Unmarshal(body, &payload)
	targetID := payload.CallID
	if targetID == "" {
		targetID = payload.ID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if payload.ExpectedLineEpoch != 0 && payload.ExpectedLineEpoch != s.epoch {
		writePipeJSON(conn, http.StatusConflict, map[string]string{"error": "epoch_mismatch"})
		return
	}
	if s.active == nil || (targetID != "" && s.active.ID != targetID) {
		writePipeJSON(conn, http.StatusConflict, map[string]string{"error": "stale_call"})
		return
	}
	switch action {
	case "answer":
		s.answerCalls++
		s.active.State = "active"
		s.active.Owned = true
	case "reject":
		s.active.State = "rejected"
		s.lastCall = s.active
		s.active = nil
	case "hangup":
		s.active.State = "ended"
		s.lastCall = s.active
		s.active = nil
	case "keep":
		// Keepalive succeeds only for the active matching call.
	}
	s.receiptCount[action+":"+targetID]++
	writePipeJSON(conn, http.StatusOK, map[string]bool{"ok": true})
}

func writePipeJSON(conn net.Conn, status int, payload any) {
	raw, _ := json.Marshal(payload)
	_, _ = fmt.Fprintf(conn, "HTTP/1.1 %d Status\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, len(raw), raw)
}

func newFourStickTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	schema := `
	CREATE TABLE sms (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		endpoint_line_id TEXT NOT NULL,
		endpoint_message_id TEXT NOT NULL,
		line_id TEXT NOT NULL,
		peer TEXT NOT NULL,
		type INTEGER NOT NULL,
		deleted_at TEXT,
		UNIQUE(endpoint_line_id, endpoint_message_id)
	);
	CREATE TABLE sms_contacts (
		line_id TEXT NOT NULL,
		peer TEXT NOT NULL,
		unread_count INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY(line_id, peer)
	);
	CREATE TABLE sms_dispatch_trace(
   sms_id INTEGER PRIMARY KEY REFERENCES sms(id) ON DELETE CASCADE,
   gate TEXT NOT NULL DEFAULT '',gate_at INTEGER NOT NULL DEFAULT 0,
   node BLOB,node_at INTEGER NOT NULL DEFAULT 0,pending INTEGER NOT NULL DEFAULT 0
 );
    CREATE TABLE rustsimhub_sms_reads (
		sms_id INTEGER PRIMARY KEY,
		synced INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE call_history (
		id TEXT PRIMARY KEY,
		endpoint_line_id TEXT NOT NULL,
		endpoint_call_id TEXT NOT NULL,
		line_iccid TEXT NOT NULL DEFAULT '',
		direction TEXT NOT NULL,
		active_at TEXT,
		phase TEXT NOT NULL,
		end_reason TEXT,
		failure_code TEXT,
		remote_number TEXT NOT NULL DEFAULT '',
		reported_remote_number TEXT NOT NULL DEFAULT '',
		read_at TEXT
	);
	CREATE TABLE modemdeck_users (
		id TEXT PRIMARY KEY,
		role TEXT NOT NULL
	);
	CREATE TABLE modemdeck_user_call_state (
		user_id TEXT NOT NULL,
		call_id TEXT NOT NULL,
		is_read INTEGER NOT NULL DEFAULT 0,
		updated_at TEXT,
		PRIMARY KEY(user_id, call_id)
	);`
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	return db
}

func buildFourStickFleet(t *testing.T) (*Fleet, []*simStick, *sql.DB) {
	t.Helper()
	db := newFourStickTestDB(t)
	operators := []string{"Carrier-A", "Carrier-B", "Carrier-C", "Carrier-D"}
	sticks := make([]*simStick, 4)
	fleet := &Fleet{peers: map[string]*managedPeer{}, db: db}
	ctx := context.Background()
	for i := range 4 {
		st := newSimStick(i+1, byte(0x11*(i+1)), operators[i])
		sticks[i] = st
		cred := Credential{Agent: st.agentID, Key: st.key}
		client := newClient(st.dialFunc(), cred)
		peer := &managedPeer{
			profile: Profile{Credential: cred},
			client:  client,
			routes:  &SelectedPaths{},
		}
		fleet.peers[st.agentID] = peer
		if err := peer.poll(ctx); err != nil {
			t.Fatalf("initial poll stick %d failed: %v", i+1, err)
		}
	}
	return fleet, sticks, db
}

func TestRecoverManagementBeforeRoamingRegistration(t *testing.T) {
	fleet, sticks, db := buildFourStickFleet(t)
	defer db.Close()
	s := sticks[0]
	p := fleet.peers[s.agentID]
	ctx := context.Background()
	s.mu.Lock()
	s.online = false
	s.mu.Unlock()
	if p.poll(ctx) == nil || p.online {
		t.Fatal("offline device reported online")
	}
	s.mu.Lock()
	s.online, s.registered = true, false
	s.probeCounts = map[string]int{}
	s.mu.Unlock()
	if err := p.poll(ctx); err != nil {
		t.Fatal(err)
	}
	if !p.online || p.line.State != "searching" || !p.line.SIMPresent || p.readSync ||
		p.line.Capabilities.VoiceInterface || p.line.Capabilities.MessagingInterface ||
		p.line.Capabilities.Dial || p.line.Capabilities.SendMessage || p.diagnostics.Availability.LastRecovery == nil {
		t.Fatal("expected management only until registration")
	}
	s.mu.Lock()
	if len(s.probeCounts) != 2 || s.probeCounts["/api/status"] != 2 || s.probeCounts["/v1/health"] != 1 {
		t.Errorf("unexpected probes: %v", s.probeCounts)
	}
	s.probeCounts = nil
	s.registered = true
	s.mu.Unlock()
	if err := p.poll(ctx); err != nil || !p.readSync || !p.line.Capabilities.Dial || !p.line.Capabilities.SendMessage {
		t.Fatalf("service did not resume: %v", err)
	}
}

func TestManagementRecoveryRequiresIdentityAndNonzeroEpoch(t *testing.T) {
	fleet, sticks, db := buildFourStickFleet(t)
	defer db.Close()
	s := sticks[0]
	p := fleet.peers[s.agentID]
	p.online = false
	s.mu.Lock()
	s.registered = false
	s.agentID = "another-agent"
	s.mu.Unlock()
	if err := p.poll(context.Background()); !errors.Is(err, ErrDenied) || p.online {
		t.Fatalf("accepted another device during search: %v", err)
	}
	s.mu.Lock()
	s.agentID = p.profile.Credential.Agent
	s.epoch = 0
	s.mu.Unlock()
	if err := p.poll(context.Background()); !errors.Is(err, ErrInvalid) || p.online {
		t.Fatalf("published an unbound line: %v", err)
	}
}

func TestSearchingDoesNotDropKnownCallWhenCatalogueFails(t *testing.T) {
	fleet, sticks, db := buildFourStickFleet(t)
	defer db.Close()
	s := sticks[0]
	p := fleet.peers[s.agentID]
	ctx := context.Background()
	s.mu.Lock()
	s.active = &simStickCall{ID: "live", State: "incoming", Direction: "incoming"}
	s.mu.Unlock()
	if err := p.poll(ctx); err != nil || len(p.call) != 1 {
		t.Fatal("missing fixture call", err)
	}
	s.mu.Lock()
	s.registered = false
	s.timeoutNext["/api/calls/status?observe=1&history=1"] = true
	s.mu.Unlock()
	if p.poll(ctx) == nil || p.online || len(p.call) != 1 || p.call[0].ID != "live" {
		t.Fatal("unknown call catalogue must not be reported as idle")
	}
}

func TestFourStickSimultaneousIncomingCallsAndSelectiveControl(t *testing.T) {
	ctx := context.Background()
	fleet, sticks, _ := buildFourStickFleet(t)

	// Raise simultaneous incoming calls on all 4 sticks.
	for i, st := range sticks {
		st.mu.Lock()
		st.active = &simStickCall{
			ID:        fmt.Sprintf("in-call-%d", i+1),
			Number:    fmt.Sprintf("+1555000000%d", i+1),
			Direction: "incoming",
			State:     "incoming",
		}
		st.mu.Unlock()
		if err := fleet.peers[st.agentID].poll(ctx); err != nil {
			t.Fatalf("poll incoming stick %d: %v", i+1, err)
		}
	}

	lines, _, calls, _, count := fleet.NodeSnapshot()
	if count != 4 || len(lines) != 4 || len(calls) != 4 {
		t.Fatalf("expected 4 sticks/lines/ringing calls, got count=%d lines=%d calls=%d", count, len(lines), len(calls))
	}

	// Answer stick 1, reject stick 2, answer-then-hangup stick 3, leave stick 4 ringing.
	if _, err := fleet.CallAction(ctx, sticks[0].endpointID(), "in-call-1", "answer", agentclient.CallActionRequest{RequestID: "ans-1"}); err != nil {
		t.Fatalf("answer stick 1: %v", err)
	}
	if _, err := fleet.CallAction(ctx, sticks[1].endpointID(), "in-call-2", "reject", agentclient.CallActionRequest{RequestID: "rej-2"}); err != nil {
		t.Fatalf("reject stick 2: %v", err)
	}
	if _, err := fleet.CallAction(ctx, sticks[2].endpointID(), "in-call-3", "answer", agentclient.CallActionRequest{RequestID: "ans-3"}); err != nil {
		t.Fatalf("answer stick 3: %v", err)
	}
	if _, err := fleet.CallAction(ctx, sticks[2].endpointID(), "in-call-3", "hangup", agentclient.CallActionRequest{RequestID: "hup-3"}); err != nil {
		t.Fatalf("hangup stick 3: %v", err)
	}

	for _, st := range sticks {
		if err := fleet.peers[st.agentID].poll(ctx); err != nil {
			t.Fatalf("refresh stick %s: %v", st.agentID, err)
		}
	}

	_, _, after, _, _ := fleet.NodeSnapshot()
	states := map[string]string{}
	for _, c := range after {
		states[c.ID] = c.State
	}
	if states["in-call-1"] != "active" {
		t.Fatalf("stick 1 state = %q, want active", states["in-call-1"])
	}
	if _, exists := states["in-call-2"]; exists {
		t.Fatalf("stick 2 rejected call should be gone")
	}
	if _, exists := states["in-call-3"]; exists {
		t.Fatalf("stick 3 hung-up call should be gone")
	}
	if states["in-call-4"] != "ringing-in" {
		t.Fatalf("stick 4 state = %q, want ringing-in", states["in-call-4"])
	}
	if len(after) != 2 {
		t.Fatalf("expected exactly 2 live calls (stick 1 active + stick 4 ringing), got %d", len(after))
	}
}

func TestFourStickStaleNotificationsTimeoutsDuplicatesSIMSwapAndReconnect(t *testing.T) {
	ctx := context.Background()
	fleet, sticks, _ := buildFourStickFleet(t)

	// 1. Stale incoming call ID cannot affect new call on stick 1.
	st1 := sticks[0]
	st1.mu.Lock()
	st1.active = &simStickCall{ID: "call-new-1", Number: "+15550000101", Direction: "incoming", State: "incoming"}
	st1.mu.Unlock()
	if err := fleet.peers[st1.agentID].poll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fleet.CallAction(ctx, st1.endpointID(), "call-stale-0", "hangup", agentclient.CallActionRequest{RequestID: "stale-hup"}); err == nil {
		t.Fatal("stale call ID unexpectedly mutated active call")
	}
	st1.mu.Lock()
	if st1.active == nil || st1.active.ID != "call-new-1" {
		st1.mu.Unlock()
		t.Fatal("active call was disturbed by stale hangup")
	}
	st1.mu.Unlock()

	// 2. Operation timeout records ErrUnknown and does NOT blindly replay.
	st2 := sticks[1]
	st2.mu.Lock()
	st2.active = &simStickCall{ID: "call-to-2", Number: "+15550000102", Direction: "incoming", State: "incoming"}
	st2.timeoutNext["/api/calls/answer"] = true
	st2.mu.Unlock()
	if err := fleet.peers[st2.agentID].poll(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := fleet.CallAction(ctx, st2.endpointID(), "call-to-2", "answer", agentclient.CallActionRequest{RequestID: "ans-timeout"})
	if !errors.Is(err, ErrUnknown) {
		t.Fatalf("expected ErrUnknown on timeout, got %v", err)
	}
	st2.mu.Lock()
	if st2.answerCalls != 0 {
		st2.mu.Unlock()
		t.Fatalf("timed-out answer was unexpectedly replayed (%d calls)", st2.answerCalls)
	}
	st2.mu.Unlock()

	// 3. Duplicate answer for same call is rejected by client ownership guard and stays consistent.
	st3 := sticks[2]
	st3.mu.Lock()
	st3.active = &simStickCall{ID: "call-dup-3", Number: "+15550000103", Direction: "incoming", State: "incoming"}
	st3.mu.Unlock()
	if err := fleet.peers[st3.agentID].poll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fleet.CallAction(ctx, st3.endpointID(), "call-dup-3", "answer", agentclient.CallActionRequest{RequestID: "dup-0"}); err != nil {
		t.Fatalf("initial answer failed: %v", err)
	}
	if _, err := fleet.CallAction(ctx, st3.endpointID(), "call-dup-3", "answer", agentclient.CallActionRequest{RequestID: "dup-1"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("duplicate answer = %v, want ErrDenied", err)
	}
	st3.mu.Lock()
	if st3.active == nil || st3.active.State != "active" || st3.answerCalls != 1 {
		st3.mu.Unlock()
		t.Fatalf("duplicate answer corrupted call state or re-answered (%d)", st3.answerCalls)
	}
	st3.mu.Unlock()

	// 4. SIM swap bumps epoch; old line ID cannot act on new SIM's call.
	st4 := sticks[3]
	oldLineID := st4.endpointID()
	st4.mu.Lock()
	st4.epoch = 2
	st4.active = &simStickCall{ID: "call-after-swap", Number: "+15550000104", Direction: "incoming", State: "incoming"}
	st4.mu.Unlock()
	if err := fleet.peers[st4.agentID].poll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fleet.CallAction(ctx, oldLineID, "call-after-swap", "answer", agentclient.CallActionRequest{RequestID: "pre-swap-ans"}); err == nil {
		t.Fatal("old SIM epoch line ID unexpectedly controlled post-swap call")
	}
	if got := st4.endpointID(); got == oldLineID {
		t.Fatal("epoch did not advance endpoint ID")
	}

	// 5. Device reconnect drops old owned call handle when new session differs.
	st1.mu.Lock()
	st1.online = false
	st1.mu.Unlock()
	_ = fleet.peers[st1.agentID].poll(ctx)
	st1.mu.Lock()
	st1.online = true
	st1.active = &simStickCall{ID: "call-post-reconnect", Number: "+15550000199", Direction: "incoming", State: "incoming"}
	st1.mu.Unlock()
	if err := fleet.peers[st1.agentID].poll(ctx); err != nil {
		t.Fatal(err)
	}
	if owned := fleet.peers[st1.agentID].client.OwnedCall(); owned != "" {
		t.Fatalf("stale owned call %q survived reconnect", owned)
	}
}

func TestFourStickSMSCatchupDedupReadSyncAndUncertainSend(t *testing.T) {
	ctx := context.Background()
	fleet, sticks, db := buildFourStickFleet(t)

	// Stick 1 goes offline while two messages arrive, one duplicate delivery_id.
	st1 := sticks[0]
	now := time.Now().UTC().Format(time.RFC3339Nano)
	st1.mu.Lock()
	st1.online = false
	st1.sms = []*simStickSMS{
		{ID: "msg-001", Sender: "+15550001111", Content: "code-1", Timestamp: now},
		{ID: "msg-001", Sender: "+15550001111", Content: "code-1", Timestamp: now},
		{ID: "msg-002", Sender: "+15550002222", Content: "code-2", Timestamp: now},
	}
	st1.mu.Unlock()
	_ = fleet.peers[st1.agentID].poll(ctx)

	// Reconnect -> catch-up must deduplicate msg-001.
	st1.mu.Lock()
	st1.online = true
	st1.mu.Unlock()
	if err := fleet.peers[st1.agentID].poll(ctx); err != nil {
		t.Fatal(err)
	}
	_, msgs, _, _, _ := fleet.NodeSnapshot()
	if len(msgs) != 2 {
		t.Fatalf("expected 2 deduplicated SMS after catch-up, got %d", len(msgs))
	}

	// Model the committed SQLite rows and exercise Fleet ACK/read sync.
	for _, m := range msgs {
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO sms(endpoint_line_id,endpoint_message_id,line_id,peer,type) VALUES(?,?,?,?,1)`,
			m.LineID, m.ID, "nas-line-1", m.Number); err != nil {
			t.Fatal(err)
		}
		_, _ = db.ExecContext(ctx, `INSERT OR IGNORE INTO sms_contacts(line_id,peer,unread_count) VALUES(?,?,1)`, "nas-line-1", m.Number)
	}
	fleet.ack(ctx, fleet.peers[st1.agentID])
	st1.mu.Lock()
	for _, m := range st1.sms {
		if !m.Acked {
			st1.mu.Unlock()
			t.Fatalf("message %s was not ACKed after DB commit", m.ID)
		}
	}
	st1.mu.Unlock()

	// Mark first message read on NAS and sync read state to stick.
	var firstID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM sms ORDER BY id LIMIT 1`).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	if err := fleet.ConfirmSMS(ctx, firstID, "nas-line-1"); err != nil {
		t.Fatal(err)
	}
	fleet.synchronizeReads(ctx, fleet.peers[st1.agentID])
	st1.mu.Lock()
	if !st1.sms[0].Read {
		st1.mu.Unlock()
		t.Fatal("read state was not synced to stick")
	}
	st1.mu.Unlock()

	var confirmed int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sms_dispatch_trace WHERE json_extract(CAST(node AS TEXT),'$.confirmed')=1`).Scan(&confirmed); err != nil || confirmed != len(msgs) {
		t.Fatal("missing independent stick receipts", confirmed, err)
	}
	// Uncertain outbound send (timeout) must return ErrUnknown and NOT retry.
	st1.mu.Lock()
	st1.timeoutNext["/api/sms/send"] = true
	st1.mu.Unlock()
	_, err := fleet.SendMessage(ctx, agentclient.SendMessageRequest{
		LineID:    st1.endpointID(),
		Number:    "+15550003333",
		Text:      "test-outbound",
		RequestID: "sms-req-uncertain-1",
	})
	if !errors.Is(err, ErrUnknown) {
		t.Fatalf("expected ErrUnknown on uncertain SMS send, got %v", err)
	}
	st1.mu.Lock()
	if count := st1.smsSent["sms-req-uncertain-1"]; count != 0 {
		st1.mu.Unlock()
		t.Fatalf("uncertain SMS send was unexpectedly retried (%d)", count)
	}
	st1.mu.Unlock()
}

func TestFourStickDirectPCMResumesAndRoutesBytesToSelectedStick(t *testing.T) {
	ctx := context.Background()
	fleet, sticks, _ := buildFourStickFleet(t)

	// Start outgoing call on stick 2, open direct PCM and survive one drop.
	st := sticks[1]
	lineID := st.endpointID()
	receipt, err := fleet.StartCall(ctx, agentclient.StartCallRequest{
		LineID:    lineID,
		Number:    "10010",
		RequestID: "dial-rec-2",
	})
	if err != nil {
		t.Fatalf("dial stick 2: %v", err)
	}
	callID := receipt.ResourceID
	if err := fleet.peers[st.agentID].poll(ctx); err != nil {
		t.Fatalf("poll after dial: %v", err)
	}

	st.mu.Lock()
	st.dropPCMOnce = true
	st.mu.Unlock()

	format := callmedia.PCMFormat{Encoding: callmedia.PCMEncodingS16LE, SampleRate: 8000, Channels: 1, FrameDuration: 20 * time.Millisecond}
	endpoint, err := fleet.OpenDirectMedia(ctx, lineID, callID, format)
	if err != nil {
		t.Fatalf("OpenDirectMedia: %v", err)
	}
	defer endpoint.Close()

	downlink := make([]byte, format.FrameBytes())
	if err := endpoint.ReadPCM(ctx, downlink); err != nil {
		t.Fatalf("ReadPCM after single PCM drop failed: %v", err)
	}
	if downlink[1] != 0x5A {
		t.Fatalf("unexpected downlink marker: 0x%x", downlink[1])
	}
	uplink := bytes.Repeat([]byte{0x33}, format.FrameBytes())
	if err := endpoint.WritePCM(ctx, uplink); err != nil {
		t.Fatalf("WritePCM: %v", err)
	}

	// Verify bytes observed by the simulated stick under this call ID.
	if _, err := fleet.CallAction(ctx, lineID, callID, "hangup", agentclient.CallActionRequest{RequestID: "hup-rec-2"}); err != nil {
		t.Fatalf("hangup after record: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		st.mu.Lock()
		// Both directions should be present in the simulated stick's data.
		matched := len(st.observedPCM[callID]) >= format.FrameBytes()*2 && bytes.HasSuffix(st.observedPCM[callID], uplink)
		st.mu.Unlock()
		if matched {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("simulated stick did not observe uplink and downlink bytes")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, other := range sticks {
		if other == st {
			continue
		}
		other.mu.Lock()
		n := len(other.observedPCM)
		other.mu.Unlock()
		if n != 0 {
			t.Fatal("PCM reached a different simulated stick")
		}
	}
}

func TestReceiptDuringIncomingCallAndSMS(t *testing.T) {
	for _, action := range []string{"receipt", "space"} {
		t.Run(action, func(t *testing.T) { passiveUpdateDuringTraffic(t, action) })
	}
}

func passiveUpdateDuringTraffic(t *testing.T, action string) {
	ctx := context.Background()
	f, sticks, _ := buildFourStickFleet(t)
	st := sticks[0]
	p := f.peers[st.agentID]
	route := NetworkRoute{Address: "10.0.0.5", Certificate: fmt.Sprintf("%064x", 1)}
	p.profile.Paths.WiFi = &route
	p.profile.UpdatePin = route.Certificate
	p.resources.Version = 220
	target := UpdateTarget{Address: route.Address, Certificate: route.Certificate, LineEpoch: st.epoch, Installed: 220}
	// Simulate an in-flight receipt after validation, without an external connection.
	r, err := f.reserveUpdate(st.agentID, target, action, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.reserveUpdate(st.agentID, target, "upload", true); err == nil {
		t.Fatal("concurrent write admitted")
	}
	if err := f.Remove(st.agentID); err != ErrDenied {
		t.Fatal("removal during observation", err)
	}
	st.mu.Lock()
	st.active = &simStickCall{ID: "in-receipt", Direction: "incoming", State: "incoming"}
	st.mu.Unlock()
	if err := p.poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(p.call) != 1 {
		t.Fatal("receipt suppressed incoming call")
	}
	if _, err := f.CallAction(ctx, st.endpointID(), "in-receipt", "answer", agentclient.CallActionRequest{RequestID: "ans-receipt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SendMessage(ctx, agentclient.SendMessageRequest{LineID: st.endpointID(), Number: "+15550003333", Text: "fixture", RequestID: "sms-receipt"}); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	sent, answered := st.smsSent["sms-receipt"], st.answerCalls
	st.mu.Unlock()
	if sent != 1 || answered != 1 {
		t.Fatalf("sent=%d answered=%d", sent, answered)
	}
	r.release()
	if p.updating || p.readingReceipt {
		t.Fatal("receipt reservation leaked")
	}
}

func TestUploadStillBlocksCallAndSMS(t *testing.T) {
	ctx := context.Background()
	f, sticks, _ := buildFourStickFleet(t)
	st := sticks[0]
	p := f.peers[st.agentID]
	route := NetworkRoute{Address: "10.0.0.5", Certificate: fmt.Sprintf("%064x", 1)}
	p.profile.Paths.WiFi = &route
	p.resources.Version = 219
	target := UpdateTarget{Address: route.Address, Certificate: route.Certificate, LineEpoch: st.epoch, Installed: 219}
	if _, err := f.reserveUpdate(st.agentID, target, "receipt", true); err == nil {
		t.Fatal("ungranted receipt")
	}
	if _, err := f.reserveUpdate(st.agentID, target, "space", true); err == nil {
		t.Fatal("ungranted space read")
	}
	r, err := f.reserveUpdate(st.agentID, target, "upload", false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.release()
	if _, err := f.CallAction(ctx, st.endpointID(), "fixture", "answer", agentclient.CallActionRequest{}); err != ErrDenied {
		t.Fatal("call during upload", err)
	}
	if _, err := f.SendMessage(ctx, agentclient.SendMessageRequest{LineID: st.endpointID()}); err != ErrDenied {
		t.Fatal("SMS during upload", err)
	}
}
