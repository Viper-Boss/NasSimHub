// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/communication"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type queryFixture struct {
	advCommunications
	line    store.LineSummary
	unknown bool
}

func (q *queryFixture) Status(context.Context) (communication.Status, error) {
	return communication.Status{Connected: true, Lines: []store.LineSummary{q.line}}, nil
}
func (q *queryFixture) SendMessage(ctx context.Context, in communication.SendMessageInput) (store.Message, error) {
	msg, err := q.advCommunications.SendMessage(ctx, in)
	if q.unknown {
		return msg, errors.New("response lost")
	}
	return msg, err
}
func TestCarrierQueryBoundAndThrottled(t *testing.T) {
	h, _, _, _ := airsimHarness(t)
	q := &queryFixture{line: store.LineSummary{ID: advLineAlpha, ICCID: "rsh:example:5", State: "registered", Operator: "中国联通", Capabilities: store.LineCapabilities{SendMessage: true}}}
	a := h.api
	a.communications = q
	a.contactBackupDirectory = filepath.Join(t.TempDir(), "contacts", "backup")
	a.hub.ready = true
	a.hub.options = hubDefaults()
	now := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	ctx := context.Background()
	a.dispatchCarrierQuery(ctx, now)
	if len(q.sends) > 0 {
		t.Fatal("not opt in")
	}
	admin := auth.Principal{UserID: h.adminID, Role: auth.RoleAdmin, AllowedLineIDs: []string{advLineAlpha}}
	_, bind := carrierLine(q.line)
	call := func(user auth.Principal, rev int, enabled bool, query, binding string) int {
		b, _ := json.Marshal(map[string]any{"enabled": enabled, "binding": binding, "revision": rev, "query": query, "days": 1})
		req := newHomeSIMJSONRequest("PUT", "/api/v1/settings/hub/carrier-query?line="+advLineAlpha, bytes.NewReader(b))
		w := httptest.NewRecorder()
		a.carrierQuery(w, req.WithContext(auth.ContextWithPrincipal(ctx, user)))
		return w.Code
	}
	if call(auth.Principal{}, 0, true, "usage", bind) != 403 || call(admin, 0, true, "usage", "stale") != 409 || call(admin, 0, true, "custom", bind) != 400 || call(admin, 0, true, "usage", bind) != 200 {
		t.Fatal("opt in checks")
	}
	q.line.ICCID = "rsh:example:6"
	a.dispatchCarrierQuery(ctx, now)
	q.line.ICCID = "rsh:example:5"
	q.line.Roaming = true
	a.dispatchCarrierQuery(ctx, now)
	q.line.Roaming = false
	a.dispatchCarrierQuery(ctx, now.Add(-4*time.Hour))
	if len(q.sends) != 0 {
		t.Fatal("wrong SIM, roaming or night")
	}
	q.unknown = true
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { a.dispatchCarrierQuery(ctx, now) })
	}
	wg.Wait()
	if len(q.sends) != 1 || q.sends[0].Number != "10010" || q.sends[0].Text != "CXTCYL" || q.sends[0].LineID != advLineAlpha {
		t.Fatal(q.sends)
	}
	a.dispatchCarrierQuery(ctx, now.Add(24*time.Hour))
	if len(q.sends) != 1 {
		t.Fatal("unknown result must pause even the next cycle")
	}
	if call(admin, 2, false, "", "") != 200 || call(admin, 3, true, "balance", bind) != 200 {
		t.Fatal("toggle")
	}
	a.dispatchCarrierQuery(ctx, now.Add(time.Minute))
	if len(q.sends) != 1 {
		t.Fatal("uncertain send replayed")
	}
	q.unknown = false
	a.dispatchCarrierQuery(ctx, now.Add(24*time.Hour))
	if len(q.sends) != 2 || q.sends[1].Text != "CXYE" {
		t.Fatal(q.sends)
	}
	if call(admin, 5, false, "", "") != 200 {
		t.Fatal("disable")
	}
	a.dispatchCarrierQuery(ctx, now.Add(48*time.Hour))
	if len(q.sends) != 2 {
		t.Fatal("disabled")
	}
}

func TestCarrierQueryRejectsUnknownNetwork(t *testing.T) {
	for _, op := range []string{"", "10086", "other", "中国移动-测试", "virtual"} {
		if menuForOperator(op).Number != "" {
			t.Fatal(op)
		}
	}
	for op, num := range map[string]string{"China Mobile": "10086", "46001": "10010", "中国电信": "10001"} {
		if menuForOperator(op).Number != num {
			t.Fatal(op)
		}
	}
}
