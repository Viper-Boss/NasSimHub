// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"net/http"
	"slices"
	"time"
)

type familyMailboxStore interface {
	Mailboxes(context.Context) ([]store.Mailbox, error)
	ConfigureMailbox(context.Context, store.Mailbox) error
	ActiveMailbox(context.Context, string) (string, error)
	SaveVoiceNote(context.Context, string, string, string, []byte) error
	ReadVoiceNote(context.Context, string, bool) ([]byte, error)
	VoiceNotes(context.Context) ([]store.VoiceNote, error)
	Users(context.Context) ([]store.User, error)
}

func (api *API) voicemail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || isMobileRequest(r) {
		writeError(w, 403, "permission_denied", "Web login required", "")
		return
	}
	repo, ok := api.repository.(familyMailboxStore)
	if !ok || api.settingsSecrets == nil {
		writeError(w, 503, "not_ready", "Mailbox unavailable", "")
		return
	}
	var req struct {
		Action  string        `json:"action"`
		ID      string        `json:"id"`
		Mailbox store.Mailbox `json:"mailbox"`
	}
	if !decodeJSONBodyWithLimit(w, r, &req, 4096) {
		return
	}
	ctx := r.Context()
	switch req.Action {
	case "save":
		if !p.IsAdmin() || !slices.Contains(p.AllowedLineIDs, req.Mailbox.Line) {
			writeError(w, 403, "permission_denied", "Line administrator required", "")
			return
		}
		if err := repo.ConfigureMailbox(ctx, req.Mailbox); err != nil {
			writeError(w, 409, "mailbox_changed", "Check revision and recipient line access", "")
			return
		}
		api.publishDurableChange()
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "listen", "delete":
		encrypted, err := repo.ReadVoiceNote(ctx, req.ID, req.Action == "delete")
		if err != nil {
			writeError(w, 404, "not_found", "Message unavailable", "")
			return
		}
		if req.Action == "delete" {
			api.publishDurableChange()
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		var e hubEnvelope
		if json.Unmarshal(encrypted, &e) != nil {
			writeError(w, 409, "unreadable", "Audio unavailable", "")
			return
		}
		wav, err := api.settingsSecrets.Open(e.Nonce, e.Payload, []byte("member-voice/v1/"+req.ID))
		if err != nil {
			writeError(w, 409, "unreadable", "Audio unavailable", "")
			return
		}
		writeJSON(w, 200, map[string]any{"wav": wav})
	case "list":
		notes, err := repo.VoiceNotes(ctx)
		if err != nil {
			api.writeInternalError(w, r, "mailbox", err)
			return
		}
		result := map[string]any{"notes": notes}
		if p.IsAdmin() {
			boxes, err := repo.Mailboxes(ctx)
			if err != nil {
				api.writeInternalError(w, r, "mailbox settings", err)
				return
			}
			users, err := repo.Users(ctx)
			if err != nil {
				api.writeInternalError(w, r, "mailbox recipients", err)
				return
			}
			var people []map[string]any
			for _, u := range users {
				if !u.Enabled {
					continue
				}
				var lines []string
				for _, line := range u.LineIDs {
					if slices.Contains(p.AllowedLineIDs, line) {
						lines = append(lines, line)
					}
				}
				if len(lines) > 0 {
					people = append(people, map[string]any{"id": u.ID, "name": u.Username, "lines": lines})
				}
			}
			api.hub.mu.Lock()
			ready := api.hub.options.Mailbox && len(api.hub.customGreeting) > 0
			api.hub.mu.Unlock()
			result["ready"] = ready
			result["boxes"] = boxes
			result["people"] = people
		}
		writeJSON(w, 200, result)
	default:
		writeError(w, 400, "invalid_argument", "Unknown action", "")
	}
}

// A delegated message is never copied to the admin inbox or an external
// transcription service. The same revision must still be active at commit.
func (api *API) deliverFamilyNote(ctx context.Context, line, rev string, wav []byte) error {
	repo, ok := api.repository.(familyMailboxStore)
	if !ok || api.settingsSecrets == nil {
		return errVoice
	}
	id := rand.Text()
	nonce, payload, err := api.settingsSecrets.Seal(wav, []byte("member-voice/v1/"+id))
	if err != nil {
		return err
	}
	envelope, err := json.Marshal(hubEnvelope{nonce, payload})
	if err != nil {
		return err
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := repo.SaveVoiceNote(save, line, rev, id, envelope); err != nil {
		return err
	}
	api.publishDurableChange()
	return nil
}
