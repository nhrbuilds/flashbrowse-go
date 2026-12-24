# Changelog

All notable changes to this module are recorded here. The module is versioned
with the native release it pins, so a module version and a native version are
the same number.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
The native release this module drives is recorded in `pins/native.json`, and a
change of that pin is a module change of its own.

## 1.14.1 - 2026-12-24

Pins native flashbrowse v1.14.1, which fixes Firefox on Windows failing to start
its content processes: the child's standard output pipe was drained into a NUL
handle instead of being read. It also carries the shared fixture server's accept
loop, Firefox's standard error on a navigate timeout, the release tag gate and the
CI queueing.

### Changed

- The pinned release moves to v1.14.1. No client surface changes: the CLI
  surface is still 18 global flags and 10 commands, the tool surface is still 25
  tools on protocol 2025-06-18, and the conformance contract is still 41 cases.
  The generated files differ from 1.14.0 only in the version string they record.
- The suite is unchanged at 876 cases.

## 1.14.0 - 2026-12-23

Pins native flashbrowse v1.14.0. The module version and the native version are
the same number, so this release is the tag rather than a field in the tree.

This release carries the review fixes that were sitting on the branch, which the
`Fixed` and `Fixed (second pass)` sections below list in full.

### Added

- `ClientOptions.AllowLinkLocal`, which renders `--allow-link-local=true` or
  `=false` and nothing when it is nil. The native release refuses a link-local
  or cloud metadata address from the MCP server unless this is set: the instance
  metadata service answers on a link-local address with the instance's
  credentials, so an agent reading a hostile page cannot be pointed at it.
- The generated surface (`spec/cli-flags.json` and its Markdown) now names 18
  global flags, regenerated from the 1.14.0 binary.

### Fixed

- A bare `ClientOptions.BinaryPath` (a name with no directory in it) is resolved
  on the `PATH` the child runs with, which is `ClientOptions.Env` overlaid on
  this process's environment. `exec.Command` resolved it on this process's own
  `PATH`, so a binary installed only in the client's environment was reported
  missing, and a binary the client's environment does not name could be run
  instead.
- The Linux glibc probe reads the version out of the C library file when `ldd`
  is not on `PATH`, and reports "could not be read" separately from "no glibc".
  A minimal or distroless container that has glibc but no `ldd` was told it had
  none, and install refused the archive that host can run.

### Fixed (second pass)

- `Read` delivers a message the reader has already handed over before it reports
  the end of the stream. Both channels became ready at once when the server
  finished, and the select between them picked at random, so a final answer could
  be reported as a closed connection (98 drops in 200 reads with the review's
  harness, now none).
- `Write` honours its context: a pipe holds 64 KiB, so a larger request to a
  server that stopped reading parked the client for as long as the server lived.
  The write now carries a pipe write deadline from the context.
- A stopped child takes its descendants with it. They are signalled before the
  child, for SIGTERM and SIGKILL alike, and a descendant that ignores SIGTERM is
  killed on the clock after the child has exited and reparented it. `Spawn`'s
  `Kill` and `Signal` cover the whole tree for the same reason.
- An unrelated failure is no longer reported as a line-limit refusal: the last
  write failure is consulted only when the connection is what ended, and a
  line-limit error names its own side of the wire.
- A negative timeout is refused instead of being replaced with a default in
  silence, matching the negative output limit that was already refused.
- A relative `BinaryPath` resolves against the directory the command runs in,
  which is the per-call `Cwd`, not the client's own directory.
- The two spec cases require the native binary the pin names: a different
  `flashbrowse` on `PATH` now skips with the pin's version in the message instead
  of failing the surface as if the spec had drifted.
- `TextOnly` and `FullRender` together are refused before any spawn, as the
  native parser refuses them, instead of becoming an argv the binary rejects with
  exit 2.
- The version announced to the MCP server is read from the pin.

## 1.13.0 - 2026-12-20

The first release of the module at `github.com/nhrbuilds/flashbrowse-go`,
pinning native flashbrowse v1.13.0.

The module was developed before this release as one directory of a repository
that held several clients, so its import path is new with this tag: the package,
`cmd/flashbrowse-go`, the spec files and the pin tools now sit at the root of
this repository, and the import path is `github.com/nhrbuilds/flashbrowse-go`.

### Added

- The client: typed calls for `open`, `act`, `dump`, `bench`, `setup`, `doctor`,
  `stats`, `update` and `close`, a pass-through `Run`, a `Spawn` that hands back
  the child, and a `context.Context` on every call.
- An MCP client over the official Go MCP SDK, in blocking form, with bounded
  lines, the server's stderr tail, and a shutdown that repeats safely.
- Verified binary resolution: a configured path, the managed copy re-hashed
  before every run, `PATH`, and the pinned archive, whose length and SHA-256 are
  checked while it downloads and whose executable is hashed again.
- Persistent session records with a heartbeat lock, theft of a dead process's
  lock, and an attached tab closed over the DevTools endpoint.
- `cmd/flashbrowse-go`, a pass-through to the native CLI that returns the
  child's exit code.
- The bundled pin at `internal/pins/native.json`, and `pins/native.json` at the
  root as its source of truth.
- `spec/cli-flags.json`, `spec/tool-surface.json` and `spec/conformance.json`
  with the tools that regenerate and verify them.
- CI on Go 1.27.2, Go 1.25.9 and Go 1.25.0, with `-race`, gofmt, vet,
  staticcheck, golangci-lint, the pin gate and the surface gate.
