#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Build and sign the format consumed by deploy/native/nsh-native.py.
set -euo pipefail
umask 077

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION=""
MIN_COMPAT=""
OUT_DIR=""
SIGNING_KEY=""
USE_TEST_KEY=0
while (($#)); do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --min-compatible) MIN_COMPAT="$2"; shift 2 ;;
    --out) OUT_DIR="$2"; shift 2 ;;
    --signing-key) SIGNING_KEY="$2"; shift 2 ;;
    --test-key) USE_TEST_KEY=1; shift ;;
    *) printf 'Unknown argument: %s\n' "$1" >&2; exit 2 ;;
  esac
done
[[ -n "$VERSION" && -n "$MIN_COMPAT" && -n "$OUT_DIR" ]] || exit 2
# Accept the human-facing major.iteration, retaining the native wire tag
# needed by already-installed workers, version ordering, and release feeds.
native_tag() {
  if [[ "$1" =~ ^v?([1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})(-(rc|beta)\.[1-9][0-9]{0,5})?$ ]]; then
    printf 'v%s.%s.0%s' "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" "${BASH_REMATCH[3]:-}"
  else
    printf '%s' "$1"
  fi
}
VERSION="$(native_tag "$VERSION")"
MIN_COMPAT="$(native_tag "$MIN_COMPAT")"
if [[ "$USE_TEST_KEY" == 1 ]]; then
  [[ -z "$SIGNING_KEY" ]] || exit 2
else
  [[ -f "$SIGNING_KEY" ]] || exit 2
  SIGNING_KEY="$(realpath "$SIGNING_KEY")"
fi
OUT_DIR="$(realpath -m "$OUT_DIR")"
[[ ! -e "$OUT_DIR" && ! -L "$OUT_DIR" ]] || {
  printf 'Output exists; use a new directory.\n' >&2; exit 2;
}
export ROOT VERSION MIN_COMPAT
python3 - <<'PY'
import importlib.util
import os
from pathlib import Path

spec = importlib.util.spec_from_file_location("native", Path(os.environ["ROOT"]) / "deploy/native/nsh-native.py")
native = importlib.util.module_from_spec(spec)
spec.loader.exec_module(native)
if not native.version(os.environ["VERSION"]) > native.version(os.environ["MIN_COMPAT"]):
    raise SystemExit("release version must be newer than the documented minimum")
PY

WORK="$(mktemp -d)"
trap 'rm -rf -- "$WORK"' EXIT
if [[ "$USE_TEST_KEY" == 1 ]]; then
  SIGNING_KEY="$WORK/TEST-ONLY-private.pem"
  openssl genpkey -algorithm ED25519 -out "$SIGNING_KEY"
fi
PUBLIC="$WORK/release.public.pem"
openssl pkey -in "$SIGNING_KEY" -pubout -out "$PUBLIC"
openssl pkey -pubin -in "$PUBLIC" -text -noout | grep -q ED25519

# Always build web assets for the requested tag. Build dependencies should
# already be installed with npm ci for the reviewed source checkout.
(cd "$ROOT/web" && VITE_MODEMDECK_BUILD_ID="$VERSION" npm run build)
mkdir "$WORK/artifacts"

build_arch() {
  local arch="$1" cc="$2" cflags="$3" ldflags="$4"
  local stage="$WORK/$arch" name="nassimhub-linux-$arch.tgz" agent
  mkdir "$stage"
  (
    cd "$ROOT"
    export GOOS=linux GOARCH="$arch" CGO_ENABLED=1 CC="$cc"
    export CGO_CFLAGS="$cflags" CGO_LDFLAGS="$ldflags"
    # Native call audio requires libopus. Match the existing Linux app build,
    # including static links, rather than packaging the non-CGO voice stub.
    go build -mod=readonly -tags=netgo,osusergo -trimpath -buildvcs=false \
      -ldflags="-s -w -linkmode external -extldflags '-static' -X main.version=$VERSION" \
      -o "$stage/modemdeck" ./cmd/modemdeck
    export CGO_ENABLED=0
    cd agent
    for agent in modemdeck-agent modemdeck-call-watchdog; do
      go build -mod=readonly -trimpath -buildvcs=false \
        -ldflags="-s -w -X main.version=$VERSION" -o "$stage/$agent" "./cmd/$agent"
    done
  )
  cp -R "$ROOT/web/dist" "$stage/web"
  tar -C "$stage" -czf "$WORK/artifacts/$name" modemdeck modemdeck-agent modemdeck-call-watchdog web
  openssl pkeyutl -sign -rawin -inkey "$SIGNING_KEY" \
    -in "$WORK/artifacts/$name" -out "$WORK/artifacts/$name.sig"
  # Invoke the exact production installer's verifier and unpack checks only.
  python3 - "$WORK/artifacts/$name" "$PUBLIC" "$VERSION" "$arch" <<'PY'
import importlib.util
import os
from pathlib import Path
import sys
import tempfile

spec = importlib.util.spec_from_file_location("native", Path(os.environ["ROOT"]) / "deploy/native/nsh-native.py")
native = importlib.util.module_from_spec(spec)
spec.loader.exec_module(native)
archive, key, tag, arch = sys.argv[1:]
archive = Path(archive)
if archive.stat().st_size > 96 * native.MIB:
    raise SystemExit("bundle exceeds the native download limit")
native.verify(archive, Path(key))
with tempfile.TemporaryDirectory(prefix="nsh-native-unpack-") as unpacked:
    native.unpack(archive, Path(unpacked), tag, arch)
PY
}

build_arch amd64 "${NAS_CC_AMD64:-x86_64-linux-gnu-gcc}" "${NAS_CFLAGS_AMD64:-}" "${NAS_LDFLAGS_AMD64:-}"
build_arch arm64 "${NAS_CC_ARM64:-aarch64-linux-gnu-gcc}" "${NAS_CFLAGS_ARM64:-}" "${NAS_LDFLAGS_ARM64:-}"

cd "$WORK/artifacts"
channel=stable
[[ "$VERSION" != *-* ]] || channel=beta
python3 "$ROOT/scripts/update-feed.py" --product nassimhub --channel "$channel" --tag "$VERSION" \
  --signing-key "$SIGNING_KEY" --out . nassimhub-linux-*.tgz
sha256sum nassimhub-linux-*.tgz nassimhub-linux-*.tgz.sig nassimhub-update.feed > SHA256SUMS
python3 - "$USE_TEST_KEY" <<'PY'
import hashlib
import json
import os
from pathlib import Path
import sys

rows = [{"name": p.name, "bytes": p.stat().st_size,
         "sha256": hashlib.sha256(p.read_bytes()).hexdigest()}
        for p in sorted(Path(".").glob("nassimhub-linux-*.tgz"))]
Path("compatibility-manifest.json").write_text(json.dumps({
    "version": os.environ["VERSION"],
    "minimum_supported_version_advisory": os.environ["MIN_COMPAT"],
    "upgrade_order": ["nas", "sticks"],
    "test_key": sys.argv[1] == "1",
    "release_ready": False,
    "artifacts": rows,
}, indent=2) + "\n", encoding="utf-8")
PY
if [[ "$USE_TEST_KEY" == 1 ]]; then
  cp "$PUBLIC" TEST-ONLY-public.pem
  printf 'TEST KEY ONLY. Do not publish or install this package.\n' > TEST-ONLY
fi
mkdir "$OUT_DIR"
cp -- ./* "$OUT_DIR/"
printf 'Native release files staged in %s; real upgrade acceptance remains pending.\n' "$OUT_DIR"
