# SPDX-License-Identifier: AGPL-3.0-only
"""Offline tests. No modem, SSH session or NAS is required."""
import contextlib
import datetime
import importlib.util
import io
from pathlib import Path
import subprocess
import unittest
from unittest.mock import Mock, patch


spec = importlib.util.spec_from_file_location('ims', Path(__file__).with_name('node-ims-sync.py'))
ims = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ims)
NODE = ims.private_ip('10.0.0.2')
PIN = 'a' * 64


def response(offset=0, **changes):
    at = ims.now() + datetime.timedelta(seconds=offset)
    device = dict(id='fixture-private-id', online=True, registered=True, in_call=False,
                  line_epoch=1, last_seen=at.isoformat(),
                  paths={'wifi': {'address': str(NODE), 'certificate': PIN}})
    device.update(changes)
    return {'devices': [device]}


class TestIMS(unittest.TestCase):
    def test_targets(self):
        for address in ['127.0.0.1', '0.0.0.0', '169.254.1.2', '198.51.100.5', '10.0.0.2; echo']:
            with self.assertRaises(ValueError):
                ims.private_ip(address)

    def test_fresh_receipt(self):
        api = Mock(side_effect=[response(-4), response(-3), response(-2), {'saved': True}])
        with patch.object(ims.time, 'sleep'), patch.object(ims, 'probe', return_value='volte'):
            self.assertEqual(ims.sync_one(api, NODE, 'user'), 'volte')
        body = api.call_args.args[1]
        self.assertEqual(body['action'], 'voice_check')
        self.assertEqual(set(body['voice_check']), {'line_epoch', 'result', 'checked_at'})
        self.assertEqual(body['voice_check']['line_epoch'], 1)
        self.assertNotIn(PIN, str(body))

    def test_late_change(self):
        for final in (response(line_epoch=2), response(id='another'), response(in_call=True),
                      response(-60), response(registered=False), response(online=False),
                      response(paths={'wifi': {'address': str(NODE), 'certificate': 'b'*64}})):
            api = Mock(side_effect=[response(-2), response(-1), final])
            with patch.object(ims.time, 'sleep'), patch.object(ims, 'probe', return_value='vowifi'):
                with self.assertRaises(RuntimeError):
                    ims.sync_one(api, NODE, 'user')
            self.assertTrue(all(call.args[1] == {'action': 'list'} for call in api.call_args_list))

    def test_stalled_poll(self):
        api = Mock(return_value=response(-2))
        with patch.object(ims.time, 'sleep'), patch.object(ims, 'probe', return_value='volte'), \
                patch.object(ims.time, 'monotonic', side_effect=[0, 1, 18]):
            with self.assertRaises(RuntimeError):
                ims.sync_one(api, NODE, 'user')
        self.assertEqual(api.call_count, 3)

    def test_batch_failure_isolation_and_redaction(self):
        log = io.StringIO()
        failure = subprocess.TimeoutExpired('fixture-private-id', 1)
        with patch.object(ims, 'sync_one', side_effect=[failure, 'vowifi']) as sync, \
                contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
            self.assertEqual(ims.sync_batch(Mock(), [NODE, ims.private_ip('10.0.0.3')], 'user'), 1)
            self.assertEqual(sync.call_count, 2)
        self.assertIn('vowifi', log.getvalue())
        self.assertNotIn('fixture-private-id', log.getvalue())
        self.assertNotIn(str(NODE), log.getvalue())

    def test_pins_and_protocol(self):
        for output in [b'wrong\nvolte\n', (PIN + '\ninvalid\n').encode(), (PIN + '\nvolte\nextra\n').encode()]:
            with patch.object(ims.subprocess, 'run', return_value=Mock(stdout=output)) as run:
                with self.assertRaises(RuntimeError):
                    ims.probe(NODE, 'user', PIN)
                self.assertIn('-oStrictHostKeyChecking=yes', run.call_args.args[0])
                self.assertEqual(run.call_args.kwargs['stderr'], subprocess.DEVNULL)


if __name__ == '__main__':
    unittest.main()
