// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
)

type rustSimHubBluetooth struct {
	profiles  string
	backend   airsimgw.Backend
	disabled  atomic.Bool
	operation chan struct{}
	scan      func(context.Context) ([]rustsimbt.Candidate, error)
	pair      func(context.Context, string, rustsimbt.Candidate, string, string, bool) (rustsimbt.Config, error)
}

type rustSimHubBinding struct {
	MAC        string `json:"mac"`
	LineID     string `json:"line_id"`
	DeviceOnly bool   `json:"device_only,omitempty"`
}

func bluetoothDeviceLine(peer string) string {
	return "rustsimhub-bt-" + strings.ReplaceAll(strings.ToLower(peer), ":", "")
}

func bluetoothBinding(config rustsimbt.Config) rustSimHubBinding {
	return rustSimHubBinding{config.Peer, config.LineID, config.LineID == bluetoothDeviceLine(config.Peer)}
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
		bindings = append(bindings, bluetoothBinding(config))
	}
	writeJSON(response, http.StatusOK, struct {
		Available bool                `json:"available"`
		Enabled   bool                `json:"enabled"`
		Bindings  []rustSimHubBinding `json:"bindings"`
	}{true, !state.disabled.Load(), bindings})
}

func (state *rustSimHubBluetooth) disableMarker() string {
	return filepath.Join(state.profiles, ".disabled")
}

func (state *rustSimHubBluetooth) loadMode() error {
	marker, err := os.Lstat(state.disableMarker())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !marker.Mode().IsRegular() || marker.Mode().Perm() != 0600 || marker.Size() != 0 {
		return errors.New("RustSimHub Bluetooth: cannot read the local setting")
	}
	if err := rustsimbt.SetEnabled(state.backend, false, func() error { return nil }); err != nil {
		return err
	}
	state.disabled.Store(true)
	return nil
}

func (api *API) setRustSimHubBluetoothEnabled(response http.ResponseWriter, request *http.Request) {
	state, ok := api.lockRustSimHubBluetooth(response, request)
	if !ok {
		return
	}
	defer func() { <-state.operation }()
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeJSONBodyWithLimit(response, request, &input, 128) {
		return
	}
	if input.Enabled == nil {
		writeError(response, http.StatusBadRequest, "bluetooth_enabled_required", "Choose whether to enable Bluetooth", "enabled")
		return
	}
	enabled := *input.Enabled
	if state.disabled.Load() == enabled {
		err := rustsimbt.SetEnabled(state.backend, enabled, func() error {
			if enabled {
				return os.Remove(state.disableMarker())
			}
			marker, err := os.OpenFile(state.disableMarker(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			return marker.Close()
		})
		if errors.Is(err, rustsimbt.ErrEnrollmentBusy) {
			writeError(response, http.StatusConflict, "bluetooth_busy", "Finish the Bluetooth call or operation before changing this setting", "")
			return
		}
		if err != nil {
			writeError(response, http.StatusServiceUnavailable, "bluetooth_setting_unavailable", "Cannot save the Bluetooth setting", "")
			return
		}
		state.disabled.Store(!enabled)
	}
	writeJSON(response, http.StatusOK, map[string]bool{"enabled": enabled})
}

func rustSimHubBluetoothAdmin(response http.ResponseWriter, request *http.Request) bool {
	principal, ok := auth.PrincipalFromContext(request.Context())
	if !ok || principal.UserID == "" || principal.Role != auth.RoleAdmin {
		writeError(response, http.StatusForbidden, "bluetooth_admin_required", "Sign in with an administrator account", "")
		return false
	}
	return true
}

func (api *API) lockRustSimHubBluetooth(response http.ResponseWriter, request *http.Request) (*rustSimHubBluetooth, bool) {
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

func (api *API) beginRustSimHubBluetooth(response http.ResponseWriter, request *http.Request) (*rustSimHubBluetooth, bool) {
	state, ok := api.lockRustSimHubBluetooth(response, request)
	if !ok {
		return nil, false
	}
	if state.disabled.Load() {
		<-state.operation
		writeError(response, http.StatusConflict, "bluetooth_disabled", "Enable RustSimHub Bluetooth before continuing", "")
		return nil, false
	}
	return state, true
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
	if input.LineID == "" {
		mac, err := net.ParseMAC(input.Candidate.MAC)
		if err != nil || len(mac) != 6 {
			writeError(response, http.StatusBadRequest, "bluetooth_pairing_failed", "Scan and select a Bluetooth stick", "candidate")
			return
		}
		input.LineID = bluetoothDeviceLine(mac.String())
	} else if !api.requireLineAccess(response, request, input.LineID) {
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
	if api.airsim != nil {
		api.airsim.SetBackend(backend)
	}
	writeJSON(response, http.StatusCreated, bluetoothBinding(config))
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
	configs, err := rustsimbt.LoadPeerConfigs(state.profiles)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "bluetooth_profiles_unavailable", "Cannot read Bluetooth bindings", "")
		return
	}
	for _, config := range configs {
		if config.LineID == line {
			if !bluetoothBinding(config).DeviceOnly && !api.requireLineAccess(response, request, line) {
				return
			}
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
		}{bluetoothBinding(config), true})
	}
}
