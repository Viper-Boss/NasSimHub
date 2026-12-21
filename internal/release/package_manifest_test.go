package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageManifestSignVerifyAndRejections(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	payload := []byte("synthetic-nassimhub-linux-amd64-archive")
	artifactPath := filepath.Join(dir, "nassimhub-linux-amd64.tgz")
	if err := os.WriteFile(artifactPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	artifact := PackageArtifact{
		Name:       "nassimhub-linux-amd64.tgz",
		TargetArch: "amd64",
		Bytes:      int64(len(payload)),
		SHA256:     hex.EncodeToString(sum[:]),
	}
	manifest := PackageManifest{
		SchemaVersion:        PackageManifestSchema,
		Version:              "v1.5.0",
		TargetArch:           "amd64",
		MinCompatibleVersion: "v1.4.0",
		UpgradeOrder:         []string{"nas", "sticks"},
		RollbackSupported:    true,
		CreatedAt:            1766300000,
		Artifacts:            []PackageArtifact{artifact},
	}

	signed, err := SignPackageManifest(manifest, priv)
	if err != nil {
		t.Fatalf("SignPackageManifest: %v", err)
	}

	// Valid verification passes.
	verified, err := VerifyPackageManifest(signed, pub, "amd64", "v1.4.2")
	if err != nil || verified.Version != "v1.5.0" {
		t.Fatalf("VerifyPackageManifest valid failed: v=%+v err=%v", verified, err)
	}
	if err := VerifyArtifactFile(artifactPath, verified.Artifacts[0]); err != nil {
		t.Fatalf("VerifyArtifactFile valid failed: %v", err)
	}

	// Wrong architecture rejected.
	if _, err := VerifyPackageManifest(signed, pub, "arm64", "v1.4.2"); !errors.Is(err, ErrPackageArchMismatch) {
		t.Fatalf("expected ErrPackageArchMismatch, got %v", err)
	}

	// Incompatible current version below floor rejected.
	if _, err := VerifyPackageManifest(signed, pub, "amd64", "v1.3.9"); !errors.Is(err, ErrPackageVersionFloor) {
		t.Fatalf("expected ErrPackageVersionFloor, got %v", err)
	}

	// Wrong public key rejected.
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := VerifyPackageManifest(signed, otherPub, "amd64", "v1.4.2"); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("expected ErrBadSignature, got %v", err)
	}

	// Tampered artifact fails checksum.
	_ = os.WriteFile(artifactPath, append(payload, 'x'), 0o644)
	if err := VerifyArtifactFile(artifactPath, verified.Artifacts[0]); !errors.Is(err, ErrPackageChecksumFailed) {
		t.Fatalf("expected ErrPackageChecksumFailed, got %v", err)
	}
}
