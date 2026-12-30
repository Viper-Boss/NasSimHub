// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/calllease"
)

func assistantSpeechBase() string {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("NASSIMHUB_LOCAL_TTS_URL")), "/")
	if base == "" {
		base = hubAIBase()
	}
	u, e := url.Parse(base)
	if e != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return base
}

func (api *API) assistantReady() bool {
	return api.settingsSecrets != nil && assistantSpeechBase() != "" && localRecordingBase() != ""
}

func (api *API) clearAssistantNotes(owner, line string) error {
	if owner == "" {
		return errVoice
	}
	api.hub.mu.Lock()
	available := api.hub.dir != ""
	api.hub.mu.Unlock()
	if !available {
		return nil
	}
	return api.removeMatchingNotes(func(n hubNote) bool {
		return n.Owner == owner && (line == "" || line == n.Line)
	})
}

func (api *API) noteAccess(ctx context.Context) func(hubNote) bool {
	p, ok := auth.PrincipalFromContext(ctx)
	allowed := map[string]bool{}
	return func(n hubNote) bool {
		if n.Owner == "" {
			return true
		}
		if !ok || !p.IsAdmin() || n.Owner != p.UserID || !p.CanAccessLine(n.Line) {
			return false
		}
		if _, known := allowed[n.Line]; !known {
			allowed[n.Line] = api.allowLocalAI(ctx, n.Line)
		}
		return allowed[n.Line]
	}
}

func (api *API) visibleInbox(ctx context.Context) []hubNote {
	notes := api.hubInbox()
	visible := notes[:0]
	canRead := api.noteAccess(ctx)
	for _, n := range notes {
		if canRead(n) {
			n.Owner, n.Line = "", ""
			visible = append(visible, n)
		}
	}
	return visible
}

func (api *API) callApprover(ctx context.Context) string {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || !p.IsAdmin() {
		return ""
	}
	var pref aiPreferences
	if _, err := api.aiLoad(ctx, p.UserID, &pref); err == nil {
		for _, line := range pref.Lines {
			if line != "" && p.CanAccessLine(line) {
				return p.UserID
			}
		}
	}
	return ""
}

// A background poll has no HTTP principal. Rebuild the current authority
// from the approving account, never from an owner supplied by the client.
func (api *API) callAuthorized(ctx context.Context, owner, line string) bool {
	repo, ok := api.repository.(aiStore)
	if !ok || owner == "" || line == "" || api.hub.config().approvedBy != owner {
		return false
	}
	users, e := repo.Users(ctx)
	if e != nil {
		return false
	}
	for _, u := range users {
		if u.ID == owner && u.Enabled && u.Role == auth.RoleAdmin {
			p := auth.Principal{UserID: u.ID, Role: u.Role, AllowedLineIDs: u.LineIDs}
			return api.allowLocalAI(auth.ContextWithPrincipal(ctx, p), line)
		}
	}
	return false
}

// External notifications are built from fixed labels only. Arbitrary speech,
// including a code dictated as words or separated digits, stays on the NAS.
func assistantNotice(n hubNote) string {
	switch {
	case !n.Local || n.Transcript == "":
		return "已收到新留言，转写未完成，请在语音信箱收听。"
	case sensitiveVoice.MatchString(n.Transcript):
		return "留言可能含有敏感内容，请登录网关查看。"
	case strings.Contains(n.Transcript, "回电") || strings.Contains(n.Transcript, "回电话") || strings.Contains(strings.ToLower(n.Transcript), "call me"):
		return "来电者提到了回电，请在语音信箱核对。"
	case len(n.Tasks) > 0:
		return "新留言中有待办事项，请在语音信箱核对。"
	default:
		return "已收到新留言，摘要已保存至语音信箱。"
	}
}

type assistantTransfer struct {
	lifetime context.Context
	taken    atomic.Bool
}

func (d *deskCall) allowsTakeover(ctx context.Context) bool {
	if d == nil || !canAccessLine(ctx, d.source.LineID) {
		return false
	}
	if d.assistant == nil {
		return true
	}
	p, ok := auth.PrincipalFromContext(ctx)
	return ok && p.IsAdmin() && d.source.LineID != ""
}

// Register only while this exact PCM owner is capturing. closeOffer drains
// pending switches before hubHandleCall decides whether it may hang up.
func (api *API) offerAssistant(ctx context.Context, id, line string, owner calllease.Owner, transfer *assistantTransfer) func() {
	_, leaseOK := api.callLeases.(leaseMover)
	_, mediaOK := api.callMedia.(mediaStager)
	if !leaseOK || !mediaOK || line == "" {
		return func() {}
	}
	transfer.lifetime = ctx
	d := &deskCall{source: airsimgw.Identity{LineID: line}, webOwner: owner, webToken: owner.HolderID, assistant: transfer, targets: make(map[string]*deskTicket)}
	if _, exists := api.desks.active.LoadOrStore(id, d); exists {
		return func() {}
	}
	api.publishLiveState()
	return func() { api.closeOffer(id, d) }
}
