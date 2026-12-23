package flashbrowse

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.uber.org/goleak"
)

// The conformance suite runs this test binary as both fakes: the flashbrowse
// CLI, and the MCP server. The role is chosen by an environment variable, so a
// case can point a client at os.Args[0] and assert on the argv the client
// built, without needing a native binary, a browser, or the network.
const (
	helperEnv     = "FLASHBROWSE_TEST_HELPER"
	fakeRecordEnv = "FAKE_RECORD"
	fakeModeEnv   = "FAKE_MODE"
	fakeLogEnv    = "FAKE_MCP_LOG"
)

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "cli":
		os.Exit(runFakeCLI())
	case "mcp":
		os.Exit(runFakeMCP())
	}
	goleak.VerifyTestMain(m)
}

// runFakeCLI is the stand-in for the flashbrowse executable.
func runFakeCLI() int {
	argv := os.Args[1:]
	recordInvocation(argv)
	if os.Getenv("FAKE_DELETE_SESSION") == "1" {
		removeSessionRecord(argv)
	}
	mode := os.Getenv(fakeModeEnv)
	if mode == "" {
		mode = "args"
	}
	switch mode {
	case "args":
		payload, err := json.Marshal(argv)
		if err != nil {
			return 64
		}
		fmt.Print(string(payload))
		return 0
	case "raw":
		fmt.Print("flashbrowse 1.13.0 \n\n")
		return 0
	case "version":
		fmt.Print("flashbrowse 1.13.0\n")
		return 0
	case "fail":
		fmt.Fprint(os.Stderr, "boom: the page could not be opened\n")
		return 3
	case "flood":
		written := 0
		total := 2_000_000
		if configured := os.Getenv("FAKE_BYTES"); configured != "" {
			fmt.Sscanf(configured, "%d", &total)
		}
		chunk := []byte(strings.Repeat("x", 64<<10))
		for written < total {
			count, err := os.Stdout.Write(chunk)
			if err != nil {
				return 1
			}
			written += count
		}
		return 0
	case "hang":
		fmt.Print("started\n")
		_ = os.Stdout.Sync()
		time.Sleep(60 * time.Second)
		return 0
	case "marker":
		if destination := os.Getenv("FAKE_MARKER"); destination != "" {
			file, err := os.OpenFile(destination, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				_, _ = file.WriteString("ran\n")
				file.Close()
			}
		}
		return 0
	case "custom-version":
		version := os.Getenv("FAKE_VERSION")
		if version == "" {
			version = "flashbrowse 0.0.0\n"
		}
		fmt.Print(version)
		return 0
	case "exit":
		code := 2
		if configured := os.Getenv("FAKE_EXIT"); configured != "" {
			fmt.Sscanf(configured, "%d", &code)
		}
		fmt.Fprint(os.Stderr, "failing on purpose with "+fmt.Sprint(code)+"\n")
		return code
	case "stderr-flood":
		total := 4 << 20
		if configured := os.Getenv("FAKE_BYTES"); configured != "" {
			fmt.Sscanf(configured, "%d", &total)
		}
		chunk := []byte(strings.Repeat("e", 64<<10))
		written := 0
		for written < total {
			count, err := os.Stderr.Write(chunk)
			if err != nil {
				return 1
			}
			written += count
		}
		fmt.Fprint(os.Stderr, "END-OF-STDERR\n")
		return 3
	case "self-signal":
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		time.Sleep(5 * time.Second)
		return 1
	case "ignore-term":
		signal.Ignore(syscall.SIGTERM)
		fmt.Print("started\n")
		_ = os.Stdout.Sync()
		time.Sleep(60 * time.Second)
		return 0
	case "grandchild":
		// A long lived process below this one, which the client has to end
		// along with its own child.
		return runWithGrandchild(false)
	case "stubborn-grandchild":
		// The same, with a grandchild that ignores SIGTERM, below a child that
		// answers it by exiting.
		return runWithGrandchild(true)
	default:
		fmt.Fprintf(os.Stderr, "unknown FAKE_MODE %s\n", mode)
		return 64
	}
}

// runWithGrandchild starts a long lived process below this one, records its
// pid, and then waits to be signalled.
func runWithGrandchild(stubborn bool) int {
	command := exec.Command("sleep", "300")
	if stubborn {
		// The shell ignores SIGTERM and its own sleep inherits the ignore, so
		// only SIGKILL ends this one.
		command = exec.Command("sh", "-c", "trap '' TERM; sleep 300")
	}
	if err := command.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "could not start a grandchild: %v\n", err)
		return 1
	}
	if marker := os.Getenv("FAKE_MARKER"); marker != "" {
		file, err := os.OpenFile(marker, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = fmt.Fprintf(file, "%d\n", command.Process.Pid)
			_ = file.Close()
		}
	}
	fmt.Print("started\n")
	_ = os.Stdout.Sync()
	time.Sleep(60 * time.Second)
	return 0
}

// recordInvocation appends one line per invocation to the recorder file, so a
// case can assert on the argv, the pid, and the cwd the client produced.
func recordInvocation(argv []string) {
	destination := os.Getenv(fakeRecordEnv)
	if destination == "" {
		return
	}
	directory, _ := os.Getwd()
	entry, err := json.Marshal(map[string]any{
		"argv": argv, "cwd": directory, "pid": os.Getpid(),
	})
	if err != nil {
		return
	}
	file, err := os.OpenFile(destination, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(entry, '\n'))
}

// removeSessionRecord behaves like the native `close`: the record goes away.
func removeSessionRecord(argv []string) {
	sessionID := ""
	for index := 0; index+1 < len(argv); index++ {
		if argv[index] == "--session-id" {
			sessionID = argv[index+1]
			break
		}
	}
	if sessionID == "" {
		return
	}
	env := mergeEnv(os.Environ(), nil)
	_ = os.Remove(persistentSessionPath(sessionID, env, ""))
}

// fakeTool is one tool the fake MCP server exposes.
type fakeTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

var fakeTools = []fakeTool{
	{"echo", "Echo", "Returns the arguments it was given.", map[string]any{
		"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}},
		"additionalProperties": true,
	}},
	{"slow", "Slow", "Answers after a delay.", map[string]any{
		"type": "object", "properties": map[string]any{"seconds": map[string]any{"type": "number"}},
		"required": []string{"seconds"},
	}},
	{"fail", "Fail", "Answers with a JSON-RPC error.", map[string]any{
		"type": "object", "properties": map[string]any{},
	}},
	{"isfailure", "Tool level failure", "Answers with isError true.", map[string]any{
		"type": "object", "properties": map[string]any{},
	}},
	{"big", "Big", "Answers with a large text payload.", map[string]any{
		"type": "object", "properties": map[string]any{"bytes": map[string]any{"type": "integer"}},
	}},
	{"crash", "Crash", "Ends the server process.", map[string]any{
		"type": "object", "properties": map[string]any{},
	}},
}

// runFakeMCP is a minimal MCP stdio server: enough protocol to exercise a client
// without a browser.
func runFakeMCP() int {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message map[string]any
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			emitFakeMCP(map[string]any{
				"jsonrpc": "2.0", "id": nil,
				"error": map[string]any{"code": -32700, "message": "parse error"},
			})
			continue
		}
		handleFakeMCP(message)
		if os.Getenv("FAKE_MCP_MODE") == "stops-reading" && message["method"] == "notifications/initialized" {
			// Never reads again, so the pipe fills and a writer with no
			// deadline parks for as long as this process lives.
			time.Sleep(30 * time.Second)
			return 0
		}
	}
	return 0
}

func handleFakeMCP(message map[string]any) {
	method, _ := message["method"].(string)
	requestID := message["id"]
	params, _ := message["params"].(map[string]any)

	switch method {
	case "initialize":
		switch os.Getenv("FAKE_MCP_MODE") {
		case "no-init":
			time.Sleep(60 * time.Second)
			return
		case "slow-init":
			delay := 1000
			if configured := os.Getenv("FAKE_MCP_DELAY_MS"); configured != "" {
				fmt.Sscanf(configured, "%d", &delay)
			}
			time.Sleep(time.Duration(delay) * time.Millisecond)
		}
		version := os.Getenv("FAKE_MCP_PROTOCOL")
		if version == "" {
			version = "2025-06-18"
		}
		offered, _ := params["protocolVersion"].(string)
		emitFakeMCP(map[string]any{
			"jsonrpc": "2.0", "id": requestID,
			"result": map[string]any{
				"protocolVersion": version,
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
				"serverInfo":      map[string]any{"name": "fake-flashbrowse", "version": "9.9.9"},
				"instructions":    "offered " + offered,
			},
		})
		return
	case "notifications/initialized":
		logFakeNotification("notifications/initialized", params)
		// Closed after the handshake, not after the initialize response: a server
		// that hangs up mid-handshake would make the case a race on when the
		// client's notifications/initialized write lands.
		if os.Getenv("FAKE_MCP_MODE") == "close-after-init" {
			_ = os.Stdout.Close()
		}
		return
	}
	if requestID == nil {
		logFakeNotification(method, params)
		return
	}
	switch method {
	case "tools/list":
		if published := fakePublishedTools(); published != nil {
			emitFakeMCP(map[string]any{
				"jsonrpc": "2.0", "id": requestID,
				"result": map[string]any{"tools": published},
			})
			return
		}
		if os.Getenv("FAKE_MCP_PAGE_TOOLS") == "1" && params["cursor"] == nil {
			emitFakeMCP(map[string]any{
				"jsonrpc": "2.0", "id": requestID,
				"result": map[string]any{"tools": fakeTools[:2], "nextCursor": "page-2"},
			})
			return
		}
		tools := fakeTools
		if os.Getenv("FAKE_MCP_PAGE_TOOLS") == "1" {
			tools = fakeTools[2:]
		}
		emitFakeMCP(map[string]any{
			"jsonrpc": "2.0", "id": requestID,
			"result": map[string]any{"tools": tools},
		})
		return
	case "tools/call":
		handleFakeToolCall(requestID, params)
		return
	}
	emitFakeMCP(map[string]any{
		"jsonrpc": "2.0", "id": requestID,
		"error": map[string]any{"code": -32601, "message": "no method " + method},
	})
}

func handleFakeToolCall(requestID any, params map[string]any) {
	if handled := handleFramingMode(requestID); handled {
		return
	}
	name, _ := params["name"].(string)
	arguments, _ := params["arguments"].(map[string]any)
	switch name {
	case "echo":
		payload, _ := json.Marshal(arguments)
		emitFakeMCP(textResult(requestID, string(payload), false))
	case "slow":
		seconds := 5.0
		if value, ok := arguments["seconds"].(float64); ok {
			seconds = value
		}
		time.Sleep(time.Duration(seconds * float64(time.Second)))
		emitFakeMCP(textResult(requestID, "done", false))
	case "fail":
		emitFakeMCP(map[string]any{
			"jsonrpc": "2.0", "id": requestID,
			"error": map[string]any{
				"code":    -32602,
				"message": "invalid params for tool 'fail'",
				"data":    map[string]any{"tool": "fail", "reason": "deliberate"},
			},
		})
	case "isfailure":
		emitFakeMCP(textResult(requestID, "the page did not load", true))
	case "big":
		size := 4096
		if value, ok := arguments["bytes"].(float64); ok {
			size = int(value)
		}
		emitFakeMCP(textResult(requestID, strings.Repeat("x", size), false))
	case "crash":
		os.Exit(1)
	default:
		// An unknown tool answers with the arguments it was given, which is
		// what a round-trip case needs from a tool it cannot know.
		payload, _ := json.Marshal(arguments)
		emitFakeMCP(textResult(requestID, string(payload), false))
	}
}

// fakePublishedTools is the tool surface from a file, when a case points the
// fake at spec/tool-surface.json, so the client can be checked against the real
// published surface without a native binary.
func fakePublishedTools() []map[string]any {
	path := os.Getenv("FAKE_MCP_TOOLS")
	if path == "" {
		return nil
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var surface struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(contents, &surface); err != nil || len(surface.Tools) == 0 {
		return nil
	}
	return surface.Tools
}

// handleFramingMode answers a tool call the way the requested fault says, and
// reports whether it answered at all.
func handleFramingMode(requestID any) bool {
	encoded, _ := json.Marshal(textResult(requestID, "framed", false))
	switch os.Getenv("FAKE_MCP_MODE") {
	case "invalid-json":
		writeFakeStdout("{this is not json")
		return true
	case "unknown-id":
		other, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 424242,
			"result": map[string]any{"content": []map[string]any{{"type": "text", "text": "wrong request"}}},
		})
		writeFakeStdout(string(other))
		return true
	case "duplicate-id":
		writeFakeStdout(string(encoded))
		writeFakeStdout(string(encoded))
		return true
	case "no-id":
		writeFakeStdout(`{"jsonrpc":"2.0","result":{"content":[{"type":"text","text":"no id"}]}}`)
		return true
	case "close-mid":
		// A half-written message with no newline, then death: an incomplete
		// protocol line rather than an invalid one.
		os.Stdout.WriteString(`{"jsonrpc":"2.0","id":`)
		_ = os.Stdout.Sync()
		os.Exit(0)
		return true
	case "split":
		half := len(encoded) / 2
		os.Stdout.Write(encoded[:half])
		_ = os.Stdout.Sync()
		time.Sleep(80 * time.Millisecond)
		os.Stdout.Write(append(encoded[half:], '\n'))
		_ = os.Stdout.Sync()
		return true
	case "crlf":
		os.Stdout.Write(append(encoded, '\r', '\n'))
		_ = os.Stdout.Sync()
		return true
	case "blank-lines":
		writeFakeStdout("")
		writeFakeStdout("   ")
		writeFakeStdout(string(encoded))
		return true
	case "batch":
		writeFakeStdout("[" + string(encoded) + "]")
		return true
	case "server-notification":
		writeFakeStdout(`{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"hello"}}`)
		writeFakeStdout(string(encoded))
		return true
	case "server-request":
		writeFakeStdout(`{"jsonrpc":"2.0","id":"server-1","method":"roots/list"}`)
		time.Sleep(50 * time.Millisecond)
		writeFakeStdout(string(encoded))
		return true
	case "blank-only":
		writeFakeStdout("")
		writeFakeStdout("")
		os.Exit(0)
		return true
	}
	return false
}

// writeFakeStdout writes one protocol line, or a blank line when the payload is
// empty.
func writeFakeStdout(payload string) {
	os.Stdout.Write(append([]byte(payload), '\n'))
	_ = os.Stdout.Sync()
}

func textResult(requestID any, text string, isError bool) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0", "id": requestID,
		"result": map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isError,
		},
	}
}

func emitFakeMCP(payload map[string]any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	os.Stdout.Write(append(encoded, '\n'))
	_ = os.Stdout.Sync()
}

func logFakeNotification(method string, params any) {
	destination := os.Getenv(fakeLogEnv)
	if destination == "" {
		return
	}
	entry, err := json.Marshal(map[string]any{"method": method, "params": params})
	if err != nil {
		return
	}
	file, err := os.OpenFile(destination, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(entry, '\n'))
}
