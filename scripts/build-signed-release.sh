#!/usr/bin/env bash
set -euo pipefail

# Build NasSimHub native Linux release archives for amd64 and arm64 and emit
# version manifests + SHA256SUMS. Signing requires an explicit offline Ed25519
# key or --test-key (for offline CI/dry-run verification only; NEVER for release).

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${VERSION:-$(cat "$ROOT/VERSION" 2>/dev/null || echo "v0.0.0")}"
if [[ "$VERSION" != v* ]]; then
  VERSION="v$VERSION"
fi
MIN_COMPAT="${MIN_COMPAT_VERSION:-$VERSION}"
OUT_DIR="${OUT_DIR:-$ROOT/dist-release/$VERSION}"
SIGNING_KEY=""
USE_TEST_KEY=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --min-compatible) MIN_COMPAT="$2"; shift 2 ;;
    --out) OUT_DIR="$2"; shift 2 ;;
    --signing-key) SIGNING_KEY="$2"; shift 2 ;;
    --test-key) USE_TEST_KEY=1; shift ;;
    *) echo "Unknown arg: $1" >&2; exit 2 ;;
  esac
done

mkdir -p "$OUT_DIR"
rm -f "$OUT_DIR/SHA256SUMS"

for ARCH in amd64 arm64; do
  STAGE="$(mktemp -d)"
  trap 'rm -rf "$STAGE"' EXIT
  mkdir -p "$STAGE/bin" "$STAGE/web"
  echo "Building nassimhub linux/$ARCH ($VERSION)..."
  (cd "$ROOT" && GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go build -trimpath -o "$STAGE/bin/nassimhub" ./cmd/modemdeck)
  (cd "$ROOT" && GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go build -trimpath -o "$STAGE/bin/nassimhub-updater" ./cmd/modemdeck-updater)
  if [[ -d "$ROOT/web/dist" ]]; then
    cp -R "$ROOT/web/dist/." "$STAGE/web/"
  fi
  ARCHIVE="nassimhub-linux-${ARCH}.tgz"
  tar -C "$STAGE" -czf "$OUT_DIR/$ARCHIVE" bin web
  (cd "$OUT_DIR" && shasum -a 256 "$ARCHIVE" >> SHA256SUMS)
  rm -rf "$STAGE"
done

if [[ "$USE_TEST_KEY" -eq 1 || -n "$SIGNING_KEY" ]]; then
  SIGN_FLAG="--test-key"
  if [[ -n "$SIGNING_KEY" ]]; then
    SIGN_FLAG="--key=$SIGNING_KEY"
  fi
  echo "Generating signed package manifests ($SIGN_FLAG)..."
  (cd "$ROOT" && go run ./cmd/packagesign --out "$OUT_DIR" --version "$VERSION" --min "$MIN_COMPAT" "$SIGN_FLAG")
fi
echo "Release artifacts written to $OUT_DIR"
