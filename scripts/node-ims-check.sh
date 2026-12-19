#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Diagnostic only. Run over a trusted SSH session on one MSM8916 node.
# Never print raw modem replies, numbers, SIM identifiers or subscriber URIs.
set -eu
export LC_ALL=C
read_ims() {
  if reply=$(timeout 6 qmicli -d qrtr://0 "$1" 2>/dev/null); then
    printf '%s\n' "$reply"
  elif [ -c /dev/wwan0qmi0 ]; then
    timeout 6 qmicli -d /dev/wwan0qmi0 --device-open-proxy "$1" 2>/dev/null || true
  fi
}
reg=$(read_ims --imsa-get-ims-registration-status)
case "$reg" in
  *"Status: 'registered'"*) ;;
  *"Status: 'not-registered'"*) echo unregistered; exit ;;
  *) echo unknown; exit ;;
esac
rat=$(read_ims --imsa-get-ims-services-status | awk '
  /^[[:space:]]*Voice service[[:space:]]*$/ {voice=1; available=0; next}
  / service[[:space:]]*$/ {voice=0}
  voice && /Status:/ {available=($2=="\047available\047")}
  voice && available && /Technology:/ {print $2; exit}
')
case "$rat" in
  "'wwan'")
    if mmcli -m any -K --timeout=4 2>/dev/null | grep -Eq '^modem\.generic\.access-technologies\.value\[[0-9]+\] +: lte$'; then
      echo volte
    else
      echo unknown
    fi ;;
  "'wlan'"|"'iwlan'") echo vowifi ;;
  *) echo unknown ;;
esac
