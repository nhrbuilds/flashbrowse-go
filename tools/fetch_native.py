#!/usr/bin/env python3
"""Download the native release a client pin names, and verify it before it runs.

The suites that carry the `integration` marker drive the real native executable.
That executable has to be the release this module pins, not an arbitrary build,
so this script reads `pins/native.json`, downloads the archive for the host
platform, checks its length and SHA-256 against the pin, extracts the executable,
checks that digest as well, and only then reports a path.

Usage:
    python3 scripts/fetch_native.py [--out DIR] [--platform OS/ARCH] [--force]

    --out DIR           where to place the executable (default: .native/<version>/)
    --platform OS/ARCH  fetch another platform's archive (default: the host)
    --force             download again even when the verified copy is present

The downloaded archive and executable are never committed; `.native/` is
ignored by git. The script exits non-zero on a digest mismatch, a short
download, or an unsupported host, and names which of the two it is.
"""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
import platform
import re
import stat
import sys
import tarfile
import tempfile
import urllib.error
import urllib.request
import zipfile
from pathlib import Path
from typing import Any, Dict, Optional, Tuple

REPO_ROOT = Path(__file__).resolve().parent.parent
PIN_PATH = REPO_ROOT / "pins" / "native.json"
MAX_ARCHIVE_BYTES = 64 * 1024 * 1024
USER_AGENT = "flashbrowse-go-fetch/1.0"


class FetchError(RuntimeError):
    """The pinned release could not be fetched and verified."""


def host_platform() -> Tuple[str, str]:
    system = platform.system().lower()
    machine = platform.machine().lower()
    os_name = {"linux": "linux", "darwin": "macos", "windows": "windows"}.get(system)
    if os_name is None:
        raise FetchError(f"no pinned release for this operating system: {platform.system()}")
    if machine in ("x86_64", "amd64"):
        arch = "x86_64"
    elif machine in ("aarch64", "arm64"):
        arch = "aarch64"
    else:
        raise FetchError(f"no pinned release for this architecture: {platform.machine()}")
    return os_name, arch


def load_pin(path: Path) -> Dict[str, Any]:
    try:
        payload = json.loads(path.read_text(encoding="utf-8"))
    except OSError as error:
        raise FetchError(f"cannot read the pin at {path}: {error}") from error
    except ValueError as error:
        raise FetchError(f"the pin at {path} is not valid JSON: {error}") from error
    if not isinstance(payload, dict) or "assets" not in payload:
        raise FetchError(f"the pin at {path} has no assets list")
    return payload


def select_asset(pin: Dict[str, Any], os_name: str, arch: str) -> Dict[str, Any]:
    for asset in pin["assets"]:
        if asset["os"] == os_name and asset["arch"] == arch:
            return asset
    known = ", ".join(sorted(f"{item['os']}/{item['arch']}" for item in pin["assets"]))
    raise FetchError(f"the pin publishes nothing for {os_name}/{arch}; it publishes {known}")


def archive_url(pin: Dict[str, Any], asset: Dict[str, Any]) -> str:
    return f"https://github.com/{pin['repository']}/releases/download/{pin['tag']}/{asset['name']}"


def download(url: str, expected_size: int) -> bytes:
    request = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            declared = response.headers.get("Content-Length")
            if declared is not None and int(declared) > MAX_ARCHIVE_BYTES:
                raise FetchError(f"{url} declares {declared} bytes, past the {MAX_ARCHIVE_BYTES} cap")
            chunks = []
            total = 0
            while True:
                chunk = response.read(64 * 1024)
                if not chunk:
                    break
                total += len(chunk)
                if total > MAX_ARCHIVE_BYTES:
                    raise FetchError(f"{url} sent past the {MAX_ARCHIVE_BYTES} byte cap")
                chunks.append(chunk)
    except urllib.error.HTTPError as error:
        raise FetchError(f"{url} answered HTTP {error.code}") from error
    except urllib.error.URLError as error:
        raise FetchError(f"{url} could not be reached: {error.reason}") from error
    archive = b"".join(chunks)
    if len(archive) != expected_size:
        raise FetchError(
            f"{asset_name(url)} is {len(archive)} bytes, the pin says {expected_size}"
        )
    return archive


def asset_name(url: str) -> str:
    return url.rsplit("/", 1)[-1]


def sha256_hex(payload: bytes) -> str:
    return hashlib.sha256(payload).hexdigest()


def extract_executable(asset: Dict[str, Any], archive: bytes) -> bytes:
    name = asset["name"]
    executable = asset["executable"]
    if asset["format"] == "zip":
        with zipfile.ZipFile(io.BytesIO(archive)) as bundle:
            try:
                return bundle.read(executable)
            except KeyError as error:
                raise FetchError(f"{name} carries no {executable}") from error
    if asset["format"] == "tar.gz":
        with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as bundle:
            for member in bundle.getmembers():
                base = os.path.basename(member.name)
                if base == executable and member.isfile():
                    handle = bundle.extractfile(member)
                    if handle is None:
                        raise FetchError(f"{name}: {executable} could not be read")
                    return handle.read()
        raise FetchError(f"{name} carries no {executable}")
    raise FetchError(f"{name} has an archive format this script does not read: {asset['format']}")


def install(destination: Path, payload: bytes) -> Path:
    destination.parent.mkdir(parents=True, exist_ok=True)
    handle = tempfile.NamedTemporaryFile(
        dir=str(destination.parent), prefix=f".{destination.name}.", delete=False
    )
    temporary = Path(handle.name)
    try:
        with handle:
            handle.write(payload)
            handle.flush()
            os.fsync(handle.fileno())
        temporary.chmod(temporary.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
        temporary.replace(destination)
    except OSError:
        temporary.unlink(missing_ok=True)
        raise
    return destination


def verified_present(destination: Path, asset: Dict[str, Any]) -> bool:
    try:
        payload = destination.read_bytes()
    except OSError:
        return False
    return sha256_hex(payload) == asset["binary_sha256"]


def fetch(out: Optional[Path], target: Optional[Tuple[str, str]], force: bool) -> Path:
    pin = load_pin(PIN_PATH)
    os_name, arch = target if target else host_platform()
    asset = select_asset(pin, os_name, arch)
    executable = asset["executable"]
    destination = (out or REPO_ROOT / ".native" / pin["version"]) / executable

    if not force and verified_present(destination, asset):
        print(f"native: {pin['tag']} is already verified at {destination}", file=sys.stderr)
        return destination

    url = archive_url(pin, asset)
    archive = download(url, asset["size"])
    digest = sha256_hex(archive)
    if digest != asset["sha256"]:
        raise FetchError(f"{asset['name']} hashes to {digest}, the pin says {asset['sha256']}")

    payload = extract_executable(asset, archive)
    binary_digest = sha256_hex(payload)
    if binary_digest != asset["binary_sha256"]:
        raise FetchError(
            f"{executable} in {asset['name']} hashes to {binary_digest}, "
            f"the pin says {asset['binary_sha256']}"
        )

    install(destination, payload)
    print(f"native: {pin['tag']} verified at {destination}", file=sys.stderr)
    return destination


def parse_platform(value: str) -> Tuple[str, str]:
    match = re.fullmatch(r"([a-z0-9]+)[/_]([a-z0-9_]+)", value.strip().lower())
    if match is None:
        raise argparse.ArgumentTypeError("expected OS/ARCH, for example linux/x86_64")
    return match.group(1), match.group(2)


def main(argv: Optional[list] = None) -> int:
    parser = argparse.ArgumentParser(
        description="download and verify the native release the clients pin"
    )
    parser.add_argument("--out", type=Path, default=None, help="directory for the executable")
    parser.add_argument(
        "--platform",
        type=parse_platform,
        default=None,
        metavar="OS/ARCH",
        help="fetch another platform's archive",
    )
    parser.add_argument("--force", action="store_true", help="download again even when verified")
    args = parser.parse_args(argv)

    try:
        destination = fetch(args.out, args.platform, args.force)
    except FetchError as error:
        print(f"fetch_native: {error}", file=sys.stderr)
        return 1
    print(destination)
    return 0


if __name__ == "__main__":
    sys.exit(main())
