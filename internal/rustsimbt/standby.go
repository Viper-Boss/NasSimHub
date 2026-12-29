// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"strings"
)

// A standby plan is not a credential. Verify the saved LAN pin before the
// operator withdraws the old grant, then pin TLS again during enrollment.
func (f *Fleet) CheckStandby(ctx context.Context, r NetworkRoute) error {
	return f.checkStandby(ctx, r, probe)
}
func (f *Fleet) checkStandby(ctx context.Context, r NetworkRoute, inspect func(context.Context, string) (NetworkRoute, error)) error {
	if !r.valid() {
		return ErrInvalid
	}
	peers := f.all()
	if len(peers) >= 16 {
		return ErrAlreadyPaired
	}
	for _, p := range peers {
		p.mu.Lock()
		paths := p.profile.Paths
		p.mu.Unlock()
		for _, known := range []*NetworkRoute{paths.WiFi, paths.USB} {
			if known != nil && strings.EqualFold(known.Certificate, r.Certificate) {
				return ErrAlreadyPaired
			}
		}
	}
	actual, err := inspect(ctx, r.Address)
	if err != nil || actual.Address != r.Address || !strings.EqualFold(actual.Certificate, r.Certificate) {
		return ErrDenied
	}
	return nil
}

// The single-peer controller on the stick must authorize a fresh pairing.
// Do not import the old key, infer owner approval from a timeout, or copy
// forwarding destinations and software-update grants to the new NAS.
func (f *Fleet) ClaimStandby(ctx context.Context, r NetworkRoute, code string, policy Policy) (DeviceView, error) {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" || policy.Forward || !policy.valid() {
		return DeviceView{}, ErrInvalid
	}
	if !f.enrolling.TryLock() {
		return DeviceView{}, ErrEnrollmentBusy
	}
	defer f.enrolling.Unlock()
	if !f.edit.TryLock() {
		return DeviceView{}, ErrEnrollmentBusy
	}
	defer f.edit.Unlock()
	if err := f.CheckStandby(ctx, r); err != nil {
		return DeviceView{}, err
	}
	// Do not publish the binding until the live device proves the new
	// identity and its call state is known idle. A failed read after the
	// owner grant is ambiguous and requires inspection at the stick.
	credential, err := PairNetwork(ctx, r, code)
	if err != nil {
		return DeviceView{}, err
	}
	return f.addLocked(ctx, Paths{WiFi: &r}, "", &credential, policy)
}
