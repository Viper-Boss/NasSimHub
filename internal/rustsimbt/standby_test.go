// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestStandbyPreflightIsReadOnlyAndBoundToLANDevice(t *testing.T) {
	ctx := t.Context()
	f := &Fleet{peers: map[string]*managedPeer{}}
	r := NetworkRoute{"192.168.16.12", strings.Repeat("ab", 32)}
	calls := 0
	probeOne := func(context.Context, string) (NetworkRoute, error) { calls++; return r, nil }
	if f.checkStandby(ctx, r, probeOne) != nil || len(f.all()) != 0 {
		t.Fatal("preflight changed active bindings")
	}
	other := r
	other.Certificate = strings.Repeat("aa", 32)
	if !errors.Is(f.checkStandby(ctx, other, probeOne), ErrDenied) {
		t.Fatal("wrong pin")
	}
	other.Address = "127.0.0.1"
	if !errors.Is(f.checkStandby(ctx, other, probeOne), ErrInvalid) {
		t.Fatal("not LAN")
	}
	f.peers["stick"] = &managedPeer{profile: Profile{Paths: Paths{USB: &r}}}
	if !errors.Is(f.checkStandby(ctx, r, probeOne), ErrAlreadyPaired) || calls != 2 {
		t.Fatal("must not contact duplicate devices")
	}
	if _, e := f.ClaimStandby(ctx, r, "012345", DefaultPolicy()); !errors.Is(e, ErrAlreadyPaired) {
		t.Fatal("duplicate claim")
	}
	for _, code := range []string{"", "01234", "0123456", "123ab9"} {
		if _, e := f.ClaimStandby(ctx, r, code, DefaultPolicy()); !errors.Is(e, ErrInvalid) {
			t.Fatal("bad authorization")
		}
	}
	if _, e := f.ClaimStandby(ctx, r, "123456", Policy{Sync: true, Forward: true}); !errors.Is(e, ErrInvalid) {
		t.Fatal("unexpected forwarding")
	}
	f.enrolling.Lock()
	defer f.enrolling.Unlock()
	if _, e := f.ClaimStandby(ctx, r, "012345", DefaultPolicy()); !errors.Is(e, ErrEnrollmentBusy) {
		t.Fatal("enrollment race")
	}
}
