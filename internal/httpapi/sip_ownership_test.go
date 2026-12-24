// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/calllease"
	"github.com/human-agent65535/modemdeck/internal/store"
)

type sipOwnershipFixture struct{ call store.Call }

func (f *sipOwnershipFixture) CallByID(_ context.Context, id string) (store.Call, error) {
	if f.call.ID != id {
		return store.Call{}, store.ErrCallNotFound
	}
	return f.call, nil
}
func (f *sipOwnershipFixture) ActiveCalls(context.Context) ([]store.Call, error) {
	return []store.Call{f.call}, nil
}
func (*sipOwnershipFixture) EndCall(context.Context, string) error {
	return errors.New("unexpected cellular hangup")
}

func TestSIPLeaseRejectsWebAndNativeMediaTakeover(t *testing.T) {
	ctx := context.Background()
	const id = "sip-call"
	const pairing = "sip-fixture"
	fixture := &sipOwnershipFixture{call: store.Call{ID: id, LineID: "line-1", Phase: "ringing", Direction: "incoming"}}
	leases, err := calllease.New(fixture, fixture, calllease.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = leases.ReconcileAuthoritativeCalls(ctx, nil); err != nil {
		t.Fatal(err)
	}
	owner := calllease.Owner{HolderID: callLeaseHolderForScope(airsimLeaseScope(pairing)), SubjectID: "same-account"}
	if _, err = leases.ClaimFor(ctx, id, owner); err != nil {
		t.Fatal(err)
	}
	fixture.call.Phase = "active"
	if err = leases.ReconcileAuthoritativeCalls(ctx, []store.Call{fixture.call}); err != nil {
		t.Fatal(err)
	}
	media := &fakeCallMedia{}
	api := &API{callLeases: leases, callMedia: media}
	for name, session := range map[string]context.Context{
		"browser": contextWithCallLeaseSession(ctx, "test-session"),
		"mobile":  contextWithCallLeaseMobileCredential(ctx, [32]byte{1}),
	} {
		t.Run(name, func(t *testing.T) {
			holder, err := api.callLeaseHolder(session)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := leases.ClaimFor(ctx, id, calllease.Owner{HolderID: holder, SubjectID: owner.SubjectID}); !errors.Is(err, calllease.ErrCallOwned) {
				t.Fatalf("same-account takeover: %v", err)
			}
			if _, err := leases.Renew(ctx, id, holder); !errors.Is(err, calllease.ErrNotOwner) {
				t.Fatalf("renewal: %v", err)
			}
			// Knowing the PCM token must not authorize replacing or releasing it.
			for _, method := range []string{http.MethodPost, http.MethodDelete} {
				data := `{"owner_token":"` + airsimOwnerToken(pairing) + `"`
				if method == http.MethodPost {
					data += `,"offer_sdp":"test-offer"`
				}
				req := httptest.NewRequestWithContext(session, method, "/api/v1/calls/"+id+"/media", strings.NewReader(data+"}"))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				if method == http.MethodPost {
					api.exchangeCallMedia(w, req, id)
				} else {
					api.releaseCallMedia(w, req, id)
				}
				assertAPIError(t, w, http.StatusConflict, "call_not_owned")
			}
			if media.callID != "" || media.releasedCallID != "" {
				t.Fatal("non-owner reached SIP media")
			}
			if err := leases.Require(ctx, id, owner.HolderID); err != nil {
				t.Fatalf("original SIP lease lost: %v", err)
			}
		})
	}
}
