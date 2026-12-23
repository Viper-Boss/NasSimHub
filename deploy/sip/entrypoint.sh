#!/bin/sh
set -eu
umask 077
state=/sip-state
runtime=/run/nassimhub-sip
etc=$runtime/etc
user=${MODEMDECK_SIP_ARI_USER:-nassimhub}
port=${MODEMDECK_SIP_ARI_PORT:-18088}
password=$(cat /run/secrets/sip-ari-password)
case "$user" in
    ""|*[!a-zA-Z0-9_-]*) echo "Invalid ARI username" >&2; exit 1 ;;
esac
case "$password" in
    ""|*[!a-zA-Z0-9_-]*) echo "Invalid ARI password" >&2; exit 1 ;;
esac
test "${#password}" -ge 24
case "$port" in
    ""|*[!0-9]*) echo "Invalid ARI port" >&2; exit 1 ;;
esac
test "$port" -ge 1024 && test "$port" -le 65535
module_dir=$(find /usr/lib -type d -path '*/asterisk/modules' -print -quit)
test -n "$module_dir"
mkdir -p "$etc" "$runtime"/log "$runtime"/spool "$runtime"/var "$runtime"/db "$runtime"/keys "$runtime"/agi
for i in $(seq 1 60); do
    if test -f "$state/current/pjsip_nassimhub.conf" && test -f "$state/current/extensions_nassimhub.conf"; then break; fi
    sleep 1
done
test -f "$state/current/pjsip_nassimhub.conf"
test -f "$state/current/extensions_nassimhub.conf"
cat >"$etc/asterisk.conf" <<EOF
[directories]
astetcdir=$etc
astmoddir=$module_dir
astvarlibdir=/usr/share/asterisk
astdbdir=$runtime/db
astkeydir=$runtime/keys
astdatadir=/usr/share/asterisk
astagidir=$runtime/agi
astspooldir=$runtime/spool
astrundir=$runtime
astlogdir=$runtime/log
[files]
astctl=asterisk.ctl
EOF
cat >"$etc/modules.conf" <<'EOF'
[modules]
autoload=yes
noload=chan_dahdi.so
noload=chan_sip.so
EOF
cat >"$etc/http.conf" <<EOF
[general]
enabled=yes
bindaddr=127.0.0.1
bindport=$port
EOF
cat >"$etc/ari.conf" <<EOF
[general]
enabled=yes
pretty=no
[$user]
type=user
read_only=no
password=$password
EOF
unset password
printf '[general]\nrtpstart=19000\nrtpend=19255\n' >"$etc/rtp.conf"
printf '[logfiles]\nconsole => notice,warning,error\n' >"$etc/logger.conf"
printf '#include "%s/current/pjsip_nassimhub.conf"\n' "$state" >"$etc/pjsip.conf"
printf '[general]\nstatic=yes\nwriteprotect=yes\n#include "%s/current/extensions_nassimhub.conf"\n' "$state" >"$etc/extensions.conf"
exec asterisk -C "$etc/asterisk.conf" -f -g
