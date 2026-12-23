# CLI surface

Generated from `flashbrowse 1.14.0` by `tools/generate_spec.py`. Do not edit by hand.

Every client's typed API covers these flags; `tools/generate_spec.py --check` fails when the binary and this file disagree.

## Global flags

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |
| `--version` |  |  |  |  |

## `mcp`

Start the Model Context Protocol stdio server for AI agents

`flashbrowse mcp [OPTIONS]`

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--cdp-url` | cdp_url |  |  |  |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--bidi-url` | bidi_url |  |  |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--user-data-dir` | user_data_dir |  |  |  |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--storage-state-root` | storage_state_root |  |  |  |
| `--file-root` | file_root |  |  |  |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `open`

Open a URL and display the token-compressed action tree

`flashbrowse open [OPTIONS] <URL>`

| Argument | Required | Variadic |
| --- | --- | --- |
| `url` | True | False |

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--session-id` | session_id |  |  |  |
| `--cdp-url` | cdp_url |  |  |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--bidi-url` | bidi_url |  |  |  |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--user-data-dir` | user_data_dir |  |  |  |
| `--geometry` |  |  |  |  |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--max-depth` | max_depth |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--target` | target |  |  |  |
| `--outline` |  |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--auto-outline-tokens` | auto_outline_tokens |  |  |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--section` | section |  |  |  |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--page` | page |  |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--out` | out |  |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `act`

Execute a direct action against a persistent tab session

`flashbrowse act [OPTIONS] --session-id <SESSION_ID> <ACTION_ID>`

| Argument | Required | Variadic |
| --- | --- | --- |
| `action_id` | True | False |

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--session-id` | session_id |  |  |  |
| `--action` | action | `click`, `tap`, `double_click`, `right_click`, `drag_and_drop`, `fill`, `hover`, `press_key`, `scroll`, `select`, `upload` | `click` |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--value` | value |  |  |  |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--outline` |  |  |  |  |
| `--auto-outline-tokens` | auto_outline_tokens |  |  |  |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--section` | section |  |  |  |
| `--page` | page |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `dump`

Extract Markdown, the compressed AXTree, or the raw CDP AX tree

`flashbrowse dump [OPTIONS] <URL>`

| Argument | Required | Variadic |
| --- | --- | --- |
| `url` | True | False |

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--format` | format | `markdown`, `axtree`, `axtree-nested`, `raw`, `fidelity` | `markdown` |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--no-prune` |  |  |  |  |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--strict` |  |  |  |  |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--min-words` | min_words |  | `0` |  |
| `--geometry` |  |  |  |  |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--max-depth` | max_depth |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--target` | target |  |  |  |
| `--outline` |  |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--auto-outline-tokens` | auto_outline_tokens |  |  |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--section` | section |  |  |  |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--page` | page |  |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--out` | out |  |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `bench`

Run token and latency benchmarks against targets

`flashbrowse bench [OPTIONS] [URLS]...`

| Argument | Required | Variadic |
| --- | --- | --- |
| `urls` | False | True |

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--geometry` |  |  |  |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `setup`

Download managed Chrome-for-Testing (no manual install needed)

`flashbrowse setup [OPTIONS]`

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--force` |  |  |  |  |
| `--chrome` | chrome | `shell`, `full` | `shell` |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `doctor`

Diagnose the environment (Chrome, cache, disk, memory, sessions)

`flashbrowse doctor [OPTIONS]`

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--json` |  |  |  |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `stats`

Show aggregated metrics (latency, tokens, error rate)

`flashbrowse stats [OPTIONS]`

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--limit` | limit |  | `200` |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--json` |  |  |  |  |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `update`

Update flashbrowse to the latest release (respects FLASHBROWSE_UPDATE_CHANNEL)

`flashbrowse update [OPTIONS]`

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--check` |  |  |  |  |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |

## `close`

Stop a persistent `--session-id` browser

`flashbrowse close [OPTIONS] --session-id <SESSION_ID>`

| Flag | Value | Possible values | Default | Env |
| --- | --- | --- | --- | --- |
| `--engine` | engine | `chrome`, `chromium`, `firefox` | `chrome` | `FLASHBROWSE_ENGINE` |
| `--session-id` | session_id |  |  |  |
| `--chrome-path` | chrome_path |  |  | `CHROME_PATH` |
| `--firefox-path` | firefox_path |  |  | `FIREFOX_PATH` |
| `--chrome-variant` | chrome_variant | `shell`, `full` |  | `FLASHBROWSE_CHROME_VARIANT` |
| `--text-only` |  |  |  |  |
| `--full-render` |  |  |  |  |
| `--resource-policy` | resource_policy |  |  |  |
| `--stealth-profile` | stealth_profile | `host-native`, `windows` | `host-native` |  |
| `--wss-ca-file` | wss_ca_file |  |  | `FLASHBROWSE_WSS_CA_FILE` |
| `--wss-insecure` |  |  |  |  |
| `--no-sandbox` | [no_sandbox] | `true`, `false` |  |  |
| `--allow-file` | [allow_file] | `true`, `false` |  |  |
| `--allow-link-local` | [allow_link_local] | `true`, `false` |  |  |
| `--verbose` |  |  |  |  |
| `--log-format` | log_format | `text`, `json` | `text` |  |
| `--tree-format` | tree_format | `text`, `compact` | `text` | `FLASHBROWSE_TREE_FORMAT` |
| `--help` |  |  |  |  |
