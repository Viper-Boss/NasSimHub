package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/human-agent65535/modemdeck/internal/release"
)

func main() {
	outDir := flag.String("out", "", "output directory containing nassimhub-linux-{amd64,arm64}.tgz")
	ver := flag.String("version", "", "release version (e.g. v1.5.0)")
	minVer := flag.String("min", "", "minimum compatible version")
	useTest := flag.Bool("test-key", false, "sign with an ephemeral offline test key (never for production)")
	keyFile := flag.String("key", "", "path to base64-encoded Ed25519 private key file")
	flag.Parse()

	if *outDir == "" || *ver == "" || *minVer == "" {
		fmt.Fprintln(os.Stderr, "usage: packagesign --out DIR --version VER --min MIN (--test-key | --key FILE)")
		os.Exit(2)
	}

	var pub ed25519.PublicKey
	var priv ed25519.PrivateKey
	switch {
	case *useTest:
		var err error
		pub, priv, err = ed25519.GenerateKey(rand.Reader)
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(*outDir, "TEST-ONLY-public-key.b64"), []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644); err != nil {
			panic(err)
		}
	case *keyFile != "":
		raw, err := os.ReadFile(*keyFile)
		if err != nil {
			panic(err)
		}
		decoded, err := base64.StdEncoding.DecodeString(string(raw))
		if err != nil || len(decoded) != ed25519.PrivateKeySize {
			panic("invalid Ed25519 private key")
		}
		priv = ed25519.PrivateKey(decoded)
		pub = priv.Public().(ed25519.PublicKey)
	default:
		fmt.Fprintln(os.Stderr, "error: pass either --test-key or --key FILE")
		os.Exit(2)
	}

	for _, arch := range []string{"amd64", "arm64"} {
		name := "nassimhub-linux-" + arch + ".tgz"
		path := filepath.Join(*outDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		sum := sha256.Sum256(data)
		m := release.PackageManifest{
			SchemaVersion:        release.PackageManifestSchema,
			Version:              *ver,
			TargetArch:           arch,
			MinCompatibleVersion: *minVer,
			UpgradeOrder:         []string{"nas", "sticks"},
			RollbackSupported:    true,
			CreatedAt:            time.Now().Unix(),
			Artifacts: []release.PackageArtifact{{
				Name:       name,
				TargetArch: arch,
				Bytes:      int64(len(data)),
				SHA256:     hex.EncodeToString(sum[:]),
			}},
		}
		signed, err := release.SignPackageManifest(m, priv)
		if err != nil {
			panic(err)
		}
		out := filepath.Join(*outDir, "release-manifest-"+arch+".signed.json")
		if err := os.WriteFile(out, signed, 0o644); err != nil {
			panic(err)
		}
		verified, err := release.VerifyPackageManifest(signed, pub, arch, *minVer)
		if err != nil {
			panic(err)
		}
		if err := release.VerifyArtifactFile(path, verified.Artifacts[0]); err != nil {
			panic(err)
		}
		fmt.Printf("SIGNED & VERIFIED: %s (%s)\n", out, name)
	}
}
