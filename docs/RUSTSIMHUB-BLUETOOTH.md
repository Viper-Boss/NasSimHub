# RustSimHub via Classic Bluetooth

This optional NasSimHub provider connects one explicitly assigned AirSIM gateway
line to a paired RustSimHub stick. The gateway still checks its existing local
accounts and line assignments. The caller can read device state, incoming SMS
and call history, handle calls, and use the existing NasSimHub downstream
AirSIM PCM path. SMS writes, arbitrary network requests and internet sharing
are outside this provider. There are no new listening TCP ports.

## Pairing and host

The discovery command `rustsimhub-bluetooth inspect STICK_MAC` reads the
RustSimHub BLE advertisement cached by the N1's BlueZ scanner. It decodes the
Wi-Fi IPv4 address, eMMC capacity in MiB, running A/B slot and firmware version.
The MAC is the address observed by BlueZ. Missing values stay unknown.
Discovery data is informational and does not authorize a connection.

Build with `go build ./cmd/rustsimhub-bluetooth`. Use the encrypted BlueZ bond
and turn on the stick's NasSimHub mode. The current firmware candidate still
uses a maintenance-pinned N1 Bluetooth address. On the stick's owner page,
open the NasSimHub pairing window. It has a separate six-digit code, lives
for two minutes, and can create only one durable NAS binding. On the N1,
run the command as the same effective UID that will read the credential:

```sh
rustsimhub-bluetooth pair-confirmed STICK_MAC APPROVED_LINE_ID /private/peer.json /run/rustsimhub-bt
```

The command displays the inspected stick information before reading the
six-digit code on stdin. The directory must already be private
(0700). Do not pass the code in an argument. The file is created once with
0600 permissions; it is not printed or overwritten. If pairing's result is
unknown, check the list of pairings on RustSimHub and revoke an orphaned
NasSimHub binding as the stick administrator before requesting a new code.

For a native NasSimHub process that can use host Bluetooth, omit the final
socket-directory argument, then set `MODEMDECK_RUSTSIMHUB_BT_CONFIG` to the
private config path. On a native systemd installation, use a service drop-in
and keep the private file under the service user's persistent data directory.

Build the native API with CGO and libopus, as in the production
`Dockerfile`. The main binary initializes the Opus factory during startup.
For a static ARM64 build, use an ARM64 compiler and libopus, `CGO_ENABLED=1`,
`-tags=netgo,osusergo`, and
`-ldflags="-s -w -linkmode=external -extldflags=-static"`. Launch the
resulting binary against a disposable data directory and check API
liveness and administrator access before switching the installed release.

Run this read-only check as the service user before configuring the gateway:

```sh
runuser -u nassimhub -- rustsimhub-bluetooth status /var/lib/nassimhub/rustsimhub-bluetooth/peer.json
```

The command makes one signed request, with a ten-second deadline, and prints
the line state, operator, firmware and signal strength. The native service must
allow `AF_BLUETOOTH` if its systemd unit uses an address-family allowlist.
For Docker, create a host directory with mode 0700,
and run the following host process under the same UID mapped into the container:

```sh
rustsimhub-bluetooth relay STICK_MAC /private/bt-host-sockets
```

Add `docker-compose.rustsimhub-bluetooth.yml` to the existing Compose files.
Set `MODEMDECK_RUSTSIMHUB_BT_CONFIG_FILE` and
`MODEMDECK_RUSTSIMHUB_BT_HOST_SOCKETS` to the two host paths. The host process
uses RFCOMM; the container gets only the two private Unix sockets and its
own credential. The config's line ID must be assigned to the authorized
NasSimHub account and selected in the existing AirSIM settings. This change
does not register a new line in the native web/Node device catalog.
The existing AirSIM gateway remains subject to its original allowed private
network access rules. Do not publish its plaintext ports on the Internet.

## Concurrent radio validation

### Native pairing API

In the NasSimHub administrator settings, open **RustSimHub Bluetooth**
(`/settings/rustsimhub-bluetooth`). Scan, select the stick, check its details
and choose an assigned line. Enter the current six-digit code from the
stick's owner console and confirm. Use **Verify connection** to test the
saved credential on the stick.

The native API process must run on the Bluetooth host, be allowed to use BlueZ
and RFCOMM, and have a writable private profile directory assigned via
`MODEMDECK_RUSTSIMHUB_BT_PROFILES`. Existing administrator authentication and
request-origin validation apply.

| Method | API path | Result |
| --- | --- | --- |
| GET | `/api/v1/settings/rustsimhub-bluetooth` | Availability and installed bindings (MAC and line ID) |
| POST | `/api/v1/settings/rustsimhub-bluetooth/scan` | A bounded Bluetooth scan followed by a list of matching RustSimHub advertisements |
| POST | `/api/v1/settings/rustsimhub-bluetooth/pair` | Verify the one-time code, save the paired profile and activate it for the assigned gateway line |
| GET | `/api/v1/settings/rustsimhub-bluetooth/verify?line_id=...` | Check a saved binding over authenticated Bluetooth using a fresh challenge |

For pairing, send JSON with `candidate` copied verbatim from the scan,
`line_id` assigned to the signed-in administrator, and `code` as a string of
six ASCII digits. Display the candidate's `mac`, `wifi_ip`, `capacity_mib`,
`boot_slot` and `firmware_version` before confirmation. An absent field is
unknown. The API checks the same BlueZ advertisement again before submitting
the code. Existing authenticated encrypted Bluetooth transport and the
stick's owner-opened pairing window are required.

Success returns HTTP 201 with the MAC and line ID. Verification returns
`verified: true` only after a fresh device proof. Credentials and the code
are never returned. The stick can report an expired or replaced pairing window
(`bluetooth_pairing_window_closed`) or reject a code
(`bluetooth_pairing_code_rejected`). Open a new window for the first error
and check the current code for the second. On `bluetooth_pairing_unknown`, check the stick's binding
status and the verification result before issuing another request. If the stick
bound successfully and the N1 did not persist it, the stick owner can unbind
and generate a new code. The API never resubmits the claim automatically.

To rebind to the same line, first unlink NasSimHub in the stick's owner
console and generate a fresh code. Select the same stick on the NasSimHub
page and choose **Confirm rebind**. The API accepts `replace_existing: true`
only for the same MAC and line. It replaces the saved credential after the
stick accepts the fresh code. A denied or interrupted claim leaves the prior
profile in place, and other lines keep their existing call state.

### Gateway profiles

In Settings, the RustSimHub Bluetooth switch controls pairing, verification,
and Bluetooth access to existing gateway lines. Turning it off retains the
stored bindings. Finish an active Bluetooth call before turning it off.
Select **Bind device only** to establish and verify a binding without an existing
communications line. An assigned line is still required for call routing.

For a native gateway with multiple sticks, set
`MODEMDECK_RUSTSIMHUB_BT_PROFILES` to a dedicated directory owned by the API
service user (mode 0700). Keep a separate mode 0600 JSON profile for each stick
and assign each one a different authorized NasSimHub line. The gateway loads
up to seven profiles on startup. It rejects duplicate Bluetooth peers, line
IDs and host socket directories. Each profile keeps its own credential and
call ownership. The existing AirSIM connection still selects its line in
Settings. Registering Bluetooth lines in the main communications workspace
is a separate integration step.

With Docker, use `docker-compose.rustsimhub-bluetooth-profiles.yml` and set
`MODEMDECK_RUSTSIMHUB_BT_PROFILES_DIR` and
`MODEMDECK_RUSTSIMHUB_BT_HOST_SOCKETS` to the host paths. Start one existing
`relay` per stick using a different subdirectory of the host socket root.
Set each profile's socket directory to its matching container path under
`/run/rustsimhub-bt`. Use either the single-profile or the multi-profile
deployment settings.

Keep one private configuration per stick. Test several already-enrolled
sticks with a read-only status request to each:

```sh
runuser -u nassimhub -- rustsimhub-bluetooth status-all /private/one.json /private/two.json
```

The command checks up to seven distinct peers within a shared ten-second
deadline. It reports each line independently and exits unsuccessfully if any
peer did not return status. It does not open media, edit pairings, or change
the AirSIM gateway's selected line. For a real N1 capacity test, start
with two sticks, continue up to the controller's active-link limit, and verify
that links overlap on the controller. Check media stability separately under
concurrent voice load.

## Validation

`go test -race ./internal/rustsimbt` uses two in-memory application streams to
exercise sealed pairing, signed device and SMS reads, signed dialing, strict
per-downstream call ownership, media in both directions, hangup and an
ambiguous reply without retries. This does not measure N1 radio performance,
its firmware, cross-device pairing or physical call quality.
