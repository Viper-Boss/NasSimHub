// SPDX-License-Identifier: AGPL-3.0-only
package webpush

import (
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"testing"
	"time"
)

func TestVoicemailPushIsPrivateAndRechecksAccess(t *testing.T) {
	for _, mode := range []string{"deliver", "delete", "revoke", "expired"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			h.subscribe(nil)
			owner := auth.ContextWithPrincipal(t.Context(), auth.Principal{Role: auth.RoleAdmin, UserID: "test", AllowedLineIDs: []string{h.lineID}})
			member := auth.ContextWithPrincipal(t.Context(), auth.Principal{Role: auth.RoleMember, UserID: h.member, AllowedLineIDs: []string{h.lineID}})
			if err := h.repository.ConfigureMailbox(owner, store.Mailbox{Line: h.lineID, Owner: h.member, Days: 2, Enabled: true}); err != nil {
				t.Fatal(err)
			}
			rev, err := h.repository.ActiveMailbox(owner, h.lineID)
			if err != nil || rev == "" {
				t.Fatal(err)
			}
			if err = h.repository.SaveVoiceNote(owner, h.lineID, rev, "test-note", []byte("test-ciphertext")); err != nil {
				t.Fatal(err)
			}
			h.now = h.now.Add(time.Minute)
			if len(h.pending()) != 1 {
				t.Fatal("missing queued message")
			}
			switch mode {
			case "revoke":
				if _, err := h.execSQL("DELETE FROM modemdeck_user_lines WHERE user_id=? AND line_id=?", h.member, h.lineID); err != nil {
					t.Fatal(err)
				}
			case "delete":
				if _, err := h.repository.ReadVoiceNote(member, "test-note", true); err != nil {
					t.Fatal(err)
				}
			case "expired":
				h.now = h.now.Add(72 * time.Hour)
			}
			h.runtime.drain(member)
			h.runtime.drain(member)
			if mode != "deliver" {
				if h.service.count() != 0 {
					t.Fatal("stale delivery")
				}
				return
			}
			if h.service.count() != 1 {
				t.Fatal("notification count")
			}
			got := h.shown(0)
			if got.Kind != "voicemail" || got.From != "" || got.Line != "" || got.Body != "" || got.ID != "" || got.Thread != "" {
				t.Fatal("sensitive content")
			}
		})
	}
}
