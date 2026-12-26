package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/rustsimlan"
)

func (api *API) rustSignedUpdate(w http.ResponseWriter, r *http.Request) {
	if !secureManagementRequest(r) {
		writeError(w, 403, "rsh_https", "HTTPS required", "")
		return
	}
	caller, scopeErr := api.callLeaseHolder(r.Context())
	if scopeErr != nil {
		writeError(w, 403, "rsh_session", "Authenticated session required", "")
		return
	}
	if !api.updateBusy.TryLock() {
		writeError(w, 409, "rsh_busy", "One stick at a time", "")
		return
	}
	defer api.updateBusy.Unlock()
	if api.blockManualRollout(w) {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(95 * time.Second))
	invalid := func() { writeError(w, 400, "rsh_package", "Invalid application or target", "") }
	r.Body = http.MaxBytesReader(w, r.Body, rustsimlan.MaxUpdateBytes+8192)
	parts, e := r.MultipartReader()
	if e != nil {
		invalid()
		return
	}
	meta, e := parts.NextPart()
	if e != nil || meta.FormName() != "metadata" {
		invalid()
		return
	}
	b, e := io.ReadAll(io.LimitReader(meta, 2049))
	defer clear(b)
	var req struct {
		ID, Username, Password, Manifest string
		Target                           rustsimbt.UpdateTarget `json:"target"`
	}
	if e != nil || len(b) > 2048 || json.Unmarshal(b, &req) != nil || req.ID == "" {
		invalid()
		return
	}
	file, e := parts.NextPart()
	if e != nil || file.FormName() != "package" {
		invalid()
		return
	}
	pkg, e := io.ReadAll(io.LimitReader(file, rustsimlan.MaxUpdateBytes+1))
	if e != nil || len(pkg) < 76 || len(pkg) > rustsimlan.MaxUpdateBytes || string(pkg[:8]) != "RSHAPP01" {
		invalid()
		return
	}
	if _, e = parts.NextPart(); e != io.EOF {
		invalid()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
	defer cancel()
	receipt, e := api.submitStick(ctx, "upload", caller, req.ID, req.Username, req.Password, pkg, req.Manifest, req.Target)
	if e != nil {
		writeUpdateError(w, ctx, e)
		return
	}
	writeJSON(w, 200, receipt)
}

func writeUpdateError(w http.ResponseWriter, ctx context.Context, err error) {
	code := "rsh_update_failed"
	var stage rustsimlan.UpdateError
	switch {
	case ctx.Err() != nil:
		code = "rsh_update_timeout"
	case errors.As(err, &stage):
		code = "rsh_update_" + string(stage)
	case errors.Is(err, rustsimlan.ErrWrongPackage):
		code = "rsh_update_signature"
	case errors.Is(err, rustsimlan.ErrProtocol):
		code = "rsh_update_receipt"
	}
	writeError(w, 409, code, "Update not confirmed", "")
}
