# flashbrowse (Go)

Go client for [flashbrowse](https://github.com/nhrbuilds/flashbrowse), the native
browser controller that turns a page's accessibility tree into action-oriented
text, and that serves the same browser over stdio as an MCP server.

Installing this module gives you a working native binary: the client looks for
one you already have, and otherwise downloads the pinned native release for your
platform, verifies its length and SHA-256 against the published release, and
keeps a verified copy in your cache. One `go get` is the whole install.

```bash
go get github.com/nhrbuilds/flashbrowse-go
```

```go
client := flashbrowse.NewClient(nil)
tree, err := client.Open(context.Background(), "example.com", nil)
if err != nil {
    log.Fatal(err)
}
fmt.Print(tree)
```

The command line that forwards to the native CLI is
`github.com/nhrbuilds/flashbrowse-go/cmd/flashbrowse-go`:

```bash
go install github.com/nhrbuilds/flashbrowse-go/cmd/flashbrowse-go@latest
flashbrowse-go --version          # flashbrowse 1.14.0
flashbrowse-go open example.com   # the action tree, as the native binary writes it
```

This repository is the module: `go.mod`, the package, the tests, the spec files
it reads, and the tools that write and verify them all sit at the root. Nothing
here needs another checkout.

## Quickstart

```go
package main

import (
    "context"
    "fmt"
    "log"

    flashbrowse "github.com/nhrbuilds/flashbrowse-go"
)

func main() {
    ctx := context.Background()
    client := flashbrowse.NewClient(nil)

    tree, err := client.Open(ctx, "https://example.com", &flashbrowse.OpenOptions{
        SessionID: flashbrowse.Ptr("demo"),
    })
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(tree)

    if _, err := client.Act(ctx, 3, &flashbrowse.ActOptions{
        SessionID: "demo", Action: flashbrowse.ActionClick,
    }); err != nil {
        log.Fatal(err)
    }

    if _, err := client.Close(ctx, &flashbrowse.CloseOptions{SessionID: "demo"}); err != nil {
        log.Fatal(err)
    }
}
```

The first call downloads and verifies the pinned release, then starts a browser.
The tree it prints carries numbered action ids, and `Act` takes one of those ids.

## Requirements

Go 1.25 or newer. `go.mod` declares `go 1.25.0`, and the suite is verified on
that version, on Go 1.25.9 (the newest 1.25 patch) and on Go 1.27.2, so a module
that builds here builds there.

The MCP client uses the official Go MCP SDK
(`github.com/modelcontextprotocol/go-sdk`); the rest is the standard library.
The module is not vendored: a build resolves its two direct and six transitive
dependencies through `GOPROXY` (the public proxy by default) or an already
populated module cache. An environment that pins `GOFLAGS=-mod=vendor` has to
pass `-mod=mod`, because there is no `vendor/` directory to read.

## Drive the CLI

```go
options := &flashbrowse.ClientOptions{Engine: flashbrowse.EngineFirefox}
client := flashbrowse.NewClient(options)

tree, err := client.Open(ctx, "https://example.com", &flashbrowse.OpenOptions{
    SessionID: flashbrowse.Ptr("demo"),
})
after, err := client.Act(ctx, 3, &flashbrowse.ActOptions{
    SessionID: "demo", Action: flashbrowse.ActionFill, Value: flashbrowse.Ptr("flashbrowse"),
})
markdown, err := client.Dump(ctx, "https://example.com", &flashbrowse.DumpOptions{
    Format: flashbrowse.DumpFormatMarkdown, MinWords: flashbrowse.Ptr(50),
})
_, err = client.Close(ctx, &flashbrowse.CloseOptions{SessionID: "demo"})
```

Every typed method returns standard output exactly as the binary wrote it,
without trimming or parsing. `Run` forwards any other command:

```go
fmt.Print(must(client.Run(ctx, []string{"--version"}, nil)))   // "flashbrowse 1.14.0\n"
report := must(client.Doctor(ctx, &flashbrowse.DoctorOptions{JSON: true}))
```

`Spawn` returns the running child process with piped standard streams for a
command you want to drive yourself, and `StartMCP` does the same for the MCP
server.

Every method takes a `context.Context`; cancelling it ends the command it is
blocking on. Nothing is started from a background goroutine that outlives a
call.

## Use the MCP server

```go
client := flashbrowse.NewClient(nil)
mcp, err := client.StartMCPClient(ctx, nil, nil)
if err != nil {
    return err
}
defer mcp.Close()

fmt.Println(mcp.ProtocolVersion())      // "2025-06-18"
fmt.Println(mcp.ServerInfo().Name)      // "flashbrowse"
tools, err := mcp.ListTools(ctx)        // follows the server's cursor
result, err := mcp.CallTool(ctx, "browser_open", map[string]any{"url": "example.com"})
err = mcp.Notify(ctx, "notifications/progress", map[string]any{"progressToken": "t", "progress": 1})
```

`CallTool` returns the server's result unchanged, including a result that
reports a tool-level failure (`IsError`), which is not an error of the call.
`MCPClientOptions` sets `RequestTimeout` (125s), `InitializeTimeout` (20s),
`ShutdownTimeout` (5s), `MaxLineBytes` (1 MiB), `MaxResponseLineBytes` (64 MiB),
the implementation name and version, and the protocol revision to request.

The client asks for 2025-06-18, the revision the pinned server negotiates. A
server that rejects that revision with a JSON-RPC error is retried once with the
SDK's own latest, so a newer server still works; a connection that never answers
is not retried, because that would only double the wait.

The SDK owns the protocol. This client adds what a wrapper needs around it: a
byte limit on every line it accepts, the tail of the server's stderr for error
reporting, and a shutdown that is bounded and repeats safely.

## The binary, and how it is verified

Resolution order:

1. `ClientOptions.BinaryPath` (or `FLASHBROWSE_BIN`), used as given;
2. the managed copy in the cache, re-hashed against the pin before every run;
3. `flashbrowse` on `PATH`, skipping an npm JavaScript shim;
4. the pinned archive for this platform: downloaded while its length and SHA-256
   are checked, extracted, and the executable hashed again before it is
   installed.

The cache lives in `$XDG_CACHE_HOME/flashbrowse-go` (`%LOCALAPPDATA%` on
Windows) and can be moved with `ClientOptions.CacheDir` or
`FLASHBROWSE_GO_CACHE`. A Linux archive whose glibc floor is newer than the
host's is refused before anything is downloaded, naming both versions.

The pin is `pins/native.json` at the root of this repository: the tag, the
version, the commit, and for each of the five published platforms the archive
name, its length, the archive digest, the executable digest inside it, and the
glibc floor. The package cannot read a file above its own directory, so it
carries the same bytes at `internal/pins/native.json`, embedded at build time,
and `tools/sync_pins.py` writes both from that one source.

`Client.ResolveBinary` reports what would run, `Client.EnsureBinary` installs the
pin now, and `Client.Pin` is the pinned release.

## Environment variables

The client reads these from its own process. A value set on `ClientOptions` wins
over one set here.

| Variable | What it does | Default |
| --- | --- | --- |
| `FLASHBROWSE_BIN` | The executable to run. It is step one of the resolution order. | unset |
| `FLASHBROWSE_GO_CACHE` | Where managed binaries and verified copies live. `ClientOptions.CacheDir` wins. | `<user cache>/flashbrowse-go` |
| `FLASHBROWSE_DOWNLOAD_BASE_URL` | A mirror for the pinned archive. `ClientOptions.DownloadBaseURL` wins. | the GitHub release |
| `XDG_CACHE_HOME` | The base of the default cache on Linux and macOS. | `~/.cache` |
| `LOCALAPPDATA` | The base of the default cache on Windows. | `%USERPROFILE%\AppData\Local` |

`ClientOptions.Env` is overlaid on this process's environment for every command,
and `RunOptions.Env` is overlaid on that for one command. Those variables belong
to the native binary (`CHROME_PATH`, `FIREFOX_PATH`, `FLASHBROWSE_ENGINE`, and
the rest of its documented surface); this client passes them through and reads
none of them, except `PATH`, which also decides where a bare `BinaryPath` with
no directory in it is found.

The test suite reads `FLASHBROWSE_TEST_BINARY`, `FLASHBROWSE_REQUIRE_TEST_DEPS`,
`FLASHBROWSE_TEST_HELPER`, and `FLASHBROWSE_INTEGRATION_CACHE`. They configure
the suite only, never the client.

## Options

| Method | Options |
| --- | --- |
| `Open(url, *OpenOptions)` | `SessionID`, `CDPURL`, `BidiURL`, `UserDataDir`, tree flags |
| `Act(id, *ActOptions)` | `SessionID` (required), `Action`, `Value`, `Outline`, `AutoOutlineTokens`, `Section`, `Page` |
| `Dump(url, *DumpOptions)` | `Format`, `NoPrune`, `Strict`, `MinWords`, tree flags |
| `Bench(urls, *BenchOptions)` | `Geometry` |
| `Setup(*SetupOptions)` | `Force`, `Chrome` |
| `Doctor(*DoctorOptions)` | `JSON` |
| `Stats(*StatsOptions)` | `Limit`, `JSON` |
| `Update(*UpdateOptions)` | `Check` (a client-managed install only checks) |
| `Close(*CloseOptions)` | `SessionID` (required) |
| `StartMCP(*MCPOptions)` | `CDPURL`, `BidiURL`, `UserDataDir`, `StorageStateRoot`, `FileRoot` |

Tree flags (`OpenOptions`, `DumpOptions`) are `Outline`, `AutoOutlineTokens`,
`Section`, `Page`, `Geometry`, `MaxDepth`, `Target`, and `Out`. A report that
was paged carries the cursor to pass back as `Page`. Every method also takes
the process options `Cwd`, `Env`, `Timeout`, and `MaxOutputBytes`.

Everything that can be left unset is a pointer, so "unset" and "set to the empty
string" stay different: `Ptr` builds one. `ClientOptions` carries the global
flags (`Engine`, `ChromePath`, `FirefoxPath`, `ChromeVariant`, `TextOnly`,
`FullRender`, `ResourcePolicy`, `StealthProfile`, `WSSCAFile`, `WSSInsecure`,
`NoSandbox`, `AllowFile`, `AllowLinkLocal`, `TreeFormat`, `Verbose`, `LogFormat`)
plus `BinaryPath`, `CacheDir`, `DownloadBaseURL`, `DownloadTimeout`, `Cwd`,
`Env`, and `Pin`.

## API reference

| Name | What it is |
| --- | --- |
| `Client`, `NewClient` | The client, and its constructor, which takes a `*ClientOptions` or nil for the defaults. |
| `Client.Options`, `Client.Pin` | The configuration it was built with, and the pinned release it drives. |
| `Client.ResolveBinary`, `Client.EnsureBinary` | What would run, and installing the pin now. |
| `Client.Open`, `Act`, `Dump`, `Bench`, `Setup`, `Doctor`, `Stats`, `Update`, `Close` | One typed method per command, each taking a `context.Context` and the command's options. |
| `Client.Run`, `Client.Spawn` | Any other command, and the same as a running child with piped streams. |
| `Client.StartMCP` | Starts the MCP server and returns the `*ChildProcess`, for a caller that speaks the protocol itself. |
| `Client.StartMCPClient` | Starts the server and performs the initialize handshake, returning a `*MCPClient`. |
| `MCPClient` | `InitializeResult`, `ProtocolVersion`, `ServerInfo`, `Pid`, `Stderr`, `ListTools`, `ListToolsPage`, `CallTool`, `Notify`, `Close`. |
| `ChildProcess` | `Cmd`, `Stdin`, `Stdout`, `Stderr`, and the `Pid`, `Wait`, `Signal`, `Kill`, `Close` methods. |
| `ClientOptions` | The global flags plus `BinaryPath`, `CacheDir`, `DownloadBaseURL`, `DownloadTimeout`, `Cwd`, `Env`, and `Pin`. |
| `RunOptions`, `SpawnOptions`, `OutlineOptions`, `TreeOptions`, `OpenOptions`, `ActOptions`, `DumpOptions`, `BenchOptions`, `SetupOptions`, `DoctorOptions`, `StatsOptions`, `UpdateOptions`, `CloseOptions`, `MCPOptions`, `MCPClientOptions` | One options type per command, and the process, tree, and MCP client settings they share. |
| `Ptr` | Turns a value into the pointer that means "set", which is how this client tells unset from zero. |
| `Engine`, `ChromeVariant`, `ResourcePolicy`, `StealthProfile`, `LogFormat`, `TreeFormat`, `DumpFormat`, `BrowserAction` | The accepted values of each constrained option, as string types with their constants. |
| `Pin`, `Asset` | The pinned release and one of its platform archives. |
| `Failure` and the typed errors | The failure surface, below. |

Every identifier in the package has a doc comment, so `go doc` and an editor's
hover text explain each one. Example functions in `example_test.go` show the
first call, the MCP call, and how an option is set.

## Errors

Every failure carries the command, the executable, the exit code or signal, and
the tail of stderr, through the `Failure` each typed error embeds:

- `Error`: the command exited non-zero or could not start.
- `BinaryError`, `VerificationError`: resolution, download, or digest problems.
- `TimeoutError`, `OutputLimitError`: a command ran too long or wrote too much.
- `SessionError`: an id was taken, a record was unreadable.
- `MCPError` (with `Code`, `Method`, `Data`, `Stderr`), `MCPTimeoutError`: the
  protocol layer.
- `DependencyError`: the cache directory could not be written.

```go
var timeout *flashbrowse.TimeoutError
if errors.As(err, &timeout) {
    log.Printf("the browser did not answer in %s", options.Timeout)
}
```

`var failure *flashbrowse.Failure` matches every one of them, and
`errors.Is(err, context.Canceled)` reaches the context that ended a command.

## Sessions

A `--session-id` is tracked here as well as in the CLI. The record lives where
the CLI puts it (`<cache>/flashbrowse/sessions/<id>.json`), a lock file with a
heartbeat serialises concurrent opens across processes, a lock left by a dead
process is stolen, and closing an attached session closes its tab over the
DevTools endpoint before the CLI removes the record. An id the CLI would not
accept is passed through untouched, and not managed.

## The pin and the release model

This module is versioned with the native release it pins: the tag `v1.14.0`
holds a package that drives native flashbrowse v1.14.0, and a new native release
is a new module version.

The pin is written, never typed. `tools/sync_pins.py --tag vX.Y.Z` reads the
release's `SHA256SUMS` and `release-manifest.json`, downloads every archive,
checks its length and digest, hashes the executable inside, and then writes
`pins/native.json` and the bundled copy from that one source. The CI gate is the
offline half: `tools/sync_pins.py --check` fails when the bundled copy has
drifted from the root pin. The other half is the release itself: the suite's
conformance case C38 checks the pin's shape and that the two copies agree, and
the integration case installs the published release and hashes what arrives.

`tools/generate_spec.py` writes `spec/` from the pinned binary, and
`--check` fails when the committed files and the binary disagree.

```bash
# Re-pin from the published release, writing both copies (needs the network)
python3 tools/sync_pins.py --tag vX.Y.Z

# Offline gate: the bundled copy still matches the root pin
python3 tools/sync_pins.py --check

# Regenerate, then verify, the surface files from a binary
FLASHBROWSE_BIN=/path/to/flashbrowse python3 tools/generate_spec.py
FLASHBROWSE_BIN=/path/to/flashbrowse python3 tools/generate_spec.py --check
```

## Tests and the spec

This repository holds `spec/`, and the package reads it:

- `spec/cli-flags.json`: every flag and its values, generated from the binary.
- `spec/tool-surface.json`: every MCP tool and its schema.
- `spec/conformance.json`: the behaviour every flashbrowse client must pass.

The suite runs that list: one test per case, named after its id, with
`TestTheContractIsFullyImplemented` failing when a case has none. Around it sit
874 cases in nine groups, plus two runnable godoc examples, every one of which
can fail:

- the 41 conformance cases;
- a flag matrix over `spec/cli-flags.json`: every flag a command accepts is in
  its argv exactly once when set, absent when not, with the value the caller
  gave, and an enum value the binary rejects is refused before it spawns;
- a tool-surface matrix over `spec/tool-surface.json`: all 25 tools come back
  with their names, descriptions, and schemas unchanged, and a request built for
  each one round-trips its arguments;
- fault injection: a missing and a non-executable executable, a wrong archive
  length, digest, or format, HTTP 404 and 500, a chunked overflow, exit codes 1
  through 137, a signalled child, a child that ignores `SIGTERM`, a stderr
  flood, and an unwritable cache;
- the error surface: every type matched with `errors.As`, its message, and each
  of its fields;
- option semantics: unset, empty, and set for every pointer option;
- framing: partial lines, CRLF, blank lines, invalid JSON, an answer with no id
  or another id, a duplicate id, a batched payload, a server request and
  notification, a connection closed mid-message, both line limits, a buffered
  answer delivered after the stream ends, and a server that stops reading;
- lifecycle: repeated runs and start/close cycles, a close during a request,
  double close, goroutine counts that must come back, and a stopped child's
  descendants, including one that ignores SIGTERM;
- resolution: a bare configured name found on the client's own `PATH` and not
  on this process's, a C library read out of the library file when no `ldd` is
  on `PATH`, and a host whose C library no probe could read, which is not the
  same host as one without glibc.

That is 876 cases: the 874 test cases above, 757 of which are subtests, and the
two examples, which run as cases of their own. Nothing skips: 876 passed, 0
skipped, 0 failed on Go 1.25.0, on Go 1.25.9 and on Go 1.27.2, and the same
under `-race` on Go 1.27.2.

```bash
gofmt -l .
go vet ./...
go build ./...
go test ./...

# the same suite against the real binary, and the published release itself
FLASHBROWSE_TEST_BINARY=/path/to/flashbrowse go test ./...
FLASHBROWSE_TEST_BINARY=/path/to/flashbrowse go test -tags integration -run TestIntegration -v .
```

The offline cases need no browser, no native binary, and no network: the test
binary is run as both fakes (the CLI and the MCP server), fake archives are
served over loopback, and a session record is written where the CLI would write
it. `goleak` fails the suite on a leaked goroutine. The two cases that read the
published surface from a real binary skip without one, and
`FLASHBROWSE_REQUIRE_TEST_DEPS=1` turns those skips into failures instead, which
is what CI sets.

`tools/fetch_native.py` downloads the pinned release for the host, verifies it
against the pin, and prints the path to put in `FLASHBROWSE_TEST_BINARY`.

### Lint

```bash
gofmt -l .                       # no output
go vet ./...
staticcheck ./...
golangci-lint run                # v2.16.0
```

`staticcheck` 2026.2.2 needs Go 1.26 to build, so the lint step runs on Go
1.27.2 only, and the 1.25 lines are there to prove the declared floor still
builds, vets and tests. All four are clean on this tree.

Browser, soak, and stress runs belong to the machines that run them, not to this
suite.

## Troubleshooting

**`BinaryError`: the pinned release publishes no archive for this platform.**
The pin covers Linux x86_64 and aarch64, macOS x86_64 and aarch64, and Windows
x86_64. Set `ClientOptions.BinaryPath` or `FLASHBROWSE_BIN`.

**`VerificationError`: digest mismatch.** Either the archive or the cached copy
did not match the pin. A rewriting proxy or a cache entry from an older package
produces this; remove `<cache>/flashbrowse-go/<version>/` and the next call
downloads and verifies again.

**A Linux archive is refused before it is downloaded.** The error names both the
archive's glibc floor and the host's. Use an older native release or a newer
host; the client will not run a binary its libc cannot load.

**`go build` cannot resolve the module.** The module is not vendored: a build
needs `GOPROXY` or a populated module cache. An environment that sets
`GOFLAGS=-mod=vendor` has to pass `-mod=mod` for this module.

**A command times out.** `RunOptions.Timeout` bounds one run, and cancelling the
`context.Context` ends it immediately; the error is a `*TimeoutError` carrying
the tail of standard error. `ClientOptions.Verbose` and
`ClientOptions.LogFormat` ask the binary for its own logs.

**`MCPError` with a JSON-RPC code.** The server rejected the request. `Code`,
`Method`, `Data`, and `Stderr` are on the error; `errors.As` reaches them
through `*MCPError`.

**`Update` reports that it only checks.** A client-managed binary belongs to the
package that installed it, so `UpdateOptions.Check` is the only form this client
sends. The package version is what moves you to a newer native release.

**A session id is refused.** `Act` and `Close` need an id the native CLI accepts
(`[A-Za-z0-9_-]{1,64}`). An id outside that set is passed through untouched and
not managed.

## Clients for other languages

flashbrowse has a client for each of these ecosystems. They share one contract,
`spec/conformance.json`, and one pin scheme, and each is a package of its own.

| Language | Install | Repository |
| --- | --- | --- |
| JavaScript and TypeScript | `npm install @nhrbuilds/flashbrowse` | [nhrbuilds/flashbrowse-js](https://github.com/nhrbuilds/flashbrowse-js) |
| Go | `go get github.com/nhrbuilds/flashbrowse-go` | [nhrbuilds/flashbrowse-go](https://github.com/nhrbuilds/flashbrowse-go) (this repository) |
| Python | `pip install flashbrowse` | [nhrbuilds/flashbrowse-clients](https://github.com/nhrbuilds/flashbrowse-clients) |
| .NET | `dotnet add package Flashbrowse` | [nhrbuilds/flashbrowse-clients](https://github.com/nhrbuilds/flashbrowse-clients) |
| PHP | `composer require nhrbuilds/flashbrowse` | [nhrbuilds/flashbrowse-php](https://github.com/nhrbuilds/flashbrowse-php) |

The native project is [nhrbuilds/flashbrowse](https://github.com/nhrbuilds/flashbrowse):
the Rust browser controller and MCP server every client here drives.

## License

Apache-2.0. `LICENSE` sits at the module root beside `go.mod`, so the module
zip carries it.
