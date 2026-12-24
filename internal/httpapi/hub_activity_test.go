// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"github.com/human-agent65535/modemdeck/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHubActivityOnlyReturnsMetadata(t *testing.T) {
	const at = "2026-01-01T00:00:00Z"
	repo := &fakeRepository{calls: []store.Call{{StartedAt: at, Missed: true, LineID: "L", RemoteNumber: "sensitive"}}, messages: []store.Message{{LineID: "L", Direction: "incoming", Timestamp: at, Content: "sensitive", Peer: "sensitive"}, {LineID: "L", Timestamp: "?", Direction: "incoming"}}}
	api := &API{repository: repo}
	w := httptest.NewRecorder()
	api.hubActivity(w, httptest.NewRequest("GET", "/", nil))
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(body, "sensitive") || strings.Count(body, "received") != 1 || !strings.Contains(body, "missed") || repo.messageQuery.Limit != 80 {
		t.Fatal(body)
	}
}
