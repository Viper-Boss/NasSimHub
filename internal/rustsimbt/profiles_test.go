// SPDX-License-Identifier: AGPL-3.0-only
//go:build linux

package rustsimbt

import (
	"context"
	"errors"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/airsimgw"
)

type profileFallback struct {
	airsimgw.Backend
	checked []string
}

func (b *profileFallback) Authorize(_ context.Context, id airsimgw.Identity) error {
	b.checked = append(b.checked, id.LineID)
	return airsimgw.ErrForbidden
}

func (b *profileFallback) Line(_ context.Context, id airsimgw.Identity) (airsimgw.Line, error) {
	return airsimgw.Line{DeviceName: id.LineID}, nil
}

func TestBluetoothProfilesKeepLineAuthorizationAndCallStateSeparate(t *testing.T) {
	fallback := &profileFallback{}
	first := Config{
		LineID: "one", Peer: "10:11:12:13:14:15", SocketDirectory: "/tmp/rsh-one",
		Credential: Credential{Agent: "first", Key: [32]byte{1}},
	}
	second := Config{
		LineID: "two", Peer: "20:21:22:23:24:25", SocketDirectory: "/tmp/rsh-two",
		Credential: Credential{Agent: "second", Key: [32]byte{2}},
	}
	wrapped, err := WithBluetoothPeers(fallback, []Config{first, second})
	if err != nil {
		t.Fatal(err)
	}
	two := wrapped.(*backend)
	one := two.Backend.(*backend)
	one.call, one.holder = "call-one", "owner-one"
	if two.call != "" || two.holder != "" || one.client == two.client {
		t.Fatal("paired sticks share call state")
	}
	two.call, two.holder = "call-two", "owner-two"
	replacement := first
	replacement.Credential.Key = [32]byte{3}
	renewed, err := WithUpdatedBluetooth(wrapped, replacement)
	if err != nil {
		t.Fatal(err)
	}
	updatedTwo := renewed.(*backend)
	updatedOne := updatedTwo.Backend.(*backend)
	if updatedTwo.callState != two.callState || updatedTwo.client != two.client || updatedTwo.call != "call-two" ||
		updatedOne.call != "" || updatedOne.client == one.client || updatedOne.Backend != fallback {
		t.Fatal("rebind did not isolate the replaced line from the active line")
	}
	for _, line := range []string{"one", "two"} {
		if _, err := wrapped.Line(context.Background(), airsimgw.Identity{LineID: line}); !errors.Is(err, airsimgw.ErrForbidden) {
			t.Fatalf("line %s escaped existing scope check: %v", line, err)
		}
	}
	if len(fallback.checked) != 2 || fallback.checked[0] != "one" || fallback.checked[1] != "two" {
		t.Fatalf("unexpected authorization checks: %v", fallback.checked)
	}
	if line, err := wrapped.Line(context.Background(), airsimgw.Identity{LineID: "local"}); err != nil || line.DeviceName != "local" {
		t.Fatalf("unrelated line did not use fallback: %v %v", line, err)
	}
	filtered := WithManagedAgentFilter(wrapped, func(agent string) bool { return agent == "first" })
	if _, err := filtered.Line(t.Context(), airsimgw.Identity{LineID: "one"}); !errors.Is(err, airsimgw.ErrLineLost) || errors.Is(err, airsimgw.ErrForbidden) || len(fallback.checked) != 2 {
		t.Fatal("migrated direct Bluetooth route was not fenced")
	}
	if _, err := filtered.Line(t.Context(), airsimgw.Identity{LineID: "two"}); !errors.Is(err, airsimgw.ErrForbidden) || len(fallback.checked) != 3 {
		t.Fatal("unrelated Bluetooth route did not retain original authorization")
	}
	for _, field := range []string{"peer", "line", "socket"} {
		duplicate := second
		switch field {
		case "peer":
			duplicate.Peer = "10-11-12-13-14-15"
		case "line":
			duplicate.LineID = first.LineID
		case "socket":
			duplicate.SocketDirectory = first.SocketDirectory
		}
		if _, err := WithBluetoothPeers(fallback, []Config{first, duplicate}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("duplicate %s accepted: %v", field, err)
		}
	}
}
