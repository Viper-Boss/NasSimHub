#!/usr/bin/env python3
"""Verify signed artifacts and exercise native switches only under a temporary root."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('native', ROOT/'deploy/native/nsh-native.py')
native = importlib.util.module_from_spec(spec)
spec.loader.exec_module(native)
PRIVATE = re.compile(rb'-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----\s+[A-Za-z0-9+/=]{16,}')
ARCHES = ('amd64','arm64')


def check(ok, reason):
    if not ok:
        raise ValueError(reason)


def public_only(file):
    check(not file.is_symlink() and file.is_file(), 'unexpected link or missing file')
    check(not PRIVATE.search(file.read_bytes()), 'private material detected')


def review_file(p, tones):
    check(not p.name.lower().endswith(('.key','.pem','.sqlite','.db','.p12','.pfx','.env')), 'unexpected private file')
    if p.suffix.lower() in {'.ogg','.wav','.mp3','.opus','.aac','.webm','.m4a'}:
        check(hashlib.sha256(p.read_bytes()).digest() in tones, 'unexpected recording')
    public_only(p)


def simulate(old, new, tag):
    # Only the health probe and service control are mocked. The real native
    # switch and status code must restore the old symlink on a failed probe.
    with patch.object(native,'ROOT',new.parent), patch.object(native,'restart',native.switch):
        native.switch(old)
        with patch.object(native,'healthy',return_value=True):
            check(native.activate(old,new,tag)=='success' and (new.parent/'current').resolve()==new,'activation failed')
        native.switch(old)
        with patch.object(native,'healthy',side_effect=[False,True]):
            check(native.activate(old,new,tag)=='rollback' and (new.parent/'current').resolve()==old,'rollback failed')


def rehearse(folder, public, tag, stage):
    manifest = json.loads((folder/'compatibility-manifest.json').read_text())
    test = stage == 'test'
    check(manifest['version']==tag and manifest['test_key'] is test,'wrong tag or key class')
    check(native.version(tag)>native.version(manifest['minimum_supported_version_advisory']),'minimum version mismatch')
    if stage!='test':
        check(('-' in tag)==(stage=='preview'),'channel mismatch')
    public_only(public)
    packages = {f'nassimhub-linux-{a}.tgz' for a in ARCHES}
    assets = packages | {n+'.sig' for n in packages} | {'nassimhub-update.feed'}
    allowed = assets | {'compatibility-manifest.json','SHA256SUMS'}
    if test:
        allowed.update({'TEST-ONLY','TEST-ONLY-public.pem'})
    check({p.name for p in folder.iterdir()}==allowed, 'unexpected, missing or test-only artifact')
    for p in folder.iterdir():
        public_only(p)
    sums = sorted((folder/'SHA256SUMS').read_text().splitlines())
    check(sums==sorted(hashlib.sha256((folder/n).read_bytes()).hexdigest()+'  '+n for n in assets),'checksum mismatch')
    check(sorted(manifest['artifacts'],key=lambda row:row['name'])==
          [dict(name=n,bytes=(folder/n).stat().st_size,sha256=hashlib.sha256((folder/n).read_bytes()).hexdigest())
           for n in sorted(packages)],'inconsistent manifest')
    tones = {hashlib.sha256(p.read_bytes()).digest() for subdir in ('notifications','tones','ringtones')
             for p in (ROOT/'web/src/assets'/subdir).glob('*.ogg') if not p.is_symlink()}
    for arch in ARCHES:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            old = root/'previous'
            (old/'web').mkdir(parents=True)
            (old/'web/modemdeck-build.json').write_text(json.dumps({'version':manifest['minimum_supported_version_advisory']}))
            archive = folder/f'nassimhub-linux-{arch}.tgz'
            native.verify(archive,public)
            new = root/'candidate'
            native.unpack(archive,new,tag,arch)
            for p in new.rglob('*'):
                if p.is_file():
                    review_file(p,tones)
            simulate(old,new,tag)
    subprocess.run(['go','test','-count=1','-run','^TestStagedNASFeed$','./internal/autoupdate'],cwd=ROOT,
                   env=dict(os.environ,NSH_STAGE_DIR=str(folder),NSH_STAGE_PUBLIC=str(public),NSH_STAGE_TAG=tag),check=True)
    print(json.dumps({'tag':tag,'stage':stage,'architectures':ARCHES,'feed':'verified',
                      'activation':'simulated','rollback':'simulated','hardware':'untested','published':False}))


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('folder',type=Path)
    parser.add_argument('--public',required=True,type=Path)
    parser.add_argument('--tag',required=True)
    parser.add_argument('--stage',required=True,choices=['test','pilot','preview','stable'])
    args = parser.parse_args()
    rehearse(args.folder.resolve(),args.public.absolute(),args.tag,args.stage)
