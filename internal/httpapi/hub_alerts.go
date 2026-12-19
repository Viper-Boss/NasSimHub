// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"fmt"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

// Only known ModemManager states justify a local SIM alert. Never echo
// untrusted reasons, infer absence from redacted IDs or restart a locked SIM.
func hubLineFault(line store.LineSummary) (description string, repairable bool) {
	if strings.EqualFold(line.State, "locked") {
		return "SIM 卡已锁定，请检查解锁状态", false
	}
	if !strings.EqualFold(line.State, "failed") {
		return "", false
	}
	switch strings.ToLower(line.FailureReason) {
	case "sim-missing":
		return "未检测到 SIM 卡", false
	case "sim-error":
		return "SIM 卡读取异常", false
	case "esim-without-profiles", "sim-missing-and-esim-without-profiles":
		return "缺少可用的 SIM 或 eSIM 配置", false
	}
	return "模组故障", true
}

// Inspect only the active SMS worker's receipts. Operational notices go
// through a separate outbox, so their delivery errors cannot feed this loop.
// No delivery, journal pruning, file I/O or hub lock while holding the SMS lock.
func (api *API) hubForwardFailures(now time.Time) string {
	api.homeSIMForwarderMu.Lock()
	q := api.forwardRuntime.journal
	if q == nil {
		api.homeSIMForwarderMu.Unlock()
		return ""
	}
	receipts := make([]forwardReceipt, 0, len(q.Jobs))
	for i := range q.Jobs {
		receipts = append(receipts, q.Jobs[i].forwardReceipt)
	}
	api.homeSIMForwarderMu.Unlock()

	h := &api.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := make(map[string]bool)
	var failed, unknown, expired, blocked int
	for _, r := range receipts {
		if r.ID == "" || r.Created > now.Unix() || r.Created < now.Add(-24*time.Hour).Unix() {
			continue
		}
		var counter *int
		switch r.State {
		case "failed":
			counter = &failed
		case "unknown":
			counter = &unknown
		case "expired":
			counter = &expired
		case "cancelled":
			if r.Reason != "capacity" && r.Reason != "unavailable" {
				continue
			}
			counter = &blocked
		default:
			// Drop rules, retries, live sends and backup handoffs are not failures.
			continue
		}
		// Manual retries increment Attempts on a fresh claim. The persisted
		// dedupe set is bounded by the queue's retained terminal history.
		key := shortIdentity(fmt.Sprintf("receipt:%s:%d:%d", r.ID, r.Created, r.Attempts))
		if !seen[key] && !h.journal.ForwardSeen[key] {
			(*counter)++
		}
		seen[key] = true
	}
	h.journal.ForwardSeen = seen
	if failed+unknown+expired+blocked == 0 {
		return ""
	}
	return fmt.Sprintf("NAS 短信转发回执 · 失败 %d · 未确认 %d · 过期 %d · 渠道或队列不可用 %d。未确认时请先核实送达情况。", failed, unknown, expired, blocked)
}
