// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

// A reminder is an owner-defined calendar interval, never an assertion that
// incoming traffic, an unanswered call or an SMS renewed a carrier contract.
func (c hubSIM) validRenewals() bool {
	if len(c.Renewals) > 24 || c.KeepDays != nil && (*c.KeepDays < 1 || *c.KeepDays > 3650 || len(c.Renewals) == 0) {
		return false
	}
	for i, d := range c.Renewals {
		if _, err := time.Parse(time.DateOnly, d); err != nil || i > 0 && d >= c.Renewals[i-1] {
			return false
		}
	}
	return true
}
func (c hubSIM) keepDue(now time.Time) (soon, due bool) {
	if c.KeepDays == nil || !c.validRenewals() {
		return
	}
	start, _ := time.ParseInLocation(time.DateOnly, c.Renewals[0], now.Location())
	deadline := start.AddDate(0, 0, *c.KeepDays)
	if now.Before(start) {
		return
	}
	due = !now.Before(deadline)
	// Keep the warning active through the deadline so it never emits a false recovery.
	return !now.Before(deadline.AddDate(0, 0, -7)), due
}

// Only recognize explicit current-state notices. A hypothetical suspension,
// historical notice, negative balance or unknown sender is not proof of a lock.
func carrierEvent(m store.Message) string {
	if m.Direction != "incoming" || !hubProvider.MatchString(m.Peer) {
		return ""
	}
	body := strings.Join(strings.Fields(m.Content), "")
	for _, s := range []string{"验证码", "退订", "http", "如未", "如果", "如已", "若已", "可能", "即将", "将于", "已取消", "避免", "谨防", "请勿", "曾经"} {
		if strings.Contains(body, s) {
			return ""
		}
	}
	for _, s := range []string{"已复机", "已恢复正常使用", "已解除停机", "已缴清欠费", "已结清欠费"} {
		if strings.Contains(body, s) {
			return "clear"
		}
	}
	for _, s := range []string{"已欠费停机", "已被停机", "已停机", "已暂停服务", "已因欠费停机"} {
		if strings.Contains(body, s) {
			return "service"
		}
	}
	for _, s := range []string{"目前已欠费", "当前已欠费", "已欠费", "处于欠费状态"} {
		if strings.Contains(body, s) {
			return "arrears"
		}
	}
	return ""
}

func latestCarrierEvent(line store.LineSummary, messages []store.Message, now time.Time) string {
	var last time.Time
	event := ""
	for _, m := range messages {
		if m.LineID != line.ID || m.ICCID != "" && line.ICCID != "" && m.ICCID != line.ICCID {
			continue
		}
		stamp, err := time.Parse(time.RFC3339, m.Timestamp)
		if err != nil || !stamp.After(last) || stamp.After(now) || now.Sub(stamp) > 48*time.Hour {
			continue
		}
		if kind := carrierEvent(m); kind != "" {
			last, event = stamp, kind
		}
	}
	return event
}

func (api *API) checkCarrierEvents(ctx context.Context, lines []store.LineSummary, now time.Time, check func(string, string, bool)) {
	if api.repository == nil || len(lines) == 0 {
		return
	}
	sub, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// One bounded read per sample, independent of fleet size. Lack of a
	// message must not be reported as a recovery.
	msgs, err := api.repository.Messages(sub, store.MessageQuery{Limit: 100})
	if err != nil {
		return
	}
	for i, line := range lines {
		if line.ID == "" {
			continue
		}
		event := latestCarrierEvent(line, msgs, now)
		if event == "" {
			continue
		}
		key := "carrier:" + shortIdentity(line.ID)
		label := fmt.Sprintf("线路 %d 收到运营商", i+1)
		if event == "service" || event == "clear" {
			check(key+":service", label+"停机提示，请核对服务状态", event == "service")
		}
		if event == "arrears" || event == "clear" {
			check(key+":arrears", label+"欠费提示，请核对余额", event == "arrears")
		}
	}
}
