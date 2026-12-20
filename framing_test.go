package flashbrowse

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Protocol framing: the client has to keep its footing when the server writes
// something a well-behaved server would not.

// framingClient starts a fake server in one misbehaving mode.
func framingClient(t *testing.T, mode string, options *MCPClientOptions) *MCPClient {
	t.Helper()
	env := isolatedEnv(t)
	env["FAKE_MCP_MODE"] = mode
	return startMCPClient(t, env, options)
}

// TestFramingPartialLine is a response split across writes: the client must
// wait for the newline, not parse the first half.
func TestFramingPartialLine(t *testing.T) {
	client := framingClient(t, "split", nil)
	result, err := client.CallTool(t.Context(), "echo", map[string]any{})
	requireNoError(t, err, "call a tool answered in two writes")
	if len(result.Content) == 0 {
		t.Fatalf("a split response produced no content")
	}
}

// TestFramingCRLF is a response ending in \r\n, which the framing must accept
// as one line rather than leave a stray carriage return in the JSON.
func TestFramingCRLF(t *testing.T) {
	client := framingClient(t, "crlf", nil)
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	requireNoError(t, err, "call a tool answered with CRLF")
}

// TestFramingBlankLines is blank and whitespace-only lines between messages:
// they are not messages, and must be skipped rather than parsed.
func TestFramingBlankLines(t *testing.T) {
	client := framingClient(t, "blank-lines", nil)
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	requireNoError(t, err, "call a tool answered after blank lines")
}

// TestFramingInvalidJSON is a server that writes something that is not JSON:
// the client reports it instead of retrying forever.
func TestFramingInvalidJSON(t *testing.T) {
	client := framingClient(t, "invalid-json", &MCPClientOptions{RequestTimeout: 2 * time.Second})
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
	if !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("the failure does not name the framing problem: %v", err)
	}
}

// TestFramingResponseWithoutAnID is a result with no id: it answers nothing, so
// the call must fail rather than return it, and must not wait for its budget.
func TestFramingResponseWithoutAnID(t *testing.T) {
	client := framingClient(t, "no-id", &MCPClientOptions{RequestTimeout: 400 * time.Millisecond})
	started := time.Now()
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("the client waited %s on a result it could not match", elapsed)
	}
}

// TestFramingResponseForAnotherID is a result answering a different id: the
// client must not hand it to the waiting call.
func TestFramingResponseForAnotherID(t *testing.T) {
	client := framingClient(t, "unknown-id", &MCPClientOptions{RequestTimeout: 400 * time.Millisecond})
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	var timeoutErr *MCPTimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *MCPTimeoutError, not a result for another request", err)
	}
}

// TestFramingDuplicateID is the same result twice: the first answers the call,
// and the duplicate must not corrupt the connection for the next one.
func TestFramingDuplicateID(t *testing.T) {
	client := framingClient(t, "duplicate-id", &MCPClientOptions{RequestTimeout: 2 * time.Second})
	first, err := client.CallTool(t.Context(), "echo", map[string]any{"n": 1})
	requireNoError(t, err, "first call with a duplicate response")
	if len(first.Content) == 0 {
		t.Fatalf("the first call returned no content")
	}
	second, err := client.CallTool(t.Context(), "echo", map[string]any{"n": 2})
	requireNoError(t, err, "second call after a duplicate response")
	if len(second.Content) == 0 {
		t.Fatalf("the second call returned no content")
	}
}

// TestFramingIncompleteLineAtEOF is a server that dies mid-message: the client
// reports an incomplete line instead of hanging on the missing newline.
func TestFramingIncompleteLineAtEOF(t *testing.T) {
	client := framingClient(t, "close-mid", &MCPClientOptions{RequestTimeout: 2 * time.Second})
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	if err == nil {
		t.Fatalf("a truncated response was accepted")
	}
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
	if !strings.Contains(err.Error(), "incomplete") && !strings.Contains(err.Error(), "connection closed") {
		t.Fatalf("the failure does not explain the truncation: %v", err)
	}
}

// TestFramingBlankLinesThenEOF is a server that only ever writes blank lines:
// nothing was ever answered, so the call ends on its timeout.
func TestFramingBlankLinesThenEOF(t *testing.T) {
	client := framingClient(t, "blank-only", &MCPClientOptions{RequestTimeout: 400 * time.Millisecond})
	_, err := client.CallTool(t.Context(), "echo", map[string]any{})
	if err == nil {
		t.Fatalf("a server that answered nothing produced a result")
	}
}

// TestFramingBatchArray is a JSON array where the protocol revision has no
// batching: the client must not hang, and must keep the connection usable.
func TestFramingBatchArray(t *testing.T) {
	client := framingClient(t, "batch", &MCPClientOptions{RequestTimeout: 400 * time.Millisecond})
	done := make(chan error, 1)
	go func() {
		_, err := client.CallTool(t.Context(), "echo", map[string]any{})
		done <- err
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("the client hung on a batched response")
	}
	// Whatever the client decided about the batch, closing must still work.
	if err := client.Close(); err != nil {
		t.Fatalf("closing after a batched response: %v", err)
	}
}

// TestFramingServerNotification is a notification arriving before the answer:
// it is not a response, and must not be mistaken for one.
func TestFramingServerNotification(t *testing.T) {
	client := framingClient(t, "server-notification", nil)
	result, err := client.CallTool(t.Context(), "echo", map[string]any{})
	requireNoError(t, err, "call a tool that answers after a notification")
	if len(result.Content) == 0 {
		t.Fatalf("the call returned no content")
	}
}

// TestFramingServerInitiatedRequest is a server sending a request of its own
// while a call is in flight: the client answers it and the call still returns.
func TestFramingServerInitiatedRequest(t *testing.T) {
	client := framingClient(t, "server-request", &MCPClientOptions{RequestTimeout: 2 * time.Second})
	result, err := client.CallTool(t.Context(), "echo", map[string]any{})
	requireNoError(t, err, "call a tool while the server sends its own request")
	if len(result.Content) == 0 {
		t.Fatalf("the call returned no content")
	}
}

// TestFramingInitializeTimeout is a server that never answers the handshake:
// the initialize budget ends it, and the error names initialize.
func TestFramingInitializeTimeout(t *testing.T) {
	env := isolatedEnv(t)
	env["FAKE_MCP_MODE"] = "no-init"
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: withHelper(env, "mcp")})
	started := time.Now()
	_, err := client.StartMCPClient(t.Context(), nil, &MCPClientOptions{
		InitializeTimeout: 300 * time.Millisecond, ShutdownTimeout: 500 * time.Millisecond,
	})
	var timeoutErr *MCPTimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *MCPTimeoutError", err)
	}
	if !strings.Contains(err.Error(), "initialize") {
		t.Fatalf("the failure does not name the handshake: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the handshake timeout took %s", elapsed)
	}
}

// TestFramingInitializeBeyondTimeout is a handshake that arrives too late: the
// same budget ends it, and the server process does not survive.
func TestFramingInitializeBeyondTimeout(t *testing.T) {
	env := isolatedEnv(t)
	env["FAKE_MCP_MODE"] = "slow-init"
	env["FAKE_MCP_DELAY_MS"] = "1500"
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: withHelper(env, "mcp")})
	_, err := client.StartMCPClient(t.Context(), nil, &MCPClientOptions{
		InitializeTimeout: 200 * time.Millisecond, ShutdownTimeout: 500 * time.Millisecond,
	})
	var timeoutErr *MCPTimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *MCPTimeoutError", err)
	}
}

// TestFramingConnectionClosedDuringCall is a server that closes its stdout
// after the handshake: the next call reports the closed connection.
func TestFramingConnectionClosedDuringCall(t *testing.T) {
	env := isolatedEnv(t)
	env["FAKE_MCP_MODE"] = "close-after-init"
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: withHelper(env, "mcp")})
	mcp, err := client.StartMCPClient(t.Context(), nil, &MCPClientOptions{RequestTimeout: time.Second})
	requireNoError(t, err, "start the MCP client")
	defer func() { _ = mcp.Close() }()
	_, err = mcp.CallTool(t.Context(), "echo", map[string]any{})
	if err == nil {
		t.Fatalf("a call on a closed connection returned a result")
	}
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
}

// TestFramingLargeResultUnderTheCap is the positive control for the line cap:
// a result just under the limit is delivered whole.
func TestFramingLargeResultUnderTheCap(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), &MCPClientOptions{
		MaxLineBytes: 1 << 20, MaxResponseLineBytes: 1 << 20,
	})
	result, err := client.CallTool(t.Context(), "big", map[string]any{"bytes": 400000})
	requireNoError(t, err, "call a tool with a 400 KB result")
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content has an unexpected type")
	}
	if len(text.Text) != 400000 {
		t.Fatalf("result is %d bytes, want 400000", len(text.Text))
	}
}

// TestFramingOutgoingMessagePastTheLimit is the other direction: a request
// larger than the outgoing cap is refused before it is written.
func TestFramingOutgoingMessagePastTheLimit(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), &MCPClientOptions{
		MaxLineBytes: 1024, MaxResponseLineBytes: 1 << 20,
	})
	_, err := client.CallTool(t.Context(), "echo", map[string]any{"text": strings.Repeat("x", 4096)})
	if err == nil {
		t.Fatalf("an oversized request was sent")
	}
	if !strings.Contains(err.Error(), "1024") {
		t.Fatalf("the refusal does not name the limit: %v", err)
	}
}
