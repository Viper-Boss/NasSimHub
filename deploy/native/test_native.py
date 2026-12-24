import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("native", Path(__file__).with_name("nsh-native.py"))
native = importlib.util.module_from_spec(spec)
spec.loader.exec_module(native)

class NativeTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.tag = 'v1.16.0'
        self.file = self.root/'update.tgz'
        self.new = self.root/'new'
        self.new.mkdir()
        self.old = self.root/'old'
        (self.old/'web').mkdir(parents=True)
        (self.old/'web/modemdeck-build.json').write_text('{"version":"old"}')
        self.patch = patch.object(native, 'ROOT', self.root)
        self.patch.start()
        self.addCleanup(self.patch.stop)

    def create(self, bad=False):
        with tarfile.open(self.file,'w:gz') as t:
            files = {name:b'\x7fELF\x02\x01'+bytes(12)+b'\xb7\x00' for name in native.BINS}
            files['web/modemdeck-build.json'] = json.dumps({'version':self.tag}).encode()
            files['web/index.html']=b'<html>'
            if bad:
                files['web/../other']=b'invalid'
            for name,data in files.items():
                info=tarfile.TarInfo(name)
                info.size=len(data)
                t.addfile(info,io.BytesIO(data))

    def test_verify_signature_and_reject_changed_content(self):
        self.create()
        priv=self.root/'testkey'
        pub=self.root/'public'
        native.run('openssl','genpkey','-algorithm','Ed25519','-out',priv)
        native.run('openssl','pkey','-in',priv,'-pubout','-out',pub)
        native.run('openssl','pkeyutl','-sign','-rawin','-inkey',priv,'-in',self.file,'-out',str(self.file)+'.sig')
        native.verify(self.file,pub)
        self.file.write_bytes(b'changed')
        with self.assertRaises(subprocess.CalledProcessError):
            native.verify(self.file,pub)

    def test_cached_bundle_is_copied_and_verified(self):
        self.create()
        priv,pub=self.root/'testkey',self.root/'public'
        native.run('openssl','genpkey','-algorithm','Ed25519','-out',priv)
        native.run('openssl','pkey','-in',priv,'-pubout','-out',pub)
        store=self.root/'homesim/updates/hub'/self.tag
        store.mkdir(parents=True)
        source=store/'nassimhub-linux-arm64.tgz'
        out=self.root/'copy.tgz'
        with patch.object(native,'DATA',self.root),patch.object(native,'KEY',pub),patch.object(native,'ARCH','arm64'):
            self.assertFalse(native.cached(self.tag,out))
            self.file.rename(source)
            native.run('openssl','pkeyutl','-sign','-rawin','-inkey',priv,'-in',source,'-out',str(source)+'.sig')
            self.assertTrue(native.cached(self.tag,out))
            self.assertEqual(out.read_bytes(),source.read_bytes())
            out.unlink()
            Path(str(out)+'.sig').unlink()
            content=source.read_bytes()
            source.write_bytes(content+b'x')
            self.assertFalse(native.cached(self.tag,out))
            source.unlink()
            real=self.root/'real'
            real.write_bytes(content)
            source.symlink_to(real)
            self.assertFalse(native.cached(self.tag,out))
            self.assertFalse(out.exists() or Path(str(out)+'.sig').exists())
            with self.assertRaises(ValueError):
                native.cached('../../x',out)

    def test_iteration_order_after_transition(self):
        order = ['v1.16.0-rc.9', 'v1.219.0-rc.1', 'v1.219.0', 'v1.220.0', 'v1.999.0', 'v1.1000.0']
        for previous, current in zip(order, order[1:]):
            self.assertGreater(native.version(current), native.version(previous))

    def test_version_and_architecture(self):
        self.create()
        native.unpack(self.file,self.new,self.tag,'arm64')
        self.assertGreater(native.version(self.tag),native.version('v1.16.0-rc.1'))
        with self.assertRaises(ValueError):
            native.unpack(self.file,self.root/'amd64',self.tag,'amd64')
        with self.assertRaises(ValueError):
            native.unpack(self.file,self.root/'wrong','v1.17.0','arm64')

    def test_only_release_files_allowed(self):
        self.create(True)
        with self.assertRaises(ValueError):
            native.unpack(self.file,self.new,self.tag,'arm64')
        self.assertFalse((self.new/'other').exists())

    def test_healthy_activation(self):
        with patch.object(native,'restart',native.switch),patch.object(native,'healthy',return_value=True):
            self.assertEqual(native.activate(self.old,self.new,self.tag),'success')
        self.assertEqual((self.root/'current').resolve(),self.new)

    def test_failure_restores_previous_directory(self):
        with patch.object(native,'restart',native.switch),patch.object(native,'healthy',side_effect=[False,True]):
            self.assertEqual(native.activate(self.old,self.new,self.tag),'rollback')
        self.assertEqual((self.root/'current').resolve(),self.old)

    def test_failed_rollback_is_reported(self):
        with patch.object(native,'restart',native.switch),patch.object(native,'healthy',return_value=False):
            self.assertEqual(native.activate(self.old,self.new,self.tag),'rollback_failed')

    def make_history(self):
        releases = self.root / 'releases'
        history = []
        for i in range(5):
            tag = f'v1.16.{i}'
            path = releases / f'native-{tag}-{9000-i}'
            (path / 'web').mkdir(parents=True)
            (path / 'web/index.html').write_text('<html>')
            (path / 'web/modemdeck-build.json').write_text(json.dumps({'version': tag}))
            for name in native.BINS:
                (path / name).write_bytes(b'program')
            for name in ('NATIVE_VERSION', 'BUILD'):
                (path / name).write_text(tag + '\n')
            (path / 'PREVIOUS').write_text(str(history[-1] if history else releases / 'original'))
            history.append(path)
        (self.root / 'current').symlink_to(history[-1])
        return history

    def test_reclaim_only_older_native_ancestors(self):
        history = self.make_history()
        backups = self.root / 'rollback'
        backups.mkdir()
        db = backups / 'modemdeck.db'
        db.write_bytes(b'untouched')
        orphan = self.root / 'releases/native-v1.0.0-1'
        orphan.mkdir()
        native.reclaim_native()
        native.reclaim_native()
        self.assertEqual([p.exists() for p in history], [False, False, True, True, True])
        self.assertTrue(orphan.exists())
        self.assertEqual(db.read_bytes(), b'untouched')

    def test_reclaim_stops_on_journal_cycle_unknown_data_or_container_reference(self):
        history = self.make_history()
        journal = self.root / 'native-fnos-transaction.json'
        journal.touch()
        native.reclaim_native()
        self.assertTrue(history[0].exists())
        journal.unlink()
        with patch.object(native, 'FNOS') as adapter:
            adapter.retire_web.return_value = False
            native.reclaim_native()
            adapter.retire_web.assert_called_once_with(history[0])
        self.assertTrue(history[0].exists())
        extra = history[0] / 'personal.db'
        extra.touch()
        native.reclaim_native()
        self.assertTrue(extra.exists())
        extra.unlink()
        (history[0] / 'PREVIOUS').write_text(str(history[-1]))
        native.reclaim_native()
        self.assertTrue(all(p.exists() for p in history))

    def test_only_expired_owned_staging_is_reaped(self):
        self.make_history()
        root = self.root / 'releases'
        stale, linked, fresh = [root / ('.native-' + name) for name in ('12345678','abcdefgh','1234abcd')]
        unmarked = root / '.native-deadbeef'
        for path in (stale, linked, fresh, unmarked):
            path.mkdir()
            (path / 'update.tgz').touch()
            if path != unmarked:
                (path / native.STAGING_MARKER).write_text(path.name)
        (linked / 'release').symlink_to(self.old)
        for path in (stale, linked, unmarked):
            os.utime(path, (10, 10))
        native.reclaim_native(staging=True)
        self.assertFalse(stale.exists())
        self.assertTrue(unmarked.exists())
        self.assertTrue(linked.exists() and self.old.exists() and fresh.exists())

if __name__=='__main__':
    unittest.main()
