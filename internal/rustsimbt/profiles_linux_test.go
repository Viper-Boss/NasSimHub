// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPairProfileBindsOnlyTheConfirmedStickAndKeepsPrivateReceipt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	actual := Candidate{MAC: "10:11:12:13:14:15", FirmwareVersion: 132}
	inspect := func(context.Context, string) (Candidate, error) { return actual, nil }
	count := 0
	pair := func(_ context.Context, peer, code string) (Credential, error) {
		count++
		if peer != actual.MAC || code != "000042" {
			t.Fatal("pairing identity or code changed")
		}
		return Credential{Agent: "fixture", Key: [32]byte{9}}, nil
	}
	stale := actual
	stale.FirmwareVersion--
	if _, err := pairProfile(t.Context(), dir, stale, "line-a", "000042", false, inspect, pair); !errors.Is(err, ErrCandidateChanged) || count != 0 {
		t.Fatalf("stale details did not prevent pairing: %v", err)
	}
	if _, err := pairProfile(t.Context(), dir, actual, "line-a", "12345", false, inspect, pair); !errors.Is(err, ErrInvalid) || count != 0 {
		t.Fatalf("invalid code did not prevent pairing: %v", err)
	}
	got, err := pairProfile(t.Context(), dir, actual, "line-a", "000042", false, inspect, pair)
	if err != nil || count != 1 {
		t.Fatalf("paired %d times: %v", count, err)
	}
	stored, err := LoadPeerConfigs(dir)
	if err != nil || len(stored) != 1 || stored[0] != got {
		t.Fatalf("binding did not survive reload: %v", err)
	}
	if _, err := pairProfile(t.Context(), dir, actual, "line-b", "000042", false, inspect, pair); !errors.Is(err, ErrAlreadyPaired) || count != 1 {
		t.Fatalf("duplicate stick was accepted: %v", err)
	}
}

func TestRebindOnlyReplacesTheMatchingProfileAfterStickApproval(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stick := Candidate{MAC: "10:11:12:13:14:15"}
	old := Config{LineID: "line-a", Peer: stick.MAC, Credential: Credential{Agent: "old", Key: [32]byte{3}}}
	body, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "existing-profile.json")
	if err := os.WriteFile(name, body, 0600); err != nil {
		t.Fatal(err)
	}
	inspect := func(context.Context, string) (Candidate, error) { return stick, nil }
	deny := func(context.Context, string, string) (Credential, error) { return Credential{}, ErrDenied }
	if _, err := pairProfile(t.Context(), dir, stick, "line-a", "000042", true, inspect, deny); !errors.Is(err, ErrDenied) {
		t.Fatalf("stick denial was not propagated: %v", err)
	}
	if saved, err := LoadConfig(name); err != nil || saved != old {
		t.Fatalf("denial altered the previous profile: %v", err)
	}
	different := Candidate{MAC: "20:21:22:23:24:25"}
	if _, err := pairProfile(t.Context(), dir, different, "line-a", "000042", true, inspect, deny); !errors.Is(err, ErrAlreadyPaired) {
		t.Fatalf("different stick could replace the line: %v", err)
	}
	renewed := Credential{Agent: "new", Key: [32]byte{42}}
	accept := func(context.Context, string, string) (Credential, error) { return renewed, nil }
	if _, err := pairProfile(t.Context(), dir, stick, "line-a", "000042", true, inspect, accept); err != nil {
		t.Fatal(err)
	}
	if saved, err := LoadConfig(name); err != nil || saved.Credential != renewed {
		t.Fatalf("successful rebinding did not replace the private credential: %v", err)
	}
	if all, err := LoadPeerConfigs(dir); err != nil || len(all) != 1 {
		t.Fatalf("rebinding left duplicate credentials: %v", err)
	}
}

func TestLoadPeerConfigsRequiresPrivateRegularFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	config := Config{LineID: "one", Peer: "10:11:12:13:14:15", Credential: Credential{Agent: "a", Key: [32]byte{1}}}
	body, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "one.json")
	if err := os.WriteFile(first, body, 0600); err != nil {
		t.Fatal(err)
	}
	if configs, err := LoadPeerConfigs(dir); err != nil || len(configs) != 1 || configs[0] != config {
		t.Fatalf("private profile unavailable: %v", err)
	}
	second := filepath.Join(dir, "two.json")
	if err := os.Symlink(first, second); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPeerConfigs(dir); err == nil {
		t.Fatal("symlink profile accepted")
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(first, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPeerConfigs(dir); err == nil {
		t.Fatal("group-readable credential accepted")
	}
}
