// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/rustsimbt"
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
	return !due && !now.Before(deadline.AddDate(0, 0, -7)), due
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
	switch {
	case strings.Contains(body, "已复机"), strings.Contains(body, "已恢复正常使用"), strings.Contains(body, "已解除停机"):
		return "resumed"
	case strings.Contains(body, "已缴清欠费"), strings.Contains(body, "已结清欠费"):
		return "paid"
	case strings.Contains(body, "已欠费停机"), strings.Contains(body, "已因欠费停机"), strings.Contains(body, "号码已停机"), strings.Contains(body, "手机已停机"), strings.Contains(body, "号码已被停机"):
		return "service"
	case strings.Contains(body, "已欠费"), strings.Contains(body, "处于欠费状态"):
		return "arrears"
	}
	return ""
}

func latestCarrierEvent(line store.LineSummary, messages []store.Message, now time.Time, service bool) string {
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
		kind := carrierEvent(m)
		if kind != "" && (kind == "service" || kind == "resumed") == service {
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
	for i, line := range lines {
		if sub.Err() != nil {
			return
		}
		if line.ID == "" {
			continue
		}
		msgs, err := api.repository.Messages(sub, store.MessageQuery{LineID: line.ID, Limit: 100})
		if err != nil {
			continue
		}
		key := "carrier:" + shortIdentity(line.ID)
		label := fmt.Sprintf("线路 %d 收到运营商", i+1)
		if e := latestCarrierEvent(line, msgs, now, true); e != "" {
			check(key+":service", label+"停机提示，请核对服务状态", e == "service")
		}
		if e := latestCarrierEvent(line, msgs, now, false); e != "" {
			check(key+":arrears", label+"欠费提示，请核对余额", e == "arrears")
		}
	}
}

// Never use a fleet-wide count to clear a single SIM's alarm.
func checkStickSIMs(devices []rustsimbt.DeviceView, check func(string, string, bool)) {
	for i, d := range devices {
		if !d.Online || d.ID == "" {
			continue
		}
		key := "stick-sim:" + shortIdentity(d.ID)
		label := fmt.Sprintf("SIM 节点 %d ", i+1)
		state := d.Diagnostics.SIMState
		if d.Registered || state == "locked" {
			check(key+":locked", label+"卡已锁定，请检查 PIN 或 PUK", !d.Registered)
		}
		if d.Registered || state == "absent" {
			check(key+":absent", label+"未检测到卡", !d.Registered)
		}
	}
}
