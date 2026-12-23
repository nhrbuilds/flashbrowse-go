package flashbrowse

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// lineTooLongError reports a message past the configured line limit, in either
// direction: a server line the client would not buffer, or a request it would
// not send.
type lineTooLongError struct {
	limit    int
	outgoing bool
}

func (e *lineTooLongError) Error() string {
	if e.outgoing {
		return fmt.Sprintf("MCP message exceeds the %d byte line limit", e.limit)
	}
	return fmt.Sprintf("MCP server message exceeds the %d byte line limit", e.limit)
}

// stdioTransport starts one MCP server and speaks newline-delimited JSON-RPC
// over its standard streams.
//
// The process is not tied to the context that started it: a message call has
// its own timeout, and the server lives until it is closed.
type stdioTransport struct {
	executable        string
	argv              []string
	cwd               string
	env               []string
	maxReadLineBytes  int
	maxWriteLineBytes int
	shutdownTimeout   time.Duration
	stderr            *tail
}

// Connect starts the server and returns its connection.
func (t *stdioTransport) Connect(context.Context) (mcp.Connection, error) {
	stdinRead, stdinWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		stdinRead.Close()
		stdinWrite.Close()
		return nil, err
	}
	stderrRead, stderrWrite, err := os.Pipe()
	if err != nil {
		stdinRead.Close()
		stdinWrite.Close()
		stdoutRead.Close()
		stdoutWrite.Close()
		return nil, err
	}
	command := exec.Command(t.executable, t.argv...)
	command.Dir = t.cwd
	command.Env = t.env
	command.Stdin = stdinRead
	command.Stdout = stdoutWrite
	command.Stderr = stderrWrite
	startErr := command.Start()
	stdinRead.Close()
	stdoutWrite.Close()
	stderrWrite.Close()
	if startErr != nil {
		stdinWrite.Close()
		stdoutRead.Close()
		stderrRead.Close()
		return nil, startErr
	}
	go func() {
		_, _ = io.Copy(t.stderr, stderrRead)
		stderrRead.Close()
	}()
	connection := &stdioConn{
		command:         command,
		stdin:           stdinWrite,
		incoming:        make(chan jsonrpc.Message, 4),
		closed:          make(chan struct{}),
		finished:        make(chan struct{}),
		waitDone:        make(chan struct{}),
		readLimit:       t.maxReadLineBytes,
		writeLimit:      t.maxWriteLineBytes,
		shutdownTimeout: t.shutdownTimeout,
	}
	go func() {
		err := command.Wait()
		connection.waitErr = err
		close(connection.waitDone)
	}()
	go connection.readLoop(stdoutRead)
	return connection, nil
}

// stdioConn is one MCP server's JSON-RPC connection.
type stdioConn struct {
	command         *exec.Cmd
	stdin           *os.File
	incoming        chan jsonrpc.Message
	closed          chan struct{}
	finished        chan struct{}
	waitDone        chan struct{}
	waitErr         error
	readErr         error
	readLimit       int
	writeLimit      int
	writeErrMu      sync.Mutex
	writeErr        error
	shutdownTimeout time.Duration
	writeMu         sync.Mutex
	readMu          sync.Mutex
	closeOnce       sync.Once
}

// Read returns the next message the server sent, and fails with the reason the
// connection ended.
func (c *stdioConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	// A message the reader already handed over is taken first, without asking
	// about the end of the stream. Once the reader has finished, both channels
	// are ready at the same time, and a select between them picks at random:
	// that is how a final answer used to be reported as a closed connection.
	select {
	case message := <-c.incoming:
		return message, nil
	default:
	}
	for {
		select {
		case message := <-c.incoming:
			return message, nil
		case <-c.finished:
			// The reader sends before it closes finished, so whatever it
			// handed over is here and is delivered before the end is
			// reported.
			select {
			case message := <-c.incoming:
				return message, nil
			default:
			}
			c.readMu.Lock()
			err := c.readErr
			c.readMu.Unlock()
			if err == nil {
				return nil, io.EOF
			}
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.closed:
			select {
			case message := <-c.incoming:
				return message, nil
			default:
			}
			return nil, io.EOF
		}
	}
}

// Write sends one message, refusing one past the line limit.
func (c *stdioConn) Write(ctx context.Context, message jsonrpc.Message) error {
	encoded, err := jsonrpc.EncodeMessage(message)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		// A pipe takes a write deadline, so a server that stops reading turns
		// into a reported failure instead of a client parked for as long as
		// the server lives.
		_ = c.stdin.SetWriteDeadline(deadline)
		defer func() { _ = c.stdin.SetWriteDeadline(time.Time{}) }()
	}
	return c.writeRaw(encoded)
}

// writeRaw writes one already-encoded JSON-RPC message.
func (c *stdioConn) writeRaw(payload []byte) error {
	c.writeErrMu.Lock()
	c.writeErr = nil
	c.writeErrMu.Unlock()
	if c.writeLimit > 0 && len(payload)+1 > c.writeLimit {
		tooLong := &lineTooLongError{limit: c.writeLimit, outgoing: true}
		c.writeErrMu.Lock()
		c.writeErr = tooLong
		c.writeErrMu.Unlock()
		return tooLong
	}
	select {
	case <-c.closed:
		return fmt.Errorf("the MCP server connection is closed")
	default:
	}
	c.writeMu.Lock()
	_, err := c.stdin.Write(append(payload, '\n'))
	c.writeMu.Unlock()
	c.writeErrMu.Lock()
	c.writeErr = err
	c.writeErrMu.Unlock()
	return err
}

// lastWriteError is the last failure of Write, which is the cause when the
// connection closes right after the client refused to send something.
func (c *stdioConn) lastWriteError() error {
	c.writeErrMu.Lock()
	defer c.writeErrMu.Unlock()
	return c.writeErr
}

// lastReadError is the framing failure the reader hit, if any.
func (c *stdioConn) lastReadError() error {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	return c.readErr
}

// Close stops the server: it closes stdin, waits for the server to exit, and
// signals it when it does not. It may be called more than once.
func (c *stdioConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
		_ = c.stdin.Close()
		stopped := &stoppedProcesses{}
		select {
		case <-c.waitDone:
		case <-time.After(c.shutdownTimeout):
			// The server runs the browser, so the whole tree is stopped, and
			// the child is signalled after its own children.
			terminate(c.command, false, stopped)
			select {
			case <-c.waitDone:
			case <-time.After(2 * time.Second):
				terminate(c.command, true, stopped)
				<-c.waitDone
			}
		}
	})
	return nil
}

// SessionID is empty: a stdio connection has no session id.
func (c *stdioConn) SessionID() string { return "" }

// readLoop frames the server's standard output into messages.
func (c *stdioConn) readLoop(stdout io.ReadCloser) {
	defer close(c.finished)
	defer stdout.Close()
	lines := &lineReader{reader: bufio.NewReaderSize(stdout, 64<<10), limit: c.readLimit}
	for {
		line, err := lines.next()
		if err != nil {
			c.readMu.Lock()
			c.readErr = err
			c.readMu.Unlock()
			return
		}
		message, err := jsonrpc.DecodeMessage(line)
		if err != nil {
			c.readMu.Lock()
			c.readErr = fmt.Errorf("the MCP server emitted invalid JSON: %w", err)
			c.readMu.Unlock()
			return
		}
		select {
		case c.incoming <- message:
		case <-c.closed:
			return
		}
	}
}

// lineReader reads newline-delimited lines, refusing one past its limit before
// it is buffered.
type lineReader struct {
	reader *bufio.Reader
	limit  int
	buffer []byte
}

func (l *lineReader) next() ([]byte, error) {
	for {
		l.buffer = l.buffer[:0]
		for {
			chunk, err := l.reader.ReadSlice('\n')
			l.buffer = append(l.buffer, chunk...)
			if l.limit > 0 && len(l.buffer) > l.limit {
				return nil, &lineTooLongError{limit: l.limit}
			}
			if err == nil {
				break
			}
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			if errors.Is(err, io.EOF) {
				if len(bytes.TrimSpace(l.buffer)) == 0 {
					return nil, io.EOF
				}
				return nil, fmt.Errorf("the MCP server ended stdout with an incomplete protocol line")
			}
			return nil, err
		}
		line := bytes.TrimSuffix(l.buffer, []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		return line, nil
	}
}
