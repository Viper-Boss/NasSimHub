# -*- coding: utf-8 -*-
"""Upload a local file to the NAS via SFTP open+write (no size attr).
fnOS's SFTP server rejects paramiko `put` for larger files with a bogus
ENOENT (size attribute in the open request), but plain open+write works.
Usage: python upload_stream.py <local> <remote>
Env: NAS_HOST / NAS_USER / NAS_PASS, optional NAS_PORT (default 22),
NAS_SSH_KNOWN_HOSTS (custom known_hosts file), and NAS_SSH_HOST_KEY_SHA256
(pinned SHA256:<base64> or hex server host key fingerprint).
"""
import os
from pathlib import Path
import time
import sys

_SCRIPT_DIR = Path(__file__).resolve().parent
if str(_SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPT_DIR))

from ssh_host_key import connect_ssh


def upload_once(local: str, remote: str) -> tuple[int, int]:
    client = connect_ssh(
        os.environ["NAS_HOST"],
        os.environ["NAS_USER"],
        os.environ["NAS_PASS"],
        timeout=15,
    )
    try:
        sftp = client.open_sftp()
        total = 0
        with open(local, "rb") as f, sftp.open(remote, "wb") as r:
            while True:
                chunk = f.read(1 << 20)
                if not chunk:
                    break
                r.write(chunk)
                total += len(chunk)
        st = sftp.stat(remote)
        return total, st.st_size
    finally:
        client.close()


def main() -> int:
    local, remote = sys.argv[1], sys.argv[2]
    for attempt in range(1, 9):
        try:
            total, rsize = upload_once(local, remote)
            print("uploaded %s -> %s (local %d bytes, remote stat %d)"
                  % (local, remote, total, rsize))
            if rsize != total:
                print("SIZE MISMATCH")
                return 1
            return 0
        except Exception as exc:  # noqa: BLE001 - retry any transport error
            print("attempt %d failed: %r" % (attempt, exc))
            time.sleep(2)
    print("all attempts failed")
    return 1


if __name__ == "__main__":
    sys.exit(main())
