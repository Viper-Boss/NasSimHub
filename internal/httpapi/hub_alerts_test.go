// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

func TestHubLineFaultUsesReportedStateOnly(t *testing.T) {
	for _, tc := range []struct {
		state, reason, want string
		repairable          bool
	}{
		{"locked", "", "锁定", false},
		{"failed", "sim-missing", "未检测到", false},
		{"failed", "sim-error", "读取异常", false},
		{"failed", "esim-without-profiles", "eSIM", false},
		{"failed", "sim-missing-and-esim-without-profiles", "eSIM", false},
		{"failed", "private-marker", "模组故障", true},
		{"searching", "", "", false},
		{"registered", "sim-missing", "", false},
	} {
		line := store.LineSummary{State: tc.state, FailureReason: tc.reason, PhoneNumber: "private-marker"}
		message, repairable := hubLineFault(line)
		if repairable != tc.repairable || !strings.Contains(message, tc.want) || (tc.want == "" && message != "") || strings.Contains(message, "private-marker") {
			t.Fatalf("unexpected fault classification %q, repair=%v", message, repairable)
		}
	}
}

func TestHubForwardFailuresArePrivateDurableAndDoNotLoop(t *testing.T) {
	now := time.Now()
	api := &API{}
	api.hub.dir = t.TempDir()
	if api.hubForwardFailures(now) != "" {
		t.Fatal("missing journal is not a delivery failure")
	}
	q := &forwardJournal{}
	api.forwardRuntime.journal = q
	add := func(id, state, reason string, age time.Duration) {
		q.Jobs = append(q.Jobs, forwardJob{
			forwardReceipt: forwardReceipt{
				ID: "private-marker-" + id, Target: "private-marker", Reason: reason,
				State: state, Attempts: 1, Created: now.Add(-age).Unix(),
			},
			Title: "private-marker", Body: "private-marker",
		})
	}
	for _, state := range []string{"queued", "sending", "retry", "sent", "dropped"} {
		add(state, state, "", 0)
	}
	add("policy", "cancelled", "changed", 0)
	add("old", "failed", "", 25*time.Hour)
	if api.hubForwardFailures(now) != "" {
		t.Fatal("policy, backup, active or stale receipts warned")
	}
	add("one", "failed", "private-marker", 0)
	add("one", "failed", "private-marker", 0)
	add("two", "unknown", "interrupted", 0)
	add("three", "expired", "ttl", 0)
	add("four", "cancelled", "capacity", 0)
	message := api.hubForwardFailures(now)
	if !strings.Contains(message, "失败 1 · 未确认 1 · 过期 1 · 渠道或队列不可用 1") {
		t.Fatal("wrong receipt aggregation")
	}
	api.hub.event("warning", message)
	api.hub.enqueueNotice(hubOptions{Channel: "fixture"}, []string{message}, now)
	api.hub.journal.Pending[0].Failures++
	if api.hubForwardFailures(now) != "" {
		t.Fatal("duplicate alert or outbox feedback")
	}
	data, err := json.Marshal(api.hub.journal)
	if err != nil || strings.Contains(string(data), "private-marker") {
		t.Fatal("private receipt in operational history")
	}
	other := &API{}
	other.hub.dir = api.hub.dir
	other.hub.load()
	other.forwardRuntime.journal = q
	if other.hubForwardFailures(now) != "" {
		t.Fatal("duplicate after reload")
	}
	q.Jobs[len(q.Jobs)-1].Attempts++
	if other.hubForwardFailures(now) == "" || other.hubForwardFailures(now) != "" {
		t.Fatal("new failed attempt should notify once")
	}
}
