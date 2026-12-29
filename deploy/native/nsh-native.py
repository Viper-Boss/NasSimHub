#!/usr/bin/python3
"""Install a signed native NasSimHub bundle. Invoked by systemd, never by a shell in the web service."""
from contextlib import closing
import fcntl
import importlib.util
import json
import os
import platform
import re
import shutil
import sqlite3
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.request
from pathlib import Path
from urllib.parse import urlsplit

ROOT = Path('/opt/nassimhub')
DATA = Path('/var/lib/nassimhub')
KEY = Path('/etc/nassimhub/native-release.pub')
FNOS = None
BINS = ('modemdeck', 'modemdeck-agent', 'modemdeck-call-watchdog')
TAG = re.compile(r'v(0|[1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})(?:-(beta|rc)\.([1-9][0-9]{0,5}))?')
ARCH = {'aarch64':'arm64','x86_64':'amd64'}.get(platform.machine())
MIB = 1 << 20
# The web service checks for this marker: NASSIMHUB_CACHED_BUNDLE_V1

def require(condition):
    if not condition:
        raise ValueError('native update precondition failed')

def version(tag):
    match = TAG.fullmatch(tag)
    require(match)
    a,b,c,stage,n = match.groups()
    return int(a),int(b),int(c),{'beta':1,'rc':2,None:3}[stage],int(n or 0)

def run(*args, timeout=55):
    return subprocess.run(args,check=True,timeout=timeout,stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE,stderr=subprocess.PIPE).stdout

def setstatus(tag, state):
    pending=ROOT/'native-status.tmp'
    pending.write_text(json.dumps({'tag':tag,'status':state,'at':int(time.time())}))
    pending.chmod(0o644)
    os.replace(pending,ROOT/'native-status.json')

class Redirects(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,req,fp,code,msg,headers,newurl):
        url=urlsplit(newurl)
        require(url.scheme=='https' and url.hostname in ('github.com','release-assets.githubusercontent.com','objects.githubusercontent.com'))
        return super().redirect_request(req,fp,code,msg,headers,newurl)

def download(tag, bundle):
    version(tag)
    require(ARCH)
    src=f'https://github.com/Viper-Boss/NasSimHub/releases/download/{tag}/nassimhub-linux-{ARCH}.tgz'
    client=urllib.request.build_opener(urllib.request.ProxyHandler({}),Redirects())
    for suffix,limit in [('.sig',512),('',96*MIB)]:
        total=0
        with client.open(src+suffix,timeout=40) as response,open(str(bundle)+suffix,'xb') as output:
            while block:=response.read(256*1024):
                total+=len(block)
                require(total<=limit)
                output.write(block)

def cached(tag, bundle):
    """Copy a bundle the web service already downloaded.

    The cache belongs to that service, so only this root-owned copy is verified
    and installed. Any problem falls back to a fresh download.
    """
    version(tag)
    require(ARCH)
    src=DATA/'homesim/updates/hub'/tag/f'nassimhub-linux-{ARCH}.tgz'
    try:
        for suffix,limit in [('.sig',512),('',96*MIB)]:
            fd=os.open(str(src)+suffix,os.O_RDONLY|os.O_NOFOLLOW|os.O_NONBLOCK)
            with os.fdopen(fd,'rb') as source,open(str(bundle)+suffix,'xb') as output:
                require(stat.S_ISREG(os.fstat(fd).st_mode))
                total=0
                while block:=source.read(256*1024):
                    total+=len(block)
                    require(total<=limit)
                    output.write(block)
        verify(bundle,KEY)
        return True
    except (OSError,ValueError,subprocess.SubprocessError):
        for suffix in ('.sig',''):
            Path(str(bundle)+suffix).unlink(missing_ok=True)
        return False

def verify(bundle,key):
    require(key.is_file() and not key.is_symlink() and key.stat().st_uid==os.geteuid() and not key.stat().st_mode&0o022)
    require(b'ED25519' in run('openssl','pkey','-pubin','-in',key,'-text','-noout'))
    run('openssl','pkeyutl','-verify','-rawin','-pubin','-inkey',key,
        '-sigfile',str(bundle)+'.sig','-in',bundle)

def unpack(bundle, dest, tag, arch):
    total=0
    seen=set()
    with tarfile.open(bundle,'r:gz') as source:
        for entry in source:
            name=entry.name
            require(name not in seen and len(seen)<8000 and len(name)<512)
            require((entry.isfile() or entry.isdir()) and (name in BINS or name=='web' or name.startswith('web/')))
            require(not {'','..','.'}.intersection(name.split('/')) and '\\' not in name)
            seen.add(name)
            total+=entry.size
            require(total<=245*MIB)
            path=dest/name
            if entry.isdir():
                path.mkdir(exist_ok=True,parents=True)
                continue
            path.parent.mkdir(exist_ok=True,parents=True)
            with path.open('xb') as out:
                shutil.copyfileobj(source.extractfile(entry),out)
            path.chmod(0o755 if name in BINS else 0o644)
    for name in BINS:
        with (dest/name).open('rb') as handle:
            header=handle.read(20)
        require(header[:6]==b'\x7fELF\x02\x01' and int.from_bytes(header[18:20],'little')=={'arm64':183,'amd64':62}[arch])
    require((dest/'web/index.html').stat().st_size>0)
    require(json.loads((dest/'web/modemdeck-build.json').read_bytes())['version']==tag)
    for directory,_,_ in os.walk(dest):
        Path(directory).chmod(0o755)

def live_database():
    path = DATA / 'modemdeck.db'
    require(not path.is_symlink())
    # A sqlite3 connection context manages a transaction, not its lifetime.
    return closing(sqlite3.connect(path.as_uri() + '?mode=ro', uri=True, timeout=5))

def require_idle(db):
    require(db.execute('SELECT 1 FROM call_history WHERE ended_at IS NULL LIMIT 1').fetchone() is None)

def backup_and_guard(version_tag):
    # API has just created a business snapshot. Check live calls again before stopping it.
    with live_database() as source:
        require(source.execute('PRAGMA quick_check').fetchone()==('ok',))
        require_idle(source)
        backup=ROOT/'rollback'/('native-'+version_tag+'-'+str(time.time_ns()))
        backup.mkdir(mode=0o700,parents=True)
        # Some fnOS shares replace the requested creation modes with an
        # inherited ACL. Check the private directory before copying any data.
        backup.chmod(0o700)
        require(stat.S_IMODE(backup.stat().st_mode)==0o700)
        snapshot=backup/'modemdeck.db'
        with snapshot.open('xb') as empty:
            os.fchmod(empty.fileno(),0o600)
            require(stat.S_IMODE(os.fstat(empty.fileno()).st_mode)==0o600)
        with closing(sqlite3.connect(snapshot)) as target:
            source.backup(target)
            require(target.execute('PRAGMA quick_check').fetchone()==('ok',))
        require_idle(source)
        require(shutil.disk_usage(ROOT).free>512*MIB)
        return backup

def switch(target):
    link=ROOT/'current.native-next'
    link.symlink_to(target,target_is_directory=True)
    os.replace(link,ROOT/'current')

def restart(target):
    run('systemctl','stop','nassimhub-api')
    switch(target)
    run('systemctl','restart','nassimhub-agent')
    run('systemctl','start','nassimhub-api','nassimhub-web')

def healthy(tag):
    deadline=time.monotonic()+50
    while time.monotonic()<deadline:
        try:
            for unit in ('nassimhub-api','nassimhub-web','nassimhub-agent'):
                run('systemctl','is-active','--quiet',unit,timeout=5)
            # Only the local loopback readiness probe uses the host's private certificate.
            results = {}
            for endpoint in ('api/v1/health/ready', 'api/v1/version', 'modemdeck-build.json'):
                body = run('curl', '--noproxy', '*', '-kfsS', '--max-time', '3',
                           'https://127.0.0.1:7577/' + endpoint, timeout=5)
                results[endpoint] = json.loads(body)
            if (results['api/v1/health/ready'].get('status') == 'ok'
                    and results['api/v1/version'].get('version') == tag
                    and results['modemdeck-build.json'].get('version') == tag):
                return True
        except (ValueError,KeyError,subprocess.SubprocessError):
            pass
        time.sleep(1)
    return False

def activate(previous, release, tag):
    old=json.loads((previous/'web/modemdeck-build.json').read_bytes())['version']
    setstatus(tag,'switching')
    try:
        restart(release)
        require(healthy(tag))
    except Exception:
        try:
            restart(previous)
            require(healthy(old))
        except Exception:
            return 'rollback_failed'
        return 'rollback'
    return 'success'

def managed_directory(path):
    info = path.lstat()
    return (stat.S_ISDIR(info.st_mode) and info.st_uid == os.geteuid()
            and not info.st_mode & 0o022 and path.resolve(strict=True) == path)

def release_metadata(path):
    """Only follow the installer's own, validated PREVIOUS chain."""
    require(path.parent == ROOT / 'releases' and managed_directory(path))
    for name in ('PREVIOUS', 'BUILD', 'NATIVE_VERSION', *BINS):
        info = (path / name).lstat()
        require(stat.S_ISREG(info.st_mode) and info.st_uid == os.geteuid()
                and not info.st_mode & 0o022 and info.st_size > 0)
    tag = (path / 'NATIVE_VERSION').read_text().strip()
    require(TAG.fullmatch(tag) and (path / 'BUILD').read_text().strip() == tag)
    require(re.fullmatch('native-' + re.escape(tag) + '-[0-9]+', path.name))
    require(managed_directory(path / 'web'))
    index = (path / 'web/index.html').lstat()
    require(stat.S_ISREG(index.st_mode) and index.st_size > 0)
    build = path / 'web/modemdeck-build.json'
    require(stat.S_ISREG(build.lstat().st_mode) and json.loads(build.read_bytes())['version'] == tag)
    return Path((path / 'PREVIOUS').read_text().strip())

STAGING_MARKER = '.nassimhub-staging-v1'

def removable_tree(path, staging=False):
    # Installer output is regular files and directories only. Never cross
    # nested mounts (including bind mounts), even within the web subtree.
    allowed = {'web', *BINS, 'PREVIOUS', 'NATIVE_VERSION', 'BUILD',
               'nginx.conf', 'nginx-entrypoint.sh', 'nginx-proxy-common.conf'}
    if staging:
        for item in path.iterdir():
            if item.name == 'release' and managed_directory(item):
                continue
            if (item.name not in {'update.tgz', 'update.tgz.sig', STAGING_MARKER}
                    or not stat.S_ISREG(item.lstat().st_mode)):
                return False
        marker = path / STAGING_MARKER
        if not marker.exists() or marker.stat().st_size > 128 or marker.read_text() != path.name:
            return False
        contents = path / 'release'
    else:
        contents = path
    if contents.exists():
        if not managed_directory(contents):
            return False
        for item in contents.iterdir():
            if item.name == 'web' and managed_directory(item):
                continue
            if item.name == 'web' or item.name not in allowed or not stat.S_ISREG(item.lstat().st_mode):
                return False
    for line in Path('/proc/self/mountinfo').read_text().splitlines():
        target = Path(re.sub(r'\\([0-7]{3})', lambda m: chr(int(m[1], 8)), line.split()[4]))
        if target == path or path in target.parents:
            return False
    for count, item in enumerate(path.rglob('*'), 1):
        info = item.lstat()
        if (count > 12000 or info.st_uid != os.geteuid() or info.st_mode & 0o022
                or not (stat.S_ISREG(info.st_mode) or stat.S_ISDIR(info.st_mode))):
            return False
    return True

def reclaim_native(staging=False):
    """Best effort under native.lock. Never traverse rollback or data."""
    releases = ROOT / 'releases'
    journal = ROOT / 'native-fnos-transaction.json'
    try:
        if not managed_directory(releases) or journal.exists() or journal.is_symlink():
            return
        current = (ROOT / 'current').resolve(strict=True)
        require(current.parent == releases and managed_directory(current))
        if staging:
            cutoff = time.time() - 24 * 3600
            removed = 0
            for path in releases.iterdir():
                if (path != current and re.fullmatch(r'\.native-[a-z0-9_]{8}', path.name)
                        and managed_directory(path) and path.stat().st_mtime < cutoff
                        and removable_tree(path, staging=True)):
                    shutil.rmtree(path)
                    removed += 1
                    if removed == 4:
                        break
            return
        # Keep current and two actual predecessors, never order by mtime.
        chain = []
        path = current
        while path.parent == releases and re.fullmatch(r'native-v.+-[0-9]+', path.name) and path.exists():
            require(path not in chain and len(chain) < 256)
            chain.append(path)
            path = release_metadata(path)
        for retired in list(reversed(chain[3:]))[:2]:
            if (not removable_tree(retired) or (ROOT / 'current').resolve(strict=True) != current
                    or (FNOS and not FNOS.retire_web(retired))):
                break
            shutil.rmtree(retired)
    except (OSError, ValueError, KeyError, TypeError, RuntimeError, subprocess.SubprocessError) as error:
        # A failed cleanup cannot turn a healthy deployment into a failed one.
        print(f'native retirement skipped: {type(error).__name__}', file=sys.stderr)

def install(tag):
    if FNOS:
        FNOS.require_docker_space()
    reclaim_native(staging=True)
    require(ARCH and KEY.is_file() and shutil.disk_usage(ROOT).free>880*MIB)
    previous=(ROOT/'current').resolve(strict=True)
    require(previous.parent==ROOT/'releases' and previous.stat().st_uid==0)
    marker = previous / 'NATIVE_VERSION'
    if FNOS and not marker.is_file():
        marker = previous / 'BUILD'
    current = marker.read_text().strip() if marker.is_file() else 'v1.15.0'
    require(version(tag)>version(current))
    with tempfile.TemporaryDirectory(prefix='.native-',dir=ROOT/'releases') as directory:
        temp=Path(directory)
        (temp / STAGING_MARKER).write_text(temp.name)
        archive=temp/'update.tgz'
        if not cached(tag,archive):
            download(tag,archive)
            verify(archive,KEY)
        built=temp/'release'
        built.mkdir()
        unpack(archive,built,tag,ARCH)
        if not FNOS:
            for name in ('nginx.conf', 'nginx-entrypoint.sh', 'nginx-proxy-common.conf'):
                shutil.copy2(previous / name, built / name)
        (built/'PREVIOUS').write_text(str(previous)+'\n')
        (built/'NATIVE_VERSION').write_text(tag+'\n')
        (built/'BUILD').write_text(tag+'\n')
        for marker in ('BUILD','NATIVE_VERSION','PREVIOUS'):
            (built/marker).chmod(0o644)
        if not FNOS:
            backup_and_guard(tag)
        release = ROOT / 'releases' / ('native-' + tag + '-' + str(time.time_ns()))
        built.rename(release)
    if FNOS:
        return FNOS.activate(previous, release, tag)
    return activate(previous, release, tag)

def read_request(request):
    # A request selects a version only. It cannot supply any path, key or host.
    fd = os.open(request, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, 'rb') as f:
        require(stat.S_ISREG(os.fstat(fd).st_mode))
        raw = f.read(513)
        require(len(raw) <= 512)
        data = json.loads(raw)
    require(type(data) is dict and set(data) == {'tag', 'created'}
            and type(data['created']) is int and isinstance(data['tag'], str))
    version(data['tag'])
    return data

def lan_report():
    # Diagnostic only. Never change the firewall or turn an uncertain LAN
    # observation into a rollback of a healthy installation.
    helper = Path(__file__).with_name('lan_check.py')
    try:
        meta = helper.lstat()
        require(stat.S_ISREG(meta.st_mode) and meta.st_uid == 0 and not meta.st_mode & 0o022)
        args = [sys.executable, '-I', str(helper)]
        if FNOS:
            args.extend(['--port', str(urlsplit(FNOS.address).port), '--media',
                         os.environ.get('MODEMDECK_CALL_MEDIA_UDP_PORT') or '7881'])
        subprocess.run(args, check=True, timeout=10)
    except Exception:
        print('LAN checks unavailable. Verify HTTPS and media manually.', file=sys.stderr)

def main():
    global ROOT, DATA, FNOS
    os.umask(0o077)
    args = sys.argv[1:]
    recovery = len(args) == 2 and args[0] == '--fnos-recover'
    if args:
        require(len(args) == 2 and args[0] in ('--fnos', '--fnos-recover'))
        ROOT = Path('/vol2/nassimhub')
        DATA = ROOT / 'data'
        trusted = ROOT.stat()
        require(ROOT.resolve() == ROOT and trusted.st_uid == 0 and not trusted.st_mode & 0o022)
        adapter = Path(__file__).with_name('fnos_layout.py')
        require(adapter.is_file() and not adapter.is_symlink() and adapter.stat().st_uid == 0
                and not adapter.stat().st_mode & 0o022)
        spec = importlib.util.spec_from_file_location('fnos_layout', adapter)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        FNOS = module.FnOS(sys.modules[__name__], args[1])
    with (ROOT / 'native.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if FNOS and (FNOS.recover() or recovery):
            lan_report()
            return 0
        request = DATA / 'homesim/native-request.json'
        tag=''
        try:
            try:
                data = read_request(request)
            except FileNotFoundError:
                # The boot recovery service may have consumed it under native.lock.
                return 0
            require(abs(time.time() - data['created']) < 120)
            tag=data['tag']
            setstatus(tag,'checking')
            state=install(tag)
        except Exception as error:
            print(f'native update failed: {type(error).__name__}', file=sys.stderr)
            state = 'failed'
        setstatus(tag,state)
        request.unlink(missing_ok=True)
        if state == 'success':
            reclaim_native()
        lan_report()
        return 0 if state!='rollback_failed' else 1

if __name__=='__main__':
    raise SystemExit(main())
