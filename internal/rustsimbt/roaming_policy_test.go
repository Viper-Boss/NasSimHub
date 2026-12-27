// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"github.com/human-agent65535/modemdeck/internal/agentclient"
	"testing"
)

func TestFourStickRoamingChangedAfterSelection(t *testing.T) {
	f, sticks, _ := buildFourStickFleet(t)
	s := sticks[0]
	set := func(v string) { s.mu.Lock(); s.registration = v; s.mu.Unlock() }
	ctx := agentclient.WithHomeOnly(context.Background())
	p := f.peers[s.agentID]
	set("home")
	if e := p.poll(ctx); e != nil {
		t.Fatal(e)
	}
	if !p.line.RegistrationStateKnown || p.line.RegistrationState != "home" || p.line.Roaming {
		t.Fatal("home was not projected")
	}
	for _, v := range []string{"", "roaming", "home-sms-only", "unknown"} {
		set(v)
		if _, err := f.StartCall(ctx, agentclient.StartCallRequest{LineID: s.endpointID(), Number: "10010", RequestID: "cost-check"}); err == nil {
			t.Fatal("called while protected", v)
		}
		if s.active != nil {
			t.Fatal("guard ran too late")
		}
	}
	set("roaming")
	if e := p.poll(ctx); e != nil || !p.line.Roaming {
		t.Fatal("roaming was not projected", e)
	}
	if _, err := f.SendMessage(ctx, agentclient.SendMessageRequest{LineID: s.endpointID(), Number: "10010", Text: "fixture", RequestID: "cost-sms"}); err == nil || len(s.smsSent) != 0 {
		t.Fatal("SMS escaped guard")
	}
	set("home")
	if _, err := f.StartCall(ctx, agentclient.StartCallRequest{LineID: s.endpointID(), Number: "10010", RequestID: "cost-home"}); err != nil {
		t.Fatal(err)
	}
}
