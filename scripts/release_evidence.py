#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Compare local NAS release records. Never fetch, sign, deploy or approve a release."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess

ROOT = Path(__file__).resolve().parents[1]
TAG = re.compile(r'v(0|[1-9]\d{0,6})\.(0|[1-9]\d{0,6})\.(0|[1-9]\d{0,6})(?:-(beta|rc)\.([1-9]\d{0,5}))?', re.ASCII)
SHA = re.compile(r'[a-f0-9]{40}(?:[a-f0-9]{24})?')
RUN = re.compile(r'https://github\.com/[\w.-]+/[\w.-]+/actions/runs/[1-9]\d*(?:/attempts/[1-9]\d*)?(?:/job/[1-9]\d*)?', re.ASCII)
PLATFORMS = ('go', 'web', 'deploy', 'android', 'swift')
ARCHES = ('amd64', 'arm64')
MATCH, UNKNOWN, WRONG, FAILED = 'matched', 'unverified', 'mismatch', 'failed'


def version(tag):
    m = TAG.fullmatch(tag)
    if not m:
        return None
    a, b, c, stage, n = m.groups()
    return int(a), int(b), int(c), {'beta': 1, 'rc': 2, None: 3}[stage], int(n or 0)


def git(repo, *args):
    # No ref updates, replacement commits, remote helpers or lazy object fetch.
    env = dict(os.environ, GIT_ALLOW_PROTOCOL='', GIT_NO_LAZY_FETCH='1',
               GIT_NO_REPLACE_OBJECTS='1', GIT_OPTIONAL_LOCKS='0', GIT_TERMINAL_PROMPT='0')
    for key in ('GIT_DIR', 'GIT_WORK_TREE', 'GIT_COMMON_DIR', 'GIT_OBJECT_DIRECTORY'):
        env.pop(key, None)
    p = subprocess.run(['git', '-C', str(repo), *args], env=env, timeout=10,
                       stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, stdin=subprocess.DEVNULL)
    return p.stdout.decode('utf-8').strip() if p.returncode == 0 else ''


def read(path):
    if not path or not path.exists():
        return ''
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 2**20:
        raise ValueError
    return path.read_text(encoding='utf-8-sig').strip()


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError
        result[key] = value
    return result


def obj(value):
    if not isinstance(value, dict):
        raise ValueError
    return value


def load(path, last=False):
    raw = read(path)
    if not raw:
        return {}
    return obj(json.loads(raw.splitlines()[-1] if last else raw, object_pairs_hook=unique))


def compare(pairs):
    missing = False
    for actual, expected in pairs:
        if actual is None or actual == '' or expected is None or expected == '':
            missing = True
        elif type(actual) is not type(expected) or actual != expected:
            return WRONG
    return UNKNOWN if missing else MATCH


def document(text, tag, install):
    # An unversioned README alone cannot attest to the candidate version.
    token = r'(?<![\w.-])v?' + re.escape(tag[1:]) + r'(?![\w.-])'
    if not text:
        return UNKNOWN
    if not re.search(token, text):
        return WRONG if re.search(r'(?m)^#{1,6}\s+.*?(?<![\w.])v?\d+\.\d+\.\d+(?![\w.])', text) else UNKNOWN
    if install:
        return MATCH if re.search(r'\binstall\.sh\b|\bnsh-native\.py\b', text) else UNKNOWN
    sections = re.split(r'(?m)^#{1,6}\s+', text)[1:]
    for section in sections:
        heading, _, body = section.partition('\n')
        if re.search(token, heading) and body.strip():
            return MATCH
    return UNKNOWN


def ci_history(rows, sha):
    if not isinstance(rows, list):
        raise ValueError
    history, seen = [], set()
    status = UNKNOWN
    for index, item in enumerate(rows):
        row = obj(item)
        url, result = row.get('url') or '', row.get('result')
        valid_url = bool(RUN.fullmatch(url))
        identity = compare([(row.get('sha'), sha)])
        if url and (not valid_url or url in seen):
            identity = WRONG
        elif not url and identity == MATCH:
            identity = UNKNOWN
        seen.add(url)
        if result not in ('success', 'failure', 'cancelled', 'skipped', 'pending', 'timed_out'):
            result = 'unverified'
        entry = {'attempt': index + 1, 'result': result, 'identity': identity}
        if valid_url:
            entry['url'] = url
        if result == 'cancelled':
            entry['reason'] = 'runner_shortage' if row.get('reason') == 'runner_shortage' else 'unspecified'
        history.append(entry)
        status = {'success': MATCH, 'failure': FAILED, 'timed_out': FAILED}.get(result, UNKNOWN)
    if any(h['identity'] == WRONG for h in history):
        status = WRONG
    elif any(h['identity'] != MATCH for h in history):
        status = UNKNOWN
    return status, history


def physical(record, action, tag, sha):
    row = obj(record.get(action, {}))
    if record.get('kind') != 'physical':
        return UNKNOWN
    status = compare([(record.get('sha'), sha), (record.get('tag'), tag)])
    if status != MATCH:
        return status
    if row.get('result') == 'failure':
        return FAILED
    if row.get('result') != 'success' or not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]{0,95}', row.get('ref', '')):
        return UNKNOWN
    if action == 'rollback':
        restored = row.get('restored_tag')
        if not restored:
            return UNKNOWN
        if not version(restored) or version(restored) >= version(tag):
            return WRONG
    return MATCH


def audit(args):
    tag, stage, repo = args.tag, args.stage, args.repo
    if not version(tag):
        raise ValueError
    main = git(repo, 'rev-parse', '--verify', 'refs/remotes/origin/main^{commit}')
    target = git(repo, 'rev-parse', '--verify', 'refs/tags/' + tag + '^{commit}')
    if any(s and not SHA.fullmatch(s) for s in (main, target)):
        raise ValueError
    sha = target or main

    def blob(name):
        return git(repo, 'cat-file', 'blob', sha + ':' + name) if sha else ''

    checks = {
        'main_tag': compare([(main, target)]),
        'version': compare([(blob('VERSION'), tag[1:])]),
        'channel': UNKNOWN if stage == 'test' else compare([('-' in tag, stage == 'preview')]),
        'install_guide': document(read(args.install) if args.install else blob('README.md'), tag, True),
        'changelog': document(read(args.changelog) if args.changelog else blob('CHANGELOG.md'), tag, False),
    }
    record = load(args.records)
    checks['records'] = compare([(record.get('tag'), tag), (record.get('stage'), stage), (record.get('sha'), sha)])
    expected = {'tag': tag, 'stage': stage, 'architectures': list(ARCHES), 'feed': 'verified',
                'activation': 'simulated', 'rollback': 'simulated', 'hardware': 'untested', 'published': False}
    rehearsal = load(args.rehearsal, last=True)
    checks['native_rehearsal'] = compare((rehearsal.get(k), v) for k, v in expected.items())

    ci, hardware = obj(record.get('ci', {})), obj(record.get('hardware', {}))
    histories = {}
    for name in PLATFORMS:
        checks['ci.' + name], histories[name] = ci_history(ci.get(name, []), sha)
    for arch in ARCHES:
        for action in ('install', 'rollback'):
            checks[arch + '.' + action] = physical(obj(hardware.get(arch, {})), action, tag, sha)

    status = next((s for s in (WRONG, FAILED, UNKNOWN) if s in checks.values()), MATCH)
    return {'tag': tag, 'stage': stage, 'main_sha': main or None, 'tag_sha': target or None,
            'status': status, 'checks': checks, 'ci_history': histories,
            'release_ready': False, 'published': False}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--tag', required=True)
    parser.add_argument('--stage', choices=['test', 'pilot', 'preview', 'stable'], required=True)
    parser.add_argument('--repo', type=Path, default=ROOT)
    for name in ('records', 'rehearsal', 'install', 'changelog'):
        parser.add_argument('--' + name, type=Path)
    args = parser.parse_args(argv)
    try:
        report = audit(args)
    except (ValueError, TypeError, OSError, RecursionError, subprocess.SubprocessError):
        print(json.dumps({'status': 'invalid_input', 'release_ready': False, 'published': False}))
        return 2
    print(json.dumps(report, indent=2))
    return 0 if report['status'] == MATCH else 1


if __name__ == '__main__':
    raise SystemExit(main())
