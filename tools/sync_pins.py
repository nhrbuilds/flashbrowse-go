#!/usr/bin/env python3
"""Write pins/native.json, and the copy the package bundles, from a release.

Every digest in the pin is read from the release itself and re-verified
against the bytes that arrived: the SHA256SUMS file, the release manifest, and
each archive downloaded and hashed. Nothing is typed by hand.

`pins/native.json` at the repository root is the source of truth. The package
cannot read a file outside its own directory, so it carries one copy at
`internal/pins/native.json`, embedded at build time, and this script writes
both from that one source.

Usage:
    python tools/sync_pins.py [--tag vX.Y.Z] [--no-download] [--check]

    --check  fail when the bundled copy differs from pins/native.json (no network)
"""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
import shutil
import sys
import tarfile
import tempfile
import urllib.error
import urllib.request
import zipfile
from dataclasses import dataclass
from pathlib import Path
from typing import Dict, List, Optional, Tuple

REPO_ROOT = Path(__file__).resolve().parent.parent
PIN_PATH = REPO_ROOT / "pins" / "native.json"
REPOSITORY = "nhrbuilds/flashbrowse"
MAX_ARCHIVE_BYTES = 64 * 1024 * 1024
USER_AGENT = "flashbrowse-go-pin/1.0"

# Archives the native release workflow uploads, and the platform each one
# serves. The executable name inside the archive is the one the CLI ships.
ASSETS: Tuple[Tuple[str, str, str, str], ...] = (
    ("flashbrowse-linux-x86_64.tar.gz", "linux", "x86_64", "flashbrowse"),
    ("flashbrowse-linux-aarch64.tar.gz", "linux", "aarch64", "flashbrowse"),
    ("flashbrowse-macos-x86_64.tar.gz", "macos", "x86_64", "flashbrowse"),
    ("flashbrowse-macos-aarch64.tar.gz", "macos", "aarch64", "flashbrowse"),
    ("flashbrowse-windows-x86_64.zip", "windows", "x86_64", "flashbrowse.exe"),
)

# The copy the package embeds. godoc only sees files at or below the package
# directory, so the package keeps one copy here, written from the root pin.
PIN_TARGET: Path = REPO_ROOT / "internal" / "pins" / "native.json"


class PinError(RuntimeError):
    """The release could not be pinned from what it publishes."""


@dataclass(frozen=True)
class PublishedAsset:
    name: str
    os_name: str
    arch: str
    executable: str
    size: int
    sha256: str
    binary_sha256: str
    min_glibc: Optional[str]
    archive_format: str


def asset_url(tag: str, name: str) -> str:
    return f"https://github.com/{REPOSITORY}/releases/download/{tag}/{name}"


def release_url(tag: str) -> str:
    return f"https://github.com/{REPOSITORY}/releases/tag/{tag}"


def fetch_bytes(url: str) -> bytes:
    request = urllib.request.Request(url, headers={"user-agent": USER_AGENT, "accept": "application/octet-stream"})
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            data = response.read(MAX_ARCHIVE_BYTES + 1)
    except urllib.error.HTTPError as error:
        raise PinError(f"Download failed with HTTP {error.code}: {url}") from error
    except urllib.error.URLError as error:
        raise PinError(f"Download failed: {url}: {error.reason}") from error
    if len(data) > MAX_ARCHIVE_BYTES:
        raise PinError(f"Download exceeded {MAX_ARCHIVE_BYTES} bytes: {url}")
    return data


def parse_checksums(text: str) -> Dict[str, str]:
    digests: Dict[str, str] = {}
    for line in text.splitlines():
        line = line.strip()
        if not line:
            continue
        parts = line.split()
        if len(parts) != 2:
            raise PinError(f"SHA256SUMS line is not '<digest>  <name>': {line!r}")
        digest, name = parts[0], parts[1].lstrip("*")
        if len(digest) != 64 or any(character not in "0123456789abcdef" for character in digest):
            raise PinError(f"SHA256SUMS holds a malformed digest for {name}: {digest!r}")
        digests[name] = digest
    if not digests:
        raise PinError("SHA256SUMS is empty.")
    return digests


def extract_executable(archive: bytes, resource: PublishedAsset) -> bytes:
    if resource.archive_format == "tar.gz":
        with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as bundle:
            for member in bundle.getmembers():
                if member.isfile() and Path(member.name).name == resource.executable:
                    stream = bundle.extractfile(member)
                    if stream is None:
                        raise PinError(f"{resource.name} lists {member.name} without content.")
                    return stream.read()
    else:
        with zipfile.ZipFile(io.BytesIO(archive)) as bundle:
            for name in bundle.namelist():
                if Path(name).name == resource.executable:
                    return bundle.read(name)
    raise PinError(f"{resource.name} carries no file named {resource.executable}.")


def resolve_commit(tag: str) -> str:
    """The commit the annotated tag points at.

    A rejected token, a rate limit, or a network failure is an error, never a
    pin without a commit: a caller has to be able to tell "the tag points at
    this commit" from "I could not ask".
    """

    def get(url: str) -> dict:
        request = urllib.request.Request(
            url, headers={"user-agent": USER_AGENT, "accept": "application/vnd.github+json"}
        )
        token = os.environ.get("GITHUB_TOKEN")
        if token:
            request.add_header("authorization", f"Bearer {token}")
        try:
            with urllib.request.urlopen(request, timeout=30) as response:
                payload = json.loads(response.read().decode("utf-8"))
        except urllib.error.HTTPError as error:
            raise PinError(f"could not read {url}: HTTP {error.code}") from error
        except (urllib.error.URLError, OSError) as error:
            raise PinError(f"could not read {url}: {error}") from error
        except ValueError as error:
            raise PinError(f"{url} did not answer with JSON: {error}") from error
        if not isinstance(payload, dict):
            raise PinError(f"{url} did not answer with a JSON object")
        return payload

    ref = get(f"https://api.github.com/repos/{REPOSITORY}/git/ref/tags/{tag}")
    target = ref.get("object") or {}
    if target.get("type") == "commit":
        sha = target.get("sha")
    elif target.get("type") == "tag":
        tag_url = target.get("url")
        if not isinstance(tag_url, str):
            raise PinError(f"the tag {tag} has no tag object URL")
        sha = (get(tag_url).get("object") or {}).get("sha")
    else:
        raise PinError(f"the release tag {tag} points at a {target.get('type')!r}, not a commit")
    if not isinstance(sha, str) or len(sha) != 40:
        raise PinError(f"the release tag {tag} does not resolve to a commit")
    return sha


def build_pin(tag: str, download: bool, commit: str, previous: Optional[dict] = None) -> dict:
    checksums = parse_checksums(fetch_bytes(asset_url(tag, "SHA256SUMS")).decode("utf-8"))
    manifest = json.loads(fetch_bytes(asset_url(tag, "release-manifest.json")).decode("utf-8"))
    if manifest.get("tag") != tag:
        raise PinError(f"release-manifest.json is for {manifest.get('tag')!r}, not {tag!r}.")
    manifest_assets = {entry["name"]: entry for entry in manifest.get("assets", []) if isinstance(entry, dict) and "name" in entry}

    version = tag[1:] if tag.startswith("v") else tag
    published: List[PublishedAsset] = []
    for name, os_name, arch, executable in ASSETS:
        if name not in checksums:
            raise PinError(f"SHA256SUMS does not list {name}.")
        if name not in manifest_assets:
            raise PinError(f"release-manifest.json does not list {name}.")
        entry = manifest_assets[name]
        if entry.get("sha256") != checksums[name]:
            raise PinError(f"The manifest and SHA256SUMS disagree on {name}.")
        size = entry.get("bytes")
        if not isinstance(size, int) or size <= 0:
            raise PinError(f"The manifest records no usable size for {name}.")
        archive_format = "zip" if name.endswith(".zip") else "tar.gz"
        resource = PublishedAsset(
            name=name,
            os_name=os_name,
            arch=arch,
            executable=executable,
            size=size,
            sha256=checksums[name],
            binary_sha256="",
            min_glibc=entry.get("min_glibc"),
            archive_format=archive_format,
        )
        if not download:
            known = None
            if previous is not None and previous.get("tag") == tag:
                known = next(
                    (asset for asset in previous.get("assets", []) if asset.get("name") == name),
                    None,
                )
            if (
                known is None
                or known.get("sha256") != resource.sha256
                or not is_digest(known.get("binary_sha256"))
            ):
                raise PinError(
                    f"--no-download cannot pin {name}: the executable digest comes from the "
                    "archive itself, and the pin on disk does not describe this archive. "
                    "Run without --no-download."
                )
            published.append(
                PublishedAsset(
                    name=resource.name,
                    os_name=resource.os_name,
                    arch=resource.arch,
                    executable=resource.executable,
                    size=resource.size,
                    sha256=resource.sha256,
                    binary_sha256=str(known.get("binary_sha256") or ""),
                    min_glibc=resource.min_glibc,
                    archive_format=resource.archive_format,
                )
            )
            continue
        archive = fetch_bytes(asset_url(tag, name))
        if len(archive) != resource.size:
            raise PinError(f"{name} is {len(archive)} bytes, the manifest says {resource.size}.")
        digest = hashlib.sha256(archive).hexdigest()
        if digest != resource.sha256:
            raise PinError(f"{name} hashes to {digest}, SHA256SUMS says {resource.sha256}.")
        executable_bytes = extract_executable(archive, resource)
        published.append(
            PublishedAsset(
                name=resource.name,
                os_name=resource.os_name,
                arch=resource.arch,
                executable=resource.executable,
                size=resource.size,
                sha256=resource.sha256,
                binary_sha256=hashlib.sha256(executable_bytes).hexdigest(),
                min_glibc=resource.min_glibc,
                archive_format=resource.archive_format,
            )
        )

    return {
        "schema": 1,
        "repository": REPOSITORY,
        "tag": tag,
        "version": version,
        "commit": commit,
        "release_url": release_url(tag),
        "release_manifest": "release-manifest.json",
        "checksums": "SHA256SUMS",
        "assets": [
            {
                "name": asset.name,
                "os": asset.os_name,
                "arch": asset.arch,
                "format": asset.archive_format,
                "executable": asset.executable,
                "size": asset.size,
                "sha256": asset.sha256,
                "binary_sha256": asset.binary_sha256,
                "min_glibc": asset.min_glibc,
            }
            for asset in published
        ],
    }


def serialise(pin: dict) -> str:
    return json.dumps(pin, indent=2, sort_keys=False) + "\n"


def write_or_check(path: Path, text: str, check: bool) -> bool:
    if check:
        if not path.is_file():
            raise PinError(f"{path} is missing; run python tools/sync_pins.py")
        if path.read_text(encoding="utf-8") != text:
            raise PinError(f"{path} is stale; run python tools/sync_pins.py")
        return False
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_name(path.name + ".tmp")
    temporary.write_text(text, encoding="utf-8")
    shutil.move(str(temporary), str(path))
    return True


DIGEST_LENGTH = 64
DIGEST_ALPHABET = frozenset("0123456789abcdef")


def is_digest(value: object) -> bool:
    """Whether a value is a sha256 digest as this file writes one."""
    return (
        isinstance(value, str)
        and len(value) == DIGEST_LENGTH
        and all(character in DIGEST_ALPHABET for character in value)
    )


def read_local_pin() -> Tuple[dict, str]:
    """The pin on disk, parsed, with the exact text its copies must match.

    The check gate is about the copies, not about the release: it must answer
    the same way on a machine with no network and on a machine whose GitHub API
    allowance is exhausted, so it reads pins/native.json instead of rebuilding
    it. `sync_pins.py` itself is what verifies a release, and it does that when
    it writes.
    """
    try:
        text = PIN_PATH.read_text(encoding="utf-8")
    except OSError as error:
        raise PinError(f"{PIN_PATH} is missing; run python tools/sync_pins.py") from error
    try:
        pin = json.loads(text)
    except ValueError as error:
        raise PinError(f"{PIN_PATH} is not valid JSON: {error}") from error
    for field in ("tag", "version", "commit", "repository"):
        if not isinstance(pin.get(field), str) or not pin[field]:
            raise PinError(f"{PIN_PATH} has no {field}")
    if pin["version"] != pin["tag"].lstrip("v"):
        raise PinError(f"{PIN_PATH} names tag {pin['tag']} with version {pin['version']}")
    assets = pin.get("assets")
    if not isinstance(assets, list) or not assets:
        raise PinError(f"{PIN_PATH} names no assets")
    for asset in assets:
        name = asset.get("name", "an asset") if isinstance(asset, dict) else "an asset"
        if not isinstance(asset, dict):
            raise PinError(f"{PIN_PATH}: {name} is not an object")
        for field in ("name", "os", "arch", "size", "sha256", "binary_sha256"):
            if field not in asset:
                raise PinError(f"{PIN_PATH}: {name} has no {field}")
        if not isinstance(asset["size"], int) or asset["size"] <= 0:
            raise PinError(f"{PIN_PATH}: {name} has no usable size")
        for field in ("sha256", "binary_sha256"):
            if not is_digest(asset[field]):
                raise PinError(
                    f"{PIN_PATH}: {name} has no usable {field}: a digest is 64 lowercase hex characters"
                )
    return pin, text


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--tag",
        default=None,
        help="the release to pin (default: the tag the pin on disk already names)",
    )
    parser.add_argument(
        "--no-download",
        action="store_true",
        help="re-read the published digests without fetching archives, keeping the executable digests already pinned",
    )
    parser.add_argument("--check", action="store_true", help="verify the pins on disk instead of writing them")
    args = parser.parse_args(argv)

    if args.check:
        try:
            pin, text = read_local_pin()
            write_or_check(PIN_TARGET, text, check=True)
        except PinError as error:
            sys.stderr.write(f"sync_pins: {error}\n")
            return 1
        print(f"pins: {pin['tag']} is pinned ({len(pin['assets'])} assets), the bundled copy matches")
        return 0

    previous: Optional[dict] = None
    try:
        if PIN_PATH.is_file():
            previous, _ = read_local_pin()
        tag = args.tag or (previous["tag"] if previous is not None else None)
        if tag is None:
            raise PinError("no --tag was given and no pin is on disk; say which release to pin")
        if args.no_download and (previous is None or previous.get("tag") != tag):
            raise PinError(
                f"--no-download keeps the executable digests of the pin on disk, and that pin "
                f"does not describe {tag}. Run without --no-download."
            )
        commit = resolve_commit(tag)
        pin = build_pin(tag, download=not args.no_download, commit=commit, previous=previous)
        text = serialise(pin)
        write_or_check(PIN_PATH, text, check=False)
        write_or_check(PIN_TARGET, text, check=False)
    except PinError as error:
        sys.stderr.write(f"sync_pins: {error}\n")
        return 1

    for asset in pin["assets"]:
        print(f"pinned {asset['name']}: {asset['size']} bytes, {asset['sha256'][:12]}..., binary {asset['binary_sha256'][:12]}...")
    print(f"wrote {PIN_PATH.relative_to(REPO_ROOT)} and {PIN_TARGET.relative_to(REPO_ROOT)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
