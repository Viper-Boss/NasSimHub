// SPDX-License-Identifier: AGPL-3.0-only
package agentclient

import "context"

type homeOnlyKey struct{}

// WithHomeOnly is for a single new outbound operation. It never restricts
// hangup, an incoming call or passive inbox access.
func WithHomeOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, homeOnlyKey{}, true)
}
func NeedsHome(ctx context.Context) bool { return ctx.Value(homeOnlyKey{}) == true }
func ExplicitHome(registration string, sms bool) bool {
	return registration == "home" || registration == "home-csfb-not-preferred" || sms && registration == "home-sms-only"
}
