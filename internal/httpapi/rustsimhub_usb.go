package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/human-agent65535/modemdeck/internal/rustsimusb"
)

func (api *API) scanRustSimHubUSB(w http.ResponseWriter, r *http.Request) {
	if api.rustSimHubUSB == nil {
		writeError(w, http.StatusServiceUnavailable, "usb_unavailable", "RustSimHub USB is unavailable", "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), nodeOperationTimeout)
	defer cancel()
	result, err := api.rustSimHubUSB.Scan(ctx)
	if err != nil {
		writeRustSimHubUSBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api *API) bindRustSimHubUSB(w http.ResponseWriter, r *http.Request) {
	if api.rustSimHubUSB == nil {
		writeError(w, http.StatusServiceUnavailable, "usb_unavailable", "RustSimHub USB is unavailable", "")
		return
	}
	var input struct {
		DeviceKey  string  `json:"device_key"`
		Generation *uint32 `json:"generation"`
		Replace    bool    `json:"replace"`
	}
	if !decodeJSONBodyWithLimit(w, r, &input, 512) {
		return
	}
	if input.Generation == nil || input.DeviceKey == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "A scanned device and its binding generation are required", "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), nodeOperationTimeout)
	defer cancel()
	device, err := api.rustSimHubUSB.Bind(ctx, rustsimusb.Selection{
		DeviceKey: input.DeviceKey, Generation: *input.Generation, Replace: input.Replace,
	})
	if err != nil {
		writeRustSimHubUSBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, device)
}

func writeRustSimHubUSBError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, rustsimusb.ErrChanged):
		writeError(w, http.StatusConflict, "usb_binding_changed", "The device or its binding changed. Search again.", "")
	case errors.Is(err, rustsimusb.ErrProof):
		writeError(w, http.StatusBadGateway, "usb_proof_rejected", "The USB binding could not be verified. Read its current status.", "")
	case errors.Is(err, rustsimusb.ErrBusy):
		writeError(w, http.StatusConflict, "usb_busy", "A USB operation is in progress", "")
	default:
		writeError(w, http.StatusServiceUnavailable, "usb_unavailable", "The USB result could not be confirmed. Read its current status.", "")
	}
}
