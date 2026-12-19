#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
set -eu
probe=$(dirname "$0")/../node-ims-check.sh
dir=$(mktemp -d)
trap 'rm -f "$dir/qmicli" "$dir/mmcli"; rmdir "$dir"' EXIT
cat > "$dir/qmicli" <<'EOF'
#!/bin/sh
case "$*" in
  *--imsa-get-ims-registration-status) echo "Status: '$REG'" ;;
  *--imsa-get-ims-services-status)
    printf "SMS service\n Status: 'available'\n Technology: 'wwan'\n"
    printf "Voice service\n Status: '%s'\n Technology: '%s'\n" "$VOICE" "$ACCESS"
    printf "Video service\n Status: 'available'\n Technology: 'wwan'\n" ;;
  *) exit 2 ;;
esac
EOF
cat > "$dir/mmcli" <<'EOF'
#!/bin/sh
echo "modem.generic.access-technologies.value[1] : $RAT"
EOF
chmod 700 "$dir/qmicli" "$dir/mmcli"
check() {
  actual=$(PATH="$dir:$PATH" REG="$1" VOICE="$2" ACCESS="$3" RAT="$4" sh "$probe")
  test "$actual" = "$5" || { echo "Expected $5, got $actual"; exit 1; }
}
check registered available wwan lte volte
check registered available wlan lte vowifi
check registered unavailable wwan lte unknown
check registered available wwan umts unknown
check not-registered available wwan lte unregistered
check unknown available wwan lte unknown
echo '6 IMS checks passed'
