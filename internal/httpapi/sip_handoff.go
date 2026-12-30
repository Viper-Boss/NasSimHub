// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/human-agent65535/modemdeck/internal/airsimgw"
	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/callmedia"
	"github.com/human-agent65535/modemdeck/internal/siphub"
)

type leaseMover interface {
	Transfer(context.Context, string, string, calllease.Owner, func() error) error
}
type mediaStager interface {
	PrepareHandoff(context.Context, string, string, string, string, bool) (string, *callmedia.PendingHandoff, error)
}

type deskBook struct {
	active  sync.Map // call ID -> *deskCall, only for transfer-enabled phone legs
	tickets sync.Map // random ticket -> *deskTicket; retained briefly after commit
}
type deskCall struct {
	assistant *assistantTransfer
	webScope  callLeaseSessionScope
	webMobile bool
	webOwner  calllease.Owner
	webToken  string
	source    airsimgw.Identity
	mu        sync.Mutex
	targets   map[string]*deskTicket
}
type deskTicket struct {
	desk   *deskCall
	call   string
	owner  calllease.Owner
	mu     sync.Mutex
	reply  deskReply
	bridge *siphub.Handoff
	media  *callmedia.PendingHandoff
}
type deskReply struct {
	State   string    `json:"state"`
	Ticket  string    `json:"ticket,omitempty"`
	Code    string    `json:"code,omitempty"`
	Expires time.Time `json:"expires_at"`
}

func (b airsimBackend) SIPHandoffReady(id airsimgw.Identity, call string) func() {
	d := &deskCall{source: id, targets: make(map[string]*deskTicket)}
	book := &b.api.desks
	book.active.Store(call, d)
	return func() {
		book.active.CompareAndDelete(call, d)
		d.mu.Lock()
		defer d.mu.Unlock()
		for _, t := range d.targets {
			t.mu.Lock()
			t.finish("cancelled")
			t.mu.Unlock()
		}
	}
}
func (api *API) deskFor(call string) *deskCall {
	value, _ := api.desks.active.Load(call)
	d, _ := value.(*deskCall)
	return d
}
func (b airsimBackend) BeginSIPHandoff(ctx context.Context, id airsimgw.Identity, call, code string) (*siphub.Handoff, error) {
	d := b.api.deskFor(call)
	if d == nil || d.source.PairingID != id.PairingID || d.source.LineID != id.LineID || ctx.Err() != nil {
		return nil, airsimgw.ErrConflict
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, t := range d.targets {
		if h := t.invite(ctx, code); h != nil {
			return h, nil
		}
	}
	return nil, airsimgw.ErrConflict
}
func (t *deskTicket) invite(ctx context.Context, code string) *siphub.Handoff {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reply.State != "waiting" || t.reply.Code != code || !time.Now().Before(t.reply.Expires) {
		return nil
	}
	t.bridge = siphub.NewHandoff(ctx)
	t.reply.Code = ""
	t.reply.State = "invited"
	t.reply.Expires = time.Now().UTC().Add(20 * time.Second)
	go func(h *siphub.Handoff) {
		timer := time.NewTimer(20 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-h.Done():
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		t.finish("expired")
	}(t.bridge)
	return t.bridge
}

// t.mu protects the state transition, including the SIP-side commit.
func (t *deskTicket) finish(state string) {
	switch t.reply.State {
	case "waiting", "invited", "connecting":
	default:
		return
	}
	if t.bridge != nil && state != "accepted" {
		t.bridge.Cancel()
	}
	if t.media != nil {
		t.media.Close()
		t.media = nil
	}
	t.reply.State = state
	t.reply.Code = ""
}
func (api *API) newDeskTicket(call string, owner calllease.Owner, ctx context.Context) (deskReply, bool) {
	d := api.deskFor(call)
	if !d.allowsTakeover(ctx) {
		return deskReply{}, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if api.deskFor(call) != d {
		return deskReply{}, false
	}
	if prior := d.targets[owner.HolderID]; prior != nil {
		prior.mu.Lock()
		defer prior.mu.Unlock()
		if prior.reply.State == "waiting" && time.Now().Before(prior.reply.Expires) {
			return prior.reply, true
		}
		if prior.reply.State == "connecting" || prior.reply.State == "invited" || prior.reply.State == "accepted" {
			return deskReply{}, false
		}
		api.desks.tickets.Delete(prior.reply.Ticket)
	}
	if len(d.targets) >= 16 && d.targets[owner.HolderID] == nil {
		return deskReply{}, false
	}
	var code string
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(900000))
		if err != nil {
			return deskReply{}, false
		}
		code = fmt.Sprint(100000 + n.Int64())
		unique := true
		for holder, item := range d.targets {
			if holder == owner.HolderID {
				continue
			}
			item.mu.Lock()
			same := item.reply.Code == code
			item.mu.Unlock()
			if same {
				unique = false
				break
			}
		}
		if unique {
			break
		}
	}
	id := uuid.NewString()
	reply := deskReply{Ticket: id, Code: code, State: "waiting", Expires: time.Now().UTC().Add(time.Minute)}
	t := &deskTicket{desk: d, owner: owner, call: call, reply: reply}
	if d.assistant != nil {
		if d.assistant.taken.Load() || d.assistant.lifetime.Err() != nil || !api.hub.config().Assistant || t.invite(d.assistant.lifetime, code) == nil {
			return deskReply{}, false
		}
		t.mu.Lock()
		reply = t.reply
		t.mu.Unlock()
	}
	d.targets[owner.HolderID] = t
	api.desks.tickets.Store(id, t)
	time.AfterFunc(90*time.Second, func() {
		api.desks.tickets.Delete(id)
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.targets[owner.HolderID] == t {
			delete(d.targets, owner.HolderID)
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		t.finish("expired")
	})
	return reply, true
}
func (api *API) ticketFor(r *http.Request, call, id string) *deskTicket {
	v, _ := api.desks.tickets.Load(id)
	t, _ := v.(*deskTicket)
	owner, err := api.callLeaseOwner(r.Context())
	if err != nil || t == nil || t.owner != owner || t.call != call || !t.desk.allowsTakeover(r.Context()) || !secureManagementRequest(r) {
		return nil
	}
	return t
}
func (api *API) handoffAllowed(r *http.Request, call, id string) bool {
	t := api.ticketFor(r, call, id)
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reply.State == "invited" && time.Now().Before(t.reply.Expires) && api.deskFor(call) == t.desk
}
func handoffFailure(w http.ResponseWriter) {
	writeError(w, http.StatusConflict, "handoff_unavailable", "Call transfer is unavailable", "")
}
func (api *API) exchangeHandoff(w http.ResponseWriter, r *http.Request, call string, in callMediaRequest) {
	w.Header().Set("Cache-Control", "no-store")
	t := api.ticketFor(r, call, in.HandoffTicket)
	service, ok := api.callMedia.(mediaStager)
	if !ok || t == nil {
		handoffFailure(w)
		return
	}
	t.mu.Lock()
	if t.reply.State != "invited" || !time.Now().Before(t.reply.Expires) || api.deskFor(call) != t.desk {
		t.mu.Unlock()
		handoffFailure(w)
		return
	}
	t.reply.State = "connecting"
	t.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	token := t.desk.webToken
	if token == "" {
		token = airsimOwnerToken(t.desk.source.PairingID)
	}
	answer, media, err := service.PrepareHandoff(ctx, call, token, in.OwnerToken, in.OfferSDP, api.callMediaRequiresRelay(r))
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil || media == nil || t.reply.State != "connecting" || !time.Now().Before(t.reply.Expires) || ctx.Err() != nil {
		if media != nil {
			media.Close()
		}
		t.finish("failed")
		handoffFailure(w)
		return
	}
	t.media = media
	writeJSON(w, http.StatusOK, callMediaResponse{AnswerSDP: answer})
}
func (t *deskTicket) progress(api *API, r *http.Request, cancel, ready bool) deskReply {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !time.Now().Before(t.reply.Expires) {
		t.finish("expired")
	}
	if cancel || api.deskFor(t.call) != t.desk {
		t.finish("cancelled")
	}
	if ready && t.reply.State == "connecting" && t.media != nil {
		source := t.desk.source
		b := airsimBackend{api: api}
		mover, ok := api.callLeases.(leaseMover)
		ctx, done := context.WithTimeout(r.Context(), 2*time.Second)
		defer done()
		holder := b.holder(source)
		if t.desk.webToken != "" {
			holder = t.desk.webOwner.HolderID
		}
		if !ok || (t.desk.webToken == "" && b.Authorize(ctx, source) != nil) ||
			(t.desk.webToken != "" && t.desk.assistant == nil && !api.liveHandoffSource(ctx, t.desk)) ||
			(t.desk.assistant != nil && (!t.desk.allowsTakeover(ctx) || !api.hub.config().Assistant)) {
			t.finish("failed")
		} else {
			moved, err := t.media.Switch(func(swap func() error) error {
				return t.bridge.Commit(func() error {
					return mover.Transfer(ctx, t.call, holder, t.owner, func() error {
						if ctx.Err() != nil || !t.bridge.PhoneActive() || !time.Now().Before(t.reply.Expires) || api.deskFor(t.call) != t.desk {
							return siphub.ErrHandoffClosed
						}
						if err := swap(); err != nil {
							return err
						}
						if a := t.desk.assistant; a != nil {
							a.taken.Store(true)
						}
						return nil
					})
				})
			})
			if err != nil {
				t.finish("failed")
			} else if moved {
				t.finish("accepted")
				if t.desk.webToken != "" && t.desk.assistant == nil {
					api.desks.active.CompareAndDelete(t.call, t.desk)
				}
			}
		}
	}
	return deskReply{State: t.reply.State, Expires: t.reply.Expires}
}
func (api *API) callHandoff(w http.ResponseWriter, r *http.Request, call string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, 405, "method_not_allowed", "POST required", "")
		return
	}
	if !api.requireCallAccess(w, r, call) {
		return
	}
	var in struct {
		Ready  bool   `json:"ready"`
		Action string `json:"action"`
		Ticket string `json:"ticket"`
		Target string `json:"target"`
	}
	if !decodeJSONBody(w, r, &in) {
		return
	}
	owner, err := api.callLeaseOwner(r.Context())
	_, internal := airsimInternalFromContext(r.Context())
	if err != nil || internal || !secureManagementRequest(r) || owner.HolderID == developmentCallLeaseHolderID {
		handoffFailure(w)
		return
	}
	if in.Action == "hold" || in.Action == "resume" || in.Action == "offer" || in.Action == "invite" || in.Action == "desk" || in.Action == "withdraw" {
		api.ownerAction(w, r, call, owner, in.Action, in.Target)
		return
	}
	if in.Action == "create" {
		if reply, ok := api.newDeskTicket(call, owner, r.Context()); ok {
			writeJSON(w, 200, reply)
			return
		}
	} else if in.Action == "status" || in.Action == "cancel" {
		if t := api.ticketFor(r, call, in.Ticket); t != nil {
			writeJSON(w, 200, t.progress(api, r, in.Action == "cancel", in.Ready))
			return
		}
	}
	handoffFailure(w)
}
func handoffResource(path string) (string, bool) {
	id, ok := strings.CutPrefix(path, "/api/v1/calls/")
	if !ok {
		return "", false
	}
	id, ok = strings.CutSuffix(id, "/handoff")
	return id, ok && id != "" && len(id) <= maxIdentifierLength && !strings.Contains(id, "/") && id == strings.TrimSpace(id)
}
