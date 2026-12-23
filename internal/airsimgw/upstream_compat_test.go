package airsimgw

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimproto"
)

// Checks against AirSIM 1855e43 (iOS/AirSIM/APIModels.swift, AirSIMAPI.swift).

func TestSMSAndCallsNameTheirSIMTheWayTheAppReadsIt(t *testing.T) {
	_, _, phone := multiHarness(t)
	_, raw, _ := phone.do("GET", "/api/sms", nil)
	labels := map[string]bool{}
	for _, message := range decode[[]map[string]any](t, raw) {
		label, _ := message["sim_slot"].(string)
		labels[label] = true
	}
	// The app suggests the reply SIM by comparing this with "SIM <slot_index+1>".
	if !labels["SIM 1"] || !labels["SIM 2"] {
		t.Fatalf("sim_slot labels = %v in %s", labels, raw)
	}
	_, raw, _ = phone.do("GET", "/api/calls/status", nil)
	status := decode[struct {
		Active struct {
			SlotIndex *int `json:"slot_index"`
			SlotID    *int `json:"slot_id"`
		} `json:"active"`
	}](t, raw)
	if status.Active.SlotIndex == nil || *status.Active.SlotIndex != 1 || status.Active.SlotID == nil {
		t.Fatalf("call on the second line has no slot: %s", raw)
	}
}

func TestOneLostLineDoesNotTakeTheOthersOffline(t *testing.T) {
	for _, lost := range []string{"line-1", "line-2"} {
		h, b, phone := multiHarness(t)
		b.routeMu.Lock()
		b.revoked = lost
		b.routeMu.Unlock()
		for _, path := range []string{"/v1/health", "/api/status", "/api/sms", "/api/calls/status", "/api/events?after=1&timeout_ms=0"} {
			status, raw, _ := phone.do("GET", path, nil)
			if status != http.StatusOK || strings.Contains(string(raw), `"`+lost+`"`) {
				t.Errorf("%s lost, GET %s = %d %s", lost, path, status, raw)
			}
		}
		// A write names its SIM; it must never fall through to another one.
		account := map[string]int{"line-1": 1, "line-2": 2}[lost]
		if status, _, _ := phone.do("POST", "/api/sms/send", map[string]any{
			"phone": "+15555550100", "message": "synthetic", "sim_account": account}); status == http.StatusOK {
			t.Errorf("sent through the lost %s", lost)
		}
		if len(h.gateway.Status().Devices) != 1 {
			t.Errorf("losing %s dropped the pairing", lost)
		}
	}
}

func TestAllLinesLostRefusesButKeepsThePairing(t *testing.T) {
	h, b, phone := multiHarness(t)
	b.routeMu.Lock()
	b.revoked = "*"
	b.routeMu.Unlock()
	status, raw, _ := phone.do("GET", "/v1/health", nil)
	if status != http.StatusServiceUnavailable || !strings.Contains(string(raw), "line_not_assigned") {
		t.Fatalf("health = %d %s", status, raw)
	}
	if len(h.gateway.Status().Devices) != 1 {
		t.Fatal("pairing dropped")
	}
}

func TestSIMChangeWakesTheEventPoll(t *testing.T) {
	_, b, phone := multiHarness(t)
	type event struct {
		Revision    uint64           `json:"revision"`
		SIMRevision uint64           `json:"sim_revision"`
		Slots       []map[string]any `json:"sim_slots"`
	}
	_, raw, _ := phone.do("GET", "/api/events?after=0&timeout_ms=0", nil)
	before := decode[event](t, raw)
	b.routeMu.Lock()
	b.revoked = "line-1"
	b.routeMu.Unlock()
	_, raw, _ = phone.do("GET", "/api/events?after="+strconv.FormatUint(before.Revision, 10)+"&timeout_ms=0", nil)
	after := decode[event](t, raw)
	if after.Revision == before.Revision || after.SIMRevision == before.SIMRevision || len(after.Slots) != 1 {
		t.Fatalf("before %+v after %+v", before, after)
	}
}

func TestDialOperationReceiptCanBeRecovered(t *testing.T) {
	h := newHarness(t)
	phone := pairedApp(t, h)
	query := func(operation string) (int, map[string]any, string) {
		status, raw, nonce := phone.do("GET", "/api/calls/operation?operation_id="+operation, nil)
		return status, decode[map[string]any](t, raw), nonce
	}
	text := func(value any) string { result, _ := value.(string); return result }
	// Nothing was dialled for it: 404 makes the app show the original error.
	if status, _, _ := query("never-seen"); status != http.StatusNotFound {
		t.Fatalf("unknown operation = %d", status)
	}
	if status, raw, _ := phone.do("POST", "/api/calls/dial", map[string]any{"number": "10086", "operation_id": "op-1"}); status != http.StatusOK {
		t.Fatal(status, string(raw))
	}
	check := func(state string, ended bool) {
		t.Helper()
		status, body, nonce := query("op-1")
		if status != http.StatusOK || body["version"] != float64(1) || body["status"] != "confirmed" ||
			body["call_state"] != state || (text(body["ended_at"]) != "") != ended {
			t.Fatalf("operation = %d %v", status, body)
		}
		message := strings.Join([]string{"AIRSIM-OPERATION1", nonce, phone.agentID, "op-1", "confirmed",
			"call-1", "call-1", state, text(body["ended_at"])}, "\n")
		if body["status_proof"] != airsimproto.Sign(phone.secret, message) ||
			body["operation_proof"] != airsimproto.DialProof(phone.secret, nonce, "op-1", "call-1", "call-1") {
			t.Fatalf("proofs do not verify: %v", body)
		}
	}
	check("dialing", false)
	h.backend.set(func(f *fakeBackend) {
		f.active = nil
		f.history = []Call{{ID: "call-1", Direction: "outgoing", Phase: "ended", UpdatedAt: time.Now(), EndedAt: time.Now()}}
	})
	check("ended", true)
	// Still known to have been placed, but no longer listed anywhere.
	h.backend.set(func(f *fakeBackend) { f.history = nil })
	check("unknown", false)

	h.backend.set(func(f *fakeBackend) { f.dialErr = &BackendError{Kind: ErrUnavailable, Message: "line offline"} })
	if status, _, _ := phone.do("POST", "/api/calls/dial", map[string]any{"number": "10086", "operation_id": "op-2"}); status != http.StatusServiceUnavailable {
		t.Fatal(status)
	}
	if status, _, _ := query("op-2"); status != http.StatusNotFound {
		t.Fatalf("failed dial = %d; the app would hide its error", status)
	}
	// Another iPhone cannot read this one's receipt.
	other := pairedApp(t, h)
	if status, _, _ := other.do("GET", "/api/calls/operation?operation_id=op-1", nil); status != http.StatusNotFound {
		t.Fatalf("receipt leaked across pairings: %d", status)
	}
}

// offlineBackend makes one line unreachable, like a stick out of radio range.
type offlineBackend struct {
	*routedBackend
	mu      sync.Mutex
	offline string
	hang    bool
}

func (b *offlineBackend) reach(ctx context.Context, id Identity) error {
	b.mu.Lock()
	down, hang := id.LineID == b.offline, b.hang
	b.mu.Unlock()
	if !down {
		return nil
	}
	if hang {
		<-ctx.Done()
	}
	return ErrUnavailable
}

func (b *offlineBackend) setOffline(line string, hang bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.offline, b.hang = line, hang
}

func (b *offlineBackend) Line(ctx context.Context, id Identity) (Line, error) {
	if err := b.reach(ctx, id); err != nil {
		return Line{}, err
	}
	return b.routedBackend.Line(ctx, id)
}

func (b *offlineBackend) Calls(ctx context.Context, id Identity, limit int) ([]Call, []Call, error) {
	if err := b.reach(ctx, id); err != nil {
		return nil, nil, err
	}
	return b.routedBackend.Calls(ctx, id, limit)
}

func (b *offlineBackend) Messages(ctx context.Context, id Identity, since time.Time, limit int) ([]Message, error) {
	if err := b.reach(ctx, id); err != nil {
		return nil, err
	}
	return b.routedBackend.Messages(ctx, id, since, limit)
}

func offlineHarness(t *testing.T) (*harness, *offlineBackend, *app) {
	h, routed, phone := multiHarness(t)
	backend := &offlineBackend{routedBackend: routed}
	h.gateway.SetBackend(backend)
	return h, backend, phone
}

func TestOneUnreachableLineDoesNotTakeTheOthersOffline(t *testing.T) {
	_, b, phone := offlineHarness(t)
	slots := func() string {
		_, raw, _ := phone.do("GET", "/v1/health", nil)
		return fingerprint(decode[map[string]any](t, raw)["sim_slots"])
	}
	before := slots()
	b.setOffline("line-1", true)
	started := time.Now()
	for _, path := range []string{"/v1/health", "/api/health", "/api/status", "/api/sms", "/api/calls/status", "/api/events?after=0&timeout_ms=0"} {
		if status, raw, _ := phone.do("GET", path, nil); status != http.StatusOK {
			t.Errorf("GET %s = %d %s", path, status, raw)
		}
	}
	// One wait for the silent line, then it is left alone for a while.
	if waited := time.Since(started); waited > lineReadTimeout+2*time.Second {
		t.Errorf("an unreachable line held the app up for %v", waited)
	}
	if after := slots(); after != before {
		t.Error("the unreachable SIM vanished or lost its name")
	}
	if status, _, _ := phone.do("GET", "/api/sms", nil); status != http.StatusOK {
		t.Error("messages of the other line are gone")
	}
}

func TestUnreachableLineWithTheCallIsNotReportedAsEnded(t *testing.T) {
	h, b, phone := offlineHarness(t)
	if status, raw, _ := phone.do("GET", "/api/calls/status", nil); status != http.StatusOK || !strings.Contains(string(raw), "call-line-2") {
		t.Fatal(status, string(raw))
	}
	b.setOffline("line-2", false)
	for range 2 {
		if status, raw, _ := phone.do("GET", "/api/calls/status", nil); status != http.StatusServiceUnavailable {
			t.Fatalf("status = %d %s; the app would show the call as ended", status, raw)
		}
	}
	// A hangup that cannot reach the line must not claim success either.
	if status, _, _ := phone.do("POST", "/api/calls/hangup", map[string]any{"call_id": "call-line-2"}); status != http.StatusServiceUnavailable {
		t.Fatalf("hangup = %d", status)
	}
	// Back in range: the call is there at once, without the retry delay.
	b.setOffline("", false)
	if status, raw, _ := phone.do("GET", "/api/calls/status", nil); status != http.StatusOK || !strings.Contains(string(raw), "call-line-2") {
		t.Fatal(status, string(raw))
	}
	// Gone for good: after the grace period the other line works again.
	b.setOffline("line-2", false)
	h.gateway.mu.Lock()
	for id, call := range h.gateway.callLines {
		call.seenAt = call.seenAt.Add(-lineCallGrace)
		h.gateway.callLines[id] = call
	}
	h.gateway.mu.Unlock()
	if status, raw, _ := phone.do("GET", "/api/calls/status", nil); status != http.StatusOK {
		t.Fatal(status, string(raw))
	}
}

// Checks against AirSIM 0.9.12 (develop fa53a1d).

// callPCM opens call-bound audio and reports whether the gateway accepted it.
func callPCM(t *testing.T, phone *app, agentID, callID string) (net.Conn, bool) {
	t.Helper()
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(phone.pcm))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	preface := airsimproto.PCMCallPreface{AgentID: agentID, BackendID: callID, AndroidID: callID,
		PCMPreface: airsimproto.PCMPreface{Timestamp: time.Now().Unix(), Nonce: "nonce-" + strconv.FormatInt(time.Now().UnixNano(), 10)}}
	preface.Signature = airsimproto.Sign(phone.secret, airsimproto.PCMCallCanonical(preface))
	if _, err := io.WriteString(conn, preface.Line()); err != nil {
		t.Fatal(err)
	}
	ready := make([]byte, len(airsimproto.PCMReady))
	_, err = io.ReadFull(conn, ready)
	return conn, err == nil && string(ready) == airsimproto.PCMReady
}

func TestInterruptedCallAudioReconnectsToTheSameCallOnly(t *testing.T) {
	h := newHarness(t)
	phone, other := pairedApp(t, h), pairedApp(t, h)
	h.backend.set(func(f *fakeBackend) {
		f.stream = newFakeStream()
		f.active = []Call{{ID: "call-1", Direction: "outgoing", Phase: "active", Number: "10086", MediaAvailable: true}}
	})
	_, raw, _ := phone.do("GET", "/v1/health", nil)
	if decode[map[string]any](t, raw)["call_scoped_pcm_version"] != float64(2) {
		t.Fatalf("health does not offer call-bound audio: %s", raw)
	}
	for _, wrong := range [][2]string{{phone.agentID, "call-0"}, {"another-gateway", "call-1"}} {
		if _, ok := callPCM(t, phone, wrong[0], wrong[1]); ok {
			t.Fatalf("accepted audio for %v", wrong)
		}
	}
	first, ok := callPCM(t, phone, phone.agentID, "call-1")
	if !ok {
		t.Fatal("audio of the active call refused")
	}
	if _, ok := callPCM(t, other, other.agentID, "call-1"); ok {
		t.Fatal("another iPhone took the call's audio")
	}
	// Wi-Fi is gone: the first connection is never closed by the phone.
	stream := newFakeStream()
	for range 10 {
		stream.downlink <- make([]byte, stream.FrameBytes())
	}
	h.backend.set(func(f *fakeBackend) { f.stream = stream })
	second, ok := callPCM(t, phone, phone.agentID, "call-1")
	if !ok {
		t.Fatal("reconnect refused; the app would hang up")
	}
	if _, err := io.Copy(io.Discard, first); err != nil && !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("the abandoned session is still open: %v", err)
	}
	if _, err := io.ReadFull(second, make([]byte, airsimproto.PCMFrameBytes)); err != nil {
		t.Fatalf("no audio after reconnecting: %v", err)
	}
	// The call was replaced: its old binding must not reach the new one.
	h.backend.set(func(f *fakeBackend) { f.active[0].ID = "call-2" })
	if _, ok := callPCM(t, phone, phone.agentID, "call-1"); ok {
		t.Fatal("a stale binding reached another call")
	}
}

func TestPairingAgainReplacesTheSameInstallation(t *testing.T) {
	h := newHarness(t)
	const first, second = "0f9d3c52-6c1e-4b7a-9a51-1d2e3f4a5b6c", "7c1b2a39-0d4e-4f5a-8b6c-9d8e7f6a5b4c"
	pair := func(installation string) (*app, int) {
		window, err := h.gateway.StartPairing("admin-1")
		if err != nil {
			t.Fatal(err)
		}
		_, _, info := rawHTTP(t, h.ports["pairing"], "GET", "/pair/v1/info", nil)
		if !strings.Contains(string(info), `"capabilities":{"pairing_client_id":1}`) {
			t.Fatalf("info = %s", info)
		}
		phone, status, _ := h.pairAs(t, window.Code, installation, info)
		return phone, status
	}
	old, _ := pair(first)
	pair(second)
	pair("") // an app older than 0.9.12
	pair("not-a-uuid")
	for _, device := range h.gateway.Status().Devices {
		if device.ClientHash != "" {
			t.Error("the settings page is told the installation ID")
		}
	}
	if count := len(h.gateway.Status().Devices); count != 4 {
		t.Fatalf("%d pairings, want 4", count)
	}
	// Pairing again during a call would cut it off.
	h.backend.set(func(f *fakeBackend) { f.active = nil })
	if status, raw, _ := old.do("POST", "/api/calls/dial", map[string]any{"number": "10086"}); status != http.StatusOK {
		t.Fatal(status, string(raw))
	}
	if _, status := pair(first); status != http.StatusConflict {
		t.Fatalf("pairing during a call = %d", status)
	}
	// The phone went away without ending it: that must not block pairing.
	h.gateway.store.touch(h.gateway.Status().Devices[0].ID, "", time.Now().Add(-time.Hour))
	replacement, status := pair(first)
	if status != http.StatusOK || len(h.gateway.Status().Devices) != 4 {
		t.Fatalf("status %d, %d pairings", status, len(h.gateway.Status().Devices))
	}
	if status, _, _ := old.do("GET", "/v1/health", nil); status != http.StatusUnauthorized {
		t.Fatalf("the replaced credential still works: %d", status)
	}
	if status, _, _ := replacement.do("GET", "/v1/health", nil); status != http.StatusOK {
		t.Fatal(status)
	}
}

func TestAnswerTimeAndReceptionReachTheApp(t *testing.T) {
	line, answered := Line{Registered: true}, time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	for dbm, want := range map[int]int{-79: 4, -80: 3, -99: 2, -109: 1, -113: 0} {
		line.SignalDBM = &dbm
		slot := withSignal([]map[string]any{{}}, []lineRead[Line]{{value: line}}, answered)[0]
		if signal, _ := slot["signal"].(map[string]any); signal["level"] != want || signal["observed_at_ms"] != answered.UnixMilli() {
			t.Errorf("%d dBm = %v, want level %d", dbm, slot, want)
		}
	}
	// A remembered value of a line that does not answer is not a measurement.
	if slot := withSignal([]map[string]any{{}}, []lineRead[Line]{{value: line, err: ErrUnavailable}}, answered)[0]; len(slot) != 0 {
		t.Error("stale reception reported as current")
	}
	if record := toRecord(Call{ID: "c", ConnectedAt: answered}, 1); record.ConnectedAt == nil || *record.ConnectedAt != "2026-12-19T08:00:00.000Z" {
		t.Errorf("connected_at = %v", record.ConnectedAt)
	}
	if toRecord(Call{ID: "c"}, 1).ConnectedAt != nil {
		t.Error("an unanswered call has an answer time")
	}
}
