# Home communications guide

[简体中文](communications-32.md) · [Project overview](../../README.en.md) · [Companion RustSimHub branch](https://github.com/Viper-Boss/RustSimHub/tree/codex/communications-32)

This guide covers the `codex/communications-32` source branch. You can run the [offline checks](#offline-checks) without a physical SIM. No production installation is implied.

## Set up a household

1. Open **Devices → SIM nodes** and check both management connectivity and network registration. Give each SIM a recognizable name. In the control center, add the plan, purpose and expiry to the SIM profile.
2. If a stick already forwards messages, keep its rules, enable collection on the NAS and leave additional NAS forwarding off. Sending and call control have independent permissions. Preview changes before applying them to several devices.
3. Register the handsets in **Devices → SIP**, create a group and select that group for the first ring on the incoming SIM. When someone picks up, the other extensions stop ringing. Enable transfer keys only on lines that need them.
4. Select the answering mode in the control center and configure what happens after the final ring. A SIP fallback alone does not turn on recording, transcription or remote notifications.

## 1–8 · Connectivity and diagnosis

| # | Where to look | How to interpret it |
| --- | --- | --- |
| 1 | Node details | Management, SIM, network, SMS, calls and IMS are independent. Management can stay online during a network search. Unverified identity cannot authorize service. |
| 2 | Boot timeline | Seconds since boot for Wi-Fi association, modem, SIM, network, IMS and resets. Times refer to first observations. Missing samples stay unknown. |
| 3 | IMS hints | Check service availability, registration, roaming, voice readiness and observed bearer separately. An LTE icon alone cannot establish that a call used VoLTE. |
| 4 | Current and previous boot | Review the observed reset count, last timestamp, reason category and recovery interval. Rotated or unavailable logs may omit events. |
| 5 | Recent changes | The NAS retains up to 64 transitions with snapshots per node across service restarts. The history excludes phone numbers, message bodies and raw modem logs. |
| 6 | Operations and notifications | Persistent faults trigger alerts. Brief retries and scheduled upgrades are suppressed. Recovery requires fresh evidence. A lost connection or missing temperature reading cannot clear an alarm. |
| 7 | [Four-node checks](../../scripts/test-communications.py) | Simulate concurrency, connection loss, restart, SIM replacement, incoming calls and a failed first upgrade that halts the queue. |
| 8 | Health score | Review the individual deductions for connectivity, capabilities, signal, temperature, storage, resets and recent outages. Samples are required. The score cannot predict call quality. |

The health service supplies kernel boot evidence. Core reports first observations for each SIM. Older installations with an app-only update may lack `radio_boot`. The page keeps the available readings and leaves the rest unconfirmed.

## 9–16 · SIM profiles, cost controls and maintenance

| # | Control | What to expect |
| --- | --- | --- |
| 9 | SIM profile | Store number, carrier, region, plan, purpose, notes and expiry. After detaching the old line, verify the card and choose a ready target with no profile. An ICCID mismatch, existing target rules or stale revision blocks the move. |
| 10 | Outbound suggestions | Examine the reasons before dialing. Ranking uses the destination, prefix, preferred carrier, time, signal, availability and recent remaining minutes. |
| 11 | Primary and backup lines | An unavailable primary may lead to a proposed eligible backup. Confirm the destination including its country code. An uncertain dial result never triggers an automatic second call. |
| 12 | Activity reminders | Review calls, texts, activity, recorded top-ups and cycle dates. Recording a top-up does not make a payment. Check the carrier's actual requirements. |
| 13 | Allowances | Inspect balance, data, minutes and SMS from recognized carrier messages. Correct values manually where needed. Unknown values stay empty. |
| 14 | Roaming protection | Restrict NAS calls and outgoing texts per SIM. With protection enabled, the relevant operation is blocked when home registration cannot be confirmed. The stick enforces its own data policy. The NAS displays fresh evidence and never enables roaming data for you. |
| 15 | Batch permissions | Preview collection, sending, call control and additional forwarding for up to 16 idle nodes. Export a redacted comparison. The apply step checks the SIM generation, previous settings and call state again. Refresh a stale preview. |
| 16 | Maintenance window | Set a daily interval in the operations time zone. Overnight intervals are supported. Unattended upgrades and recovery defer while busy, on a call or uncertain. An upgrade already submitted remains under observation. |

A RustSimHub device ID plus a SIM generation cannot identify the physical card. After operator confirmation the NAS moves the profile, plan history, routing safeguards, applicable forwarding rules and labels for an unlabeled target. Existing target labels take precedence. Prior communications, hardware configuration, credentials, device grants and the stick's own rules stay in place.

## 17–24 · Home phones, voicemail and recordings

| # | Feature | How to use it |
| --- | --- | --- |
| 17 | Incoming routes | Select the SIM, first group, later extensions, per-round delay and no-answer action. The preview shows start and end times. Answering stops subsequent rings. |
| 18 | Extension groups | Ring together, in order or on a single extension. Edits update the routes that reference a group. |
| 19 | Internal calls | Dial a registered extension directly, for example 201 to 202. The call stays on the local PBX. |
| 20 | Transfers | Use `**extension#` for direct transfer or `***extension#` for private consultation. After the target answers, press `#` to complete or `*` to return. After 60 seconds without confirmation the PBX tries to return to the original extension if still available. |
| 21 | Standalone voicemail | Upload a 1–25 second mono 16-bit PCM WAV at 8, 16, 24, 44.1 or 48 kHz. Explain recording and any transcription in the greeting. Preview audio, manage messages and optionally notify without sending the content. |
| 22 | AI answering | Manual answering is the default. Standalone voicemail can use local transcription. AI mode uses the configured service for greetings, transcription, summaries and action items. Sending content to notification channels requires a separate choice. |
| 23 | Call quality | Inspect uplink and downlink levels, silence, suspected clipping, loss and jitter. Muting or missing samples cannot establish silence. The browser cannot measure the remote earpiece. |
| 24 | Recordings | Preview waveforms, change speed, seek and jump by transcript segment. Synchronized text requires timestamps. Favorites are per account. Administrator protection is checked before deleting recordings or associated calls. |

Standalone voicemail requires no external AI. For local transcription, point `NASSIMHUB_LOCAL_ASR_URL` at a numeric loopback address reachable by the service. AI mode uses `NASSIMHUB_AI_BASE_URL`. External services require HTTPS and `NASSIMHUB_AI_KEY`. Configure `/audio/speech`, `/audio/transcriptions` and `/chat/completions` as needed. Confirm consent for recording, transcription, processing and sharing before enabling them. The admin inbox retains the latest 30 entries. Review its text separately when deleting audio.

## 25–32 · Messages

| # | Feature | How to use it |
| --- | --- | --- |
| 25 | All messages | Local labels cover banking, parcels, purchases, travel, billing and security. Multiple labels can apply. A sender signature alone cannot authenticate the sender. |
| 26 | Code vault | Review by platform and expiry. Copying hides the code. Missing validity defaults to an estimated five minutes. Expired entries cannot be copied and can leave the vault automatically. Original texts remain. |
| 27 | Search | Combine keywords, dates, SIM, sender, amount, category and code purpose. Check the scanned count and load more pages for sparse matches. |
| 28 | Forwarding timeline | Admins can inspect receipt, sync, rule evaluation, forwarding ownership, attempts, responses and retries. Nodes return authorized summaries for the requested page. Provider acceptance does not establish handset delivery. |
| 29 | Forwarding preview | Try a sample text to identify matches, shadowed rules, duplicate destinations, paused channels and stick ownership. The preview never queues or sends. |
| 30 | Extracted actions | Copy pickup codes, flights, train numbers, bill dates and card repayment dates. Check the source message when needed. |
| 31 | Spam and overrides | Use sender lists, keywords, marketing patterns and similarity clusters. Restore a message or return to rule-based classification. Changes affect the account's view and preserve shared messages and forwarding policy. |
| 32 | Archive and export | Save a filtered or selected set in a private encrypted archive. Restore CSV or JSON. HTML is an offline reading copy. Imports trigger no forwarding, notifications or live codes. |

Keep plaintext exports private. One operation handles up to 25,000 entries or 32 MiB, in batches of at most 250. Duplicates match on line, peer, direction, time and body. An interrupted import can be repeated. Deleting a personal archive copy leaves the shared source intact. Existing line permissions apply.

## Offline checks

On Linux use the project's Go and Node versions, populate the Go module cache and run `npm ci` in `web` first. Omit `--web` for the Go checks only. The runner uses simulated SIMs and local data.

```sh
python3 scripts/test-communications.py --race --web
```

The runner checks the expected cases in each group and reports missing, skipped or renamed cases. The [isolated SIP checks](../../scripts/test-sip-asterisk.sh) use a real Asterisk process with virtual extensions. With Asterisk, Python and the required dependencies installed, run on a Linux host supporting unprivileged network namespaces.

```sh
unshare -Urn bash -c 'ip link set lo up && bash scripts/test-sip-asterisk.sh'
```

Field acceptance remains separate. Check boot evidence on both boards, SIM moves, simultaneous ringing, two-way listening, external transcription and delivery, actual roaming controls and rollback on representative hardware.
