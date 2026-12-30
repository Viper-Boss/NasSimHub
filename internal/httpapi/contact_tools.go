// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"net/http"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func (api *API) mergeContacts(w http.ResponseWriter, r *http.Request, pair []store.ContactRevision) {
	if _, ok := auth.PrincipalFromContext(r.Context()); !ok || isMobileRequest(r) {
		writeError(w, 403, "permission_denied", "Web account required", "")
		return
	}
	repo, ok := api.repository.(interface {
		MergeContacts(context.Context, []store.ContactRevision) (store.Contact, error)
	})
	if !ok {
		writeError(w, 503, "unavailable", "Contact merge unavailable", "")
		return
	}
	if len(pair) != 2 || pair[0].ID == pair[1].ID {
		writeError(w, 400, "invalid_argument", "Two distinct contacts required", "contacts")
		return
	}
	// nMobile stores links in another file. Do not orphan one, even when a
	// second tab adds it between showing the merge preview and confirming.
	if _, err := api.repository.Contact(r.Context(), pair[1].ID); err != nil {
		api.writeContactError(w, r, "merge contacts", err)
		return
	}
	nknChatPeers.mu.Lock()
	defer nknChatPeers.mu.Unlock()
	notes, err := api.loadNKNChatPeers()
	if err != nil {
		writeError(w, 503, "unavailable", "Cannot verify contact links", "")
		return
	}
	for _, note := range notes {
		if note.ContactID == pair[1].ID {
			writeError(w, 409, "linked_contact", "Keep the contact linked to nMobile or unlink it first", "")
			return
		}
	}
	merged, err := repo.MergeContacts(r.Context(), pair)
	if err != nil {
		api.writeContactError(w, r, "merge contacts", err)
		return
	}
	api.publishDurableChange()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, contactResponse{Contact: merged})
}

func (api *API) dialRules(w http.ResponseWriter, r *http.Request) {
	if _, ok := auth.PrincipalFromContext(r.Context()); !ok || isMobileRequest(r) {
		writeError(w, 403, "permission_denied", "Web account required", "")
		return
	}
	repo, ok := api.repository.(interface {
		DialRules(context.Context, store.DialRulesInput) (store.DialRulesResult, error)
	})
	if !ok {
		writeError(w, 503, "unavailable", "Line rules unavailable", "")
		return
	}
	var req store.DialRulesInput
	if !decodeJSONBodyWithLimit(w, r, &req, 32<<10) {
		return
	}
	data, err := repo.DialRules(r.Context(), req)
	if err != nil {
		api.writeContactError(w, r, "line rules", err)
		return
	}
	if req.Action == "replace" {
		api.publishDurableChange()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, data)
}
