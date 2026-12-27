<div align="center">

# NasSimHub

**One NAS for all your SIMs. Read texts, take calls and check each line from a browser.**

[简体中文](README.md) · [Try it](#local-demo) · [Deploy](#deploy-on-a-nas) · [Pair](#pair-a-rustsimhub-stick) · [FAQ](#faq)

[![CI](https://github.com/Viper-Boss/NasSimHub/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Viper-Boss/NasSimHub/actions/workflows/ci.yml)
[![Linux](https://img.shields.io/badge/Linux-x86__64%20%2F%20ARM64-146782)](deploy/README.md)
[![License](https://img.shields.io/badge/License-PolyForm%20NC%20%2B%20AGPLv3-6355b5)](NOTICE.md)

<a href="docs/images/guide/en-home.png"><img src="docs/images/guide/en-home.png" alt="Dashboard with four lines, masked numbers, signal strength, recent texts and NAS resource usage" width="100%"></a>

<sub>Four-line demo · <a href="docs/images/guide/en-mobile.png">Mobile layout</a> · <a href="docs/images/guide/en-home.png">Full size</a> · <a href="https://github.com/Viper-Boss/RustSimHub">RustSimHub</a></sub>

</div>

NasSimHub is a self-hosted console for cellular devices. Each stick maintains its own mobile connection. The NAS brings messages, calls and device status together. Keep one SIM for incoming texts, use another for calls, and give family members access to specific lines.

**Already forwarding texts from a stick?** Leave **Sync messages** on and **Also forward from NAS** off. You can read new messages on the NAS while the stick continues to deliver notifications.

[Home communications guide](docs/guide/communications-32.en.md) · Check node health, choose a backup line, set up a ring group and manage recordings and message archives on this branch. Includes offline checks.

## From a text to a callback

| Find a message | Return a call |
| --- | --- |
| [![Inbox with recent verification codes, line labels and a conversation](docs/images/guide/en-messages.png)](docs/images/guide/en-messages.png) | [![Incoming call details with the source SIM and a recording player](docs/images/guide/en-calls.png)](docs/images/guide/en-calls.png) |
| Check recent codes, filter by line or unread status, then check the SIM label before replying. | Check which SIM took the call and when. If recording was enabled, play the matching segment here. |

Screenshots show the web client at [3e338be](https://github.com/Viper-Boss/NasSimHub/commit/3e338be0ca5852db2f4e83a1c1522e7a48924fe0) with synthetic data and masked numbers. Messages, codes, resource usage and addresses are illustrative.

## Local demo

Try the interface with Node.js 24. The demo uses sample data, requires no SIM and cannot place cellular calls or send texts.

```sh
git clone https://github.com/Viper-Boss/NasSimHub.git
cd NasSimHub/web
npm ci
VITE_MODEMDECK_FIXTURE=1 npm run dev -- --host 127.0.0.1 --port 5174 --strictPort
```

In Windows PowerShell, run `.\preview.cmd` after `npm ci` in place of the last line. Open the [local demo](http://127.0.0.1:5174/) and press `Ctrl+C` to stop it.

## Deploy on a NAS

Use Linux on x86_64 or ARM64 with Docker Engine and the Compose plugin. Before an upgrade, back up the database, pairing profiles, certificates and keys. Keep a working release available for rollback.

> [!IMPORTANT]
> The default `simple` mode disables host modem services including ModemManager and takes control of local modems. On a shared host, review [advanced mode](deploy/README.md#advanced-mode) first. On fnOS, check the data and recording mounts in the [fnOS preflight guide](deploy/fnos/README.md) (Chinese).

Run `./install.sh --help` from the repository root. On a dedicated host where the installer can manage all modems, run `sudo ./install.sh --git` to build and install this checkout. The default listener is local only. Open the [HTTPS console](https://localhost:7577) on the host to create the administrator account. For LAN access, configure `--bind-address` and `--tls-hosts` and trust the corresponding certificate.

## Pair a RustSimHub stick

1. On a trusted LAN, sign in to the stick and check that its SIM is registered and its NAS TLS service is available. On NasSimHub, open **Devices → SIM node pairing**.
2. Pick a discovered device or enter its private IPv4 address. Verify the address and enter the **stick administrator’s** credentials. A compatible, unbound stick can pair in one step. Use advanced pairing to verify a certificate fingerprint manually.
3. Choose permissions and select **Verify and pair**. Check the line and number on the dashboard before adding another stick.

[![Device address, administrator sign-in and the four permissions for a SIM node](docs/images/guide/en-sim-nodes.png)](docs/images/guide/en-sim-nodes.png)

| Per-device permission | Default | Effect |
| --- | --- | --- |
| Sync messages | On | Copy new incoming messages to the NAS. Switching this off keeps history and disables additional NAS forwarding. |
| Send SMS | On | Send texts through this SIM. Switch it off for a receive-only line. |
| Manage calls | On | Dial, answer and hang up from the NAS. End any active call before changing this setting. |
| Also forward from NAS | Off | Run matching NAS rules as well. Overlapping destinations can receive duplicate notifications. |

Each stick authorizes one NAS at a time. When moving to another NAS, check the existing authorization on the stick. Removing a local entry does not revoke it. Keep the device management port and TLS port 7602 off the public internet.

## Devices and clients

Standard SIP desk phones can use the [SIP home phone system](docs/SIP-HOME-PHONE.md) with independent extensions, SIM routes and incoming ring groups.

| Connection | Use case | What to check |
| --- | --- | --- |
| [RustSimHub](docs/RUSTSIMHUB-MANAGED.md) | Manage UFI001C and UFI003_MB_V02 sticks | Check each device’s permissions, signal and health. Configured paths prefer USB networking, then Wi-Fi, then Bluetooth. [Transport details](docs/rustsimhub-multitransport.md) |
| USB modem | Directly attached QDC507 or EG25-G | Voice depends on firmware, audio interfaces and carrier support. Test call control and audio in both directions separately. |
| ZTE F50 | Status, SMS and traffic | Access uses the device HTTP interface. Features vary by firmware. Use a voice-capable modem for calls. |
| [AirSIM for iPhone](docs/AIRSIM-COMPAT.md) | Access selected lines from a phone | Each pairing can authorize up to 32 lines. That limit describes access, not simultaneous calls. |

**Field check · 19 December 2026**　Four previously paired sticks reconnected and registered after an ARM64 fnOS upgrade. All four lines reported a number, signal strength and call and SMS capabilities. Their permissions were unchanged. No live calls, outgoing SMS or concurrent call tests were performed. [What we verified](docs/guide/field-check.md#english)

## FAQ

<details>
<summary><strong>Why is a number visible but the signal bars are empty?</strong></summary>

The number may come from a saved line setting. The signal meter needs a fresh reading for the registered SIM. Check the device connection, cellular registration and support for signal reporting on both ends. A missing sample does not mean zero signal.

</details>

<details>
<summary><strong>How do I tell identical sticks apart?</strong></summary>

Assign distinct names and colors. If a number is missing, select the device and enter its international number under **SIM → My number**. The NAS stores it locally. Check it again after changing SIMs. [Number and IMS checks](docs/node-voice-and-number.md)

</details>

<details>
<summary><strong>Can I get message alerts with the page closed?</strong></summary>

Yes. Turn on **Control center → Mobile & members → Background notifications** to get new messages and missed calls as system notifications. It needs an HTTPS address with a trusted certificate, and both the browser and the NAS must reach the browser vendor's push service. [Details (Chinese)](docs/web-push.md)

</details>

<details>
<summary><strong>Can two NAS pass messages to each other?</strong></summary>

Yes. Pair them once under **Network → NAS direct link**. They find each other on the public BitTorrent network and exchange new messages and missed calls directly and encrypted, with no public IP or server in between. Whether a direct link works depends on both routers and carriers. It is verified in simulated networks, not yet on real carrier networks. [Details (Chinese)](docs/nas-direct.md)

</details>

<details>
<summary><strong>Why did the call connect without audio?</strong></summary>

Check browser trust for the HTTPS certificate, microphone permission and audio output. Then check modem audio routing, line permissions and media connectivity. LTE registration and signal bars alone cannot verify VoLTE, Wi-Fi calling or two-way audio. [Call control](docs/call-ownership-and-convergence.md)

</details>

## Development and licensing

Run `npm test`, `npm run lint` and `npm run build` in `web/`. Run `go test ./...` in both the repository root and `agent/`. See the [CI workflow](.github/workflows/ci.yml) for build dependencies.

NasSimHub builds on [ModemDeck](https://github.com/human-agent65535/ModemDeck). Derived components retain [PolyForm Noncommercial 1.0.0](LICENSE) for noncommercial use only. Original NasSimHub additions are licensed under [GNU AGPL v3](LICENSE-AGPL.txt). Check the [licensing scope](NOTICE.md) and retain the [third-party notices](THIRD_PARTY_NOTICES.md) and [upstream attribution](UPSTREAM.md) when distributing.

[Historical hardware and build notes](https://github.com/Viper-Boss/NasSimHub/blob/3e338be0ca5852db2f4e83a1c1522e7a48924fe0/README.md) · [Deployment guide](deploy/README.md) · [Issues](https://github.com/Viper-Boss/NasSimHub/issues)
