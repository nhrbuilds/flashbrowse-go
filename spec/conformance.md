# Conformance contract

The behaviour every flashbrowse client must show. Each case is written so it can be implemented from this text alone, in any language.

Cases: 41. The machine-readable form is `spec/conformance.json`; this page is rendered from it by `tools/generate_spec.py`.

| Id | Surface | Title | Needs |
| --- | --- | --- | --- |
| `C01` | binary | an explicitly configured executable wins | offline |
| `C02` | binary | FLASHBROWSE_BIN is the environment fallback | offline |
| `C03` | binary | PATH is searched for the real executable | offline |
| `C04` | binary | an npm JavaScript shim is refused | offline |
| `C05` | binary | the managed cache is reused when it verifies | offline |
| `C06` | binary | a corrupted cache is replaced, never run | offline |
| `C07` | binary | an archive with the wrong digest is refused | offline |
| `C08` | binary | an archive of the wrong length is refused before extraction | offline |
| `C09` | binary | an unsupported platform is named | offline |
| `C10` | binary | an old glibc is refused with both versions | offline |
| `C11` | process | stdout is returned untouched | offline |
| `C12` | process | a failing command raises a typed error with its exit code and stderr | offline |
| `C13` | process | output past the limit stops the child | offline |
| `C14` | process | a timeout ends the process | offline |
| `C15` | typed | global flags precede the command word | offline |
| `C16` | typed | values that could read as flags are joined | offline |
| `C17` | typed | optional booleans are always explicit | offline |
| `C18` | typed | open renders its arguments in the documented order | offline |
| `C19` | typed | act takes the action id positionally and only outline flags | offline |
| `C20` | typed | update only checks under a package manager | offline |
| `C21` | typed | an invalid choice is refused before spawning | offline |
| `C22` | session | an unusable session id is passed through, not managed | offline |
| `C23` | session | a live session refuses a second open | offline |
| `C24` | session | a lock left by a dead process is stolen | offline |
| `C25` | session | an unreadable record is an error, not an absent session | offline |
| `C26` | session | close removes the record, releases the lock, and closes an attached tab | offline |
| `C27` | session | session records live where the CLI puts them | offline |
| `C28` | mcp | initialize negotiates a revision and reports the server | offline |
| `C29` | mcp | list_tools returns the server's whole tool surface | offline |
| `C30` | mcp | call_tool returns the server's result, including tool-level failures | offline |
| `C31` | mcp | a JSON-RPC error carries code, method and data | offline |
| `C32` | mcp | a request past its timeout raises the MCP timeout error | offline |
| `C33` | mcp | an oversized server line fails the connection | offline |
| `C34` | mcp | close is idempotent and stops the server | offline |
| `C35` | mcp | notify reaches the server | offline |
| `C36` | spec | spec/cli-flags.json matches the binary | binary |
| `C37` | spec | spec/tool-surface.json matches the server | binary |
| `C38` | spec | the pin is the published release, and every client copy matches | offline |
| `C39` | spec | every flag in the spec is reachable from the client | offline |
| `C40` | packaging | the package ships its types | offline |
| `C41` | packaging | the console script forwards and propagates | offline |

## What each case asserts

### C01: an explicitly configured executable wins

With binary_path (or the constructor equivalent) set to a fake executable, the client runs exactly that file, and neither PATH nor the cache nor a download is consulted.

### C02: FLASHBROWSE_BIN is the environment fallback

With no configured path and FLASHBROWSE_BIN pointing at a fake executable, that executable runs. An explicit configured path still wins over the variable.

### C03: PATH is searched for the real executable

With no configured path, no cache, and a directory on PATH holding an executable named flashbrowse (flashbrowse.exe on Windows), that file is chosen. A non-executable file of the same name is skipped.

### C04: an npm JavaScript shim is refused

A file named flashbrowse on PATH whose first bytes are a Node shebang (#!/usr/bin/env node) is never spawned; resolution fails with the binary error type, and the message names both remedies (install the platform package, or set the configured path or FLASHBROWSE_BIN).

### C05: the managed cache is reused when it verifies

When the cache already holds the pinned executable and its SHA-256 equals the pin's binary_sha256, a command runs it and no download happens (a download base URL pointing at nothing is never contacted).

### C06: a corrupted cache is replaced, never run

When the cached executable does not match the pin's binary_sha256, the client does not run it: it downloads the pinned archive, verifies it, installs the verified executable over the cache entry, and only then runs it.

### C07: an archive with the wrong digest is refused

An archive that is the pinned length but hashes to something else raises the verification error, and no executable is left in the cache.

### C08: an archive of the wrong length is refused before extraction

An archive shorter than the pinned size raises the verification error; the client must not extract it, and the cache must remain empty.

### C09: an unsupported platform is named

For an os/arch combination the pin publishes no archive for, resolution raises the binary error type and the message contains the os and the arch it could not serve.

### C10: an old glibc is refused with both versions

On Linux, when the host glibc is older than the pinned asset's min_glibc, installing raises the binary error type whose message names the required version and the detected version.

### C11: stdout is returned untouched

For a fake executable writing 'flashbrowse 1.13.0\n' plus a trailing space and an empty line, run() returns exactly those bytes decoded as UTF-8: no strip, no split, no parsing.

### C12: a failing command raises a typed error with its exit code and stderr

A fake executable that exits 3 with stderr 'boom' makes run() raise the base flashbrowse error type, whose exit_code is 3, whose stderr contains 'boom', and whose command list is the argv that ran.

### C13: output past the limit stops the child

A fake executable that writes more than max_output_bytes raises the output-limit error type, and the process is terminated rather than drained to completion.

### C14: a timeout ends the process

A fake executable that sleeps past the configured timeout raises the timeout error type, and afterwards the child process is no longer running.

### C15: global flags precede the command word

With engine 'firefox' configured, the argv a command receives is ['--engine', 'firefox', '<command>', ...]: global flags first, then the command, then its arguments.

### C16: values that could read as flags are joined

A flag value that is empty, or that starts with '-', is rendered as --flag=value; any other value is rendered as two argv entries, --flag and value.

### C17: optional booleans are always explicit

Setting no_sandbox or allow_file to true or false always renders --no-sandbox=true/false and --allow-file=true/false; leaving them unset renders nothing.

### C18: open renders its arguments in the documented order

open(url) renders 'open <url>' followed by --session-id, --cdp-url, --bidi-url, --user-data-dir when set, then the tree flags in this order: --geometry, --max-depth, --target, --out, --auto-outline-tokens, --section, --outline.

### C19: act takes the action id positionally and only outline flags

act(id, options) renders 'act <id>' followed by --session-id, --action, --value, --auto-outline-tokens, --section, then --outline when requested; it never renders --geometry, --max-depth, --target or --out, which the native command does not accept.

### C20: update only checks under a package manager

update() without check raises the base flashbrowse error type and spawns nothing; update(check=true) runs 'update --check'.

### C21: an invalid choice is refused before spawning

Passing an enum option a value the binary does not accept (for example engine 'webkit') raises ValueError whose message lists the allowed values, and no process is started.

### C22: an unusable session id is passed through, not managed

For a session id outside [A-Za-z0-9_-]{1,64}, open() performs no locking and no record bookkeeping, and still passes --session-id with that exact value to the binary.

### C23: a live session refuses a second open

When the session record names a live pid that belongs to a browser, open() raises the session error type and the binary is not spawned.

### C24: a lock left by a dead process is stolen

A lock file whose recorded pid is not alive does not block open(): the client takes the lock and runs the command.

### C25: an unreadable record is an error, not an absent session

A session record that is not valid JSON raises the session error type whose message contains the file path, and the binary is not spawned.

### C26: close removes the record, releases the lock, and closes an attached tab

For a record with pid 0 (attached) pointing at a loopback DevTools endpoint, close() asks the endpoint to close the target, then runs 'close --session-id <id>'; afterwards the lock file is gone and the framework no longer treats the id as open.

### C27: session records live where the CLI puts them

The record path is <XDG_CACHE_HOME or ~/.cache>/flashbrowse/sessions/<id>.json, honouring an XDG_CACHE_HOME set per call, and %LOCALAPPDATA%\flashbrowse on Windows.

### C28: initialize negotiates a revision and reports the server

initialize() completes the handshake, and the negotiated protocol revision equals what the server answered (2025-06-18 for v1.13.0), with the server's name and version exposed.

### C29: list_tools returns the server's whole tool surface

list_tools() returns one entry per tool with its name, description, and input schema, and follows nextCursor until the server stops sending one.

### C30: call_tool returns the server's result, including tool-level failures

call_tool() returns the result object unchanged; a result carrying isError=true is returned, not raised.

### C31: a JSON-RPC error carries code, method and data

A JSON-RPC error response raises the MCP error type whose code, method and data equal what the server sent, and whose message is the server's message.

### C32: a request past its timeout raises the MCP timeout error

With a request timeout shorter than the tool takes, call_tool raises the MCP timeout error type naming the method.

### C33: an oversized server line fails the connection

With max_response_line_bytes smaller than a tool result, the client raises an MCP error naming the byte limit instead of buffering the line.

### C34: close is idempotent and stops the server

close() twice does not raise, and after it the server process is no longer running.

### C35: notify reaches the server

notify(method, params) delivers a JSON-RPC notification the server observes with that method and those params.

### C36: spec/cli-flags.json matches the binary

Regenerating the CLI surface from the binary's own --help reproduces spec/cli-flags.json byte for byte.

### C37: spec/tool-surface.json matches the server

Regenerating the tool surface from the binary's MCP server reproduces spec/tool-surface.json byte for byte.

### C38: the pin is the published release, and every client copy matches

pins/native.json records a tag whose version matches, one asset per published platform with 64-character lowercase hex digests and positive sizes, and every client's copy is byte-identical to it.

### C39: every flag in the spec is reachable from the client

Every flag in spec/cli-flags.json is either rendered by a typed option of the client or reachable through the documented raw passthrough, and no typed option renders a flag the spec does not list.

### C40: the package ships its types

py.typed is installed with the package and the strictest type checker of the ecosystem passes over the package with no errors.

### C41: the console script forwards and propagates

The console script runs the configured binary with the arguments it was given (unchanged, including flags before the command word) and exits with the child's exit code.

## Requirements

- `offline`: no network and no native binary; fakes are enough
- `binary`: a flashbrowse binary for this platform
- `network`: the published release assets
