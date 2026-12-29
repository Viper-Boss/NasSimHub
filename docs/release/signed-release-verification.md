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
python3 -I scripts/rehearse_native.py "$out/test" --tag v1.5.0 \
  --stage test --public "$out/test/TEST-ONLY-public.pem"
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

## Release evidence

Keep an evidence record outside the asset directory. Record the release channel,
tag and exact commit. Check the tag against the reviewed main commit with
`git rev-parse "$tag^{commit}" origin/main`. Build both architectures at that
commit. Check release notes against the changelog, current install commands
and the [LAN acceptance procedure](../operations/lan-check.md).

Use `test` for disposable keys only. Use `pilot` for restricted trials,
`preview` for a beta or RC tag, and `stable` for a final tag. Supply an
independently trusted public key for all three non-test stages. The rehearsal
checks the exact artifact set, both packages and their embedded web versions,
the signed feed through the NAS client, and switching and rollback in an
isolated directory. Health and service restarts are simulated. A test pass
never publishes, changes trust, or certifies a physical upgrade.

Record Go, Web, deployment, Android and Swift checks by commit with run URLs
and results. Keep cancellations and missing runners distinct from failures.
For Swift, retain both the original outcome and any rerun. Mark absent evidence
unverified. Record AMD64 and ARM64 real installation and rollback separately.
Do not treat a local build as a release or upload a test-only directory.

## Rollout acceptance

Rehearse rollback before publication. Upgrade the NAS first. Verify health,
login, the deployed web version and two-way call audio. In the device panel
select idle sticks and explicitly authorize the first device. For background
rollout, wait for a matching receipt and 120 seconds of healthy registered
samples for the first device, then 45 seconds each for subsequent devices.
High temperature, storage alarms, calls, changed target, rollback or timeout
stop progression. The NAS continues background rollout with the page closed.
An accepted installation can still finish. Check its status before retrying.
Record real upgrade and rollback separately on both supported board types.
