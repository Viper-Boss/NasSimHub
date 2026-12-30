# SPDX-License-Identifier: AGPL-3.0-only
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / 'release_evidence.py'
SPEC = importlib.util.spec_from_file_location('release_evidence', SCRIPT)
tool = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(tool)


class EvidenceTests(unittest.TestCase):
    tag = 'v1.55.0'
    url = 'https://github.com/example/project/actions/runs/22'

    def git(self, *args):
        return subprocess.check_output(['git', '-c', 'commit.gpgSign=false',
                                        '-c', 'user.name=Test', '-c', 'user.email=test@example.invalid',
                                        '-c', 'core.hooksPath=.unused-hooks', *args],
                                       cwd=self.root, text=True).strip()

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.git('init', '-q')
        for path, text in [('README.md', '# Install v1.55.0\n./install.sh --git'),
                           ('CHANGELOG.md', '## v1.55.0\nImprove chat.'),
                           ('VERSION', '1.55.0\n')]:
            (self.root / path).write_text(text)
        self.git('add', 'README.md', 'CHANGELOG.md', 'VERSION')
        self.git('commit', '-qm', 'fixture')
        self.sha = self.git('rev-parse', 'HEAD')
        self.git('update-ref', 'refs/remotes/origin/main', self.sha)
        self.git('update-ref', 'refs/tags/' + self.tag, self.sha)
        ci = {key: [{'sha': self.sha, 'url': self.url, 'result': 'success'}] for key in tool.PLATFORMS}
        self.data = {'tag': self.tag, 'sha': self.sha, 'stage': 'stable', 'ci': ci, 'hardware': {
            arch: {'sha': self.sha, 'tag': self.tag, 'kind': 'physical',
                   'install': {'result': 'success', 'ref': arch + '-install'},
                   'rollback': {'result': 'success', 'ref': arch + '-rollback', 'restored_tag': 'v1.54.0'}}
            for arch in tool.ARCHES}}
        self.native = {'tag': self.tag, 'stage': 'stable', 'feed': 'verified',
                       'architectures': ['amd64', 'arm64'], 'activation': 'simulated',
                       'rollback': 'simulated', 'hardware': 'untested', 'published': False}

    def run_check(self, expected, *extra, raw=None):
        records = self.root / 'records.json'
        records.write_text(json.dumps(self.data) if raw is None else raw)
        log = self.root / 'log'
        log.write_text('test output\n' + json.dumps(self.native) + '\n')
        stdout = io.StringIO()
        with contextlib.redirect_stdout(stdout):
            code = tool.main(['--repo', str(self.root), '--tag', self.tag, '--stage', 'stable',
                              '--records', str(records), '--rehearsal', str(log), *extra])
        report = json.loads(stdout.getvalue())
        self.assertEqual(expected, code, report)
        self.assertFalse(report['release_ready'])
        self.assertFalse(report['published'])
        return report

    def test_reads_commit_and_observes_moved_main(self):
        (self.root / 'VERSION').write_text('9.9.9')
        self.assertEqual('matched', self.run_check(0)['status'])
        self.git('commit', '-qam', 'unrelated changes')
        self.git('update-ref', 'refs/remotes/origin/main', 'HEAD')
        self.assertEqual('mismatch', self.run_check(1)['checks']['main_tag'])
        self.git('update-ref', 'refs/tags/' + self.tag, 'HEAD')
        self.assertEqual('mismatch', self.run_check(1)['checks']['version'])

    def test_missing_evidence_is_never_approval(self):
        self.git('update-ref', '-d', 'refs/tags/' + self.tag)
        self.native = self.data = {}
        report = self.run_check(1)
        self.assertEqual('unverified', report['status'])
        for key in ['native_rehearsal', 'main_tag', 'ci.android', 'ci.swift', 'arm64.install']:
            self.assertEqual('unverified', report['checks'][key])

    def test_runner_shortage_and_rerun(self):
        rows = self.data['ci']['swift']
        rows[0].update(result='cancelled', reason='runner_shortage')
        cancelled = self.run_check(1)
        self.assertEqual('unverified', cancelled['checks']['ci.swift'])
        rows.append({'url': self.url + '/attempts/2', 'result': 'success', 'sha': self.sha})
        history = self.run_check(0)['ci_history']['swift']
        self.assertEqual(['cancelled', 'success'], [r['result'] for r in history])
        self.assertEqual('runner_shortage', history[0]['reason'])
        rows[-1]['sha'] = 'a' * 40
        self.assertEqual('mismatch', self.run_check(1)['checks']['ci.swift'])

    def test_failure_and_unsafe_urls(self):
        self.data['ci']['web'][0]['result'] = 'failure'
        self.assertEqual('failed', self.run_check(1)['checks']['ci.web'])
        self.data['ci']['go'][0]['url'] = self.url + '?token=private'
        report = self.run_check(1)
        self.assertNotIn('private', json.dumps(report))
        self.assertEqual('mismatch', report['checks']['ci.go'])

    def test_simulation_and_incomplete_rollback(self):
        self.data['hardware']['amd64']['kind'] = 'simulated'
        self.data['hardware']['arm64']['rollback'].pop('restored_tag')
        checks = self.run_check(1)['checks']
        self.assertEqual('matched', checks['native_rehearsal'])
        self.assertEqual('unverified', checks['amd64.install'])
        self.assertEqual('matched', checks['arm64.install'])
        self.assertEqual('unverified', checks['arm64.rollback'])
        self.data['hardware']['arm64']['rollback']['restored_tag'] = self.tag
        self.assertEqual('mismatch', self.run_check(1)['checks']['arm64.rollback'])

    def test_feed_and_channel(self):
        self.native['feed'] = 'failed'
        self.assertEqual('mismatch', self.run_check(1)['checks']['native_rehearsal'])
        self.assertEqual('mismatch', self.run_check(1, '--stage', 'preview')['checks']['channel'])
        self.assertEqual('unverified', self.run_check(1, '--stage', 'test')['checks']['channel'])

    def test_release_documents_and_ambiguous_input(self):
        self.assertEqual('unverified', tool.document('127.0.0.1 install.sh', self.tag, True))
        self.assertEqual('mismatch', tool.document('## v1.55.0-rc.1\nNotes', self.tag, False))
        self.assertEqual('unverified', tool.document('## v1.55.0\n## Old\nOld notes', self.tag, False))
        self.assertEqual('unverified', tool.document('## v1.55.0\nNo command', self.tag, True))
        self.assertEqual('invalid_input', self.run_check(2, raw='{"ci":{},"ci":{}}')['status'])
        self.assertEqual('invalid_input', self.run_check(2, '--tag', 'HEAD~1')['status'])


if __name__ == '__main__':
    unittest.main()
