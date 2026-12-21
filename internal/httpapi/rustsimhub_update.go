package httpapi

import (
	"context"
	"encoding/json"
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
	if !api.updateBusy.TryLock() {
		writeError(w, 409, "rsh_busy", "One stick at a time", "")
		return
	}
	defer api.updateBusy.Unlock()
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
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	receipt, e := api.rustTransport.SignedUpdate(ctx, req.ID, req.Username, req.Password, pkg, req.Manifest, req.Target)
	if e != nil {
		writeError(w, 409, "rsh_update_failed", "Update not confirmed", "")
		return
	}
	writeJSON(w, 200, receipt)
}

func (api *API) rustBatchUpgradeStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, 405, "method_not_allowed", "Only GET is supported", "")
		return
	}
	writeJSON(w, 200, rustsimbt.BatchStatus{
		State:        "idle",
		Completed:    []string{},
		DeferredBusy: []string{},
		Pending:      []string{},
	})
}
