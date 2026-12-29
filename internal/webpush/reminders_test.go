// SPDX-License-Identifier: AGPL-3.0-only
package webpush

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func scheduleTask(t *testing.T, h *harness) (context.Context, store.FollowupRef) {
	t.Helper()
	// No subscription when the source arrives. It must never become an SMS replay.
	m := h.receive("scheduled")
	ctx := auth.ContextWithPrincipal(t.Context(), auth.Principal{UserID: h.member, Role: auth.RoleMember, AllowedLineIDs: []string{h.lineID}})
	ref := store.FollowupRef{Kind: "message", ID: strconv.FormatInt(m.ID, 10)}
	_, err := h.repository.Followups(ctx, store.FollowupRequest{Action: "schedule", DueMS: h.now.Add(time.Minute).UnixMilli(), Items: []store.FollowupRef{ref}})
	if err != nil {
		t.Fatal(err)
	}
	ref.Revision = 1
	h.subscribe(nil)
	return ctx, ref
}

func TestReminderGrantRevokedWhileWaiting(t *testing.T) {
	h := newHarness(t)
	ctx, _ := scheduleTask(t, h)
	h.now = h.now.Add(2 * time.Minute)
	if err := h.repository.QueueDueReminders(ctx, h.now); err != nil {
		t.Fatal(err)
	}
	wait := h.pending()
	if len(wait) != 1 || !wait[0].Eligible {
		t.Fatal("missing delivery")
	}
	if _, err := h.execSQL("DELETE FROM modemdeck_user_lines WHERE user_id=? AND line_id=?", h.member, h.lineID); err != nil {
		t.Fatal(err)
	}
	h.runtime.deliver(ctx, wait[0])
	if h.service.count() != 0 || len(h.pending()) != 0 {
		t.Fatal("stale grant")
	}
}

func TestReminderRestartRetryPrivacy(t *testing.T) {
	h := newHarness(t)
	ctx, _ := scheduleTask(t, h)
	h.runtime.drain(ctx)
	if h.service.count() != 0 {
		t.Fatal("early notification")
	}
	h.now = h.now.Add(2 * time.Minute)
	h.service.err = errors.New("offline")
	h.newRuntime().drain(ctx)
	if h.service.count() != 1 {
		t.Fatal("expected one delivery attempt")
	}
	h.service.err = nil
	h.now = h.now.Add(time.Minute)
	h.newRuntime().drain(ctx)
	h.runtime.drain(ctx)
	if h.service.count() != 2 {
		t.Fatal("unexpected retry or duplicate")
	}
	shown := h.shown(1)
	if shown.Kind != "reminder" || shown.From != "" || shown.Line != "" || shown.Body != "" || shown.ID != "" || shown.Thread != "" || shown.Tag == "" {
		t.Fatal("reminder must be generic")
	}
}

func TestReminderCancellationAndExpiry(t *testing.T) {
	for _, action := range []string{"done", "later", "expired"} {
		t.Run(action, func(t *testing.T) {
			h := newHarness(t)
			ctx, ref := scheduleTask(t, h)
			h.now = h.now.Add(2 * time.Minute)
			if action == "expired" {
				h.now = h.now.Add(25 * time.Hour)
			} else {
				if err := h.repository.QueueDueReminders(ctx, h.now); err != nil {
					t.Fatal(err)
				}
				pending := h.pending()
				if len(pending) != 1 {
					t.Fatal("expected pending delivery")
				}
				req := store.FollowupRequest{Action: action, Items: []store.FollowupRef{ref}}
				if action == "later" {
					req.DueMS = h.now.Add(time.Minute).UnixMilli()
				}
				if _, err := h.repository.Followups(ctx, req); err != nil {
					t.Fatal(err)
				}
				h.runtime.deliver(ctx, pending[0])
			}
			h.runtime.drain(ctx)
			if h.service.count() != 0 {
				t.Fatal("stale reminder")
			}
			if action == "later" {
				h.now = h.now.Add(2 * time.Minute)
				h.runtime.drain(ctx)
				if h.service.count() != 1 {
					t.Fatal("reschedule lost")
				}
			}
		})
	}
}

func TestResolvedFailureSuppressesReminder(t *testing.T) {
	for _, queued := range []bool{false, true} {
		h := newHarness(t)
		ctx, ref := scheduleTask(t, h)
		if _, err := h.execSQL("UPDATE sms SET type=2,delivery_status='failed' WHERE id=?", ref.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.execSQL("UPDATE communication_followups SET kind='failed' WHERE sms_id=?", ref.ID); err != nil {
			t.Fatal(err)
		}
		h.now = h.now.Add(2 * time.Minute)
		if queued {
			if err := h.repository.QueueDueReminders(ctx, h.now); err != nil {
				t.Fatal(err)
			}
			if len(h.pending()) != 1 {
				t.Fatal("failed SMS reminder not queued")
			}
		}
		if _, err := h.execSQL("UPDATE sms SET delivery_status='delivered' WHERE id=?", ref.ID); err != nil {
			t.Fatal(err)
		}
		h.runtime.drain(ctx)
		if h.service.count() != 0 {
			t.Fatal("delivered SMS must not cause a failure reminder")
		}
	}
}
