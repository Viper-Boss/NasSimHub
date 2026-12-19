#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Diagnostic only. Run over a trusted SSH session on one MSM8916 node.
# Never print raw modem replies, numbers, SIM identifiers or subscriber URIs.
set -eu
export LC_ALL=C
read_ims() {
  if reply=$(timeout 6 qmicli -d qrtr://0 "$1" 2>/dev/null); then
    printf '%s\n' "$reply"
  elif [ -c /dev/wwan0qmi0 ] && reply=$(timeout 6 qmicli -d /dev/wwan0qmi0 --device-open-proxy "$1" 2>/dev/null); then
    printf '%s\n' "$reply"
  fi
}

# Failed commands and contradictory fields cannot establish voice service.
registration() {
  read_ims --imsa-get-ims-registration-status | awk '
    /^[[:space:]]*Status:/ { count++; state=$2 }
    END {
      if (count == 1 && state == "\047registered\047") print "registered"
      else if (count == 1 && state == "\047not-registered\047") print "unregistered"
      else print "unknown"
    }'
}
reg=$(registration)
case "$reg" in
  registered) ;;
  unregistered) echo unregistered; exit ;;
  *) echo unknown; exit ;;
esac
rat=$(read_ims --imsa-get-ims-services-status | awk '
  /^[[:space:]]*Voice service:?[[:space:]]*$/ { voice=1; sections++; next }
  / service:?[[:space:]]*$/ { voice=0 }
  voice && $1=="Status:" { status++; available=($2=="\047available\047") }
  voice && $1=="Technology:" { technologies++; tech=$2 }
  END { if (sections==1 && status==1 && technologies==1 && available) print tech }')
result=unknown
case "$rat" in
  "'wwan'")
    if modem=$(timeout 5 mmcli -m any -K --timeout=4 2>/dev/null) &&
       printf '%s\n' "$modem" | awk '
          /^[[:space:]]*modem\.generic\.access-technologies\.value\[[0-9]+\][[:space:]]*:/ {
            count++
            if ($NF=="lte") lte++
          }
          END {exit !(count==1 && lte==1)}'
    then
      result=volte
    fi ;;
  "'wlan'"|"'iwlan'") result=vowifi ;;
esac
if [ "$result" != unknown ] && [ "$(registration)" != registered ]; then
  result=unknown
fi
echo "$result"
