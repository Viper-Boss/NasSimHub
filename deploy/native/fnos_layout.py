"""Native NasSimHub activation on the fnOS Docker-fronted installation."""
import ipaddress
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
from urllib.parse import urlsplit

WEB = 'nassimhub-web'
SIP = 'nassimhub-sip'
API = 'nassimhub-api'
AGENT = 'nassimhub-agent'
SIP_CONFIG = '/run/nassimhub-sip/etc/asterisk.conf'
# Docker persists restart policies and creates the replacement container here.
# The web assets are mounted read-only, so only metadata and logs need space.
DOCKER_RESERVE = 64 << 20
WEB_ENTRY = ('mkdir /tmp/nassimhub-web && chmod 0755 /tmp/nassimhub-web && '
             'cp -R /opt/nassimhub-web/. /tmp/nassimhub-web && '
             'exec /opt/nassimhub-config/nginx-entrypoint.sh '
             '-c /opt/nassimhub-config/nginx.conf -g "daemon off;"')


class DockerVolumeFull(OSError):
    """Report the failing volume in the worker's exception-type-only log."""


class FnOS:
    def __init__(self, native, address):
        self.native = native
        self.root = native.ROOT
        self.data = native.DATA
        self.journal = self.root / 'native-fnos-transaction.json'
        url = urlsplit(address)
        native.require(url.scheme == 'https' and url.port == 7577 and
                       not url.path and not url.query and not url.fragment and
                       url.username is None and ipaddress.IPv4Address(url.hostname).is_private)
        self.address = address

    def run(self, *args, timeout=55):
        return self.native.run(*args, timeout=timeout)

    def inspect(self, name):
        result = subprocess.run(['docker', 'inspect', '--type', 'container', name],
                                capture_output=True, timeout=10, check=False)
        if result.returncode == 0:
            (container,) = json.loads(result.stdout)
            return container
        if b'No such container' in result.stderr or b'No such object' in result.stderr:
            return None
        result.check_returncode()

    def owned_release(self, path):
        path = Path(path)
        self.native.require(path.parent == self.root / 'releases' and path.resolve(strict=True) == path
                            and path.is_dir() and path.stat().st_uid == os.geteuid()
                            and not path.stat().st_mode & 0o022)
        return path

    def retire_web(self, release):
        """Only retire the stopped, labelled predecessor created by activate()."""
        ids = self.run('docker', 'ps', '-aq', '--no-trunc', timeout=8).decode().split()
        if not ids or len(ids) > 256 or not all(re.fullmatch('[a-f0-9]{64}', cid) for cid in ids):
            return False
        lines = self.run('docker', 'inspect', '--type', 'container', '--format',
                         '{{json .Mounts}}', *ids, timeout=12).splitlines()
        if len(lines) != len(ids):
            return False
        refs = []
        for cid, line in zip(ids, lines):
            for mount in json.loads(line) or []:
                if not mount.get('Source'):
                    continue
                source = Path(mount['Source']).resolve()
                if source == release or release in source.parents:
                    if (source != release / 'web' or mount['Destination'] != '/opt/nassimhub-web'
                            or mount['Type'] != 'bind' or mount['RW']):
                        return False
                    refs.append(cid)
        if not refs:
            return True
        if len(refs) != 1:
            return False
        cid = refs[0]
        archive = self.inspect(cid)
        if not archive or archive['Id'] != cid:
            return False
        labels = archive['Config'].get('Labels') or {}
        if (not re.fullmatch('/' + WEB + '-native-before-[0-9]+', archive['Name'])
                or not re.fullmatch('[0-9]+', labels.get('nassimhub.native', ''))
                or archive['State']['Status'] != 'exited'
                or archive['HostConfig']['RestartPolicy']['Name'] != 'no'
                or not archive['HostConfig']['ReadonlyRootfs']):
            return False
        # Use the immutable ID. No force, volume deletion or image cleanup.
        self.run('docker', 'rm', cid, timeout=10)
        return True

    def idle_sip(self):
        output = self.run('docker', 'exec', SIP, 'asterisk', '-C', SIP_CONFIG,
                          '-rx', 'core show channels count', timeout=10)
        counts = output.splitlines()
        self.native.require(b'0 active calls' in counts and b'0 active channels' in counts)

    def require_docker_space(self):
        # The engine and the signed package can be on different volumes.
        directory = Path(os.fsdecode(self.run(
            'docker', 'info', '--format', '{{.DockerRootDir}}', timeout=12).strip()))
        self.native.require(directory.is_absolute() and directory.is_dir())
        if shutil.disk_usage(directory).free < DOCKER_RESERVE:
            raise DockerVolumeFull('insufficient free space on Docker data volume')

    def fsync_root(self):
        fd = os.open(self.root, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)

    def write_journal(self, entry):
        self.native.require(not self.journal.exists() and not self.journal.is_symlink())
        path = None
        try:
            with tempfile.NamedTemporaryFile(mode='w', dir=self.root, prefix='.native-txn-', delete=False) as out:
                path = Path(out.name)
                # fnOS shared-folder ACLs can override the create mode even
                # with umask 077. Do not switch with an unrecoverable journal.
                os.fchmod(out.fileno(), 0o600)
                self.native.require(os.fstat(out.fileno()).st_mode & 0o777 == 0o600)
                json.dump(entry, out)
                out.flush()
                os.fsync(out.fileno())
                os.replace(path, self.journal)
                path = None
                self.fsync_root()
        finally:
            if path is not None:
                path.unlink(missing_ok=True)

    def clear_journal(self):
        self.journal.unlink()
        self.fsync_root()

    def switch(self, release):
        with tempfile.TemporaryDirectory(prefix='.native-link-', dir=self.root) as scratch:
            link = Path(scratch) / 'current'
            link.symlink_to(release, target_is_directory=True)
            os.replace(link, self.root / 'current')
        self.fsync_root()

    def healthy(self, tag, sip_id):
        until = time.monotonic() + 44
        while time.monotonic() < until:
            try:
                self.run('systemctl', 'is-active', '--quiet', API, timeout=4)
                self.run('systemctl', 'is-active', '--quiet', AGENT, timeout=4)
                web = self.inspect(WEB)
                sip = self.inspect(SIP)
                if not (web and web['State']['Running'] and sip and
                        sip['State']['Running'] and sip['Id'] == sip_id):
                    raise ValueError('service stopped')
                pages = {}
                for endpoint in ('api/v1/health/ready', 'api/v1/version', 'modemdeck-build.json'):
                    pages[endpoint] = json.loads(self.run(
                        'curl', '--noproxy', '*', '--cacert', str(self.root / 'config/lan-ca.crt'),
                        '-fsS', '--max-time', '3', self.address + '/' + endpoint, timeout=5))
                if (pages['api/v1/health/ready'].get('status') == 'ok' and
                        pages['api/v1/version'].get('version') == tag and
                        pages['modemdeck-build.json'].get('version') == tag):
                    return True
            except (ValueError, KeyError, OSError, subprocess.SubprocessError):
                pass
            time.sleep(1)
        return False

    def create_web(self, release, image, marker):
        args = ['docker', 'run', '-d', '--name', WEB, '--network', 'host',
                '--restart', 'unless-stopped', '--label', 'nassimhub.native=' + marker,
                '--read-only', '--tmpfs', '/tmp:rw,nosuid,nodev,size=50m,mode=1777',
                '--security-opt', 'no-new-privileges', '--cap-drop', 'ALL']
        for cap in ('DAC_OVERRIDE', 'CHOWN', 'SETUID', 'SETGID', 'KILL'):
            args += ['--cap-add', cap]
        args += ['--log-opt', 'max-size=4m', '--log-opt', 'max-file=2']
        for origin, target in ((self.root / 'config', 'nassimhub-config'),
                               (release / 'web', 'nassimhub-web'),
                               (self.data / 'tls', 'var/lib/modemdeck/tls')):
            destination = '/opt/' + target if target.startswith('nassimhub-') else '/' + target
            args += ['--mount', f'type=bind,src={origin},dst={destination},readonly']
        self.run(*args, '--entrypoint', '/bin/sh', image, '-c', WEB_ENTRY, timeout=35)

    def rollback(self, entry, *, recovering=False):
        previous = self.owned_release(entry['previous'])
        marker = entry['marker']
        self.native.require(re.fullmatch('[0-9]+', marker))
        backup_name = WEB + '-native-before-' + marker
        failed_name = WEB + '-native-failed-' + marker
        active = self.inspect(WEB)
        backup = self.inspect(backup_name)
        if active and active['Id'] != entry['web_id']:
            labels = active['Config'].get('Labels') or {}
            self.native.require(labels.get('nassimhub.native') == marker and backup and
                                backup['Id'] == entry['web_id'] and not self.inspect(failed_name))
            self.run('docker', 'update', '--restart=no', WEB)
            self.run('docker', 'stop', WEB)
            self.run('docker', 'rename', WEB, failed_name)
        self.run('systemctl', 'stop', API)
        self.switch(previous)
        self.run('systemctl', 'restart', AGENT)
        self.run('systemctl', 'start', API)
        if backup:
            self.native.require(backup['Id'] == entry['web_id'])
            self.run('docker', 'rename', backup_name, WEB)
        original = self.inspect(WEB)
        self.native.require(original and original['Id'] == entry['web_id'])
        # A failed initial Docker metadata write may leave the original
        # container entirely intact. Repeating that write could fail again.
        if original['HostConfig']['RestartPolicy']['Name'] != entry['restart']:
            self.run('docker', 'update', '--restart=' + entry['restart'], WEB)
        if not original['State']['Running']:
            self.run('docker', 'start', WEB)
        self.native.require(self.healthy(entry['old_tag'], entry['sip_id']))
        self.native.setstatus(entry['tag'], 'rollback')
        if recovering:
            # A .path trigger can fire again on reboot. Retire only the request
            # for this interrupted switch while the journal still blocks new work.
            request = self.data / 'homesim/native-request.json'
            try:
                pending = self.native.read_request(request)
            except (OSError, ValueError):
                # Invalid requests are handled by the normal path worker.
                # A bad request must not prevent recovery of a healthy service.
                pending = None
            if pending and pending['tag'] == entry['tag']:
                request.unlink(missing_ok=True)
        self.clear_journal()
        return 'rollback'

    def recover(self):
        if not self.journal.exists():
            return False
        stat = self.journal.lstat()
        self.native.require(self.journal.is_file() and not self.journal.is_symlink() and
                            stat.st_uid == os.geteuid() and stat.st_nlink == 1 and
                            not stat.st_mode & 0o077 and stat.st_size < 4096)
        entry = json.loads(self.journal.read_bytes())
        self.rollback(entry, recovering=True)
        return True

    def activate(self, previous, release, tag):
        self.owned_release(previous)
        self.owned_release(release)
        web = self.inspect(WEB)
        sip = self.inspect(SIP)
        self.native.require(web and web['State']['Running'] and sip and sip['State']['Running'])
        mounts = {mount['Destination']: mount for mount in web['Mounts']}
        for destination, source in (('/opt/nassimhub-web', previous / 'web'),
                                    ('/opt/nassimhub-config', self.root / 'config'),
                                    ('/var/lib/modemdeck/tls', self.data / 'tls')):
            mount = mounts[destination]
            self.native.require(mount['Type'] == 'bind' and mount['Source'] == str(source) and not mount['RW'])
        restart = web['HostConfig']['RestartPolicy']['Name']
        self.native.require(restart in ('always', 'unless-stopped'))
        old_tag = json.loads((previous / 'web/modemdeck-build.json').read_bytes())['version']
        self.native.version(old_tag)
        self.native.require(self.healthy(old_tag, sip['Id']))
        self.require_docker_space()
        self.idle_sip()
        backup = self.native.backup_and_guard(tag)
        for source, name in ((self.data / 'sip', 'sip'), (self.root / 'config', 'config')):
            if source.is_dir():
                shutil.copytree(source, backup / name, symlinks=True)
        self.require_docker_space()
        self.idle_sip()
        # A new cellular call may have arrived while copying SIP and web files.
        with self.native.live_database() as db:
            self.native.require_idle(db)
        marker = str(time.time_ns())
        entry = {'previous': str(previous), 'tag': tag, 'old_tag': old_tag, 'marker': marker,
                 'web_id': web['Id'], 'sip_id': sip['Id'], 'restart': restart}
        self.write_journal(entry)
        self.native.setstatus(tag, 'switching')
        try:
            self.run('systemctl', 'stop', API)
            self.switch(release)
            self.run('systemctl', 'restart', AGENT)
            self.run('systemctl', 'start', API)
            self.run('docker', 'update', '--restart=no', WEB)
            self.run('docker', 'stop', WEB)
            self.run('docker', 'rename', WEB, WEB + '-native-before-' + marker)
            self.create_web(release, web['Image'], marker)
            self.native.require(self.healthy(tag, entry['sip_id']))
        except Exception:
            try:
                return self.rollback(entry)
            except Exception:
                return 'rollback_failed'
        self.clear_journal()
        return 'success'
