package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	// PackageManifestDomain binds detached signatures to native package manifests.
	PackageManifestDomain = "NasSimHub.PackageManifest.v1\x00"
	// PackageManifestSchema is the current native package manifest schema.
	PackageManifestSchema = 1
)

var (
	ErrPackageArchMismatch   = errors.New("release: package target_arch does not match host")
	ErrPackageVersionFloor   = errors.New("release: version is below min_compatible_version")
	ErrPackageChecksumFailed = errors.New("release: artifact checksum mismatch")
	nativeArchAllowed        = map[string]bool{"amd64": true, "arm64": true}
	packageSemverPattern     = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(?:beta|rc)\.[1-9][0-9]*)?$`)
)

// PackageArtifact records one downloadable native release tarball.
type PackageArtifact struct {
	Name       string `json:"name"`
	TargetArch string `json:"target_arch"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
}

// PackageManifest describes a signed native NAS release across amd64/arm64.
type PackageManifest struct {
	SchemaVersion        int               `json:"schema_version"`
	Version              string            `json:"version"`
	TargetArch           string            `json:"target_arch"`
	MinCompatibleVersion string            `json:"min_compatible_version"`
	UpgradeOrder         []string          `json:"upgrade_order"`
	RollbackSupported    bool              `json:"rollback_supported"`
	CreatedAt            int64             `json:"created_at"`
	Artifacts            []PackageArtifact `json:"artifacts"`
}

// SignedPackageManifest wraps canonical manifest bytes with an Ed25519 signature.
type SignedPackageManifest struct {
	Manifest  PackageManifest `json:"manifest"`
	Signature string          `json:"signature"`
}

func packageSigningBytes(manifest PackageManifest) ([]byte, error) {
	canonical, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(PackageManifestDomain)+len(canonical))
	out = append(out, PackageManifestDomain...)
	out = append(out, canonical...)
	return out, nil
}

// SignPackageManifest signs a validated PackageManifest using an offline Ed25519 private key.
func SignPackageManifest(manifest PackageManifest, priv ed25519.PrivateKey) ([]byte, error) {
	if err := ValidatePackageManifest(manifest); err != nil {
		return nil, err
	}
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("release: invalid Ed25519 private key size")
	}
	msg, err := packageSigningBytes(manifest)
	if err != nil {
		return nil, err
	}
	sig := ed25519.Sign(priv, msg)
	return json.MarshalIndent(SignedPackageManifest{
		Manifest:  manifest,
		Signature: base64.StdEncoding.EncodeToString(sig),
	}, "", "  ")
}

// ValidatePackageManifest checks structural validity and compatibility fields.
func ValidatePackageManifest(m PackageManifest) error {
	if m.SchemaVersion != PackageManifestSchema {
		return ErrUnsupportedSchema
	}
	if !packageSemverPattern.MatchString(m.Version) || !packageSemverPattern.MatchString(m.MinCompatibleVersion) {
		return fmt.Errorf("%w: invalid version or min_compatible_version", ErrMalformed)
	}
	if !nativeArchAllowed[m.TargetArch] {
		return fmt.Errorf("%w: unsupported target_arch %q", ErrMalformed, m.TargetArch)
	}
	if len(m.UpgradeOrder) == 0 || len(m.Artifacts) == 0 {
		return fmt.Errorf("%w: upgrade_order and artifacts are required", ErrMalformed)
	}
	for _, a := range m.Artifacts {
		if a.Name == "" || !nativeArchAllowed[a.TargetArch] || a.Bytes <= 0 || len(a.SHA256) != 64 {
			return fmt.Errorf("%w: invalid artifact entry %q", ErrMalformed, a.Name)
		}
		if a.TargetArch != m.TargetArch {
			return fmt.Errorf("%w: artifact %s arch=%s != manifest arch=%s", ErrPackageArchMismatch, a.Name, a.TargetArch, m.TargetArch)
		}
	}
	return nil
}

// VerifyPackageManifest verifies signature, target architecture, and minimum compatible version.
func VerifyPackageManifest(raw []byte, pub ed25519.PublicKey, expectedArch, currentVersion string) (PackageManifest, error) {
	if len(pub) != ed25519.PublicKeySize {
		return PackageManifest{}, ErrBadSignature
	}
	var env SignedPackageManifest
	if err := json.Unmarshal(raw, &env); err != nil {
		return PackageManifest{}, ErrMalformed
	}
	if err := ValidatePackageManifest(env.Manifest); err != nil {
		return PackageManifest{}, err
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return PackageManifest{}, ErrBadSignature
	}
	msg, err := packageSigningBytes(env.Manifest)
	if err != nil {
		return PackageManifest{}, err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return PackageManifest{}, ErrBadSignature
	}
	if expectedArch != "" && env.Manifest.TargetArch != expectedArch {
		return PackageManifest{}, fmt.Errorf("%w: manifest=%s host=%s", ErrPackageArchMismatch, env.Manifest.TargetArch, expectedArch)
	}
	if currentVersion != "" && comparePackageVersion(currentVersion, env.Manifest.MinCompatibleVersion) < 0 {
		return PackageManifest{}, fmt.Errorf("%w: current=%s min=%s", ErrPackageVersionFloor, currentVersion, env.Manifest.MinCompatibleVersion)
	}
	return env.Manifest, nil
}

// VerifyArtifactFile verifies an artifact file's byte length and SHA-256 against the manifest.
func VerifyArtifactFile(path string, expected PackageArtifact) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != expected.Bytes {
		return fmt.Errorf("%w: size %d != %d", ErrPackageChecksumFailed, info.Size(), expected.Bytes)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if actual != strings.ToLower(expected.SHA256) {
		return fmt.Errorf("%w: sha256 %s != %s", ErrPackageChecksumFailed, actual, expected.SHA256)
	}
	return nil
}

func comparePackageVersion(a, b string) int {
	pa := parseSemverTriple(a)
	pb := parseSemverTriple(b)
	for i := range 3 {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parseSemverTriple(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}
