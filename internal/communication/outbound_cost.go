// SPDX-License-Identifier: AGPL-3.0-only
package communication

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/store"
)

func (s *Service) SetCostPolicy(fn func(string, bool) (bool, error)) {
	s.otpGateMu.Lock()
	defer s.otpGateMu.Unlock()
	s.homeOnly = fn
}
func (s *Service) outboundContext(ctx context.Context, line store.LineSummary, sms bool) (context.Context, error) {
	s.otpGateMu.RLock()
	read := s.homeOnly
	s.otpGateMu.RUnlock()
	if read == nil {
		return ctx, nil
	}
	guard, err := read(line.ID, sms)
	if err != nil {
		return ctx, operationError(CodeUnavailable, "outbound guard", "SIM policy unavailable", err)
	}
	if !guard {
		return ctx, nil
	}
	if line.Roaming || !line.RegistrationStateKnown || !agentclient.ExplicitHome(line.RegistrationState, sms) {
		return ctx, operationError(CodeUnavailable, "outbound guard", "home registration required by SIM policy", nil)
	}
	return agentclient.WithHomeOnly(normalizeContext(ctx)), nil
}
