#!/usr/bin/env python3
"""Generate spec/cli-flags.json and spec/tool-surface.json from a flashbrowse binary.

Both files describe the surface every flashbrowse client has to expose, so
they are read from the binary a client actually drives instead of from a
document people copy: the CLI surface comes from the binary's own
`--help` output, and the tool surface comes from its MCP server answering
`initialize` and `tools/list` over stdio.

Usage:
    python tools/generate_spec.py [--binary PATH] [--check] [--skip-tools]

    --check  compare the files on disk with what the binary says, and fail on drift
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import threading
from pathlib import Path
from typing import Any, Dict, List, Optional, Sequence, Tuple

REPO_ROOT = Path(__file__).resolve().parent.parent
SPEC_DIR = REPO_ROOT / "spec"
CLI_FLAGS_PATH = SPEC_DIR / "cli-flags.json"
CLI_FLAGS_MD_PATH = SPEC_DIR / "cli-flags.md"
TOOL_SURFACE_PATH = SPEC_DIR / "tool-surface.json"
TOOL_SURFACE_MD_PATH = SPEC_DIR / "tool-surface.md"
CONFORMANCE_PATH = SPEC_DIR / "conformance.json"
CONFORMANCE_MD_PATH = SPEC_DIR / "conformance.md"

COMMANDS: Tuple[str, ...] = ("mcp", "open", "act", "dump", "bench", "setup", "doctor", "stats", "update", "close")
PROTOCOL_VERSIONS: Tuple[str, ...] = ("2025-06-18", "2025-03-26", "2024-11-05")
MAX_LINE_BYTES = 64 * 1024 * 1024


class SpecError(RuntimeError):
    """The binary did not answer in a shape this generator understands."""


def normalise_program_name(text: str, binary: str) -> str:
    """Replace the invoked file name with `flashbrowse`.

    clap prints the usage line from argv[0], so a copy of the binary called
    something else would otherwise write its own name into the generated file
    and make `--check` fail on every machine that names it differently.
    """
    invoked = Path(binary).name
    if not invoked:
        return text
    normalised = text.replace(invoked, "flashbrowse")
    stem = Path(invoked).stem
    if stem and stem != invoked:
        normalised = normalised.replace(stem, "flashbrowse")
    return normalised


def run_help(binary: str, args: Sequence[str]) -> str:
    completed = subprocess.run(
        [binary, *args, "--help"],
        stdin=subprocess.DEVNULL,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        env={**os.environ, "NO_COLOR": "1", "CLICOLOR": "0", "TERM": "dumb"},
        check=False,
    )
    if completed.returncode != 0:
        raise SpecError(f"`{' '.join([*args, '--help'])}` exited with {completed.returncode}: {completed.stderr.decode('utf-8', 'replace')}")
    return normalise_program_name(completed.stdout.decode("utf-8"), binary)


def parse_flag_blocks(section: str) -> List[Dict[str, Any]]:
    """Parse clap's long help option blocks into flag records."""
    flags: List[Dict[str, Any]] = []
    current: Optional[Dict[str, Any]] = None
    body: List[str] = []

    def finish() -> None:
        nonlocal current, body
        if current is None:
            return
        help_lines: List[str] = []
        for raw in body:
            paragraph = raw.strip()
            if not paragraph:
                continue
            meta = re.match(r"^\[(env|default|possible values):\s*(.*)\]$", paragraph)
            if meta is None:
                help_lines.append(paragraph)
                continue
            key, value = meta.group(1), meta.group(2)
            if key == "env":
                current["env"] = value.split("=", 1)[0].strip()
            elif key == "default":
                current["default"] = value.strip().strip("`")
            else:
                current["possible_values"] = [item.strip() for item in value.split(",") if item.strip()]
        current["help"] = " ".join(" ".join(help_lines).split())
        flags.append(current)
        current, body = None, []

    for line in section.splitlines():
        # A flag header sits at a small indent; clap indents a description by
        # ten columns, so a body line that starts with "--" cannot be mistaken
        # for one.
        indent = len(line) - len(line.lstrip(" "))
        header = re.match(r"^(-[A-Za-z], )?(--[A-Za-z0-9-]+)(.*)$", line.strip())
        if header is not None and 0 < indent <= 8:
            finish()
            tail = header.group(3).strip()
            value_match = re.search(r"[<\[]([A-Z_]+)[>\]]", tail)
            current = {
                "name": header.group(2),
                "short": header.group(1)[1:2] if header.group(1) else None,
                "value": value_match.group(1).lower() if value_match else None,
                "optional_value": "[=" in tail,
                "variadic_value": tail.endswith("..."),
                "possible_values": [],
                "default": None,
                "env": None,
                "help": "",
            }
            continue
        if current is not None:
            body.append(line.strip())
    finish()
    return flags


def parse_positionals(section: str) -> List[Dict[str, Any]]:
    positionals: List[Dict[str, Any]] = []
    current: Optional[Dict[str, Any]] = None
    body: List[str] = []
    for line in section.splitlines():
        header = re.match(r"^ {2}(<[A-Z_]+>|\[[A-Z_]+\])(\.\.\.)?\s*$", line)
        if header is not None:
            token = header.group(1)
            current = {
                "name": token[1:-1].lower(),
                "required": token.startswith("<"),
                "variadic": bool(header.group(2)),
                "help": "",
            }
            positionals.append(current)
            body = []
            continue
        if current is not None and line.strip():
            body.append(line.strip())
            current["help"] = " ".join(" ".join(body).split())
    return positionals


def split_sections(help_text: str) -> Dict[str, str]:
    sections: Dict[str, List[str]] = {}
    name: Optional[str] = None
    for line in help_text.splitlines():
        heading = re.match(r"^([A-Z][A-Za-z ]+):\s*$", line)
        if heading is not None:
            name = heading.group(1)
            sections[name] = []
            continue
        if name is not None:
            sections[name].append(line)
    return {key: "\n".join(value) for key, value in sections.items()}


def describe_command(binary: str, command: Optional[str]) -> Dict[str, Any]:
    args: List[str] = [] if command is None else [command]
    help_text = run_help(binary, args)
    sections = split_sections(help_text)
    about_lines = help_text.split("Usage:", 1)[0].strip().splitlines()
    usage = ""
    if "Usage:" in help_text:
        usage = help_text.split("Usage:", 1)[1].strip().splitlines()[0].strip()
    return {
        "about": " ".join(about_lines).strip(),
        "usage": usage,
        "positionals": parse_positionals(sections.get("Arguments", "")),
        "flags": parse_flag_blocks(sections.get("Options", "")),
    }


def build_cli_surface(binary: str) -> Dict[str, Any]:
    completed = subprocess.run([binary, "--version"], stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False)
    if completed.returncode != 0:
        raise SpecError(f"`{binary} --version` exited with {completed.returncode}")
    version = normalise_program_name(completed.stdout.decode("utf-8"), binary).strip()
    surface: Dict[str, Any] = {
        "schema": 1,
        "generated_by": "tools/generate_spec.py",
        "source": "the flashbrowse binary's own --help output",
        "version": version,
        # No path and no file name: this file describes a release, and it has to
        # reproduce byte for byte on every machine and against every copy of the
        # binary. `version` identifies the release; how it was invoked does not.
        "global": describe_command(binary, None),
        "commands": {command: describe_command(binary, command) for command in COMMANDS},
    }
    return surface


class StdioJsonRpc:
    """Enough JSON-RPC over a child's stdio to read the tool surface."""

    def __init__(self, command: Sequence[str], env: Dict[str, str]) -> None:
        self.process = subprocess.Popen(
            list(command),
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            env=env,
        )
        self.next_id = 1
        self.stderr_chunks: List[bytes] = []
        reader = threading.Thread(target=self._drain_stderr, daemon=True)
        reader.start()

    def _drain_stderr(self) -> None:
        assert self.process.stderr is not None
        while True:
            chunk = self.process.stderr.read(4096)
            if not chunk:
                return
            self.stderr_chunks.append(chunk)
            del self.stderr_chunks[:-32]

    def stderr_tail(self) -> str:
        return b"".join(self.stderr_chunks).decode("utf-8", "replace")[-2000:]

    def send(self, message: Dict[str, Any]) -> None:
        assert self.process.stdin is not None
        self.process.stdin.write((json.dumps(message) + "\n").encode("utf-8"))
        self.process.stdin.flush()

    def read_message(self) -> Dict[str, Any]:
        assert self.process.stdout is not None
        while True:
            line = self.process.stdout.readline(MAX_LINE_BYTES + 1)
            if not line:
                raise SpecError(f"The MCP server closed stdout. stderr: {self.stderr_tail()}")
            if len(line) > MAX_LINE_BYTES:
                raise SpecError("The MCP server emitted a line past the size limit.")
            text = line.decode("utf-8", "strict").rstrip("\r\n")
            if not text:
                continue
            return json.loads(text)

    def request(self, method: str, params: Optional[Dict[str, Any]] = None) -> Dict[str, Any]:
        request_id = self.next_id
        self.next_id += 1
        payload: Dict[str, Any] = {"jsonrpc": "2.0", "id": request_id, "method": method}
        if params is not None:
            payload["params"] = params
        self.send(payload)
        while True:
            message = self.read_message()
            if message.get("id") != request_id:
                continue
            if "error" in message:
                raise SpecError(f"{method} failed: {json.dumps(message['error'])}")
            return message.get("result") or {}

    def close(self) -> None:
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait(timeout=10)


def build_tool_surface(binary: str) -> Dict[str, Any]:
    client = StdioJsonRpc([binary, "mcp"], {**os.environ, "NO_COLOR": "1"})
    try:
        negotiated = ""
        result: Dict[str, Any] = {}
        for version in PROTOCOL_VERSIONS:
            try:
                result = client.request(
                    "initialize",
                    {
                        "protocolVersion": version,
                        "capabilities": {},
                        "clientInfo": {"name": "flashbrowse-spec-generator", "version": "1.0.0"},
                    },
                )
            except SpecError:
                continue
            negotiated = version
            break
        if not negotiated:
            raise SpecError("The MCP server accepted no protocol revision this generator knows.")
        client.send({"jsonrpc": "2.0", "method": "notifications/initialized"})
        tools: List[Dict[str, Any]] = []
        cursor: Optional[str] = None
        while True:
            listing = client.request("tools/list", {"cursor": cursor} if cursor else None)
            tools.extend(listing.get("tools", []))
            cursor = listing.get("nextCursor")
            if not cursor:
                break
        return {
            "schema": 1,
            "generated_by": "tools/generate_spec.py",
            "source": "the flashbrowse MCP server answering initialize and tools/list over stdio",
            "requested_protocol_version": negotiated,
            "protocol_version": result.get("protocolVersion"),
            "server_info": result.get("serverInfo"),
            "capabilities": result.get("capabilities"),
            "instructions": result.get("instructions"),
            "tools": tools,
        }
    finally:
        client.close()


def render_cli_markdown(surface: Dict[str, Any]) -> str:
    lines: List[str] = [
        "# CLI surface",
        "",
        f"Generated from `{surface['version']}` by `tools/generate_spec.py`. Do not edit by hand.",
        "",
        "Every client's typed API covers these flags; `tools/generate_spec.py --check` fails when the binary and this file disagree.",
        "",
        "## Global flags",
        "",
        "| Flag | Value | Possible values | Default | Env |",
        "| --- | --- | --- | --- | --- |",
    ]
    for flag in surface["global"]["flags"]:
        lines.append(_flag_row(flag))
    for command in COMMANDS:
        entry = surface["commands"][command]
        lines.extend(["", f"## `{command}`", "", entry["about"], "", f"`{entry['usage']}`", ""])
        if entry["positionals"]:
            lines.extend(["| Argument | Required | Variadic |", "| --- | --- | --- |"])
            for positional in entry["positionals"]:
                lines.append(f"| `{positional['name']}` | {positional['required']} | {positional['variadic']} |")
            lines.append("")
        lines.extend(["| Flag | Value | Possible values | Default | Env |", "| --- | --- | --- | --- | --- |"])
        for flag in entry["flags"]:
            lines.append(_flag_row(flag))
    return "\n".join(lines) + "\n"


def _flag_row(flag: Dict[str, Any]) -> str:
    value = flag["value"] or ""
    if value and flag["optional_value"]:
        value = f"[{value}]"
    elif value and flag["variadic_value"]:
        value = f"{value}..."
    possible = ", ".join(f"`{item}`" for item in flag["possible_values"]) or ""
    default = f"`{flag['default']}`" if flag["default"] else ""
    env = f"`{flag['env']}`" if flag["env"] else ""
    return f"| `{flag['name']}` | {value} | {possible} | {default} | {env} |"


def render_tools_markdown(surface: Dict[str, Any]) -> str:
    server = surface.get("server_info") or {}
    lines: List[str] = [
        "# MCP tool surface",
        "",
        f"Generated from `flashbrowse mcp` answering `initialize` and `tools/list` by `tools/generate_spec.py`. Do not edit by hand.",
        "",
        f"- Negotiated protocol revision: `{surface['protocol_version']}` (requested `{surface['requested_protocol_version']}`)",
        f"- Server: `{server.get('name')}` `{server.get('version')}`",
        f"- Tools: {len(surface['tools'])}",
        "",
        "| Tool | Required arguments | Description |",
        "| --- | --- | --- |",
    ]
    for tool in surface["tools"]:
        schema = tool.get("inputSchema") or {}
        required = ", ".join(f"`{name}`" for name in schema.get("required", [])) or ""
        description = " ".join((tool.get("description") or "").split())
        if len(description) > 160:
            description = description[:157].rstrip() + "..."
        description = description.replace("|", "\\|")
        lines.append(f"| `{tool['name']}` | {required} | {description} |")
    return "\n".join(lines) + "\n"


def render_conformance_markdown(contract: Dict[str, Any]) -> str:
    cases = contract.get("cases", [])
    lines: List[str] = [
        "# Conformance contract",
        "",
        contract.get("purpose", ""),
        "",
        f"Cases: {len(cases)}. The machine-readable form is `spec/conformance.json`; this page is rendered from it by `tools/generate_spec.py`.",
        "",
        "| Id | Surface | Title | Needs |",
        "| --- | --- | --- | --- |",
    ]
    for case in cases:
        lines.append(
            f"| `{case['id']}` | {case['surface']} | {case['title'].replace('|', chr(92) + '|')} | "
            f"{', '.join(case.get('requires', []))} |"
        )
    lines.extend(["", "## What each case asserts", ""])
    for case in cases:
        lines.extend([f"### {case['id']}: {case['title']}", "", case["asserts"], ""])
    legend = contract.get("requires_legend", {})
    if legend:
        lines.extend(["## Requirements", ""])
        for key, value in legend.items():
            lines.append(f"- `{key}`: {value}")
        lines.append("")
    return "\n".join(lines).rstrip() + "\n"


def serialise(payload: Any) -> str:
    return json.dumps(payload, indent=2, sort_keys=False) + "\n"


def emit(path: Path, text: str, check: bool) -> bool:
    if check:
        if not path.is_file():
            raise SpecError(f"{path.name} is missing; run python tools/generate_spec.py")
        if path.read_text(encoding="utf-8") != text:
            raise SpecError(f"{path.name} does not match the binary; run python tools/generate_spec.py")
        return False
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")
    return True


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", default=os.environ.get("FLASHBROWSE_BIN") or os.environ.get("FLASHBROWSE_TEST_BINARY") or "flashbrowse")
    parser.add_argument("--check", action="store_true", help="compare the files on disk with the binary")
    parser.add_argument("--skip-tools", action="store_true", help="only read the CLI surface (no MCP handshake)")
    args = parser.parse_args(argv)

    try:
        cli_surface = build_cli_surface(args.binary)
        emit(CLI_FLAGS_PATH, serialise(cli_surface), args.check)
        emit(CLI_FLAGS_MD_PATH, render_cli_markdown(cli_surface), args.check)
        print(f"cli surface: {cli_surface['version']}, {len(cli_surface['global']['flags'])} global flags, {len(COMMANDS)} commands")
        if not args.skip_tools:
            tools_surface = build_tool_surface(args.binary)
            emit(TOOL_SURFACE_PATH, serialise(tools_surface), args.check)
            emit(TOOL_SURFACE_MD_PATH, render_tools_markdown(tools_surface), args.check)
            print(f"tool surface: {len(tools_surface['tools'])} tools at protocol {tools_surface['protocol_version']}")
        if CONFORMANCE_PATH.is_file():
            contract = json.loads(CONFORMANCE_PATH.read_text(encoding="utf-8"))
            emit(CONFORMANCE_MD_PATH, render_conformance_markdown(contract), args.check)
            print(f"conformance: {len(contract.get('cases', []))} cases")
    except SpecError as error:
        sys.stderr.write(f"generate_spec: {error}\n")
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
