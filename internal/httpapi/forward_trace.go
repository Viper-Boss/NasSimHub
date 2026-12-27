// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/messageevents"
	"github.com/human-agent65535/modemdeck/internal/smsclass"
)

// The UI and the worker use the same matcher. The sample endpoint never
// queues an event, probes a provider or evaluates an interactive OTP gate.
func (r forwardRule) explain(m messageevents.IncomingSMS, category smsclass.Category, lower string) string {
	switch {
	case !r.Enabled:
		return "disabled"
	case r.LineID != "" && m.LineID != r.LineID:
		return "line"
	case r.Sender != "" && !strings.EqualFold(strings.TrimSpace(r.Sender), strings.TrimSpace(m.Peer)):
		return "sender"
	case r.Category != "" && r.Category != category:
		return "category"
	case !strings.Contains(lower, strings.ToLower(strings.TrimSpace(r.Keyword))):
		return "keyword"
	}
	return "match"
}

type ruleTrace struct {
	Rule     int    `json:"rule"`
	Decision string `json:"decision"`
	Repeated bool   `json:"repeated,omitempty"`
}
type forwardSample struct {
	forwardPlan
	Checks    []ruleTrace `json:"checks"`
	Ownership string      `json:"ownership"`
	Paused    bool        `json:"paused"`
	Repeated  bool        `json:"repeated"`
}

// Expose only a boolean for identical destinations, never URLs or secrets.
// Two distinct credentials could still reach the same user; do not infer
// delivery to an external device from a simulated match.
func sameDestination(settings homeSIMForwarderSettings, a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	x, ok := forwardChannel(settings, a)
	if !ok {
		return false
	}
	y, ok := forwardChannel(settings, b)
	return ok && x.Type == y.Type && x.Config == y.Config && x.Config != (homeSIMForwarderConfig{})
}
func (api *API) sampleForward(ctx context.Context, p forwardPolicy, settings homeSIMForwarderSettings, m messageevents.IncomingSMS) forwardSample {
	out := forwardSample{forwardPlan: p.route(settings, m), Checks: []ruleTrace{}, Ownership: "unspecified"}
	body := strings.ToLower(m.Content)
	for index, rule := range p.Rules {
		decision := rule.explain(m, out.Category, body)
		item := ruleTrace{Rule: index + 1, Decision: decision}
		if decision == "match" && out.Rule != index+1 {
			item.Decision = "shadowed"
			for _, target := range out.Targets {
				if sameDestination(settings, target, rule.Target) {
					item.Repeated = true
				}
			}
		}
		out.Checks = append(out.Checks, item)
	}
	for i, target := range out.Targets {
		for _, other := range append(append([]string{}, out.Targets[:i]...), out.Backup) {
			if sameDestination(settings, target, other) {
				out.Repeated = true
			}
		}
	}
	if m.LineID != "" && api.repository != nil {
		out.Ownership = "unknown"
		if lines, err := api.repository.Lines(ctx); err == nil {
			for _, line := range lines {
				if line.ID != m.LineID || line.EndpointID == "" {
					continue
				}
				out.Ownership = "nas"
				if api.rustTransport != nil && !api.rustTransport.AllowForward(line.EndpointID) {
					out.Ownership = "node_gated"
				}
				break
			}
		}
		out.Paused = api.pausedForLine(m.LineID, false, time.Now())
	}
	return out
}

// Inactive installations should not rewrite the entire encrypted forward
// journal for every SMS. Mark only the exact, newly ingested message.
// This describes rule-based channels, not separate push subscriptions.
func (api *API) noForwardChannel(m messageevents.IncomingSMS) {
	repo, ok := api.repository.(interface {
		MarkNoForwardChannel(context.Context, int64, string) error
	})
	id, err := strconv.ParseInt(m.MessageID, 10, 64)
	if !ok || err != nil || id < 1 {
		return
	}
	if q := api.forwardRuntime.journal; q != nil {
		key := forwardEventKey(m)
		for _, seen := range q.Seen {
			if seen == key {
				return
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
	defer cancel()
	_ = repo.MarkNoForwardChannel(ctx, id, m.LineID)
}

type attemptTrace struct {
	Started  int64  `json:"started"`
	Finished int64  `json:"finished,omitempty"`
	Number   int    `json:"number"`
	Channel  string `json:"channel"`
	Backup   bool   `json:"backup"`
	Result   string `json:"result"`
	Reason   string `json:"reason,omitempty"`
	Next     int64  `json:"next,omitempty"`
}

func (j *forwardJob) traceClaim(kind string) {
	if !forwarderTypes[kind] {
		kind = "other"
	}
	// Keep trace size bounded even if the user has manually retried.
	n := len(j.Trace)
	first := max(0, n-11)
	j.Trace = append(append([]attemptTrace{}, j.Trace[first:]...), attemptTrace{
		Started: time.Now().UnixMilli(), Channel: kind, Number: j.Attempts, Backup: j.BackupUsed, Result: "sending",
	})
}
func (j *forwardJob) traceResult() {
	if len(j.Trace) == 0 {
		return
	}
	last := &j.Trace[len(j.Trace)-1]
	if last.Result != "sending" {
		return
	}
	last.Finished = time.Now().UnixMilli()
	last.Result = j.State
	last.Reason = j.Reason
	last.Next = j.Next
	if last.Result == "sent" {
		last.Result = "accepted"
	}
	if last.Result == "queued" {
		last.Result = "fallback"
	}
}
