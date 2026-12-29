// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type followupStore interface {
	Followups(context.Context, store.FollowupRequest) (store.FollowupResult, error)
}

// POST even for search so a partial number or name stays out of access logs.
func (api *API) followups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := auth.PrincipalFromContext(r.Context()); !ok || isMobileRequest(r) {
		writeError(w, http.StatusForbidden, "permission_denied", "Web account required", "")
		return
	}
	// An explicit zero starts a new schedule. An absent or null revision
	// must not silently request creation against an unchecked detail view.
	var body struct {
		store.FollowupRequest
		Items []struct {
			Kind     string `json:"kind"`
			ID       string `json:"id"`
			Revision *int64 `json:"revision"`
		} `json:"items"`
	}
	if !decodeJSONBodyWithLimit(w, r, &body, 32<<10) {
		return
	}
	req := body.FollowupRequest
	for _, item := range body.Items {
		ref := store.FollowupRef{Kind: item.Kind, ID: item.ID}
		if item.Revision != nil {
			ref.Revision = *item.Revision
		} else if req.Action == "schedule" {
			writeError(w, http.StatusBadRequest, "invalid_argument", "Revision required", "")
			return
		}
		req.Items = append(req.Items, ref)
	}
	repo, ok := api.repository.(followupStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Follow-ups unavailable", "")
		return
	}
	out, err := repo.Followups(r.Context(), req)
	switch {
	case errors.Is(err, store.ErrFollowupInput):
		writeError(w, http.StatusBadRequest, "invalid_argument", "Invalid follow-up request", "")
	case errors.Is(err, store.ErrFollowupChanged):
		writeError(w, http.StatusConflict, "followup_changed", "Selection changed. Refresh and try again.", "")
	case err != nil:
		api.writeInternalError(w, r, "process follow-ups", err)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}
