package flashbrowse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// singleUseTransport hands an already-connected connection to the SDK, which
// takes a Transport and calls it exactly once.
type singleUseTransport struct{ connection mcp.Connection }

// Connect returns the connection this transport was built with.
func (t singleUseTransport) Connect(context.Context) (mcp.Connection, error) {
	return t.connection, nil
}

// MCPClient is one managed MCP server process and its JSON-RPC session.
//
// The official Go SDK owns the protocol: it performs the initialize handshake,
// negotiates the revision the server supports, and encodes requests and
// decoded results into its own types. This client adds the three things a
// wrapper needs around it, because the SDK leaves them to the caller: a byte
// limit on every line it accepts, the tail of the server's stderr for error
// reporting, and a shutdown that is bounded and repeats safely.
type MCPClient struct {
	options    MCPClientOptions
	connection *stdioConn
	session    *mcp.ClientSession
	initialize *mcp.InitializeResult
	stderr     *tail
	closeOnce  sync.Once
}

// StartMCPClient starts one MCP server and returns an initialized client.
//
// The revision it asks for is 2025-06-18, the one the pinned server negotiates.
// A server that rejects that revision is retried once with the SDK's latest, so
// a newer server still works.
func (c *Client) StartMCPClient(
	ctx context.Context,
	options *MCPOptions,
	clientOptions *MCPClientOptions,
) (*MCPClient, error) {
	settings := MCPOptions{}
	if options != nil {
		settings = *options
	}
	clientSettings := MCPClientOptions{}
	if clientOptions != nil {
		clientSettings = *clientOptions
	}
	if err := clientSettings.validate(); err != nil {
		return nil, err
	}
	clientSettings = clientSettings.withDefaults()
	if clientOptions == nil || clientOptions.ClientVersion == "" {
		// The version announced to the server is the release this client
		// drives, read from the pin rather than repeated as a constant.
		clientSettings.ClientVersion = c.resolver.pin.Version
	}

	argv, err := c.argv(mcpArgs(&settings))
	if err != nil {
		return nil, err
	}
	cwd := settings.Cwd
	if cwd == "" {
		cwd = c.options.Cwd
	}
	executable, err := c.resolver.resolve(ctx, cwd)
	if err != nil {
		return nil, err
	}
	env := c.resolver.childEnv(settings.Env)

	versions := []string{clientSettings.ProtocolVersion, ""}
	if clientSettings.ProtocolVersion != preferredProtocolVersion {
		versions = []string{clientSettings.ProtocolVersion}
	}
	var lastErr error
	for _, version := range versions {
		client, connectErr := connectMCP(ctx, executable, argv, cwd, env, clientSettings, version)
		if connectErr == nil {
			return client, nil
		}
		lastErr = connectErr
		var rpcErr *jsonrpc.Error
		if !errors.As(lastErr, &rpcErr) {
			// Only a server that answers the handshake with an error is worth
			// retrying under a different revision.
			break
		}
	}
	return nil, lastErr
}

func connectMCP(
	ctx context.Context,
	executable string,
	argv []string,
	cwd string,
	env []string,
	options MCPClientOptions,
	protocolVersion string,
) (*MCPClient, error) {
	stderr := newTail(stderrExcerptBytes)
	transport := &stdioTransport{
		executable:        executable,
		argv:              argv,
		cwd:               cwd,
		env:               env,
		maxReadLineBytes:  options.MaxResponseLineBytes,
		maxWriteLineBytes: options.MaxLineBytes,
		shutdownTimeout:   options.ShutdownTimeout,
		stderr:            stderr,
	}
	connection, err := transport.Connect(context.Background())
	if err != nil {
		failure := newMCPError(fmt.Sprintf("could not start the MCP server %s: %v", executable, err))
		failure.Command = argv
		failure.BinaryPath = executable
		failure.Stderr = stderr.String()
		failure.Cause = err
		return nil, failure
	}
	server := connection.(*stdioConn)

	logger := options.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	client := mcp.NewClient(
		&mcp.Implementation{Name: options.ClientName, Version: options.ClientVersion},
		&mcp.ClientOptions{Logger: logger},
	)
	initializeCtx, cancel := context.WithTimeout(ctx, options.InitializeTimeout)
	defer cancel()
	session, err := client.Connect(
		initializeCtx,
		singleUseTransport{connection: server},
		&mcp.ClientSessionOptions{ProtocolVersion: protocolVersion},
	)
	if err != nil {
		_ = server.Close()
		if errors.Is(initializeCtx.Err(), context.DeadlineExceeded) {
			return nil, newMCPTimeoutError(fmt.Sprintf(
				"MCP request %q timed out after %s", "initialize", options.InitializeTimeout,
			), "initialize")
		}
		return nil, mapMCPError(err, "initialize", server, stderr, options)
	}
	result := session.InitializeResult()
	if result == nil || result.ProtocolVersion == "" {
		_ = session.Close()
		failure := newMCPError("the MCP server returned an invalid initialize result")
		failure.Method = "initialize"
		failure.Stderr = stderr.String()
		return nil, failure
	}
	return &MCPClient{
		options:    options,
		connection: server,
		session:    session,
		initialize: result,
		stderr:     stderr,
	}, nil
}

// InitializeResult is what the server answered the handshake with, including
// the revision the two sides negotiated.
func (m *MCPClient) InitializeResult() *mcp.InitializeResult { return m.initialize }

// ProtocolVersion is the revision the server and the client negotiated.
func (m *MCPClient) ProtocolVersion() string {
	if m.initialize == nil {
		return ""
	}
	return m.initialize.ProtocolVersion
}

// ServerInfo is the server's own name and version.
func (m *MCPClient) ServerInfo() *mcp.Implementation {
	if m.initialize == nil {
		return nil
	}
	return m.initialize.ServerInfo
}

// Pid is the server process's id, or 0 when it has already been reaped.
func (m *MCPClient) Pid() int {
	if m.connection == nil || m.connection.command == nil || m.connection.command.Process == nil {
		return 0
	}
	return m.connection.command.Process.Pid
}

// Stderr is the tail of what the server wrote to standard error, which is where
// flashbrowse logs.
func (m *MCPClient) Stderr() string { return m.stderr.String() }

// ListTools returns the server's whole tool surface, following the server's
// cursor until it stops sending one.
func (m *MCPClient) ListTools(ctx context.Context) (*mcp.ListToolsResult, error) {
	collected := &mcp.ListToolsResult{}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := callMCP(ctx, m, "tools/list", func(callCtx context.Context) (*mcp.ListToolsResult, error) {
			params := &mcp.ListToolsParams{}
			if cursor != "" {
				params.Cursor = cursor
			}
			return m.session.ListTools(callCtx, params)
		})
		if err != nil {
			return nil, err
		}
		collected.Tools = append(collected.Tools, page.Tools...)
		if page.NextCursor == "" || seen[page.NextCursor] {
			return collected, nil
		}
		seen[page.NextCursor] = true
		cursor = page.NextCursor
	}
}

// ListToolsPage returns one page of the tool surface, for a caller that wants
// to paginate itself.
func (m *MCPClient) ListToolsPage(ctx context.Context, cursor string) (*mcp.ListToolsResult, error) {
	return callMCP(ctx, m, "tools/list", func(callCtx context.Context) (*mcp.ListToolsResult, error) {
		params := &mcp.ListToolsParams{}
		if cursor != "" {
			params.Cursor = cursor
		}
		return m.session.ListTools(callCtx, params)
	})
}

// CallTool calls one tool and returns the server's result unchanged, including
// a result that reports a tool-level failure.
func (m *MCPClient) CallTool(ctx context.Context, name string, arguments any) (*mcp.CallToolResult, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("tool name must not be empty")
	}
	return callMCP(ctx, m, "tools/call", func(callCtx context.Context) (*mcp.CallToolResult, error) {
		return m.session.CallTool(callCtx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	})
}

// Notify sends a JSON-RPC notification with an arbitrary method name.
func (m *MCPClient) Notify(ctx context.Context, method string, params any) error {
	if strings.TrimSpace(method) == "" {
		return fmt.Errorf("MCP method must not be empty")
	}
	payload := struct {
		JSONRPC string `json:"jsonrpc"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{JSONRPC: "2.0", Method: method, Params: params}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	if err := m.connection.writeRaw(encoded); err != nil {
		failure := newMCPError(fmt.Sprintf("the MCP notification %q could not be sent: %v", method, err))
		failure.Method = method
		failure.Stderr = m.stderr.String()
		failure.Cause = err
		return failure
	}
	return nil
}

// Close stops the server and releases the connection. It may be called more
// than once, and it is bounded: the SDK's session waits for calls that are in
// flight before it closes the connection, so a slow request must not be able to
// keep Close open past the shutdown timeout.
func (m *MCPClient) Close() error {
	m.closeOnce.Do(func() {
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			if m.session != nil {
				_ = m.session.Close()
			}
		}()
		select {
		case <-closed:
		case <-time.After(m.options.ShutdownTimeout):
			// End the server under the waiting session; that is what the
			// in-flight call is blocked on.
			_ = m.connection.Close()
			<-closed
		}
		_ = m.connection.Close()
	})
	return nil
}

// callMCP runs one request under the client's request timeout and reports what
// went wrong in this package's own error types.
func callMCP[T any](
	ctx context.Context,
	m *MCPClient,
	method string,
	operation func(context.Context) (T, error),
) (T, error) {
	var zero T
	callCtx, cancel := context.WithTimeout(ctx, m.options.RequestTimeout)
	defer cancel()
	result, err := operation(callCtx)
	if err == nil {
		return result, nil
	}
	if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return zero, newMCPTimeoutError(
			fmt.Sprintf("MCP request %q timed out after %s", method, m.options.RequestTimeout), method,
		)
	}
	return zero, mapMCPError(err, method, m.connection, m.stderr, m.options)
}

// mapMCPError turns an SDK error into the typed error a caller can inspect.
//
// When a connection ends, the reason it ended matters more than the closure it
// produced, so a refused write or a framing failure the reader hit is reported
// as the cause, not as "connection closed".
func mapMCPError(err error, method string, connection *stdioConn, stderr *tail, options MCPClientOptions) error {
	message := err.Error()
	closed := errors.Is(err, io.EOF) || errors.Is(err, mcp.ErrConnectionClosed) ||
		strings.Contains(strings.ToLower(message), "connection closed")

	failure := newMCPError(message)
	failure.Method = method
	failure.Stderr = stderr.String()
	failure.Cause = err

	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) {
		failure.Message = rpcErr.Message
		failure.Code = int(rpcErr.Code)
		failure.Data = rpcErr.Data
		return failure
	}

	// A line-limit refusal carries its own side of the wire, so it is reported
	// from the error itself rather than guessed from the response cap.
	var tooLongRefusal *lineTooLongError
	if errors.As(err, &tooLongRefusal) {
		failure.Message = tooLongRefusal.Error()
		return failure
	}

	if connection != nil && closed {
		// Only a connection that ended can report the write that ended it: an
		// older refusal that the connection survived is not this failure.
		if writeErr := connection.lastWriteError(); writeErr != nil {
			failure.Message = writeErr.Error()
			return failure
		}
		var tooLong *lineTooLongError
		if readErr := connection.lastReadError(); readErr != nil && !errors.Is(readErr, io.EOF) {
			if errors.As(readErr, &tooLong) {
				failure.Message = tooLong.Error()
				return failure
			}
			failure.Message = readErr.Error()
			return failure
		}
	}

	if strings.Contains(message, "byte line limit") {
		failure.Message = fmt.Sprintf("MCP server message exceeds the %d byte line limit", options.MaxResponseLineBytes)
		return failure
	}
	if closed || errors.Is(err, context.Canceled) {
		failure.Message = fmt.Sprintf("the MCP server connection closed during %q", method)
		return failure
	}
	failure.Message = fmt.Sprintf("MCP request %q failed: %s", method, message)
	return failure
}
