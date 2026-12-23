package flashbrowse

import (
	"context"
	"errors"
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
