# The spec

Everything in this directory is a contract between the native release this
module pins and the package that reads it.

| File | Written by | Meaning |
| --- | --- | --- |
| `cli-flags.json` | `tools/generate_spec.py` | Every flag the binary accepts, with the values it accepts, its default, and its environment variable. |
| `cli-flags.md` | `tools/generate_spec.py` | The same, readable. |
| `tool-surface.json` | `tools/generate_spec.py` | Every MCP tool the server exposes, with the full input schema and the negotiated protocol revision. |
| `tool-surface.md` | `tools/generate_spec.py` | The same, readable. |
| `conformance.json` | a person | The behaviour every flashbrowse client must show, written so it can be implemented from the text alone. |
| `conformance.md` | `tools/generate_spec.py` | The same, readable. |

`pins/native.json` at the repository root is the other half of the contract: the
release whose surface these files describe, and the digests of every archive it
publishes.

## How this package uses it

1. **Its flags.** `flags_matrix_test.go` renders every typed option and asserts
   the flag set equals the spec's, so a native flag that has no option fails the
   build rather than being discovered by a user.
2. **Its tools.** `tool-surface.json` is what the MCP server answers, so the
   suite compares a live server against it, and its fake server serves it.
3. **Its behaviour.** `conformance.json` is implemented case by case, with one
   test per case and `TestTheContractIsFullyImplemented` failing when a case has
   none.

## Regenerating

```bash
FLASHBROWSE_BIN=/path/to/flashbrowse python3 tools/generate_spec.py
FLASHBROWSE_BIN=/path/to/flashbrowse python3 tools/generate_spec.py --check
```

The binary is asked for its own `--help` for each command and is asked, over
stdio, to `initialize` and `tools/list`. Nothing here is transcribed from a
document, so a release that adds a flag or a tool is visible the moment the
generator runs. Any copy of the pinned binary satisfies it, whatever it is named
and wherever it sits: the generator normalises the program name out of clap's own
help text, so the committed spec never records the path it was produced from.

`tools/fetch_native.py` downloads the release the pin names and prints its path,
which is what CI passes in `FLASHBROWSE_BIN`.

## Changing the contract

A conformance case is a promise to every flashbrowse client, so it changes only
when the behaviour must: adding a case is normal, weakening one is a decision
that belongs in review. The implementation of a case lives in
`conformance_test.go` and is named after its id.
