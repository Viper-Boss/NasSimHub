// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

type rustSimHubBluetooth struct {
	profiles  string
	backend   airsimgw.Backend
	operation chan struct{}
	scan      func(context.Context) ([]rustsimbt.Candidate, error)
	pair      func(context.Context, string, rustsimbt.Candidate, string, string, bool) (rustsimbt.Config, error)
}

type rustSimHubBinding struct {
	MAC    string `json:"mac"`
	LineID string `json:"line_id"`
}

func (api *API) rustSimHubBluetoothSettings(response http.ResponseWriter, request *http.Request) {
	state := api.rustSimHubBluetooth
	if state == nil {
		writeJSON(response, http.StatusOK, map[string]bool{"available": false})
		return
	}
	if !rustSimHubBluetoothAdmin(response, request) {
		return
	}
	configs, err := rustsimbt.LoadPeerConfigs(state.profiles)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "bluetooth_profiles_unavailable", "Cannot read Bluetooth bindings", "")
		return
	}
	bindings := make([]rustSimHubBinding, 0, len(configs))
	for _, config := range configs {
		bindings = append(bindings, rustSimHubBinding{config.Peer, config.LineID})
	}
	writeJSON(response, http.StatusOK, struct {
		Available bool                `json:"available"`
		Bindings  []rustSimHubBinding `json:"bindings"`
	}{true, bindings})
}

func rustSimHubBluetoothAdmin(response http.ResponseWriter, request *http.Request) bool {
	principal, ok := auth.PrincipalFromContext(request.Context())
	if !ok || principal.UserID == "" || principal.Role != auth.RoleAdmin {
		writeError(response, http.StatusForbidden, "bluetooth_admin_required", "Sign in with an administrator account", "")
		return false
	}
	return true
}

func (api *API) beginRustSimHubBluetooth(response http.ResponseWriter, request *http.Request) (*rustSimHubBluetooth, bool) {
	if !rustSimHubBluetoothAdmin(response, request) {
		return nil, false
	}
	state := api.rustSimHubBluetooth
	if state == nil {
		writeError(response, http.StatusServiceUnavailable, "bluetooth_unavailable", "RustSimHub Bluetooth is not configured", "")
		return nil, false
	}
	select {
	case state.operation <- struct{}{}:
		return state, true
	default:
		writeError(response, http.StatusConflict, "bluetooth_busy", "Another Bluetooth operation is in progress", "")
		return nil, false
	}
}

func (api *API) scanRustSimHubBluetooth(response http.ResponseWriter, request *http.Request) {
	state, ok := api.beginRustSimHubBluetooth(response, request)
	if !ok {
		return
	}
	defer func() { <-state.operation }()
	candidates, err := state.scan(request.Context())
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "bluetooth_scan_failed", "Cannot scan for RustSimHub devices", "")
		return
	}
	writeJSON(response, http.StatusOK, candidates)
}

func (api *API) pairRustSimHubBluetooth(response http.ResponseWriter, request *http.Request) {
	state, ok := api.beginRustSimHubBluetooth(response, request)
	if !ok {
		return
	}
	defer func() { <-state.operation }()
	var input struct {
		Candidate rustsimbt.Candidate `json:"candidate"`
		LineID    string              `json:"line_id"`
		Code      string              `json:"code"`
		Replace   bool                `json:"replace_existing"`
	}
	if !decodeJSONBodyWithLimit(response, request, &input, 1024) {
		return
	}
	if input.LineID == "" || strings.TrimSpace(input.LineID) != input.LineID {
		writeError(response, http.StatusBadRequest, "bluetooth_line_required", "Choose a line for the stick", "line_id")
		return
	}
	if !api.requireLineAccess(response, request, input.LineID) {
		return
	}
	config, err := state.pair(request.Context(), state.profiles, input.Candidate, input.LineID, input.Code, input.Replace)
	switch {
	case errors.Is(err, rustsimbt.ErrUnknown):
		writeError(response, http.StatusConflict, "bluetooth_pairing_unknown", "Pairing result is uncertain. Check both devices before trying again.", "")
		return
	case errors.Is(err, rustsimbt.ErrPairingWindow):
		writeError(response, http.StatusGone, "bluetooth_pairing_window_closed", "Open a fresh pairing window on the stick.", "")
		return
	case errors.Is(err, rustsimbt.ErrPairingCode):
		writeError(response, http.StatusBadRequest, "bluetooth_pairing_code_rejected", "Enter the current six-digit pairing code.", "code")
		return
	case errors.Is(err, rustsimbt.ErrAlreadyPaired):
		writeError(response, http.StatusConflict, "bluetooth_pairing_conflict", "This stick or line is already bound, or the profile limit was reached.", "")
		return
	case errors.Is(err, rustsimbt.ErrEnrollmentBusy):
		writeError(response, http.StatusConflict, "bluetooth_busy", "Another Bluetooth operation is in progress", "")
		return
	case errors.Is(err, rustsimbt.ErrCandidateChanged):
		writeError(response, http.StatusConflict, "bluetooth_candidate_changed", "Device details changed. Scan and confirm again.", "")
		return
	case err != nil:
		writeError(response, http.StatusBadRequest, "bluetooth_pairing_failed", "Check the one-time code, Bluetooth connection and profile storage.", "")
		return
	}
	backend, err := rustsimbt.WithUpdatedBluetooth(state.backend, config)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "bluetooth_pairing_unknown", "Binding saved. Verify it before trying again.", "")
		return
	}
	if api.rustTransport != nil {
		backend = rustsimbt.WithManagedAgentFilter(backend, api.rustTransport.ManagesAgent)
	}
	state.backend = backend
	api.airsim.SetBackend(backend)
	writeJSON(response, http.StatusCreated, rustSimHubBinding{config.Peer, config.LineID})
}

func (api *API) verifyRustSimHubBluetooth(response http.ResponseWriter, request *http.Request) {
	state, ok := api.beginRustSimHubBluetooth(response, request)
	if !ok {
		return
	}
	defer func() { <-state.operation }()
	line := request.URL.Query().Get("line_id")
	if line == "" || strings.TrimSpace(line) != line {
		writeError(response, http.StatusBadRequest, "bluetooth_line_required", "Choose a line to verify", "line_id")
		return
	}
	if !api.requireLineAccess(response, request, line) {
		return
	}
	configs, err := rustsimbt.LoadPeerConfigs(state.profiles)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "bluetooth_profiles_unavailable", "Cannot read Bluetooth bindings", "")
		return
	}
	for _, config := range configs {
		if config.LineID == line {
			verifyBluetoothProfile(response, request, config)
			return
		}
	}
	writeError(response, http.StatusNotFound, "bluetooth_binding_not_found", "This line has no Bluetooth binding", "line_id")
}

func verifyBluetoothProfile(response http.ResponseWriter, request *http.Request, config rustsimbt.Config) {
	client, err := config.NewClient()
	if err == nil {
		ctx, cancel := context.WithTimeout(request.Context(), 10*time.Second)
		defer cancel()
		// Device verifies the stick's identity proof using a fresh challenge.
		_, err = client.Device(ctx)
	}
	switch {
	case errors.Is(err, rustsimbt.ErrDenied):
		writeError(response, http.StatusConflict, "bluetooth_binding_denied", "The stick did not prove the saved binding", "")
	case err != nil:
		writeError(response, http.StatusServiceUnavailable, "bluetooth_stick_unreachable", "Cannot verify the binding over Bluetooth now", "")
	default:
		writeJSON(response, http.StatusOK, struct {
			rustSimHubBinding
			Verified bool `json:"verified"`
		}{rustSimHubBinding{config.Peer, config.LineID}, true})
	}
}
