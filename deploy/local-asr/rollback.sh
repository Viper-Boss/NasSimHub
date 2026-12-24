#!/bin/sh
# Preserves the model and package for inspection. Does not restart the API.
set -eu
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ]
unit=/etc/systemd/system/nassimhub-asr.service
drop=/etc/systemd/system/nassimhub-api.service.d/90-local-asr.conf
for item in "$unit" "$drop"; do
    if [ -e "$item" ]; then
        cmp -s "$(basename "$item")" "$item" || {
            echo "Refusing to remove modified file $item" >&2
            exit 1
        }
    fi
done
if [ -e "$drop" ]; then rm -- "$drop"; fi
if [ -e "$unit" ]; then
    systemctl disable --now nassimhub-asr.service
    rm -- "$unit"
fi
systemctl daemon-reload
echo "Offline ASR disabled. Restart nassimhub-api.service to clear its environment."
echo "The package under /vol2/nassimhub-asr has been retained."
