// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"bytes"
	"crypto/ed25519"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

// The release script and this package must agree on every byte of the feed.
func TestReleaseScriptWritesAFeedThisPackageAccepts(t *testing.T) {
	for _, tool := range []string{"python3", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	f := setup(t)
	dir := t.TempDir()
	script, _ := filepath.Abs("../../scripts/update-feed.py")
	run := func(seed byte, args ...string) error {
		key := filepath.Join(dir, "seed")
		if err := os.WriteFile(key, bytes.Repeat([]byte{seed}, 32), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", append([]string{"-I", script, "--signing-key", key, "--out", dir}, args...)...)
		cmd.Dir = dir
		return cmd.Run()
	}
	hub, assets := hubAssets("v2")
	stick := stickBundle(testKey(2), "ufi001c", 9, bytes.Repeat([]byte("x"), 600000))
	for name, data := range map[string][]byte{assets[0].name: hub, assets[1].name: assets[1].data, "nassimhub-linux-amd64.tgz": []byte("a"),
		"nassimhub-linux-amd64.tgz.sig": ed25519.Sign(testKey(1), []byte("a")), "rustsimhub-ufi001c-9.rshapp": stick} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(p product, channel string, key byte, name string, data []byte) {
		raw, err := os.ReadFile(filepath.Join(dir, p.feedName()))
		if err != nil || len(raw) > 4096 {
			t.Fatal(err, len(raw))
		}
		item, err := btlite.ParseItem(raw, [32]byte(public(testKey(key))), p.salt(channel))
		if err != nil {
			t.Fatal(err)
		}
		found := f.manager.fromFeed(p, item, channel)
		info, _ := btlite.Build(name, int64(len(data)), bytes.NewReader(data))
		if len(found) != 1 || found[0].Name != name || *found[0].Torrent != info.Hash() || f.manager.verify(&found[0], data) != nil {
			t.Fatalf("%+v", found)
		}
	}
	if err := run(1, "--product", "nassimhub", "--channel", "stable", "--tag", "v2", assets[0].name, "nassimhub-linux-amd64.tgz"); err != nil {
		t.Fatal(err)
	}
	check(hubProduct, "stable", 1, assets[0].name, hub)
	if err := run(2, "--product", "rustsimhub", "--channel", "beta", "--tag", "fw-9-preview", "rustsimhub-ufi001c-9.rshapp"); err != nil {
		t.Fatal(err)
	}
	check(stickProduct, "beta", 2, "rustsimhub-ufi001c-9.rshapp", stick)
	_ = os.Remove(filepath.Join(dir, hubProduct.feedName()))
	if run(5, "--product", "nassimhub", "--channel", "stable", "--tag", "v2", assets[0].name) == nil {
		t.Fatal("signed a feed for a package from another key")
	}
}
