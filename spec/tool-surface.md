# MCP tool surface

Generated from `flashbrowse mcp` answering `initialize` and `tools/list` by `tools/generate_spec.py`. Do not edit by hand.

- Negotiated protocol revision: `2025-06-18` (requested `2025-06-18`)
- Server: `flashbrowse` `1.13.0`
- Tools: 25

| Tool | Required arguments | Description |
| --- | --- | --- |
| `browser_open` | `url` | Navigates to a URL, applies stealth and network filtering, and returns the token-compressed, numbered semantic action tree. Use browser_screenshot on this sa... |
| `browser_act` | `action` | Executes an interaction (click, tap, double_click, right_click, drag_and_drop, fill, hover, press_key, scroll, select) against a numbered action element ID.... |
| `browser_mouse` | `action`, `x`, `y` | Drives the mouse at viewport coordinates, for the things no action ID can reach: canvas, maps, custom drag handles, and anything a screenshot shows but the a... |
| `browser_snapshot` |  | Reads the current page again and returns its tree, without acting on it. This is the tool to reach for after a page changed on its own, and the place to pass... |
| `browser_extract_markdown` |  | Extracts the visible text of the current page as clean Markdown, with headings, lists, code blocks and links. Every visible word is kept, including navigatio... |
| `browser_evaluate` | `expression` | Evaluate a JavaScript expression in the live page and return the JSON-serialized result. A promise the expression returns is awaited, so the resolved value i... |
| `browser_screenshot` |  | Captures a viewport, full-page, or element-clipped PNG of the current session (after browser_open/browser_act). Waits for images/network to settle. Use this... |
| `browser_tabs` | `action` | Lists, selects, or closes pages in the current browser session. |
| `browser_storage_state` | `action`, `name` | Imports or exports browser cookies and per-origin localStorage to a named JSON file confined to the configured storage-state root. |
| `browser_upload` | `action_id`, `files` | Uploads one or more files to a file input. Paths are resolved inside the configured MCP file root. |
| `browser_downloads` |  | Lists download progress or waits for one download to complete or fail. Downloads are saved under the configured MCP file root's downloads directory. |
| `browser_fill_form` | `fields` | Fills multiple form fields sequentially from the current action tree and returns the refreshed final tree. |
| `browser_navigate` | `action` | Navigates session history back or forward, or reloads the current page, returning the refreshed semantic tree. |
| `browser_wait_for` |  | Waits for text, a CSS selector (including open shadow roots), a URL substring, or network idle, then returns the refreshed semantic tree. |
| `browser_locator` | `action_id` | Returns a locator for an element of the current tree, for example a CSS selector or a role and name pair. The locator is verified against the page: it is onl... |
| `browser_find` | `query` | Searches the current tree for text or a regular expression, optionally filtered by role, and returns the matching lines with their action ids. Use it to find... |
| `browser_verify` | `checks` | Checks what the page currently shows, without changing it. The page is read again for every call, so a tree from an earlier moment cannot make a check pass.... |
| `browser_cookies` | `action` | Lists, reads, writes, deletes and clears the cookies of the browser context. The scope is the browser context of the session, so a clear removes every cookie... |
| `browser_web_storage` | `area`, `action` | Lists, reads, writes, deletes and clears the localStorage or sessionStorage of the current origin. The scope is the origin of the current document, and sessi... |
| `browser_console` |  | Lists or clears captured browser console messages and uncaught JavaScript exceptions. |
| `browser_network` |  | Lists captured network requests, reads a response body by request_id, clears logs, or sets extra HTTP headers. Every listed entry carries body_available, whi... |
| `browser_route` |  | Adds, lists, or clears lazy Fetch request interception rules to mock responses or abort matching URLs. |
| `browser_contexts` |  | Lists, creates, selects, or closes isolated incognito-like browser contexts sharing one Chrome process. |
| `browser_emulate` |  | Configures viewport/mobile emulation, timezone, locale, geolocation, and browser permissions on the active session. |
| `browser_pdf` | `name` | Exports the current page to a PDF file confined under the configured MCP file root's pdfs directory and returns {path, bytes}. Temporarily lifts font/image b... |
