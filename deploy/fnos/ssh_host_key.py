"""Strict SSH host key verification helper for fnOS NAS tooling.

Uses OpenSSH known_hosts files by default and rejects unknown or changed host
keys. Optional environment variables provide compatibility with headless fnOS
NAS setups without disabling host key verification:

- NAS_PORT: SSH TCP port (1-65535, default: 22).
- NAS_SSH_KNOWN_HOSTS: Explicit path to a known_hosts file. When unset, system
  host keys and ~/.ssh/known_hosts (if present) are loaded.
- NAS_SSH_HOST_KEY_SHA256: Expected server host key fingerprint in OpenSSH
  format (e.g. ``SHA256:<base64>``) or 64-character hex SHA-256 digest of the
  wire-encoded server key. When set, the remote server key is always verified
  against this pin with constant-time comparison.
"""

from __future__ import annotations

import base64
import binascii
import hashlib
import hmac
import os
from pathlib import Path

import paramiko

DEFAULT_SSH_PORT = 22
ENV_PORT = "NAS_PORT"
ENV_KNOWN_HOSTS = "NAS_SSH_KNOWN_HOSTS"
ENV_HOST_KEY_SHA256 = "NAS_SSH_HOST_KEY_SHA256"


def parse_ssh_port(raw_port: str | int | None = None) -> int:
    """Return a validated SSH port from *raw_port* or NAS_PORT (default 22)."""
    value = os.environ.get(ENV_PORT, "") if raw_port is None else str(raw_port)
    value = value.strip()
    if not value:
        return DEFAULT_SSH_PORT
    try:
        port = int(value)
    except ValueError as exc:
        raise ValueError(f"Invalid {ENV_PORT}: {value!r} (expected integer 1-65535)") from exc
    if not (1 <= port <= 65535):
        raise ValueError(f"Invalid {ENV_PORT}: {port} (expected integer 1-65535)")
    return port


def host_key_sha256(key: paramiko.PKey) -> str:
    """Compute the OpenSSH SHA-256 fingerprint string for *key*."""
    digest = hashlib.sha256(key.asbytes()).digest()
    encoded = base64.b64encode(digest).decode("ascii").rstrip("=")
    return f"SHA256:{encoded}"


def normalize_sha256_pin(raw_pin: str) -> str:
    """Normalize a pinned SHA-256 fingerprint to ``SHA256:<unpadded-base64>``."""
    pin = raw_pin.strip()
    if not pin:
        raise ValueError(f"{ENV_HOST_KEY_SHA256} must not be empty")
    if pin.startswith("SHA256:"):
        b64 = pin[len("SHA256:") :].strip().rstrip("=")
        try:
            decoded = base64.b64decode(b64 + "=" * (-len(b64) % 4), validate=True)
        except binascii.Error as exc:
            raise ValueError(f"Invalid {ENV_HOST_KEY_SHA256} base64 fingerprint") from exc
        if len(decoded) != 32:
            raise ValueError(f"Invalid {ENV_HOST_KEY_SHA256} length: expected 32-byte SHA-256 digest")
        return f"SHA256:{base64.b64encode(decoded).decode('ascii').rstrip('=')}"
    if len(pin) == 64:
        try:
            decoded = bytes.fromhex(pin)
        except ValueError as exc:
            raise ValueError(f"Invalid {ENV_HOST_KEY_SHA256} hex fingerprint") from exc
        return f"SHA256:{base64.b64encode(decoded).decode('ascii').rstrip('=')}"
    raise ValueError(
        f"Invalid {ENV_HOST_KEY_SHA256} format: expected 'SHA256:<base64>' or 64-character hex digest"
    )


def _remediation_hint(host: str, port: int, actual_fingerprint: str) -> str:
    return (
        f"Verify the NAS host key out-of-band, then either add it via "
        f"`ssh-keyscan -p {port} -H {host} >> ~/.ssh/known_hosts` "
        f"(or set {ENV_KNOWN_HOSTS}) or pin it with "
        f"{ENV_HOST_KEY_SHA256}={actual_fingerprint}."
    )


class PinnedHostKeyPolicy(paramiko.MissingHostKeyPolicy):
    """Accept an unknown host key only when its SHA-256 fingerprint matches a pin."""

    def __init__(self, expected_pin: str, port: int = DEFAULT_SSH_PORT) -> None:
        self.expected_pin = normalize_sha256_pin(expected_pin)
        self.port = port

    def missing_host_key(
        self, client: paramiko.SSHClient, hostname: str, key: paramiko.PKey
    ) -> None:
        actual = host_key_sha256(key)
        if not hmac.compare_digest(actual, self.expected_pin):
            raise paramiko.SSHException(
                f"SSH host key fingerprint mismatch for {hostname}:{self.port} "
                f"(got {actual}, expected {self.expected_pin}). "
                f"{_remediation_hint(hostname, self.port, actual)}"
            )


def _load_known_hosts(
    client: paramiko.SSHClient,
    known_hosts_path: str | None,
    has_pin: bool,
) -> None:
    if known_hosts_path:
        path = Path(known_hosts_path).expanduser()
        if not path.is_file():
            if has_pin:
                return
            raise FileNotFoundError(
                f"{ENV_KNOWN_HOSTS} file not found: {path}. "
                f"Create it with ssh-keyscan or set {ENV_HOST_KEY_SHA256}."
            )
        client.load_host_keys(str(path))
        return

    client.load_system_host_keys()
    user_known_hosts = Path.home() / ".ssh" / "known_hosts"
    if user_known_hosts.is_file():
        client.load_host_keys(str(user_known_hosts))


def configure_host_key_verification(
    client: paramiko.SSHClient,
    *,
    port: int = DEFAULT_SSH_PORT,
    known_hosts_path: str | None = None,
    host_key_pin: str | None = None,
) -> str | None:
    """Configure *client* with known_hosts loading and strict missing-key policy.

    Returns the normalized SHA-256 pin if configured, or ``None``.
    """
    env_known_hosts = os.environ.get(ENV_KNOWN_HOSTS, "").strip() or None
    env_pin = os.environ.get(ENV_HOST_KEY_SHA256, "").strip() or None
    resolved_known_hosts = known_hosts_path if known_hosts_path is not None else env_known_hosts
    resolved_pin = host_key_pin if host_key_pin is not None else env_pin

    normalized_pin = normalize_sha256_pin(resolved_pin) if resolved_pin else None
    _load_known_hosts(client, resolved_known_hosts, has_pin=normalized_pin is not None)

    if normalized_pin is not None:
        client.set_missing_host_key_policy(PinnedHostKeyPolicy(normalized_pin, port=port))
    else:
        client.set_missing_host_key_policy(paramiko.RejectPolicy())

    return normalized_pin


def verify_connected_host_key(
    client: paramiko.SSHClient,
    host: str,
    port: int,
    expected_pin: str,
) -> None:
    """Verify the active transport's server host key matches *expected_pin*."""
    transport = client.get_transport()
    if transport is None:
        raise paramiko.SSHException(f"No active SSH transport for {host}:{port}")
    remote_key = transport.get_remote_server_key()
    actual = host_key_sha256(remote_key)
    if not hmac.compare_digest(actual, expected_pin):
        raise paramiko.SSHException(
            f"SSH host key fingerprint mismatch for {host}:{port} "
            f"(got {actual}, expected {expected_pin}). "
            f"{_remediation_hint(host, port, actual)}"
        )


def connect_ssh(
    host: str,
    username: str,
    password: str,
    *,
    port: int | None = None,
    timeout: float = 15,
    allow_agent: bool = False,
    look_for_keys: bool = False,
    known_hosts_path: str | None = None,
    host_key_pin: str | None = None,
) -> paramiko.SSHClient:
    """Create and connect a Paramiko SSHClient with strict host key verification."""
    resolved_port = parse_ssh_port(port)
    client = paramiko.SSHClient()
    expected_pin = configure_host_key_verification(
        client,
        port=resolved_port,
        known_hosts_path=known_hosts_path,
        host_key_pin=host_key_pin,
    )
    try:
        client.connect(
            host,
            port=resolved_port,
            username=username,
            password=password,
            timeout=timeout,
            allow_agent=allow_agent,
            look_for_keys=look_for_keys,
        )
        if expected_pin is not None:
            verify_connected_host_key(client, host, resolved_port, expected_pin)
    except Exception:
        client.close()
        raise
    return client
