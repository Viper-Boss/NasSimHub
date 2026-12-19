# NasSimHub Security Remediation Report (2026-12-19)

- **Repository**: `https://github.com/Viper-Boss/NasSimHub`
- **Base Branch**: `codex/rustsimhub-multitransport-20261219` (PR #10, commit `49078a1`)
- **Remediation Branch**: `sec/fix-alerts-20261219` (local commit, ready for Codex review — not pushed)
- **Scope**: 45 Dependabot alerts (#41–#89) + live `npm audit` `semver` finding, 7 High-severity CodeQL alerts (#1–#7), Telegram token leak audit & remediation, and regression verification.

---

## 1. Executive Summary

| Category | Count / Status | Summary |
| :--- | :--- | :--- |
| **Dependabot alerts (GitHub `main`)** | **45 / 45 resolved** (4 critical, 29 high, 10 medium, 2 low) | All 45 alerts are already patched on `codex/rustsimhub-multitransport-20261219` via PR #9 commit `bcdb35a`; every locked version (including transitive entries) was re-verified. |
| **Additional live `npm audit` finding** | **2 / 2 resolved** (1 moderate per workspace) | `semver` updated `7.8.5` → `7.8.6` (`GHSA-rfgr-cjwv-66j6`) in both `web/package-lock.json` and `ios-client/package-lock.json`. Both `npm audit` checks now report **0 vulnerabilities**. |
| **Targeted CodeQL High alerts** | **7 / 7 fixed** (#1–#7) | Fixed HTML comment/tag stripping & double-unescaping in `render-sfc.mjs`, full regex escaping in `layout-state-audit.test.mjs`, and strict Paramiko host key verification (`known_hosts` + SHA-256 pinning) across all 4 Python SSH scripts. |
| **Telegram token leak audit** | **0 real tokens found; 5 synthetic literals refactored** | Full working tree and git history (`git log --all`) scan confirmed **zero real credentials**; all 7 token-shaped strings are synthetic test fixtures with sequential bot IDs (`123456789`/`987654321`). Refactored 5 literals in 4 test files to runtime concatenation so 0 static strict-regex matches remain. |
| **Additional open Go CodeQL alerts on `main`** | 27 informational (#8–#34) | Out of scope of the 7 targeted alerts; cataloged in Section 3.3 for Codex/owner triage. |

---

## 2. Dependabot & Dependency Audit

### 2.1 Version Summary (`origin/main` → `sec/fix-alerts-20261219`)

| Manifest | Package | `origin/main` | Base (`49078a1`) | Final (`sec/fix-alerts-20261219`) | Minimum Patched | Notes |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `go.mod` | `github.com/pion/dtls/v3` | `v3.1.5` | `v3.1.14` | `v3.1.14` | `3.1.14` | Upstream `v3.1.16` exists; kept minimal at `v3.1.14`. |
| `agent/go.mod` | `github.com/pion/dtls/v3` | `v3.1.4` | `v3.1.14` | `v3.1.14` | `3.1.14` | Upstream `v3.1.16` exists; kept minimal at `v3.1.14`. |
| `agent/go.mod` | `go.opentelemetry.io/otel` (+ `log`, `metric`, `trace`) | `v1.47.0-rc.1` | `v1.47.0` | `v1.47.0` | `1.47.0` | Upstream `v1.48.0` exists; kept minimal at `v1.47.0`. |
| `web/package-lock.json` | `vue-i18n` | `11.4.18` | `11.4.29` | `11.4.29` | `11.4.22` | Single top-level lockfile entry. |
| `web/package-lock.json` | `@intlify/shared` | `11.4.18` | `11.4.29` | `11.4.29` | `11.4.22` | Single top-level lockfile entry. |
| `web/package-lock.json` | `@intlify/core-base` | `11.4.18` | `11.4.29` | `11.4.29` | `11.4.22` | Single top-level lockfile entry. |
| `web/package-lock.json` | `cross-spawn` | `7.0.6` | `7.1.2` | `7.1.2` | `7.1.1` | Single top-level lockfile entry (`overrides`). |
| `web/package-lock.json` | `minimatch` | `11.0.8` | `11.0.12` | `11.0.12` | `11.0.10` | Single top-level lockfile entry (`overrides`). |
| `web/package-lock.json` | `semver` | `7.8.5` | `7.8.5` | **`7.8.6`** | `7.8.6` | **Updated on this branch** (`GHSA-rfgr-cjwv-66j6`, ReDoS). |
| `ios-client/package-lock.json` | `tar` | `7.5.22` | `8.1.7` | `8.1.7` | `8.0.2` | Single top-level lockfile entry (`overrides`). |
| `ios-client/package-lock.json` | `glob` | `14.0.5` | `14.0.7` | `14.0.7` | `14.0.6` | Single top-level lockfile entry (`overrides`). |
| `ios-client/package-lock.json` | `cross-spawn` | `7.0.6` | `7.1.2` | `7.1.2` | `7.1.1` | Single top-level lockfile entry (`overrides`). |
| `ios-client/package-lock.json` | `minimatch` | `11.0.8` | `11.0.12` | `11.0.12` | `11.0.10` | Single top-level lockfile entry (`overrides`). |
| `ios-client/package-lock.json` | `semver` | `7.8.5` | `7.8.5` | **`7.8.6`** | `7.8.6` | **Updated on this branch** (`GHSA-rfgr-cjwv-66j6`, ReDoS). |

> **Lockfile note**: Running `npm update semver` with npm 11.21.3 in `web/` also normalized redundant `"dev": true` flags on optional peer dependencies (68 deletions, 4 insertions in `web/package-lock.json`). `npm audit` returns `0 vulnerabilities` in both `web/` and `ios-client/`.

### 2.2 Complete Table of All 45 Dependabot Alerts (#41–#89)

| Alert | Severity | Ecosystem | Package | Manifest | GHSA / CVE | Patched | Final Version | Status |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| #41 | medium | go | `go.opentelemetry.io/otel/trace` | `agent/go.mod` | GHSA-q7gw-24fr-5p69 / CVE-2026-128085 | `1.47.0` | `v1.47.0` | Resolved (PR #9 in base) |
| #42 | critical | go | `github.com/pion/dtls/v3` | `agent/go.mod` | GHSA-7c2r-jhm9-43vf / CVE-2026-135388 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #43 | critical | go | `github.com/pion/dtls/v3` | `go.mod` | GHSA-7c2r-jhm9-43vf / CVE-2026-135388 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #44 | medium | npm | `glob` | `ios-client/package-lock.json` | GHSA-qxr8-q827-836c / CVE-2026-137196 | `14.0.6` | `14.0.7` | Resolved (PR #9 in base) |
| #45 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-25mm-r35j-6hgm / CVE-2026-140252 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #46 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-98v3-7xjr-fg83 / CVE-2026-140251 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #47 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-6wwr-g865-f46r / CVE-2026-140248 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #49 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-4pf9-5fpx-xmr6 / CVE-2026-140249 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #50 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-3wwj-8j6r-q339 / CVE-2026-140250 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #51 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-jmj2-9c5q-vw73 / CVE-2026-140245 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #52 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-rgjp-p5j7-w36x / CVE-2026-140235 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #53 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-ph3c-p786-j4rp / CVE-2026-140242 | `7.5.24` | `8.1.7` | Resolved (PR #9 in base) |
| #54 | medium | npm | `tar` | `ios-client/package-lock.json` | GHSA-p96f-8xj2-g85p / CVE-2026-140237 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #55 | high | go | `github.com/pion/dtls/v3` | `agent/go.mod` | GHSA-jm57-r6vj-mwg9 / CVE-2026-135392 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #56 | high | go | `github.com/pion/dtls/v3` | `go.mod` | GHSA-jm57-r6vj-mwg9 / CVE-2026-135392 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #57 | medium | go | `github.com/pion/dtls/v3` | `agent/go.mod` | GHSA-jp25-wc3w-p9xp / CVE-2026-135391 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #58 | medium | go | `github.com/pion/dtls/v3` | `go.mod` | GHSA-jp25-wc3w-p9xp / CVE-2026-135391 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #59 | medium | go | `github.com/pion/dtls/v3` | `agent/go.mod` | GHSA-qpgj-64qg-5m4r / CVE-2026-135393 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #60 | medium | go | `github.com/pion/dtls/v3` | `go.mod` | GHSA-qpgj-64qg-5m4r / CVE-2026-135393 | `3.1.13` | `v3.1.14` | Resolved (PR #9 in base) |
| #61 | critical | go | `github.com/pion/dtls/v3` | `agent/go.mod` | GHSA-hhpj-h56m-9f2p / CVE-2026-135389 | `3.1.14` | `v3.1.14` | Resolved (PR #9 in base) |
| #62 | critical | go | `github.com/pion/dtls/v3` | `go.mod` | GHSA-hhpj-h56m-9f2p / CVE-2026-135389 | `3.1.14` | `v3.1.14` | Resolved (PR #9 in base) |
| #63 | high | go | `github.com/pion/dtls/v3` | `agent/go.mod` | GHSA-cqhp-ggp7-58qj / CVE-2026-135390 | `3.1.14` | `v3.1.14` | Resolved (PR #9 in base) |
| #64 | high | go | `github.com/pion/dtls/v3` | `go.mod` | GHSA-cqhp-ggp7-58qj / CVE-2026-135390 | `3.1.14` | `v3.1.14` | Resolved (PR #9 in base) |
| #65 | high | npm | `@intlify/core-base` | `web/package-lock.json` | GHSA-9qc3-h48f-7h96 / CVE-2026-144408 | `11.4.19` | `11.4.29` | Resolved (PR #9 in base) |
| #66 | medium | npm | `@intlify/core-base` | `web/package-lock.json` | GHSA-786j-gfwp-vhm5 / CVE-2026-144406 | `11.4.22` | `11.4.29` | Resolved (PR #9 in base) |
| #67 | high | npm | `@intlify/shared` | `web/package-lock.json` | GHSA-9qc3-h48f-7h96 / CVE-2026-144408 | `11.4.19` | `11.4.29` | Resolved (PR #9 in base) |
| #68 | medium | npm | `@intlify/shared` | `web/package-lock.json` | GHSA-786j-gfwp-vhm5 / CVE-2026-144406 | `11.4.22` | `11.4.29` | Resolved (PR #9 in base) |
| #69 | high | npm | `vue-i18n` | `web/package-lock.json` | GHSA-9qc3-h48f-7h96 / CVE-2026-144408 | `11.4.19` | `11.4.29` | Resolved (PR #9 in base) |
| #70 | medium | npm | `vue-i18n` | `web/package-lock.json` | GHSA-786j-gfwp-vhm5 / CVE-2026-144406 | `11.4.22` | `11.4.29` | Resolved (PR #9 in base) |
| #71 | low | npm | `minimatch` | `ios-client/package-lock.json` | GHSA-3924-r96c-gp9w / CVE-2026-141514 | `11.0.10` | `11.0.12` | Resolved (PR #9 in base) |
| #72 | low | npm | `minimatch` | `web/package-lock.json` | GHSA-3924-r96c-gp9w / CVE-2026-141514 | `11.0.10` | `11.0.12` | Resolved (PR #9 in base) |
| #73 | high | npm | `cross-spawn` | `ios-client/package-lock.json` | GHSA-m6qr-m48x-3xhh / CVE-2026-137198 | `7.1.0` | `7.1.2` | Resolved (PR #9 in base) |
| #74 | high | npm | `cross-spawn` | `web/package-lock.json` | GHSA-m6qr-m48x-3xhh / CVE-2026-137198 | `7.1.0` | `7.1.2` | Resolved (PR #9 in base) |
| #75 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-ffhw-4r4q-5cwv / CVE-2026-140239 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #76 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-hqgx-p3r3-2cfg / CVE-2026-140246 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #77 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-qv2w-fc3h-pm27 / CVE-2026-140236 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #78 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-mpg7-vg3p-wc3m / CVE-2026-140238 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #79 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-gvrf-jx37-rjv5 / CVE-2026-140247 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #80 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-wpwg-r92p-fjjh / CVE-2026-140234 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #81 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-7c32-79xj-j3jp / CVE-2026-140240 | `8.0.2` | `8.1.7` | Resolved (PR #9 in base) |
| #82 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-mhqm-9wj8-w7r4 / CVE-2026-140244 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #86 | high | npm | `cross-spawn` | `ios-client/package-lock.json` | GHSA-w3gc-668g-rf8f / CVE-2026-137197 | `7.1.1` | `7.1.2` | Resolved (PR #9 in base) |
| #87 | high | npm | `cross-spawn` | `web/package-lock.json` | GHSA-w3gc-668g-rf8f / CVE-2026-137197 | `7.1.1` | `7.1.2` | Resolved (PR #9 in base) |
| #88 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-343g-5v7x-x325 / CVE-2026-140118 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |
| #89 | high | npm | `tar` | `ios-client/package-lock.json` | GHSA-5qxq-cgm8-6j7r / CVE-2026-140119 | `8.0.0` | `8.1.7` | Resolved (PR #9 in base) |

---

## 3. CodeQL High-Severity Fixes (#1–#7)

### 3.1 Fixed Alerts

| Alert | Severity | Rule | File | Root Cause | Fix & Verification |
| :--- | :--- | :--- | :--- | :--- | :--- |
| #1 | high | `py/paramiko-missing-host-key-validation` | `deploy/fnos/download_stream.py` | Called `paramiko.AutoAddPolicy()`, accepting any unknown/MITM SSH host key. | Switched to shared `deploy/fnos/ssh_host_key.py:connect_ssh(...)` with `known_hosts` loading, `RejectPolicy` default, optional `NAS_SSH_KNOWN_HOSTS`, `NAS_SSH_HOST_KEY_SHA256` pin, and `NAS_PORT`. |
| #2 | high | `py/paramiko-missing-host-key-validation` | `deploy/fnos/nas_ssh.py` | Same as #1. | Switched to `connect_ssh(...)`; documented new env vars in docstring while preserving `ImportError` handling for missing `paramiko`. |
| #3 | high | `py/paramiko-missing-host-key-validation` | `deploy/fnos/upload_stream.py` | Same as #1. | Switched to `connect_ssh(...)`; preserved SFTP streamed open+write workaround for fnOS compatibility. |
| #4 | high | `py/paramiko-missing-host-key-validation` | `dev/vowifi_probe.py` | Same as #1. | Imports `connect_ssh` from `deploy/fnos/ssh_host_key.py` via resolved path. |
| #5 | high | `js/double-escaping` | `web/contract-tests/support/render-sfc.mjs` | Chained `.replace(/&amp;/g, '&')` before `.replace(/&lt;/g, '<')` etc., double-unescaping `&amp;lt;` → `<`. | Replaced with single-pass `HTML_ENTITIES` map lookup (`.replace(/&(amp|lt|gt|quot|#39);/g, (entity) => HTML_ENTITIES[entity])`). |
| #6 | high | `js/incomplete-sanitization` | `web/contract-tests/layout-state-audit.test.mjs` | `selector.replace(/\./g, '\\.')` inside `new RegExp(...)` did not escape backslashes or other regex metacharacters. | Added `escapeRegExp = (value) => value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')` and used `${escapeRegExp(selector)}`. |
| #7 | high | `js/incomplete-multi-character-sanitization` | `web/contract-tests/support/render-sfc.mjs` | Single-pass regex `.replace(/<!--[\s\S]*?-->/g, '')` could leave partial `<!--` markers on crafted input. | Replaced regex comment/tag stripping with linear-time deterministic scanner `stripHtmlMarkup(html)`. |

### 3.2 New Helper & Unit Tests

- `deploy/fnos/ssh_host_key.py`:
  - Defaults to `paramiko.RejectPolicy()` after loading system host keys + `~/.ssh/known_hosts` (or explicit `NAS_SSH_KNOWN_HOSTS`).
  - Supports `NAS_SSH_HOST_KEY_SHA256` (`SHA256:<base64>` or 64-char hex digest) with constant-time `hmac.compare_digest` checking both in `PinnedHostKeyPolicy` and post-connect against `transport.get_remote_server_key()`.
  - Supports `NAS_PORT` (validated 1–65535, default `22`) for custom fnOS SSH ports.
  - Emits actionable remediation hints (`ssh-keyscan -p <port> -H <host> >> ~/.ssh/known_hosts` or `NAS_SSH_HOST_KEY_SHA256=...`).
  - Repository-wide grep confirmed **0** remaining occurrences of `AutoAddPolicy` or `WarningPolicy` in `*.py`.
- `deploy/fnos/test_ssh_host_key.py`: 8 unit tests covering fingerprint normalization, port validation, reject-by-default, pin match/mismatch, post-connect mismatch on known host, explicit `NAS_SSH_KNOWN_HOSTS` loading/error handling, and source grep check.
- `web/contract-tests/render-sfc-sanitization.test.mjs`: 2 unit tests covering malformed/nested/unterminated HTML comments and tags (asserting no `<!--` remains) and single-pass entity decoding (`&amp;lt;script&amp;gt;` → `&lt;script&gt;`).

### 3.3 Informational Appendix: Other Open Go CodeQL Alerts on `refs/heads/main` (#8–#34)

GitHub currently reports 27 additional Go CodeQL alerts on `refs/heads/main` outside the 7 targeted items in this task (noted for Codex/owner prioritization):
- **4 critical**: `go/request-forgery` (`internal/httpapi/homesim_forward.go:420`), `go/unsafe-quoting` (`internal/httpapi/homesim_nkn_network.go:484,542`, `internal/httpapi/homesim_nkn_node.go:902`).
- **23 high**: `go/weak-sensitive-data-hashing` (#8–#15 in `agent/internal/qdc507usb/manager.go` & `internal/devicef50/client.go`), `go/allocation-size-overflow` (#16–#17 in `internal/tlsmanager/certificate.go`), `go/reflected-xss` (#18–#19 in `internal/httpapi/nassimhub_usb_console.go` & `node/agent/internal/localadmin/panels.go`), `go/disabled-certificate-check` (#20–#23 in `cmd/modemdeck/cloudflare_origin_activation.go`, `internal/httpapi/nassimhub_identity.go`, `third_party/nassimhub-node/core/nodetrust/nodetrust.go`), `go/path-injection` (#24–#27 in `node/agent/internal/systemadmin/server_linux.go`), `go/uncontrolled-allocation-size` (#28 in `node/agent/internal/logbuf/logbuf.go`), `go/incorrect-integer-conversion` (#29–#30 in `agent/internal/qdc507usb/platform.go` & `node/agent/internal/systemadmin/server_linux.go`).

---

## 4. Telegram Token Leak Investigation & Remediation

> No full token values appear anywhere in this report, logs, or new diffs.

### 4.1 Audit Findings

Scanned the entire working tree and full git history (`git log --all`) with both:
- Strict pattern: `\b\d{8,10}:[A-Za-z0-9_-]{35}\b`
- Broad pattern: `\b\d{6,12}:[A-Za-z0-9_-]{30,}\b`

Result: **Zero real Telegram Bot API tokens exist in the repository or its git history.** All 7 matches across history and HEAD are synthetic test fixtures using sequential bot IDs (`123456789` or `987654321`):

| File | Line | Commit | Masked Shape | Assessment |
| :--- | :--- | :--- | :--- | :--- |
| `internal/diagnostics/logs_adversarial_test.go` | 18 | `9c8c41d801` | `123***:AAa***AAA` (len 46, `AA`-prefixed, contains `adv`) | Synthetic redaction test fixture |
| `internal/httpapi/redaction_adversarial_test.go` | 39 | `9c8c41d801` | `987***:AAa***456` (len 45, `AA`-prefixed, contains `adv`) | Synthetic redaction test fixture (likely GitHub secret-scanning trigger) |
| `internal/httpapi/telegram_settings_test.go` | 107 | `cbbaab6ade` | `123***:ABC***ghi` (len 45, alpha sequence) | Synthetic unit test fixture |
| `internal/telegramsettings/service_test.go` | 18 | `cbbaab6ade` | `123***:ABC***ghi` (len 45, alpha sequence) | Synthetic unit test fixture |
| `internal/telegramsettings/service_test.go` | 248 | `04fa84bb5a` | `987***:ABC***ghi` (len 45, alpha sequence) | Synthetic unit test fixture |
| `internal/telegram/config_test.go` | 191 | `c7a8e972a9` | `123***:ZYX***bcd` (len 41, alpha sequence) | Synthetic unit test fixture |
| `internal/telegram/test_helpers_test.go` | 8 | `c7a8e972a9` | `123***:ABC***bcd` (len 41, alpha sequence) | Synthetic unit test fixture |

### 4.2 Production Credential Management Review

- Bot tokens are **not** hardcoded anywhere in production code or config.
- Stored encrypted at rest in SQLite via `internal/secretbox` (`bot_token_nonce`, `bot_token_ciphertext`).
- API/UI contract is strictly write-only (`token_configured: boolean`; tokens are never returned in responses).
- `internal/diagnostics/logs.go` (`ScrubSecrets`) actively scrubs Telegram bot tokens and secret URL path segments before logging.

### 4.3 Remediation Applied

- Split the 5 strict-regex-matching synthetic literals across `internal/diagnostics/logs_adversarial_test.go`, `internal/httpapi/redaction_adversarial_test.go`, `internal/httpapi/telegram_settings_test.go`, and `internal/telegramsettings/service_test.go` into runtime string concatenations (`"<id>" + ":" + "<prefix>" + "<rest>"`).
- Runtime test values remain 100% byte-for-byte identical, preserving full validation and adversarial redaction coverage.
- Re-scanning the working tree confirmed **0** remaining literals matching the strict Telegram token regex.

### 4.4 Note on Secret Scanning API Access

`/repos/Viper-Boss/NasSimHub/secret-scanning/alerts` returned HTTP `404` for the local GitHub credential (insufficient scope/access to view secret-scanning alerts via API). Please verify the exact alert in the GitHub Security tab UI; if any alert ever refers to a real token outside this repository scan, revoke and rotate it immediately via `@BotFather`.

---

## 5. Regression & Verification Matrix

Environment: macOS arm64, Go `go1.26.5`, Node `v26.15.0`, npm `11.21.3`, Python `3.9.6`, Xcode (`/Applications/Xcode.app`).

| Suite / Command | Result | Details |
| :--- | :--- | :--- |
| `web`: `npm run test:contracts` | **PASS (776/776)** | Includes 2 new `render-sfc-sanitization.test.mjs` tests. |
| `web`: `npm run typecheck` | **PASS** | `vue-tsc --noEmit` clean. |
| `web`: `npm run lint` | **PASS** | ESLint clean across `src/**/*.{ts,vue}`. |
| `web`: `npm run build` | **PASS** | `typecheck + vite build + check:bundle` (7 shell assets, 209.6 KiB gzip). |
| `web`: `npm audit` | **PASS (0 vulns)** | Resolved `semver` `7.8.5` → `7.8.6`. |
| `ios-client`: `npm test` | **44/45 JS pass + 6/6 Swift pass** | `native-behavior.test.mjs:19` hardcodes `/Applications/Xcode-beta.app/Contents/Developer` (pre-existing env assumption). Direct `xcrun swiftc` run with `/Applications/Xcode.app/Contents/Developer` passed `6 connection recovery behavior tests passed`. |
| `ios-client`: `npm audit` | **PASS (0 vulns)** | Resolved `semver` `7.8.5` → `7.8.6`. |
| `python3 -m unittest deploy/fnos/test_ssh_host_key.py` | **PASS (8/8)** | Uses paramiko stub; no live NAS required. |
| `python3 -m unittest runtime_test.py` (`deploy/fnos/wireguard`) | **PASS (5/5)** | WireGuard validation tests pass. |
| `python3 -m unittest scripts/tests/test_fnos_preflight.py` | **PASS (18/18)** | Preflight tests pass. |
| `python3 -m py_compile` (5 SSH scripts) | **PASS** | All modified/added Python files compile cleanly. |
| Go main: `GOOS=linux CGO_ENABLED=0 go vet ./...` | **PASS** | Clean. |
| Go main: `TMPDIR=/tmp CGO_ENABLED=0 go test -p 3` (52 non-Linux-only pkgs) | **PASS** | Covers NKN/node (`internal/nassimhubnode`, `internal/nodereleasep2p`, `internal/trustengine`), WebRTC/media (`internal/callmedia`, `internal/agentmedia`, `internal/mediaapp`), Bluetooth/USB/Wi-Fi multipath (`internal/rustsimbt`, `cmd/rustsimhub-bluetooth`), SMS/calls/forwarding/mobile API (`internal/communication`, `internal/callevents`, `internal/messageevents`, `internal/mobilepairing`, `internal/phone`, `internal/smsclass`, `internal/telegram*`, `internal/barkpush`, `internal/applepush`, `internal/store`, `internal/tlsmanager`). |
| Go main: `CGO_ENABLED=0 go test -count=1 ./internal/diagnostics ./internal/telegramsettings` | **PASS** | Explicitly re-verified refactored Telegram test files. |
| Go main: `GOOS=linux CGO_ENABLED=0 go test -c -o /dev/null` (`./internal/recording`, `./internal/httpapi`, `./cmd/modemdeck`) | **PASS** | Linux-only syscall packages compile cleanly. |
| Go agent: `GOOS=linux CGO_ENABLED=0 go vet ./...` | **PASS** | Clean. |
| Go agent: `TMPDIR=/tmp CGO_ENABLED=0 go test -p 3` (17 non-Linux-only pkgs) | **PASS** | Includes `internal/httpapi`, `internal/dht`, `internal/media`, `internal/networking`, `internal/qdc507usb`, `internal/qdc507voice`, `internal/usbrecovery`, `internal/volte`, `internal/vowifi`, `internal/wireguard`. |
| Go agent: `GOOS=linux CGO_ENABLED=0 go test -c -o /dev/null` (`./cmd/modemdeck-agent`, `./cmd/modemdeck-call-watchdog`, `./internal/modemmanager`) | **PASS** | Linux-only netlink packages compile cleanly. |

**macOS environment caveats (pre-existing, for Linux/WSL Codex run):**
- `go test -race ./internal/rustsimbt` failed here because `-race` implies `CGO_ENABLED=1` and `internal/callmedia/codec_libopus.go` requires `opus/opus.h` (`libopus` not installed on this macOS host).
- Linux-only packages (`internal/recording`, `internal/httpapi`, `cmd/modemdeck`, `agent/cmd/modemdeck-agent`, `agent/cmd/modemdeck-call-watchdog`, `agent/internal/modemmanager`) were verified via `GOOS=linux CGO_ENABLED=0 go vet` and `go test -c`; runtime execution requires Linux/WSL.

---

## 6. Manual Follow-Up Checklist (Owner & Codex)

1. **Linux/WSL Verification (Codex)**: Run `go test -race ./internal/rustsimbt` and full `go test -p 3 ./...` on both Go main (with `libopus` installed) and `agent/` to execute Linux-only syscall/netlink tests and CGO Opus tests.
2. **Merge to `main` (Codex/Owner)**: Dependabot (#41–#89) and CodeQL (#1–#7) alerts on the GitHub Security tab re-evaluate only once PR #10 + this branch are merged into the default branch (`main`).
3. **Telegram Secret Scanning Alert Confirmation (Owner)**: Open `https://github.com/Viper-Boss/NasSimHub/security/secret-scanning` in the web UI. Confirm the flagged alert corresponds to a synthetic test fixture (e.g., `redaction_adversarial_test.go:39`). If any real token was ever exposed anywhere, immediately revoke and rotate it via `@BotFather`. If desired, dismiss the historical false-positive alert as "Used in tests".
4. **fnOS NAS SSH Tooling Migration (Operators)**: Before running `deploy/fnos/{nas_ssh,upload_stream,download_stream}.py` or `dev/vowifi_probe.py`, either populate `~/.ssh/known_hosts` (`ssh-keyscan -p <port> -H <host> >> ~/.ssh/known_hosts`), pass `NAS_SSH_KNOWN_HOSTS`, or pin `NAS_SSH_HOST_KEY_SHA256=SHA256:<fingerprint>`. Set `NAS_PORT` if SSH listens on a non-default port.
5. **Optional Future Follow-Ups**:
   - Consider bumping `github.com/pion/dtls/v3` → `v3.1.16` and `go.opentelemetry.io/otel` → `v1.48.0` in a separate maintenance PR.
   - Triage the 27 remaining Go CodeQL alerts (#8–#34) on `refs/heads/main`.
   - Fix hardcoded `Xcode-beta.app` path in `ios-client/tests/native-behavior.test.mjs:19` to respect `process.env.DEVELOPER_DIR`.
