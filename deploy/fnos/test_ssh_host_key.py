"""Unit tests for strict SSH host key verification in deploy/fnos/ssh_host_key.py."""

from __future__ import annotations

import base64
import hashlib
import os
import sys
import tempfile
import types
import unittest
from pathlib import Path
from unittest import mock

SCRIPT_DIR = Path(__file__).resolve().parent
if str(SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPT_DIR))


def _ensure_paramiko_stub():
    if "paramiko" in sys.modules:
        return sys.modules["paramiko"]

    mod = types.ModuleType("paramiko")

    class SSHException(Exception):
        pass

    class MissingHostKeyPolicy:
        def missing_host_key(self, client, hostname, key):
            raise NotImplementedError

    class RejectPolicy(MissingHostKeyPolicy):
        def missing_host_key(self, client, hostname, key):
            raise SSHException(f"Server {hostname!r} not found in known_hosts")

    class PKey:
        def __init__(self, raw: bytes) -> None:
            self._raw = raw

        def asbytes(self) -> bytes:
            return self._raw

    class _FakeTransport:
        def __init__(self, server_key: PKey) -> None:
            self._server_key = server_key

        def get_remote_server_key(self) -> PKey:
            return self._server_key

    class SSHClient:
        def __init__(self) -> None:
            self.system_host_keys_loaded = False
            self.loaded_host_keys: list[str] = []
            self.policy: MissingHostKeyPolicy | None = None
            self.connected_kwargs: dict | None = None
            self.closed = False
            self._known = False
            self._server_key = PKey(b"default-test-host-key")

        def load_system_host_keys(self, filename=None) -> None:
            self.system_host_keys_loaded = True

        def load_host_keys(self, filename: str) -> None:
            self.loaded_host_keys.append(filename)

        def set_missing_host_key_policy(self, policy: MissingHostKeyPolicy) -> None:
            self.policy = policy

        def connect(self, hostname: str, **kwargs) -> None:
            self.connected_kwargs = {"hostname": hostname, **kwargs}
            if not self._known and self.policy is not None:
                self.policy.missing_host_key(self, hostname, self._server_key)

        def get_transport(self):
            return _FakeTransport(self._server_key)

        def close(self) -> None:
            self.closed = True

    mod.SSHException = SSHException
    mod.MissingHostKeyPolicy = MissingHostKeyPolicy
    mod.RejectPolicy = RejectPolicy
    mod.PKey = PKey
    mod.SSHClient = SSHClient
    sys.modules["paramiko"] = mod
    return mod


paramiko = _ensure_paramiko_stub()
import ssh_host_key  # noqa: E402


class FakeKey:
    def __init__(self, raw: bytes) -> None:
        self._raw = raw

    def asbytes(self) -> bytes:
        return self._raw


def _fingerprint(raw: bytes) -> str:
    return "SHA256:" + base64.b64encode(hashlib.sha256(raw).digest()).decode("ascii").rstrip("=")


class SshHostKeyTests(unittest.TestCase):
    def test_host_key_sha256_and_normalize(self) -> None:
        raw = b"example-fnos-ssh-host-key"
        expected = _fingerprint(raw)
        digest = hashlib.sha256(raw).digest()
        b64_padded = "SHA256:" + base64.b64encode(digest).decode("ascii")
        hex_digest = digest.hex()

        self.assertEqual(ssh_host_key.host_key_sha256(FakeKey(raw)), expected)
        self.assertEqual(ssh_host_key.normalize_sha256_pin(expected), expected)
        self.assertEqual(ssh_host_key.normalize_sha256_pin(b64_padded), expected)
        self.assertEqual(ssh_host_key.normalize_sha256_pin(hex_digest), expected)

        with self.assertRaises(ValueError):
            ssh_host_key.normalize_sha256_pin("MD5:aa:bb:cc")
        with self.assertRaises(ValueError):
            ssh_host_key.normalize_sha256_pin("SHA256:short")

    def test_parse_ssh_port(self) -> None:
        with mock.patch.dict(os.environ, {}, clear=True):
            self.assertEqual(ssh_host_key.parse_ssh_port(), 22)
        with mock.patch.dict(os.environ, {"NAS_PORT": "2222"}, clear=True):
            self.assertEqual(ssh_host_key.parse_ssh_port(), 2222)
        for bad in ("0", "65536", "abc"):
            with self.assertRaises(ValueError):
                ssh_host_key.parse_ssh_port(bad)

    def test_rejects_unknown_host_without_pin(self) -> None:
        with mock.patch.dict(os.environ, {}, clear=True):
            with self.assertRaises(paramiko.SSHException):
                ssh_host_key.connect_ssh("192.0.2.10", "admin", "pw")

    def test_accepts_unknown_host_with_matching_pin(self) -> None:
        raw_key = b"default-test-host-key"
        pin = _fingerprint(raw_key)
        with mock.patch.dict(os.environ, {"NAS_SSH_HOST_KEY_SHA256": pin}, clear=True):
            client = ssh_host_key.connect_ssh("192.0.2.10", "admin", "pw", port=2222)
            self.assertFalse(client.closed)
            self.assertEqual(client.connected_kwargs["port"], 2222)

    def test_rejects_unknown_host_with_mismatched_pin(self) -> None:
        wrong_pin = _fingerprint(b"different-host-key")
        with mock.patch.dict(os.environ, {"NAS_SSH_HOST_KEY_SHA256": wrong_pin}, clear=True):
            with self.assertRaises(paramiko.SSHException) as ctx:
                ssh_host_key.connect_ssh("192.0.2.10", "admin", "pw")
            self.assertIn("mismatch", str(ctx.exception))

    def test_post_connect_pin_verification_rejects_mismatched_known_host(self) -> None:
        wrong_pin = _fingerprint(b"other-key")
        client = paramiko.SSHClient()
        client._known = True
        with mock.patch.object(paramiko, "SSHClient", return_value=client):
            with mock.patch.dict(os.environ, {"NAS_SSH_HOST_KEY_SHA256": wrong_pin}, clear=True):
                with self.assertRaises(paramiko.SSHException):
                    ssh_host_key.connect_ssh("192.0.2.10", "admin", "pw")
        self.assertTrue(client.closed)

    def test_explicit_known_hosts_path(self) -> None:
        with tempfile.NamedTemporaryFile("w", delete=False) as tmp:
            tmp_path = tmp.name
        try:
            client = paramiko.SSHClient()
            with mock.patch.dict(os.environ, {"NAS_SSH_KNOWN_HOSTS": tmp_path}, clear=True):
                pin = ssh_host_key.configure_host_key_verification(client)
            self.assertIsNone(pin)
            self.assertEqual(client.loaded_host_keys, [tmp_path])
            self.assertIsInstance(client.policy, paramiko.RejectPolicy)
        finally:
            os.unlink(tmp_path)

        with mock.patch.dict(
            os.environ,
            {"NAS_SSH_KNOWN_HOSTS": "/nonexistent/path/known_hosts"},
            clear=True,
        ):
            with self.assertRaises(FileNotFoundError):
                ssh_host_key.configure_host_key_verification(paramiko.SSHClient())

    def test_no_autoadd_policy_used(self) -> None:
        files = [
            SCRIPT_DIR / "ssh_host_key.py",
            SCRIPT_DIR / "nas_ssh.py",
            SCRIPT_DIR / "upload_stream.py",
            SCRIPT_DIR / "download_stream.py",
            SCRIPT_DIR.parents[1] / "dev" / "vowifi_probe.py",
        ]
        for path in files:
            content = path.read_text(encoding="utf-8")
            self.assertNotIn("AutoAddPolicy", content, str(path))
            self.assertNotIn("WarningPolicy", content, str(path))


if __name__ == "__main__":
    unittest.main()
