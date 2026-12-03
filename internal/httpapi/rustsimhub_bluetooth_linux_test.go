// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/airsimproto"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

func TestRustSimHubBluetoothPairingEndpoint(t *testing.T) {
	const path = "/api/v1/settings/rustsimhub-bluetooth/pair"
	const body = `{"candidate":{"mac":"10:11:12:13:14:15","firmware_version":132},"line_id":"line-a","code":"000042"}`
	gateway, err := airsimgw.New(airsimgw.Config{StatePath: filepath.Join(t.TempDir(), "airsim.json"), Secrets: airsimTestBox{}})
	if err != nil {
		t.Fatal(err)
	}
	api := &API{airsim: gateway}
	calls := 0
	pairError := rustsimbt.ErrUnknown
	api.rustSimHubBluetooth = &rustSimHubBluetooth{
		profiles: t.TempDir(), backend: airsimBackend{api: api}, operation: make(chan struct{}, 1),
		pair: func(_ context.Context, _ string, candidate rustsimbt.Candidate, line, code string, replace bool) (rustsimbt.Config, error) {
			calls++
			if code != "000042" || candidate.FirmwareVersion != 132 || line != "line-a" || replace {
				t.Fatal("incorrect pairing payload")
			}
			return rustsimbt.Config{Peer: candidate.MAC, LineID: line, Credential: rustsimbt.Credential{Agent: "private-fixture", Key: [32]byte{1}}}, pairError
		},
	}
	if !adminOnlyAPIPath(path, http.MethodPost) || !adminOnlyAPIPath("/api/v1/settings/rustsimhub-bluetooth/scan", http.MethodPost) ||
		!adminOnlyAPIPath("/api/v1/settings/rustsimhub-bluetooth", http.MethodGet) {
		t.Fatal("a Bluetooth route lost administrator protection")
	}
	do := func(principal auth.Principal, payload string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(auth.ContextWithPrincipal(request.Context(), principal))
		response := httptest.NewRecorder()
		api.pairRustSimHubBluetooth(response, request)
		return response
	}
	admin := auth.Principal{UserID: "admin", Role: auth.RoleAdmin, AllowedLineIDs: []string{"line-a"}}
	member := auth.Principal{UserID: "member", Role: auth.RoleMember, AllowedLineIDs: []string{"line-a"}}
	if got := do(member, body); got.Code != http.StatusForbidden || calls != 0 {
		t.Fatalf("member reached pairing: %d", got.Code)
	}
	if got := do(admin, strings.Replace(body, "line-a", "line-b", 1)); got.Code != http.StatusNotFound || calls != 0 {
		t.Fatalf("unassigned line reached pairing: %d", got.Code)
	}
	api.rustSimHubBluetooth.operation <- struct{}{}
	if got := do(admin, body); got.Code != http.StatusConflict || calls != 0 {
		t.Fatalf("parallel request reached pairing: %d", got.Code)
	}
	<-api.rustSimHubBluetooth.operation
	if got := do(admin, body); got.Code != http.StatusConflict || calls != 1 || !strings.Contains(got.Body.String(), "bluetooth_pairing_unknown") {
		t.Fatalf("ambiguous pairing was retried or misreported: %d", got.Code)
	}
	pairError = rustsimbt.ErrPairingWindow
	if got := do(admin, body); got.Code != http.StatusGone || calls != 2 || !strings.Contains(got.Body.String(), "bluetooth_pairing_window_closed") {
		t.Fatalf("expired window was misreported: %d", got.Code)
	}
	pairError = rustsimbt.ErrPairingCode
	if got := do(admin, body); got.Code != http.StatusBadRequest || calls != 3 || !strings.Contains(got.Body.String(), "bluetooth_pairing_code_rejected") {
		t.Fatalf("invalid code was misreported: %d", got.Code)
	}
	pairError = nil
	if got := do(admin, body); got.Code != http.StatusCreated || calls != 4 ||
		strings.Contains(got.Body.String(), "000042") || strings.Contains(got.Body.String(), "private-fixture") {
		t.Fatalf("pairing reply did not report a safe receipt: %d", got.Code)
	}
}

func TestBluetoothSwitchPersistsAndBlocksPairingWhileOff(t *testing.T) {
	profiles := t.TempDir()
	api := &API{rustSimHubBluetooth: &rustSimHubBluetooth{profiles: profiles, operation: make(chan struct{}, 1)}}
	do := func(role auth.Role, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/settings/rustsimhub-bluetooth/enabled", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(auth.ContextWithPrincipal(request.Context(), auth.Principal{UserID: "test", Role: role}))
		response := httptest.NewRecorder()
		api.setRustSimHubBluetoothEnabled(response, request)
		return response
	}
	if got := do(auth.RoleMember, `{"enabled":false}`); got.Code != http.StatusForbidden {
		t.Fatalf("member switch status = %d", got.Code)
	}
	if got := do(auth.RoleAdmin, `{}`); got.Code != http.StatusBadRequest {
		t.Fatalf("missing setting status = %d", got.Code)
	}
	if got := do(auth.RoleAdmin, `{"enabled":false}`); got.Code != http.StatusOK {
		t.Fatalf("disable status = %d: %s", got.Code, got.Body.String())
	}
	next := &rustSimHubBluetooth{profiles: profiles, operation: make(chan struct{}, 1)}
	if err := next.loadMode(); err != nil || !next.disabled.Load() {
		t.Fatalf("disabled setting did not survive restart: %v", err)
	}
	api.rustSimHubBluetooth = next
	request := httptest.NewRequest(http.MethodPost, "/api/v1/settings/rustsimhub-bluetooth/pair", nil)
	request = request.WithContext(auth.ContextWithPrincipal(request.Context(), auth.Principal{UserID: "admin", Role: auth.RoleAdmin}))
	response := httptest.NewRecorder()
	api.pairRustSimHubBluetooth(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "bluetooth_disabled") {
		t.Fatalf("disabled pairing status = %d: %s", response.Code, response.Body.String())
	}
	if got := do(auth.RoleAdmin, `{"enabled":true}`); got.Code != http.StatusOK || next.disabled.Load() {
		t.Fatalf("enable status = %d: %s", got.Code, got.Body.String())
	}
	if _, err := os.Stat(next.disableMarker()); !os.IsNotExist(err) {
		t.Fatalf("disable marker retained: %v", err)
	}
}

func TestBTVerify(t *testing.T) {
	root, sockets := t.TempDir(), t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(sockets, "control.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	config := rustsimbt.Config{
		Peer: "10:11:12:13:14:15", LineID: "line-a", SocketDirectory: sockets,
		Credential: rustsimbt.Credential{Agent: "fixture", Key: [32]byte{8}},
	}
	body, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "device.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	verify := func(principal auth.Principal) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/settings/rustsimhub-bluetooth/verify?line_id=line-a", nil)
		request = request.WithContext(auth.ContextWithPrincipal(request.Context(), principal))
		response := httptest.NewRecorder()
		api := &API{rustSimHubBluetooth: &rustSimHubBluetooth{profiles: root, operation: make(chan struct{}, 1)}}
		api.verifyRustSimHubBluetooth(response, request)
		return response
	}
	admin := auth.Principal{UserID: "admin", Role: auth.RoleAdmin, AllowedLineIDs: []string{"line-a"}}
	member := auth.Principal{UserID: "member", Role: auth.RoleMember, AllowedLineIDs: []string{"line-a"}}
	if result := verify(member); result.Code != http.StatusForbidden {
		t.Fatalf("member could verify a Bluetooth binding: %d", result.Code)
	}
	for _, tc := range []struct {
		proof  bool
		status int
	}{
		{true, http.StatusOK}, {false, http.StatusConflict},
	} {
		done := make(chan error, 1)
		if err := listener.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		go func() {
			conn, err := listener.Accept()
			if err != nil {
				done <- err
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			reader := bufio.NewReader(conn)
			selector, err := reader.ReadByte()
			if err != nil || selector != 1 {
				done <- rustsimbt.ErrInvalid
				return
			}
			request, err := http.ReadRequest(reader)
			if err != nil || request.Method != http.MethodGet || request.URL.Path != "/v1/health" {
				done <- rustsimbt.ErrInvalid
				return
			}
			proof := "invalid-proof"
			if tc.proof {
				proof = airsimproto.HealthProof(config.Credential.Key[:], request.Header.Get(airsimproto.HeaderNonce), config.Credential.Agent)
			}
			data, _ := json.Marshal(map[string]string{"agent_id": config.Credential.Agent, "identity_proof": proof})
			reply := http.Response{ProtoMajor: 1, ProtoMinor: 1, StatusCode: http.StatusOK, ContentLength: int64(len(data)), Body: io.NopCloser(strings.NewReader(string(data)))}
			done <- reply.Write(conn)
		}()
		result := verify(admin)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if result.Code != tc.status || strings.Contains(result.Body.String(), "identity_proof") ||
			strings.Contains(result.Body.String(), `"verified":true`) != tc.proof {
			t.Fatalf("unexpected verification receipt: %d %s", result.Code, result.Body.String())
		}
	}
}
