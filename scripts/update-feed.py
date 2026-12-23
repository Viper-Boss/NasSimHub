#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Sign the small update feed that lets installations find a release without GitHub.

Publish the output beside the packages. The first installation that reads it
stores it on the BitTorrent DHT (BEP 44) and every later one keeps it alive.
The feed only describes packages: each package still carries its own signature.
"""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess
import tempfile
import time

PIECE = 256 << 10
PRODUCTS = {
    'nassimhub': (re.compile(r'nassimhub-linux-(arm64|amd64)\.tgz'), 96 << 20),
    'rustsimhub': (re.compile(r'rustsimhub-(ufi003-v02|ufi001c)-[1-9][0-9]{0,14}\.rshapp'), (24 << 20) + 8192 + 76),
}


def bencode(value):
    if isinstance(value, int):
        return b'i%de' % value
    if isinstance(value, str):
        value = value.encode('ascii')
    if isinstance(value, bytes):
        return b'%d:%s' % (len(value), value)
    if isinstance(value, list):
        return b'l' + b''.join(map(bencode, value)) + b'e'
    return b'd' + b''.join(bencode(k) + bencode(v) for k, v in sorted(value.items())) + b'e'


def info_hash(name, data):
    """The canonical torrent every holder of the package derives from the file."""
    pieces = b''.join(hashlib.sha1(data[i:i + PIECE]).digest() for i in range(0, len(data), PIECE))
    return hashlib.sha1(bencode({'length': len(data), 'name': name, 'piece length': PIECE, 'pieces': pieces})).digest()


def openssl(*args):
    return subprocess.run(['openssl', *map(str, args)], check=True, timeout=60, stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE).stdout


def build(product, channel, tag, key, files, sequence=None):
    pattern, limit = PRODUCTS[product]
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._+-]{0,95}', tag) or channel not in ('stable', 'beta') or not files:
        raise ValueError('invalid release')
    with tempfile.TemporaryDirectory(prefix='update-feed-') as directory:
        work = Path(directory)
        raw = Path(key).read_bytes()
        if len(raw) == 32:  # the seed format of the RustSimHub updater
            Path(work / 'key.der').touch(mode=0o600)
            (work / 'key.der').write_bytes(bytes.fromhex('302e020100300506032b657004220420') + raw)
            private = ('-inkey', work / 'key.der', '-keyform', 'DER')
        else:
            private = ('-inkey', key)
        public = openssl('pkey', '-in', private[1], *(('-inform', 'DER') if len(private) > 2 else ()), '-pubout', '-outform', 'DER')
        if len(public) != 44 or public[:12] != bytes.fromhex('302a300506032b6570032100'):
            raise ValueError('an Ed25519 release key is required')
        (work / 'public').write_bytes(public)
        entries = []
        for path in sorted(map(Path, files)):
            data = path.read_bytes()
            if not pattern.fullmatch(path.name) or not 0 < len(data) <= limit:
                raise ValueError('unexpected package ' + path.name)
            entry = {'n': path.name, 'l': len(data), 's': hashlib.sha256(data).digest(), 'h': info_hash(path.name, data)}
            if product == 'nassimhub':
                signature = Path(str(path) + '.sig')
                openssl('pkeyutl', '-verify', '-rawin', '-pubin', '-inkey', work / 'public', '-keyform', 'DER', '-sigfile', signature, '-in', path)
                entry['g'] = signature.read_bytes()
            entries.append(entry)
        value = bencode({'t': tag, 'p': int(channel == 'beta'), 'f': entries})
        if len(value) > 1000:
            raise ValueError('the DHT cannot carry this many packages')
        salt = product + '/' + channel
        sequence = int(time.time()) if sequence is None else sequence
        (work / 'message').write_bytes(b'4:salt' + bencode(salt) + b'3:seqi%de1:v' % sequence + value)
        signature = openssl('pkeyutl', '-sign', '-rawin', *private, '-in', work / 'message')
        return bencode({'k': public[12:], 'salt': salt, 'seq': sequence, 'sig': signature, 'v': value})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--product', required=True, choices=PRODUCTS)
    parser.add_argument('--channel', required=True, choices=('stable', 'beta'))
    parser.add_argument('--tag', required=True, help='exact GitHub release tag')
    parser.add_argument('--signing-key', required=True, type=Path)
    parser.add_argument('--out', required=True, type=Path, help='directory for PRODUCT-update.feed')
    parser.add_argument('files', nargs='+', type=Path)
    args = parser.parse_args()
    feed = build(args.product, args.channel, args.tag, args.signing_key, args.files)
    target = args.out / (args.product + '-update.feed')
    with target.open('xb') as output:
        output.write(feed)
    print(target)


if __name__ == '__main__':
    main()
