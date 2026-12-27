// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"net/http"
)

type libraryStore interface {
	MessageLibrary(context.Context, store.LibraryRequest, store.LibraryBox) (store.LibraryResult, error)
}

func (api *API) messageLibrary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, 405, "method_not_allowed", "POST required", "")
		return
	}
	if _, ok := auth.PrincipalFromContext(r.Context()); !ok || isMobileRequest(r) {
		writeError(w, 403, "permission_denied", "Web account required", "")
		return
	}
	var req store.LibraryRequest
	if !decodeJSONBodyWithLimit(w, r, &req, 2<<20) {
		return
	}
	if req.Query.Line != "" && !api.requireLineAccess(w, r, req.Query.Line) {
		return
	}
	repo, ok := api.repository.(libraryStore)
	if !ok {
		writeError(w, 503, "unavailable", "Message library unavailable", "")
		return
	}
	out, err := repo.MessageLibrary(r.Context(), req, api.settingsSecrets)
	switch {
	case errors.Is(err, store.ErrLibraryInput):
		writeError(w, 400, "invalid_argument", "Invalid message selection or filter", "")
	case errors.Is(err, store.ErrLibraryKey):
		writeError(w, 503, "library_locked", "Encrypted library unavailable", "")
	case err != nil:
		api.writeInternalError(w, r, "message library", err)
	default:
		writeJSON(w, 200, out)
	}
}
