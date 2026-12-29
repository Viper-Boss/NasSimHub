// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/secretbox"
	"github.com/human-agent65535/modemdeck/internal/store"
	"testing"
	"time"
)

func TestFamilyVoicemailPrivacyRetention(t *testing.T) {
	h, _, alice, bob, _, _ := advCrossUserHarness(t)
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	h.api.settingsSecrets = box
	h.exec("INSERT OR IGNORE INTO modemdeck_user_lines(user_id,line_id) VALUES(?,?)", h.adminID, advLineAlpha)
	admin := h.admin()
	const path = "/api/v1/voicemail"
	post := func(client *advClient, action string, x any, status int) []byte {
		t.Helper()
		m := map[string]any{"action": action}
		if action == "save" {
			m["mailbox"] = x
		} else if x != nil {
			m["id"] = x
		}
		body, _ := json.Marshal(m)
		res := client.send("POST", path, string(body))
		if res.Code != status {
			t.Fatalf("%s got %d, want %d: %s", action, res.Code, status, res.Body)
		}
		return res.Body.Bytes()
	}
	cfg := store.Mailbox{Line: advLineAlpha, Owner: h.bob.ID, Enabled: true, Days: 3}
	post(alice, "save", cfg, 403)
	post(admin, "save", cfg, 409)
	cfg.Owner = h.alice.ID
	post(admin, "save", cfg, 200)
	post(admin, "save", cfg, 409)
	ctx := t.Context()
	revision, err := h.store.ActiveMailbox(ctx, cfg.Line)
	if err != nil || revision == "" {
		t.Fatalf("missing mailbox %v", err)
	}
	wav := hubWave(16000, bytes.Repeat([]byte{29, 33}, 16000))
	save := func() string {
		t.Helper()
		if err := h.api.deliverFamilyNote(ctx, cfg.Line, revision, wav); err != nil {
			t.Fatal(err)
		}
		var resp struct {
			Notes []store.VoiceNote `json:"notes"`
		}
		if json.Unmarshal(post(alice, "list", nil, 200), &resp) != nil || len(resp.Notes) != 1 || resp.Notes[0].Expires-resp.Notes[0].Created != 3*86400000 {
			t.Fatal("listing")
		}
		return resp.Notes[0].ID
	}
	id := save()
	var data []byte
	if err := h.db.QueryRow("SELECT samples FROM sip_voicemail WHERE id=?", id).Scan(&data); err != nil || bytes.Contains(data, wav[0:60]) {
		t.Fatal("audio at rest")
	}
	// A second member even with exactly the same line cannot read this message.
	h.exec("INSERT OR IGNORE INTO modemdeck_user_lines(user_id,line_id) VALUES(?,?)", h.bob.ID, advLineAlpha)
	post(bob, "listen", id, 404)
	post(bob, "delete", id, 404)
	post(admin, "listen", id, 404)
	if bytes.Contains(post(bob, "list", nil, 200), []byte(id)) {
		t.Fatal("mail leaked")
	}
	for _, c := range []*advClient{alice, bob, admin} {
		res := c.send("POST", "/api/v1/daily", `{"action":"notices"}`)
		if res.Code != 200 || bytes.Contains(res.Body.Bytes(), []byte(id)) != (c == alice) {
			t.Fatal("unexpected notice scope")
		}
	}
	var listen struct {
		Wav []byte `json:"wav"`
	}
	if json.Unmarshal(post(alice, "listen", id, 200), &listen) != nil || !bytes.Equal(listen.Wav, wav) {
		t.Fatal("playback mismatch")
	}
	post(alice, "delete", id, 200)
	post(alice, "listen", id, 404)
	id = save()
	cfg.Revision = revision
	cfg.Owner = h.bob.ID
	post(admin, "save", cfg, 200)
	if err := h.api.deliverFamilyNote(ctx, cfg.Line, revision, wav); !errors.Is(err, store.ErrMailboxChanged) {
		t.Fatal("stale recipient")
	}
	post(bob, "listen", id, 404)
	post(alice, "listen", id, 200)
	h.exec("DELETE FROM modemdeck_user_lines WHERE user_id=? AND line_id=?", h.alice.ID, cfg.Line)
	post(alice, "listen", id, 404)
	if err := h.store.ExpireVoiceNotes(ctx, time.Now().Add(4*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.QueryRow("SELECT (SELECT count(*) FROM sip_voicemail)+(SELECT count(*) FROM modemdeck_notification_events WHERE event_type='sip_voicemail')").Scan(&n); err != nil || n != 0 {
		t.Fatal("cleanup incomplete")
	}
}
