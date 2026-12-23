package flashbrowse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// TestAReadDeliversABufferedMessageAfterTheStreamEnds is the race the review
// measured: once the reader has finished, both channels are ready and a plain
// select picks between them at random, so a final answer could be reported as a
// closed connection.
func TestAReadDeliversABufferedMessageAfterTheStreamEnds(t *testing.T) {
	lost := 0
	for attempt := 0; attempt < 200; attempt++ {
		connection := &stdioConn{
			incoming: make(chan jsonrpc.Message, 4),
			finished: make(chan struct{}),
			closed:   make(chan struct{}),
		}
		message, err := jsonrpc.DecodeMessage([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
		requireNoError(t, err, "build a message")
		connection.incoming <- message
		close(connection.finished)

		read, err := connection.Read(t.Context())
		if err != nil || read == nil {
			lost++
		}
	}
	if lost != 0 {
		t.Fatalf("%d of 200 reads dropped a buffered message", lost)
	}
}

// TestAMCPErrorDoesNotReportAStaleWriteFailure is the nit: the last write
// failure is kept for the case where it ended the connection, and must not be
// the answer for an unrelated later failure.
func TestAMCPErrorDoesNotReportAStaleWriteFailure(t *testing.T) {
	connection := &stdioConn{
		incoming:   make(chan jsonrpc.Message, 1),
		finished:   make(chan struct{}),
		closed:     make(chan struct{}),
		writeLimit: 16,
	}
	refusal := connection.writeRaw([]byte(strings.Repeat("x", 64)))
	if refusal == nil {
		t.Fatalf("an oversized write was accepted")
	}
	failure := mapMCPError(
		errors.New("the server sent a message that is not JSON-RPC"),
		"tools/call",
		connection,
		newTail(64),
		MCPClientOptions{MaxResponseLineBytes: DefaultMaxResponseLine},
	)
	if strings.Contains(failure.Error(), "line limit") {
		t.Fatalf("a stale write refusal was reported as this failure: %v", failure)
	}
}

// TestAWriteToAServerThatStopsReadingHonoursItsContext is the other half of the
// line cap: a pipe holds 64 KiB, so a bigger request parks the writer until the
// server drains it, and the context is what has to end that wait.
func TestAWriteToAServerThatStopsReadingHonoursItsContext(t *testing.T) {
	env := isolatedEnv(t)
	env["FAKE_MCP_MODE"] = "stops-reading"
	client := startMCPClient(t, env, &MCPClientOptions{MaxLineBytes: 8 << 20, MaxResponseLineBytes: 1 << 20})

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	started := time.Now()
	_, err := client.CallTool(ctx, "echo", map[string]any{"text": strings.Repeat("x", 2<<20)})
	if err == nil {
		t.Fatalf("a write to a server that stopped reading was reported as sent")
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the write waited %s with a 2 second context", elapsed)
	}
}

// TestANegativeMCPTimeoutIsRefused is the option nit: a negative value is not
// an unset one, and must not be replaced with a default in silence.
func TestANegativeMCPTimeoutIsRefused(t *testing.T) {
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: withHelper(isolatedEnv(t), "mcp")})
	_, err := client.StartMCPClient(t.Context(), nil, &MCPClientOptions{RequestTimeout: -time.Second})
	if err == nil {
		t.Fatalf("a negative request timeout was accepted")
	}
	if !strings.Contains(err.Error(), "RequestTimeout") {
		t.Fatalf("the refusal does not name the setting: %v", err)
	}
}

// TestANegativeRunTimeoutIsRefused is the same rule on the process options,
// which already refused a negative output limit.
func TestANegativeRunTimeoutIsRefused(t *testing.T) {
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), recorderPath(t))))
	_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{Timeout: -time.Second})
	if err == nil {
		t.Fatalf("a negative timeout was accepted")
	}
	if !strings.Contains(err.Error(), "Timeout") {
		t.Fatalf("the refusal does not name the setting: %v", err)
	}
}

// TestARelativeBinaryPathUsesThePerCallDirectory is the last option nit: a
// relative path resolved against the client's directory while the child runs in
// another is resolved against the wrong tree.
func TestARelativeBinaryPathUsesThePerCallDirectory(t *testing.T) {
	base := t.TempDir()
	directory := filepath.Join(base, "somewhere")
	if err := os.MkdirAll(filepath.Join(directory, "bin"), 0o755); err != nil {
		t.Fatalf("could not create the tree: %v", err)
	}
	stub := filepath.Join(directory, "bin", "flashbrowse")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 'flashbrowse 1.13.0'\n"), 0o755); err != nil {
		t.Fatalf("could not write the stub: %v", err)
	}
	client := NewClient(&ClientOptions{BinaryPath: "bin/flashbrowse", Env: isolatedEnv(t)})

	output, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{Cwd: directory})
	requireNoError(t, err, "run a relative binary path from the call's own directory")
	if output != "flashbrowse 1.13.0\n" {
		t.Fatalf("output = %q, want the stub's own line", output)
	}
}
