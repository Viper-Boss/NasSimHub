#!/usr/bin/env python3
"""Exercise the fnOS switch, SQLite and SIP backup, and interrupted recovery."""
from contextlib import closing
import importlib.util
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch

from fnos_layout import DOCKER_RESERVE, FnOS, WEB, SIP

spec = importlib.util.spec_from_file_location('native_fixture', Path(__file__).with_name('nsh-native.py'))
native = importlib.util.module_from_spec(spec)
spec.loader.exec_module(native)


class Fixture(FnOS):
    def __init__(self, root):
        super().__init__(native, 'https://192.168.0.2:7577')
        self.operations = []
        self.containers = {}
        self.docker_root = root / 'docker data volume'
        self.docker_root.mkdir()
        self.fail_candidate = False
        self.fail_after_rename = False
        self.busy = False

    def inspect(self, name):
        return self.containers.get(name)

    def run(self, *args, timeout=55):
        self.operations.append(args)
        if args == ('docker', 'info', '--format', '{{.DockerRootDir}}'):
            return os.fsencode(self.docker_root) + b'\n'
        if args[:3] == ('docker', 'exec', SIP):
            return b'1 active channels\n1 active calls\n' if self.busy else b'0 active channels\n0 active calls\n'
        if args[0] == 'systemctl':
            return b''
        if args[:2] == ('docker', 'update'):
            self.containers[args[3]]['HostConfig']['RestartPolicy']['Name'] = args[2].split('=')[1]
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
                                    'HostConfig': {'RestartPolicy': {'Name': 'unless-stopped'}},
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
        with closing(sqlite3.connect(self.data / 'modemdeck.db')) as db, db:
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
        self.assertEqual((backup / 'modemdeck.db').stat().st_mode & 0o777, 0o600)
        self.assertEqual((backup / 'sip/config.json').read_text(), 'unchanged SIP configuration')
        self.assertEqual((backup / 'config/nginx.conf').read_text(), 'existing nginx')
        with closing(sqlite3.connect(backup / 'modemdeck.db')) as db:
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

    def test_docker_disk_checked_separately_before_and_after_backup(self):
        original = shutil.disk_usage
        for remaining in ([65536], [DOCKER_RESERVE, DOCKER_RESERVE - 1]):
            with self.subTest(remaining=remaining):
                free = iter(remaining)
                def usage(path):
                    result = original(path)
                    if path == self.adapter.docker_root:
                        return result._replace(free=next(free))
                    return result._replace(free=2 << 30)
                with patch.object(shutil, 'disk_usage', side_effect=usage):
                    with self.assertRaisesRegex(OSError, 'Docker data volume'):
                        self.activate()
                self.assertEqual((self.root / 'rollback').exists(), len(remaining) == 2)
                self.assertFalse(self.adapter.journal.exists())
                self.assertEqual((self.root / 'current').resolve(), self.old)
                self.assertFalse(any(cmd[:2] in (('systemctl', 'stop'), ('docker', 'update'))
                                     for cmd in self.adapter.operations))

    def test_no_docker_root_does_not_fall_back_to_app_volume(self):
        for value in (b'', b'.', os.fsencode(self.root / 'absent')):
            with patch.object(self.adapter, 'run', return_value=value):
                with self.assertRaises(ValueError):
                    self.adapter.require_docker_space()

    def test_docker_metadata_write_fails_with_original_web_unchanged(self):
        calls = []
        old = self.adapter.run
        def fail_update(*args, **kwargs):
            if args[:2] == ('docker', 'update'):
                calls.append(args)
                raise subprocess.CalledProcessError(1, args)
            return old(*args, **kwargs)
        with patch.object(self.adapter, 'run', side_effect=fail_update):
            self.assertEqual(self.activate(), 'rollback')
        self.assertEqual(len(calls), 1)
        self.assertFalse(any(cmd[:2] == ('docker', 'start') for cmd in self.adapter.operations))
        self.assert_rollback()

    def test_journal_overrides_inherited_mode_and_still_recovers(self):
        create = tempfile.NamedTemporaryFile
        def shared(*args, **kwargs):
            out = create(*args, **kwargs)
            os.fchmod(out.fileno(), 0o750)
            return out
        with patch.object(tempfile, 'NamedTemporaryFile', side_effect=shared), \
                patch.object(self.adapter, 'create_web', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.activate()
        self.assertEqual(self.adapter.journal.stat().st_mode & 0o777, 0o600)
        self.assertTrue(self.adapter.recover())
        self.assertEqual(self.adapter.inspect(WEB)['HostConfig']['RestartPolicy']['Name'], 'unless-stopped')
        self.assert_rollback()

    def test_unfixable_journal_mode_never_stops_services(self):
        chmod = os.fchmod
        def inherited(fd, mode):
            chmod(fd, 0o750)
        with patch.object(os, 'fchmod', side_effect=inherited):
            with self.assertRaises(ValueError):
                self.adapter.write_journal({'tag': self.new.name})
            with self.assertRaises(ValueError):
                self.activate()
        self.assertFalse(list(self.root.glob('.native-txn-*')))
        self.assertFalse(self.adapter.journal.exists())
        self.assertFalse(any(cmd[:2] == ('systemctl', 'stop') for cmd in self.adapter.operations))

    def test_recovery_rejects_non_private_or_hardlinked_journal(self):
        self.adapter.write_journal({'tag': self.new.name})
        self.adapter.journal.chmod(0o750)
        with self.assertRaises(ValueError):
            self.adapter.recover()
        self.adapter.journal.chmod(0o600)
        os.link(self.adapter.journal, self.root / 'copy')
        with self.assertRaises(ValueError):
            self.adapter.recover()
        self.assertTrue(self.adapter.journal.is_file())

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
        request = self.data / 'homesim/native-request.json'
        request.parent.mkdir()
        request.write_text(json.dumps({'tag': self.new.name, 'created': int(time.time())}))
        with patch.object(self.adapter, 'create_web', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.activate()
        self.assertTrue(self.adapter.journal.exists())
        self.assertEqual((self.root / 'current').resolve(), self.new)
        self.assertTrue(self.adapter.recover())
        self.assertFalse(request.exists())
        self.assertFalse(self.adapter.recover())
        self.assert_rollback()

    def test_recovery_preserves_unrelated_request(self):
        request = self.data / 'homesim/native-request.json'
        request.parent.mkdir()
        request.write_text(json.dumps({'tag': 'v1.229.0', 'created': int(time.time())}))
        with patch.object(self.adapter, 'create_web', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.activate()
        self.assertTrue(self.adapter.recover())
        self.assertEqual(native.read_request(request)['tag'], 'v1.229.0')
        self.assert_rollback()

    def test_recovery_does_not_follow_request_symlink(self):
        request = self.data / 'homesim/native-request.json'
        request.parent.mkdir()
        other = self.root / 'unrelated.json'
        other.write_text(json.dumps({'tag': self.new.name, 'created': int(time.time())}))
        request.symlink_to(other)
        with patch.object(self.adapter, 'create_web', side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.activate()
        self.assertTrue(self.adapter.recover())
        self.assertTrue(request.is_symlink())
        self.assertTrue(other.is_file())
        self.assert_rollback()

    def test_backup_closes_both_connections_even_on_failure(self):
        connect = sqlite3.connect

        class BrokenBackup(sqlite3.Connection):
            def backup(self, target):
                raise sqlite3.OperationalError('simulated write failure')

        for factory in (sqlite3.Connection, BrokenBackup):
            with self.subTest(factory=factory):
                connections = []

                def record(*args, **kwargs):
                    db = connect(*args, factory=factory, **kwargs)
                    connections.append(db)
                    return db

                with patch.object(sqlite3, 'connect', side_effect=record):
                    if factory is BrokenBackup:
                        with self.assertRaises(sqlite3.OperationalError):
                            native.backup_and_guard(self.new.name)
                    else:
                        native.backup_and_guard(self.new.name)
                self.assertEqual(len(connections), 2)
                for db in connections:
                    with self.assertRaises(sqlite3.ProgrammingError):
                        db.execute('SELECT 1')

    def test_channel_without_connected_call_blocks_switch(self):
        with patch.object(self.adapter, 'run', return_value=b'1 active channels\n0 active calls\n'):
            with self.assertRaises(ValueError):
                self.adapter.idle_sip()

    def test_call_arrives_during_configuration_backup(self):
        idle_sip = self.adapter.idle_sip
        def check():
            idle_sip()
            if (self.root / 'rollback').exists():
                with closing(sqlite3.connect(self.data / 'modemdeck.db')) as db, db:
                    db.execute('INSERT INTO call_history VALUES (NULL)')
        with patch.object(self.adapter, 'idle_sip', side_effect=check):
            with self.assertRaises(ValueError):
                self.activate()
        self.assertEqual((self.root / 'current').resolve(), self.old)
        self.assertFalse(self.adapter.journal.exists())
        self.assertFalse(any(command[:2] == ('systemctl', 'stop') for command in self.adapter.operations))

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
