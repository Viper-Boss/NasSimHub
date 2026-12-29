// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/human-agent65535/modemdeck/internal/store"
)

type callerMark struct {
	Number string `json:"number"`
	Kind   string `json:"kind"`
}

type screeningRules struct {
	Directory    []string     `json:"directory"`
	Marks        []callerMark `json:"marks"`
	RejectLocal  bool         `json:"rejectLocal"`
	Lookup       bool         `json:"lookup"`
	RejectRemote bool         `json:"rejectRemote"`
}

func spamLabel(kind string) string {
	switch kind {
	case "marketing":
		return "推销"
	case "fraud":
		return "疑似诈骗"
	case "spam":
		return "骚扰"
	}
	return ""
}

func (s screeningRules) valid() bool {
	if len(s.Directory) > 5000 || len(s.Marks) > 500 || s.RejectRemote && !s.Lookup {
		return false
	}
	seen := map[string]bool{}
	for _, p := range s.Directory {
		if !homeSIMPhone.MatchString(p) || seen[hubPhone(p)] {
			return false
		}
		seen[hubPhone(p)] = true
	}
	clear(seen)
	for _, m := range s.Marks {
		if !homeSIMPhone.MatchString(m.Number) || seen[hubPhone(m.Number)] || spamLabel(m.Kind) == "" {
			return false
		}
		seen[hubPhone(m.Number)] = true
	}
	return true
}

func spamProvider() string {
	s := strings.TrimSpace(os.Getenv("NASSIMHUB_SPAM_URL"))
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return ""
	}
	if u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback() {
		return s
	}
	return ""
}

// The gateway never sends the caller ID itself. A digest is still linkable
// and can be enumerated, so a configured endpoint alone is not consent.
func lookupCaller(ctx context.Context, number string) string {
	digest := sha256.Sum256([]byte(number))
	body, _ := json.Marshal(map[string]string{"sha256": hex.EncodeToString(digest[:])})
	ctx, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
	defer cancel()
	b, err := hubPostTo(ctx, spamProvider(), os.Getenv("NASSIMHUB_SPAM_KEY"), "", "application/json", body, 1024)
	var reply struct {
		Kind string `json:"kind"`
	}
	if err != nil || json.Unmarshal(b, &reply) != nil || reply.Kind != "clean" && spamLabel(reply.Kind) == "" {
		return "failed"
	}
	return reply.Kind
}

func ringCandidate(c store.Call) bool {
	return c.ID != "" && c.Phase == "ringing" && c.Direction == "incoming" && !c.Multiparty
}

// Local exceptions always win, including after a delayed provider reply.
func callerRisk(v hubOptions, c store.Call, remote string) (reason string, reject bool) {
	if !ringCandidate(c) || hubMatch(v.VIP, c.RemoteNumber) {
		return "", false
	}
	if v.Filter && hubMatch(v.Deny, c.RemoteNumber) {
		return "手动拒接名单", true
	}
	n := hubPhone(c.RemoteNumber)
	for _, m := range v.Screening.Marks {
		if hubPhone(m.Number) == n {
			return "人工标记 · " + spamLabel(m.Kind), v.Screening.RejectLocal
		}
	}
	if hubMatch(v.Screening.Directory, n) {
		return "本地骚扰号码库", v.Screening.RejectLocal
	}
	if mayQueryCaller(v, c) && spamLabel(remote) != "" {
		return "第三方识别 · " + spamLabel(remote), v.Screening.RejectRemote
	}
	return "", false
}

func mayQueryCaller(v hubOptions, c store.Call) bool {
	n := hubPhone(c.RemoteNumber)
	return v.Screening.Lookup && ringCandidate(c) && c.ContactID == "" && c.ContactName == "" &&
		!hubMatch(v.VIP, n) && !hubMatch(v.Deny, n) && len(n) >= 7 && homeSIMPhone.MatchString(n)
}

// One bounded lookup per ringing call. No lookup can stall the other lines,
// repeat on each poll, or outlive the number it was issued for.
type callerCheck struct {
	number  string
	pending chan string
	cancel  context.CancelFunc
	result  string
	logged  string
}

func (x *callerCheck) reset() {
	if x.cancel != nil {
		x.cancel()
	}
	*x = callerCheck{}
}
func (api *API) screen(ctx context.Context, x *callerCheck, v hubOptions, c store.Call) string {
	h := &api.hub
	n := hubPhone(c.RemoteNumber)
	local, _ := callerRisk(v, c, "")
	query := local == "" && mayQueryCaller(v, c)
	if x.number != n || !query && x.pending != nil {
		x.reset()
		x.number = n
	}
	if query && x.pending == nil {
		lookup, cancel := context.WithCancel(ctx)
		x.cancel = cancel
		out := make(chan string, 1)
		x.pending = out
		go func() {
			task, done, ok := api.startAI(lookup, v.approvedBy)
			if !ok {
				return
			}
			defer done()
			live := h.config()
			if reason, _ := callerRisk(live, c, ""); reason == "" && mayQueryCaller(live, c) && api.callAuthorized(task, v.approvedBy, c.LineID) {
				result := lookupCaller(task, n)
				if task.Err() == nil && api.callAuthorized(task, v.approvedBy, c.LineID) {
					out <- result
				}
			}
		}()
	}
	select {
	case x.result = <-x.pending:
		if x.result == "failed" {
			h.event("warning", "第三方识别不可用，保留本地来电规则")
		}
	default:
	}
	if reason, reject := callerRisk(v, c, x.result); !reject && reason != "" && x.logged != reason {
		h.event("info", screeningEvent(n, reason, false))
		x.logged = reason
	}
	return x.result
}

func screeningEvent(number, reason string, reject bool) string {
	n := hubPhone(number)
	who := "来电"
	if len(n) >= 7 && homeSIMPhone.MatchString(n) {
		who += "尾号 " + n[len(n)-3:]
	}
	if reject {
		return "已请求拒接" + who + " · " + reason
	}
	return who + " · " + reason + " · 仅提示"
}
