// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestKeepDeadlineUsesOnlyExplicitRenewal(t *testing.T) {
	interval := 30
	card := hubSIM{KeepDays: &interval, Renewals: []string{"2026-01-01"}, LastUse: "2026-01-30"}
	for _, tt := range []struct {
		day       string
		soon, due bool
	}{{"2026-01-23", false, false}, {"2026-01-24", true, false}, {"2026-01-31", false, true}} {
		now, _ := time.Parse(time.DateOnly, tt.day)
		if a, b := card.keepDue(now); a != tt.soon || b != tt.due {
			t.Fatal(tt)
		}
	}
	for _, days := range [][]string{nil, {"invalid"}, {"2026-01-01", "2026-01-01"}, {"2026-02-01", "2026-03-01"}} {
		card.Renewals = days
		if card.validRenewals() {
			t.Fatal(days)
		}
	}
}
func TestCarrierNoticesAreCurrentAndLineBound(t *testing.T) {
	now := time.Now().UTC()
	line := store.LineSummary{ID: "a", ICCID: "1"}
	base := store.Message{Peer: "10010", Direction: "incoming", LineID: "a", ICCID: "1", Timestamp: now.Add(-time.Minute).Format(time.RFC3339), Content: "您的号码已欠费停机"}
	if latestCarrierEvent(line, []store.Message{base}, now, true) != "service" {
		t.Fatal("missing service notice")
	}
	for _, change := range []func(*store.Message){
		func(m *store.Message) { m.LineID = "b" }, func(m *store.Message) { m.ICCID = "2" },
		func(m *store.Message) { m.Timestamp = now.Add(-49 * time.Hour).Format(time.RFC3339) },
		func(m *store.Message) { m.Content = "如已欠费停机，请充值" }, func(m *store.Message) { m.Peer = "13100000000" },
		func(m *store.Message) { m.Direction = "outgoing" }, func(m *store.Message) { m.Content = "验证码 11，已欠费" },
	} {
		m := base
		change(&m)
		if latestCarrierEvent(line, []store.Message{m}, now, true) != "" {
			t.Fatalf("unexpected notice: %v", m)
		}
	}
	recovered := base
	recovered.Timestamp = now.Format(time.RFC3339)
	recovered.Content = "号码已复机"
	if latestCarrierEvent(line, []store.Message{recovered, base}, now, true) != "resumed" {
		t.Fatal("stale notice")
	}
}

func TestStickAlertsDoNotMaskAnotherSIM(t *testing.T) {
	views := []rustsimbt.DeviceView{{ID: "one", Online: true}, {ID: "two", Online: true}}
	for i := range views {
		views[i].Diagnostics.SIMState = "locked"
	}
	changes := map[string]bool{}
	record := func(k, _ string, fail bool) { changes[k] = fail }
	checkStickSIMs(views, record)
	if len(changes) != 2 {
		t.Fatal(changes)
	}
	views[0].Online = false
	views[1].Registered = true
	checkStickSIMs(views, record)
	if !changes["stick-sim:"+shortIdentity("one")+":locked"] || changes["stick-sim:"+shortIdentity("two")+":locked"] {
		t.Fatal(changes)
	}
}
func TestCarrierPaymentDoesNotImplyResumption(t *testing.T) {
	now := time.Now()
	msg := store.Message{Peer: "10086", Direction: "incoming", LineID: "id", Timestamp: now.Format(time.RFC3339), Content: "本月套餐已暂停服务"}
	if carrierEvent(msg) != "" {
		t.Fatal("unrelated message")
	}
	msg.Content = "已缴清欠费"
	line := store.LineSummary{ID: "id"}
	if latestCarrierEvent(line, []store.Message{msg}, now, true) != "" || latestCarrierEvent(line, []store.Message{msg}, now, false) != "paid" {
		t.Fatal("payment interpreted as resumption")
	}
}
