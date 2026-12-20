#!/usr/bin/env python3
"""Check every link in the repository's Markdown.

A relative link must point at a path that exists, and a `#fragment` must point
at a heading that the target file defines. An external link must at least be
well formed: a scheme this repository uses, an authority, and no whitespace.
The check needs no network, so it runs in CI and in a pre-publication pass
alike.

Usage:
    python3 scripts/check-links.py [FILE ...]

With no arguments it checks every Markdown file git tracks, plus the top level
`README.md`.
"""

from __future__ import annotations

import re
import subprocess
import sys
import unicodedata
from pathlib import Path
from typing import Dict, Iterable, List, Optional, Set, Tuple
from urllib.parse import unquote, urlsplit

REPO_ROOT = Path(__file__).resolve().parent.parent

FENCE = re.compile(r"^\s*(```|~~~)")
INLINE_CODE = re.compile(r"`[^`\n]*`")
LINK = re.compile(r"(?<!!)\[([^\]]*)\]\(\s*([^)\s]+)(?:\s+\"[^\"]*\")?\s*\)")
IMAGE = re.compile(r"!\[([^\]]*)\]\(\s*([^)\s]+)(?:\s+\"[^\"]*\")?\s*\)")
REFERENCE = re.compile(r"^\s*\[[^\]]+\]:\s*(\S+)")
AUTOLINK = re.compile(r"<((?:https?|mailto):[^>\s]+)>")
HEADING = re.compile(r"^(#{1,6})\s+(.*)$")
HTML_ANCHOR = re.compile(r"<a\s+(?:name|id)=\"([^\"]+)\"")
EXTERNAL_SCHEMES = ("http", "https")


class Report:
    def __init__(self) -> None:
        self.problems: List[str] = []
        self.links = 0
        self.files = 0

    def problem(self, file: Path, line: int, message: str) -> None:
        self.problems.append(f"{relative(file)}:{line}: {message}")


def relative(path: Path) -> str:
    try:
        return str(path.relative_to(REPO_ROOT))
    except ValueError:
        return str(path)


def tracked_markdown() -> List[Path]:
    raw = subprocess.run(
        ["git", "ls-files", "-z", "*.md"],
        cwd=str(REPO_ROOT),
        capture_output=True,
        check=True,
    ).stdout
    paths = [REPO_ROOT / name for name in raw.decode("utf-8").split("\0") if name]
    return sorted(path for path in paths if path.is_file())


def code_free_lines(text: str) -> Iterable[Tuple[int, str]]:
    """Yield (line number, line) for the lines outside fenced code blocks."""
    inside = False
    for number, line in enumerate(text.split("\n"), start=1):
        if FENCE.match(line):
            inside = not inside
            continue
        if inside:
            continue
        yield number, line


def slug(text: str) -> str:
    lowered = text.strip().lower()
    lowered = re.sub(r"<[^>]+>", "", lowered)
    lowered = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", lowered)
    lowered = re.sub(r"[`*_]", "", lowered)
    kept = []
    for character in lowered:
        if character in " -":
            kept.append(character)
        elif unicodedata.category(character)[0] in ("L", "N"):
            kept.append(character)
    return re.sub(r"\s", "-", "".join(kept))


def anchors(path: Path) -> Set[str]:
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        return set()
    found: Set[str] = set()
    counts: Dict[str, int] = {}
    for _, line in code_free_lines(text):
        match = HEADING.match(line)
        if match is not None:
            base = slug(match.group(2))
            count = counts.get(base, 0)
            counts[base] = count + 1
            found.add(base if count == 0 else f"{base}-{count}")
        for anchor in HTML_ANCHOR.findall(line):
            found.add(anchor)
    return found


def well_formed(url: str) -> Optional[str]:
    parts = urlsplit(url)
    if parts.scheme not in EXTERNAL_SCHEMES:
        return f"unsupported scheme in {url}"
    if not parts.netloc:
        return f"no host in {url}"
    if any(character.isspace() for character in url):
        return f"whitespace in {url}"
    host = parts.netloc.split("@")[-1].split(":")[0]
    if "." not in host and host not in ("localhost", "127.0.0.1"):
        return f"host {host} is not a domain name"
    return None


def check_target(report: Report, file: Path, line: int, target: str) -> None:
    if target.startswith("mailto:"):
        if "@" not in target:
            report.problem(file, line, f"malformed mail address: {target}")
        return
    parts = urlsplit(target)
    if parts.scheme in EXTERNAL_SCHEMES:
        problem = well_formed(target)
        if problem is not None:
            report.problem(file, line, problem)
        return
    if parts.scheme and parts.scheme not in ("", "file"):
        report.problem(file, line, f"unsupported scheme in {target}")
        return

    path_text = unquote(parts.path)
    fragment = parts.fragment
    if not path_text:
        destination = file
    else:
        candidate = Path(path_text)
        destination = candidate if candidate.is_absolute() else file.parent / candidate
        try:
            destination = destination.resolve()
        except OSError:
            report.problem(file, line, f"cannot resolve {target}")
            return
        if not destination.exists():
            report.problem(file, line, f"missing path: {target}")
            return
    if fragment and destination.suffix == ".md":
        known = anchors(destination)
        if fragment not in known:
            report.problem(file, line, f"missing anchor #{fragment} in {relative(destination)}")


def check_file(report: Report, file: Path) -> None:
    try:
        text = file.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as error:
        report.problem(file, 1, f"cannot read: {error}")
        return
    report.files += 1
    for number, line in code_free_lines(text):
        stripped = INLINE_CODE.sub("", line)
        targets = [match[1] for match in LINK.findall(stripped)]
        targets += [match[1] for match in IMAGE.findall(stripped)]
        targets += AUTOLINK.findall(stripped)
        reference = REFERENCE.match(stripped)
        if reference is not None:
            targets.append(reference.group(1))
        for target in targets:
            report.links += 1
            check_target(report, file, number, target)


def main(argv: Optional[List[str]] = None) -> int:
    arguments = sys.argv[1:] if argv is None else argv
    if arguments:
        files = [Path(argument) for argument in arguments]
    else:
        files = tracked_markdown()
        top_level = REPO_ROOT / "README.md"
        if top_level.is_file() and top_level not in files:
            files.append(top_level)
    report = Report()
    unique = sorted({path.resolve() for path in files})
    for file in unique:
        check_file(report, file)
    if report.problems:
        for problem in report.problems:
            print(problem, file=sys.stderr)
        print(f"links: {len(report.problems)} problems in {report.links} links", file=sys.stderr)
        return 1
    print(f"links: {report.links} links in {report.files} Markdown files resolve")
    return 0


if __name__ == "__main__":
    sys.exit(main())
