// SPDX-License-Identifier: AGPL-3.0-only
package rustsimbt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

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
