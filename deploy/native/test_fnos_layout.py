#!/usr/bin/env python3
"""Exercise the fnOS switch, SQLite and SIP backup, and interrupted recovery."""
import importlib.util
import json
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from fnos_layout import FnOS, WEB, SIP

spec = importlib.util.spec_from_file_location('native_fixture', Path(__file__).with_name('nsh-native.py'))
native = importlib.util.module_from_spec(spec)
spec.loader.exec_module(native)


class Fixture(FnOS):
    def __init__(self, root):
        super().__init__(native, 'https://192.168.0.2:7577')
        self.operations = []
        self.containers = {}
        self.fail_candidate = False
        self.fail_after_rename = False
        self.busy = False

    def inspect(self, name):
        return self.containers.get(name)

    def run(self, *args, timeout=55):
        self.operations.append(args)
        if args[:3] == ('docker', 'exec', SIP):
            return b'1 active calls\n' if self.busy else b'0 active calls\n'
        if args[0] == 'systemctl':
            return b''
        if args[:3] == ('docker', 'update', '--restart=no'):
            return b''
        if args[:2] == ('docker', 'update'):
            return b''
        if args[:2] in (('docker', 'stop'), ('docker', 'start')):
            self.containers[args[2]]['State']['Running'] = args[1] == 'start'
        elif args[:2] == ('docker', 'rename'):
            self.containers[args[3]] = self.containers.pop(args[2])
        elif args[:2] == ('docker', 'run'):
            if self.fail_after_rename:
                raise subprocess.CalledProcessError(1, args)
            marker = args[args.index('--label') + 1].split('=', 1)[1]
            self.containers[WEB] = {'Id': 'next', 'State': {'Running': True},
                                    'Config': {'Labels': {'nassimhub.native': marker}}}
        elif args[0] == 'curl':
            if args[-1].endswith('/api/v1/health/ready'):
                return b'{"status":"ok"}'
            current = (self.root / 'current').resolve()
            version = json.loads((current / 'web/modemdeck-build.json').read_text())['version']
            if self.fail_candidate and version == 'v1.16.0-rc.4':
                return b'{"version":"broken"}'
            return json.dumps({'version': version}).encode()
        return b''


class FnOSTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name)
        self.data = self.root / 'data'
        self.old, self.new = (self.root / 'releases' / tag for tag in ('v1.16.0-rc.3', 'v1.16.0-rc.4'))
        for release in (self.old, self.new):
            (release / 'web').mkdir(parents=True)
            (release / 'web/modemdeck-build.json').write_text(json.dumps({'version': release.name}))
        (self.root / 'current').symlink_to(self.old)
        (self.data / 'sip').mkdir(parents=True)
        (self.data / 'sip/config.json').write_text('unchanged SIP configuration')
        (self.root / 'config').mkdir()
        (self.root / 'config/nginx.conf').write_text('existing nginx')
        with sqlite3.connect(self.data / 'modemdeck.db') as db:
            db.execute('CREATE TABLE call_history(ended_at TEXT)')
            db.execute("INSERT INTO call_history VALUES ('finished')")
        self.enterContext(patch.multiple(native, ROOT=self.root, DATA=self.data))
        self.adapter = Fixture(self.root)
        self.adapter.containers[SIP] = {'Id': 'sip-original', 'State': {'Running': True}}
        mounts = [dict(Type='bind', Source=str(path), Destination=dest, RW=False) for path, dest in
                  [(self.root / 'config', '/opt/nassimhub-config'),
                   (self.old / 'web', '/opt/nassimhub-web'),
                   (self.data / 'tls', '/var/lib/modemdeck/tls')]]
        self.adapter.containers[WEB] = {'Id': 'previous', 'Image': 'fixture-image', 'Mounts': mounts,
                                         'State': {'Running': True}, 'Config': {'Labels': None},
                                         'HostConfig': {'RestartPolicy': {'Name': 'unless-stopped'}}}

    def check_backup(self):
        (backup,) = (self.root / 'rollback').iterdir()
        self.assertEqual(backup.stat().st_mode & 0o777, 0o700)
        self.assertEqual((backup / 'sip/config.json').read_text(), 'unchanged SIP configuration')
        self.assertEqual((backup / 'config/nginx.conf').read_text(), 'existing nginx')
        with sqlite3.connect(backup / 'modemdeck.db') as db:
            self.assertEqual(db.execute('PRAGMA quick_check').fetchone(), ('ok',))
            self.assertEqual(db.execute('SELECT * FROM call_history').fetchall(), [('finished',)])

    def test_only_installer_owned_archived_web_can_be_retired(self):
        cid = 'a' * 64
        container = self.adapter.containers[WEB]
        container['Id'] = cid
        container['Name'] = '/nassimhub-web-native-before-1234'
        container['HostConfig'] = {'ReadonlyRootfs':True, 'RestartPolicy':{'Name':'no'}}
        container['State'] = {'Status':'exited'}
        self.adapter.containers[cid] = container
        with patch.object(self.adapter, 'run') as run:
            def respond(*args, **kwargs):
                if args[1] == 'ps':
                    return cid.encode()
                if args[1] == 'inspect':
                    return json.dumps(container['Mounts']).encode()
                self.assertEqual(args, ('docker', 'rm', cid))
            run.side_effect = respond
            self.assertFalse(self.adapter.retire_web(self.old))
            container['Config']['Labels'] = {'nassimhub.native':'1111'}
            container['State']['Status'] = 'running'
            self.assertFalse(self.adapter.retire_web(self.old))
            container['State']['Status'] = 'exited'
            self.assertTrue(self.adapter.retire_web(self.old))
            self.assertEqual([call.args for call in run.call_args_list if call.args[1] == 'rm'],
                             [('docker', 'rm', cid)])

    def assert_rollback(self):
        self.assertEqual((self.root / 'current').resolve(), self.old)
        self.assertEqual(self.adapter.inspect(WEB)['Id'], 'previous')
        self.assertEqual(self.adapter.inspect(SIP)['Id'], 'sip-original')
        self.assertFalse(self.adapter.journal.exists())
        self.check_backup()

    def activate(self):
        with patch('fnos_layout.time.sleep'), patch('fnos_layout.time.monotonic', side_effect=range(0, 1000, 5)):
            return self.adapter.activate(self.old, self.new, self.new.name)

    def test_updates_application_and_website_keeps_original_sip_and_backup(self):
        self.assertEqual(self.activate(), 'success')
        self.assertEqual((self.root / 'current').resolve(), self.new)
        self.assertEqual(self.adapter.inspect(WEB)['Id'], 'next')
        self.assertEqual(self.adapter.inspect(SIP)['Id'], 'sip-original')
        self.assertFalse(self.adapter.journal.exists())
        self.check_backup()

    def test_failed_health_restores_old_service_container_and_keeps_data(self):
        self.adapter.fail_candidate = True
        self.assertEqual(self.activate(), 'rollback')
        self.assert_rollback()
        self.assertEqual(json.loads((self.root / 'native-status.json').read_text())['status'], 'rollback')

    def test_web_launch_error_after_rename_restores_previous_container(self):
        self.adapter.fail_after_rename = True
        self.assertEqual(self.activate(), 'rollback')
        self.assert_rollback()

    def test_interruption_is_recovered_in_a_new_worker(self):
        with patch.object(self.adapter, 'create_web', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.activate()
        self.assertTrue(self.adapter.journal.exists())
        self.assertEqual((self.root / 'current').resolve(), self.new)
        self.adapter.recover()
        self.assert_rollback()

    def test_sip_busy_stops_before_backup_or_switch(self):
        self.adapter.busy = True
        with self.assertRaises(ValueError):
            self.activate()
        self.assertFalse((self.root / 'rollback').exists())
        self.assertFalse(self.adapter.journal.exists())
        self.assertEqual((self.root / 'current').resolve(), self.old)
        self.assertFalse(any(command[:2] == ('systemctl', 'stop') for command in self.adapter.operations))


if __name__ == '__main__':
    unittest.main()
