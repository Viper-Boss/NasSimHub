# Native NAS release rehearsal

This Linux workflow builds the standalone application consumed by
`deploy/native/nsh-native.py`. It does not build a Docker image, publish a
release, change trust settings, or update a device.

Use a reviewed checkout with Node 24, web dependencies installed using
`npm ci`, Go as pinned by the modules, Python 3, OpenSSL 3, GNU tar,
amd64 and arm64 Linux compilers and static libopus for both architectures.
Supply the target sysroot through `NAS_CC_AMD64`, `NAS_CC_ARM64` and
the corresponding `NAS_CFLAGS_*` and `NAS_LDFLAGS_*` variables if needed.
Build from a clean tree without local web environment overrides.

```bash
out=$(mktemp -d)
bash scripts/build-signed-release.sh --test-key --version v1.5.0 \
  --min-compatible v1.4.0 --out "$out/test"
(cd "$out/test" && sha256sum -c SHA256SUMS)
```

The versions above are examples. Both tarballs contain the three native
programs and a matching web build. The installer checks each raw Ed25519
signature, archive layout, binary architecture and web version offline.
The SHA-256 list detects transfer errors. The compatibility JSON is advisory
and does not enforce a minimum version on deployed clients.

Test output is marked TEST-ONLY. Never install its key or publish its files.
Only a maintainer on an isolated signing host may replace `--test-key` with
`--signing-key FILE` using the existing trusted key. Keep key material outside
the source and output trees. Check trust against the installed public key
separately. The script always leaves release_ready false.

## Rollout acceptance

Rehearse rollback before publication. Upgrade the NAS first. Verify health,
login, the deployed web version and two-way call audio. In the device panel
select idle sticks of one board type. Keep the panel open. Verify the package
and authorize each stick individually. Wait for two distinct healthy samples
of the new version and return to network registration if previously registered.
High temperature, storage alarms, calls, changed target, rollback or timeout
stop progression. Closing the page stops monitoring and further submissions.
An accepted installation can still finish. Check its status before retrying.
Record real upgrade and rollback separately on both supported board types.
