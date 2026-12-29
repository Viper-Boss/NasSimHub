// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/auth"
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/mobilepairing"
	"github.com/human-agent65535/modemdeck/internal/siphub"
)

type holdLease interface {
	SetHold(context.Context, string, calllease.Owner, bool, func() error) error
}
type holdMedia interface {
	SetLocalHold(string, bool, func(func() error) error) error
}
type webTransfer interface {
	WebSource(string) string
	MoveToPCM(string, string, string, func(func() error) error) (*callmedia.PCMLink, error)
}

func (api *API) ownerAction(w http.ResponseWriter, r *http.Request, id string, owner calllease.Owner, action, target string) {
	ctx := r.Context()
	if api.callLeases == nil || api.callLeases.Require(ctx, id, owner.HolderID) != nil {
		handoffFailure(w)
		return
	}
	if action == "hold" || action == "resume" {
		m, ok := api.callMedia.(holdMedia)
		l, valid := api.callLeases.(holdLease)
		hold := action == "hold"
		if !ok || !valid || m.SetLocalHold(id, hold, func(commit func() error) error { return l.SetHold(ctx, id, owner, hold, commit) }) != nil {
			handoffFailure(w)
			return
		}
		api.withdrawOffer(id, owner)
		writeJSON(w, 200, deskReply{State: action})
		return
	}
	media, ok := api.callMedia.(webTransfer)
	lookup, found := api.repository.(callLineRepository)
	if !ok || !found {
		handoffFailure(w)
		return
	}
	line, err := lookup.CallLineID(ctx, id)
	if err != nil || line == "" || !canAccessLine(ctx, line) {
		handoffFailure(w)
		return
	}
	if action == "withdraw" {
		api.withdrawOffer(id, owner)
		writeJSON(w, 200, deskReply{State: "cancelled"})
		return
	}
	token := media.WebSource(id)
	if token == "" {
		handoffFailure(w)
		return
	}
	switch action {
	case "desk":
		mover, available := api.callLeases.(leaseMover)
		if !available || api.sipManager == nil {
			handoffFailure(w)
			return
		}
		api.withdrawOffer(id, owner)
		err := api.sipManager.TransferToDesk(ctx, line, id, target, func(c context.Context, dst airsimgw.Identity) (airsimgw.PCMStream, error) {
			b := airsimBackend{api: api}
			allowed, err := api.currentStreamCanAccessLine(r.WithContext(c), line)
			if err != nil || !allowed || dst.LineID != line || b.Authorize(c, dst) != nil {
				return nil, siphub.ErrHandoffClosed
			}
			to := calllease.Owner{HolderID: b.holder(dst), SubjectID: dst.UserID}
			link, e := media.MoveToPCM(id, token, airsimOwnerToken(dst.PairingID), func(swap func() error) error {
				return mover.Transfer(c, id, owner.HolderID, to, swap)
			})
			if e != nil {
				return nil, e
			}
			return airsimPCMStream{link: link}, nil
		})
		if err == nil {
			writeJSON(w, 200, deskReply{State: "accepted"})
			return
		}
	case "offer":
		scope, valid := ctx.Value(callLeaseSessionScopeContextKey{}).(callLeaseSessionScope)
		if !valid || callLeaseHolderForScope(scope) != owner.HolderID {
			break
		}
		_, mobile := mobileAuthenticationFromContext(ctx)
		if old := api.deskFor(id); old != nil && old.webOwner == owner && old.webToken != "" && old.webToken != token {
			api.closeOffer(id, old)
		}
		d := &deskCall{source: airsimgw.Identity{LineID: line}, webScope: scope, webMobile: mobile, webOwner: owner, webToken: token, targets: make(map[string]*deskTicket)}
		if _, exists := api.desks.active.LoadOrStore(id, d); !exists {
			expiry := time.Now().UTC().Add(90 * time.Second)
			time.AfterFunc(90*time.Second, func() { api.closeOffer(id, d) })
			writeJSON(w, 200, deskReply{State: "offered", Expires: expiry})
			return
		}
	case "invite":
		d := api.deskFor(id)
		if d != nil && d.webOwner == owner && d.webToken == token && d.source.LineID == line && len(target) == 6 {
			d.mu.Lock()
			defer d.mu.Unlock()
			if api.deskFor(id) != d {
				handoffFailure(w)
				return
			}
			for _, ticket := range d.targets {
				if ticket.owner.HolderID != owner.HolderID && ticket.invite(context.Background(), target) != nil {
					writeJSON(w, 200, deskReply{State: "invited"})
					return
				}
			}
		}
	}
	handoffFailure(w)
}

func (api *API) liveHandoffSource(ctx context.Context, d *deskCall) bool {
	if callLeaseHolderForScope(d.webScope) != d.webOwner.HolderID {
		return false
	}
	if d.webMobile {
		p, found, err := api.repository.IOSPairingPrincipalByTokenDigest(ctx, mobilepairing.TokenDigest(d.webScope))
		return err == nil && found && p.IOSPairingEnabled && p.UserID == d.webOwner.SubjectID && p.Allows(d.source.LineID, auth.Calls)
	}
	check, ok := api.authenticator.(interface {
		SessionStillAllowsLine(context.Context, auth.SessionTokenDigest, string, string) bool
	})
	return ok && check.SessionStillAllowsLine(ctx, auth.SessionTokenDigest(d.webScope), d.webOwner.SubjectID, d.source.LineID)
}

func (api *API) withdrawOffer(id string, owner calllease.Owner) {
	if d := api.deskFor(id); d != nil && d.webToken != "" && d.webOwner == owner {
		api.closeOffer(id, d)
	}
}
func (api *API) closeOffer(id string, d *deskCall) {
	if !api.desks.active.CompareAndDelete(id, d) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.targets {
		t.mu.Lock()
		t.finish("cancelled")
		t.mu.Unlock()
	}
}
