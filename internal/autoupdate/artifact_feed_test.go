// SPDX-License-Identifier: AGPL-3.0-only
package autoupdate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/human-agent65535/modemdeck/internal/btlite"
)

// The rehearsal invokes the same feed reader and package checks as the NAS,
// without fetching an update or installing a key into the local trust store.
func TestStagedNASFeed(t *testing.T) {
	dir := os.Getenv("NSH_STAGE_DIR")
	if dir == "" {
		t.Skip("no signed staging directory")
	}
	tag := os.Getenv("NSH_STAGE_TAG")
	channel := "stable"
	if strings.Contains(tag, "-") {
		channel = "beta"
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	block, rest := pem.Decode(read(os.Getenv("NSH_STAGE_PUBLIC")))
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatal("expected one public key")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := pub.(ed25519.PublicKey)
	if err != nil || !ok {
		t.Fatal("invalid release public key")
	}
	item, err := btlite.ParseItem(read(filepath.Join(dir, hubProduct.feedName())), [32]byte(key), hubProduct.salt(channel))
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		m := Manager{options: Options{Arch: arch, ValidTag: func(s string) bool { return s == tag }, HubKey: func() (ed25519.PublicKey, error) { return key, nil }}}
		choices := m.fromFeed(hubProduct, item, channel)
		if len(choices) != 1 {
			t.Fatalf("%s: expected one compatible release", arch)
		}
		r := choices[0]
		payload := read(filepath.Join(dir, r.Name))
		if err := m.verify(&r, payload); err != nil {
			t.Fatal(err)
		}
		info, err := btlite.Build(r.Name, r.Size, bytes.NewReader(payload))
		if err != nil || r.Torrent == nil || info.Hash() != *r.Torrent || !bytes.Equal(r.Sig, read(filepath.Join(dir, r.Name+".sig"))) {
			t.Fatalf("%s: feed differs from release assets", arch)
		}
	}
}
