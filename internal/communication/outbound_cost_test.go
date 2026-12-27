// SPDX-License-Identifier: AGPL-3.0-only
package communication

import (
	"context"
	"errors"
	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"github.com/human-agent65535/modemdeck/internal/store"
	"testing"
)

func TestPerSIMCostGuard(t *testing.T) {
	s := &Service{}
	s.SetCostPolicy(func(id string, sms bool) (bool, error) {
		if id == "broken" {
			return false, errors.New("invalid profile")
		}
		return id == "A" || sms, nil
	})
	for _, tc := range []struct {
		id, state         string
		sms, allow, guard bool
	}{
		{"A", "", false, false, false}, {"A", "home-sms-only", true, true, true}, {"A", "home-sms-only", false, false, false},
		{"A", "home", false, true, true}, {"A", "roaming", true, false, false}, {"A", "registered", true, false, false},
		{"B", "roaming", false, true, false}, {"B", "roaming", true, false, false}, {"broken", "home", false, false, false},
	} {
		ctx, e := s.outboundContext(context.Background(), store.LineSummary{ID: tc.id, RegistrationStateKnown: tc.state != "", RegistrationState: tc.state}, tc.sms)
		if (e == nil) != tc.allow || agentclient.NeedsHome(ctx) != tc.guard {
			t.Errorf("%#v: %v", tc, e)
		}
	}
}
