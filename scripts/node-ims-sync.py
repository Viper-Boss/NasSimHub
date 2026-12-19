#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Refresh a dated IMS observation for a paired LAN node. No SIM writes."""
import argparse
import datetime
import getpass
import http.client
import http.cookies
import ipaddress
import json
from pathlib import Path
import ssl
import subprocess


def probe(ip, ssh_user, certificate):
    # The address is an IPv4Address, never a shell fragment. No NAS session
    # data travels over SSH. Require a known host as well as the pairing pin.
    script = Path(__file__).with_name('node-ims-check.sh').read_text(encoding='utf-8')
    verify = f"""set -eu
ip -o -4 addr show | awk '{{print $4}}' | cut -d/ -f1 | grep -Fxq '{ip}'
timeout 6 openssl s_client -connect {ip}:7602 </dev/null 2>/dev/null | openssl x509 -outform DER | sha256sum | cut -d' ' -f1
"""
    output = subprocess.run(
        ['ssh', '-T', '-oBatchMode=yes', '-oStrictHostKeyChecking=yes',
         '-oForwardAgent=no', '-oClearAllForwardings=yes', '-oConnectTimeout=6',
         '-l', ssh_user, str(ip), 'sh -s'],
        input=(verify + script).encode(), stdout=subprocess.PIPE,
        timeout=45, check=True,
    ).stdout.decode('ascii').splitlines()
    if len(output) != 2 or output[0] != certificate:
        raise RuntimeError('Device certificate or response mismatch')
    if output[1] not in {'volte', 'vowifi', 'unregistered', 'unknown'}:
        raise RuntimeError('Unexpected voice response')
    return output[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('nas', type=ipaddress.IPv4Address)
    parser.add_argument('node', type=ipaddress.IPv4Address)
    parser.add_argument('--port', default=7577, type=int)
    parser.add_argument('--ca', required=True, help='Trusted NAS CA certificate')
    parser.add_argument('--ssh-user', required=True)
    args = parser.parse_args()
    if not args.node.is_private or args.node.is_loopback or args.node.is_unspecified:
        parser.error('Expected a paired LAN IPv4 address')
    ctx = ssl.create_default_context(cafile=args.ca)
    session = '/api/v1/session'
    fleet = '/api/v1/nodes/rustsimhub-transport'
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
        devices = request(fleet, dict(action='list'))['devices']
        matches = [d for d in devices if d['online'] and d['registered']
                   and d['paths'].get('wifi', {}).get('address') == str(args.node)]
        if len(matches) != 1:
            raise RuntimeError('Expected one registered, paired LAN node')
        device = matches[0]
        result = probe(args.node, args.ssh_user, device['paths']['wifi']['certificate'])
        sample = dict(result=result, line_epoch=device['line_epoch'],
                      checked_at=datetime.datetime.now(datetime.timezone.utc).isoformat())
        saved = request(fleet, dict(action='voice_check', id=device['id'], voice_check=sample))
        if not saved.get('saved'):
            raise RuntimeError('NAS did not confirm the observation')
        print('IMS observation saved:', result)
    finally:
        request(session)


if __name__ == '__main__':
    main()
