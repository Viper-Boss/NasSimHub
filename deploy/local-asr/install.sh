#!/bin/sh
# New installs only. The main API is deliberately not restarted here.
set -eu
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ] && [ "$(uname -m)" = aarch64 ] || exit 1
root=/vol2/nassimhub-asr
unit=/etc/systemd/system/nassimhub-asr.service
drop=/etc/systemd/system/nassimhub-api.service.d/90-local-asr.conf
for item in "$root" "$unit" "$drop"; do
    if [ -e "$item" ] || [ -L "$item" ]; then
        echo "Refusing to replace $item" >&2
        exit 1
    fi
done
mountpoint -q /vol2 || { echo "Verify /vol2 is mounted" >&2; exit 1; }
[ "$(systemctl show -p LoadState --value nassimhub-api.service)" = loaded ]
[ "$(systemctl show -p LoadState --value nassimhub-asr.service)" = not-found ]
pid=$(systemctl show -p MainPID --value nassimhub-api.service)
if [ "$pid" != 0 ] && grep -zq '^NASSIMHUB_LOCAL_ASR_URL=' "/proc/$pid/environ"; then
    echo "API has an existing NASSIMHUB_LOCAL_ASR_URL. Leaving it unchanged." >&2
    exit 1
fi
if systemctl show -p Environment --value nassimhub-api.service | grep -q 'NASSIMHUB_LOCAL_ASR_URL='; then
    echo "Existing API unit setting. Leaving it unchanged." >&2
    exit 1
fi
sha256sum -c SHA256SUMS >/dev/null
/usr/bin/python3 -IB -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",18089)); s.close()'
umask 022
mkdir -m 0755 "$root"
trap 'echo "Install incomplete. Check systemctl status nassimhub-asr and run sh rollback.sh." >&2' EXIT
cp -R asr.py libvosk.so vosk-model-small-cn-0.22 Apache-2.0.txt README.md rollback.sh nassimhub-asr.service 90-local-asr.conf SHA256SUMS install.sh "$root/"
chown -R root:root "$root"
chmod -R u=rwX,go=rX "$root"
(cd "$root" && sha256sum -c SHA256SUMS >/dev/null)
install -m 0644 nassimhub-asr.service "$unit"
systemctl daemon-reload
systemctl enable --now nassimhub-asr.service
/usr/bin/python3 -IB - <<'PY'
import http.client, json, time
for attempt in range(45):
    try:
        c = http.client.HTTPConnection("127.0.0.1", 18089, timeout=2)
        c.request("GET", "/healthz")
        r = c.getresponse()
        if r.status == 200 and json.load(r).get("ready"):
            break
    except (OSError, http.client.HTTPException):
        pass
    time.sleep(1)
else:
    raise SystemExit("ASR not ready")
PY
systemctl is-active --quiet nassimhub-asr.service
install -D -m 0644 90-local-asr.conf "$drop"
systemctl daemon-reload
trap - EXIT
echo "Local ASR ready. Restart nassimhub-api.service during the API upgrade."
