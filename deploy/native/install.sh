#!/bin/sh
set -eu
# Install only after the operator supplies an independently verified public key.
test "$(id -u)" = 0
test "$#" = 1
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
test -f "$1"
test ! -e /etc/nassimhub/native-release.pub
test -x /opt/nassimhub/current/modemdeck
openssl pkey -pubin -in "$1" -text -noout | grep -q ED25519
install -d -m 755 /usr/local/lib/nassimhub
if [ ! -d /etc/nassimhub ]; then install -d -m 755 /etc/nassimhub; fi
install -m 0644 "$1" /etc/nassimhub/native-release.pub
install -m 0755 "$here/nsh-native.py" /usr/local/lib/nassimhub/nsh-native
install -m 0755 "$here/lan_check.py" /usr/local/lib/nassimhub/lan_check.py
install -m 0644 "$here/nassimhub-native.path" "$here/nassimhub-native.service" /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now nassimhub-native.path
python3 -I /usr/local/lib/nassimhub/lan_check.py || echo 'Check LAN access manually.' >&2
