// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/store"
	"net/http"
	"time"
)

type activityItem struct {
	At     int64  `json:"at"`
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Line   string `json:"line"`
}

// Read existing scoped collections. No event copies are stored, and a read
// cannot mark an SMS or a missed call read. No body or peer enters the result.
func (api *API) hubActivity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	rows := []activityItem{}
	add := func(stamp, kind, action, line string) {
		t, err := time.Parse(time.RFC3339, stamp)
		if err == nil && line != "" && canAccessLine(ctx, line) {
			rows = append(rows, activityItem{t.UnixMilli(), kind, action, line})
		}
	}
	if api.repository == nil {
		writeError(w, 503, "unavailable", "Activity unavailable", "")
		return
	}
	calls, e1 := api.repository.Calls(auth.ForPermission(ctx, auth.Calls), store.CallQuery{Kind: store.CallKindAll, Limit: 80})
	for _, c := range calls {
		action := "outgoing"
		if c.Missed {
			action = "missed"
		} else if c.Direction == "incoming" {
			action = "incoming"
		} else if c.Direction != "outgoing" {
			continue
		}
		add(c.StartedAt, "calls", action, c.LineID)
	}
	messages, e2 := api.repository.Messages(auth.ForPermission(ctx, auth.SMS), store.MessageQuery{Limit: 80})
	for _, m := range messages {
		switch m.Direction {
		case "incoming":
			add(m.Timestamp, "sms", "received", m.LineID)
		case "outgoing":
			action := "outbox"
			if m.DeliveryStatus == "failed" {
				action = "failed"
			}
			add(m.Timestamp, "sms", action, m.LineID)
		}
	}
	writeJSON(w, 200, map[string]any{"items": rows, "partial": e1 != nil || e2 != nil})
}
