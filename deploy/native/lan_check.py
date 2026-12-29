#!/usr/bin/env python3
"""Read-only checks. Host evidence cannot prove a different LAN client has access."""
import argparse
import http.client
import ipaddress
import json
import os
from pathlib import Path
import shutil
import ssl
import subprocess
import sys


def port(value):
    number = int(value)
    if not 1 <= number <= 65535:
        raise ValueError('invalid port')
    return number


def private(value):
    ip = ipaddress.IPv4Address(value)
    if not any(ip in ipaddress.ip_network(prefix) for prefix in
               ('10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16')):
        raise ValueError('expected private IPv4')
    return str(ip)


def listener(root, proto, number):
    states = set()
    inspected = False
    for suffix in ('', '6'):
        try:
            data = (root / (proto + suffix)).read_text('ascii')
        except OSError:
            continue
        inspected = True
        for line in data.splitlines()[1:]:
            fields = line.split()
            if len(fields) < 4 or fields[3] != ('0A' if proto == 'tcp' else '07'):
                continue
            addr, _, p = fields[1].partition(':')
            if p.upper() != f'{number:04X}':
                continue
            if suffix:
                states.add('ipv6')
            elif addr.upper().endswith('7F'):
                states.add('loopback')
            else:
                states.add('bound')
    for state in ('bound', 'ipv6', 'loopback'):
        if state in states:
            return state
    return 'not_seen' if inspected else 'unknown'


def query(args):
    cmd = shutil.which(args[0], path='/usr/sbin:/usr/bin:/sbin:/bin')
    if not cmd:
        return None
    try:
        return subprocess.run([cmd, *args[1:]], capture_output=True, text=True, timeout=3,
                              stdin=subprocess.DEVNULL, check=True).stdout
    except (OSError, subprocess.SubprocessError, UnicodeError):
        return None


def firewall(rules, number):
    if not rules:
        return 'unknown'
    for line in rules.splitlines():
        words = line.split()
        if '--dport' not in words or '-p tcp' not in line:
            continue
        i = words.index('--dport') + 1
        if i < len(words) and words[i] == str(number) and '-j ACCEPT' in line:
            return 'explicit_rule_seen'
    if '-P INPUT DROP' in rules or '-j REJECT' in rules or '-j DROP' in rules:
        return 'filtering_possible'
    return 'unverified'


def host(web, media, client=None, root=Path('/proc/net'), run=query):
    route = run(['ip', 'route', 'get', private(client)]) if client else None
    return dict(check='host', tcp=web, web_listener=listener(root,'tcp',web),
                media_udp=media, media_listener=listener(root,'udp',media) if media else 'not_configured',
                return_route=('not_tested' if not client else 'found' if route and ' dev ' in route
                              and not route.startswith(('blackhole','unreachable','prohibit')) else 'unconfirmed'),
                firewall=firewall(run(['iptables','-S']),web), lan_https='not_tested',
                two_way_audio='not_tested')


def peer(address, web, ca=None):
    conn = None
    try:
        context = ssl.create_default_context(cafile=ca)
        conn = http.client.HTTPSConnection(private(address), web, timeout=4, context=context)
        conn.request('GET', '/api/v1/health/ready')
        response = conn.getresponse()
        ok = response.status == 200 and json.loads(response.read(4096)).get('status') == 'ok'
        return 'ready' if ok else 'not_ready'
    except ssl.SSLCertVerificationError:
        return 'certificate_untrusted'
    except ssl.SSLError:
        return 'tls_failed'
    except ConnectionRefusedError:
        return 'refused'
    except TimeoutError:
        return 'timeout'
    except (OSError, ValueError, AttributeError, http.client.HTTPException):
        return 'unconfirmed'
    finally:
        if conn:
            conn.close()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--port', type=port, default=7577)
    p.add_argument('--media', type=port, default=os.getenv('MODEMDECK_CALL_MEDIA_UDP_PORT') or None)
    group = p.add_mutually_exclusive_group()
    group.add_argument('--client', type=private, help='check return route to this LAN client')
    group.add_argument('--peer', type=private, help='from a LAN client, verify this NAS HTTPS readiness')
    p.add_argument('--ca', help='verified public CA file on the LAN client')
    args = p.parse_args()
    if args.peer:
        result = peer(args.peer, args.port, args.ca)
        print(json.dumps(dict(check='client', lan_https=result, two_way_audio='not_tested')))
        return 0 if result == 'ready' else 1
    result = host(args.port, args.media, args.client)
    print(json.dumps(result, sort_keys=True))
    if result['web_listener'] != 'bound' or result['firewall'] == 'filtering_possible':
        print('Check the HTTPS bind address, Docker published ports and 1Panel rules. Verify from a LAN client. No rules changed.', file=sys.stderr)
    return 0


if __name__ == '__main__':
    sys.exit(main())
