#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Refresh a dated IMS observation for paired LAN nodes. No SIM writes."""
import argparse
import datetime
import getpass
import http.client
import http.cookies
import ipaddress
import json
from pathlib import Path
import re
import ssl
import subprocess
import sys
import time

FLEET = '/api/v1/nodes/rustsimhub-transport'
LAN = tuple(map(ipaddress.IPv4Network, ('10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16')))
RESULTS = {'volte', 'vowifi', 'unregistered', 'unknown'}


def private_ip(value):
    address = ipaddress.IPv4Address(value)
    if not any(address in network for network in LAN):
        raise ValueError('Expected private IPv4')
    return address


def probe(ip, ssh_user, certificate):
    # The address is an IPv4Address, never a shell fragment. No NAS session
    # data travels over SSH. Require a known host as well as the pairing pin.
    ip = private_ip(ip)
    if not re.fullmatch(r'[a-f0-9]{64}', certificate):
        raise ValueError('Invalid certificate pin')
    script = Path(__file__).with_name('node-ims-check.sh').read_text(encoding='utf-8')
    verify = f"""set -eu
ip -o -4 addr show | awk '{{print $4}}' | cut -d/ -f1 | grep -Fxq '{ip}'
pin=$(timeout 6 openssl s_client -connect {ip}:7602 </dev/null 2>/dev/null | openssl x509 -outform DER | sha256sum | cut -d' ' -f1)
test "$pin" = '{certificate}'
echo "$pin"
"""
    output = subprocess.run(
        ['ssh', '-T', '-oBatchMode=yes', '-oStrictHostKeyChecking=yes',
         '-oForwardAgent=no', '-oClearAllForwardings=yes', '-oConnectTimeout=6',
         '-l', ssh_user, str(ip), 'sh -s'],
        input=(verify + script).encode(), stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL, timeout=50, check=True,
    ).stdout.decode('ascii').splitlines()
    if len(output) != 2 or output[0] != certificate:
        raise RuntimeError('Device certificate or response mismatch')
    if output[1] not in RESULTS:
        raise RuntimeError('Unexpected voice response')
    return output[1]


def now():
    return datetime.datetime.now(datetime.timezone.utc)


def current(request, ip):
    devices = request(FLEET, dict(action='list'))['devices']
    matches = [d for d in devices if d['paths'].get('wifi', {}).get('address') == str(ip)]
    if len(matches) != 1:
        raise RuntimeError('Expected one pairing')
    d = matches[0]
    seen = datetime.datetime.fromisoformat(d['last_seen'].replace('Z', '+00:00'))
    if (d['online'] is not True or d['registered'] is not True or d['in_call'] is not False
            or type(d['line_epoch']) is not int or d['line_epoch'] < 1
            or not -5 <= (now() - seen).total_seconds() <= 30):
        raise RuntimeError('Node busy, offline or stale')
    return (d['id'], d['line_epoch'], d['paths']['wifi']['certificate'].lower()), seen


def sync_one(request, node, ssh_user):
    before, seen = current(request, node)
    checked = now()
    result = probe(node, ssh_user, before[2])
    # Wait for a new NAS poll after the probe, even if the previous line
    # snapshot was recently updated. Compare NAS timestamps to NAS timestamps.
    after, barrier = current(request, node)
    if before != after:
        raise RuntimeError('Pairing changed')
    deadline = time.monotonic() + 14
    while time.monotonic() < deadline:
        time.sleep(1)
        after, latest = current(request, node)
        if before != after:
            raise RuntimeError('Pairing changed')
        if latest > max(seen, barrier):
            break
    else:
        raise RuntimeError('No new poll')
    if not 0 <= (now() - checked).total_seconds() <= 105:
        raise RuntimeError('Expired sample')
    sample = dict(result=result, line_epoch=before[1], checked_at=checked.isoformat())
    saved = request(FLEET, dict(action='voice_check', id=before[0], voice_check=sample))
    if saved.get('saved') is not True:
        raise RuntimeError('NAS did not confirm the observation')
    return result


def sync_batch(request, nodes, ssh_user):
    failed = 0
    for index, node in enumerate(nodes, 1):
        try:
            result = sync_one(request, node, ssh_user)
        except (OSError, ValueError, TypeError, KeyError, AttributeError, RuntimeError,
                http.client.HTTPException, http.cookies.CookieError, subprocess.SubprocessError):
            # An SSH error, NAS error body or malformed response may include
            # credentials, serials and addresses. Never print exception text.
            print(f'设备 {index} · 未确认，请检查配对、驻网、时钟及 SSH 授权', file=sys.stderr)
            failed += 1
        else:
            print(f'设备 {index} · 已保存 · {result}')
    return int(failed > 0)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('nas')
    parser.add_argument('node', nargs='+', help='One to sixteen paired LAN IPv4 addresses')
    parser.add_argument('--port', default=7577, type=int)
    parser.add_argument('--ca', required=True, help='Trusted NAS CA certificate')
    parser.add_argument('--ssh-user', required=True)
    args = parser.parse_args()
    try:
        args.nas = private_ip(args.nas)
        nodes = [private_ip(value) for value in args.node]
    except ValueError:
        parser.error('Expected private LAN IPv4 addresses')
    if len(nodes) > 16 or len(nodes) != len(set(nodes)) or args.nas in nodes:
        parser.error('Expected 1–16 distinct nodes separate from the NAS')
    if not 1 <= args.port <= 65535 or not re.fullmatch(r'[a-zA-Z_][a-zA-Z0-9_.-]{0,63}', args.ssh_user):
        parser.error('Invalid port or SSH user')
    ctx = ssl.create_default_context(cafile=args.ca)
    session = '/api/v1/session'
    cookies = http.cookies.SimpleCookie()
    headers = {'Content-Type': 'application/json', 'Origin': f'https://{args.nas}:{args.port}'}

    def request(path, payload=None):
        conn = http.client.HTTPSConnection(str(args.nas), args.port, context=ctx, timeout=30)
        try:
            headers['Cookie'] = '; '.join(m.OutputString(attrs=[]) for m in cookies.values())
            conn.request('POST' if payload else 'DELETE', path,
                         json.dumps(payload).encode() if payload else None, headers)
            response = conn.getresponse()
            if not 200 <= response.status < 300:
                raise RuntimeError(f'NAS HTTP {response.status}')
            for cookie in response.headers.get_all('Set-Cookie', []):
                cookies.load(cookie)
            return json.loads(response.read(1048576) or b'{}')
        finally:
            conn.close()

    login = request(session, dict(username=input('NAS username: '), password=getpass.getpass()))
    if not login.get('authenticated') or not login.get('csrf_token'):
        raise RuntimeError('NAS login failed')
    headers['X-ModemDeck-CSRF'] = login['csrf_token']
    try:
        return sync_batch(request, nodes, args.ssh_user)
    finally:
        request(session)


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (OSError, ValueError, TypeError, KeyError, AttributeError, RuntimeError,
            http.client.HTTPException, http.cookies.CookieError, EOFError):
        sys.exit('NAS 操作未确认，请检查证书、管理员权限、时钟及会话状态。')
