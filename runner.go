package flashbrowse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Process defaults and limits.
const (
	// DefaultMaxOutputBytes is the most standard output a command may write
	// before the client stops it.
	DefaultMaxOutputBytes = 64 << 20
	// stderrExcerptBytes is how much of a child's stderr an error carries.
	stderrExcerptBytes = 4000
	// killGrace is how long a child has to exit after SIGTERM before SIGKILL.
	killGrace = 250 * time.Millisecond
	// drainWait bounds how long the client waits for a reader to finish once
	// the child is gone.
	drainWait = 5 * time.Second
	// truncatedPrefix marks a stderr excerpt that dropped earlier output.
	truncatedPrefix = "[stderr excerpt truncated]\n"
)

// ChildProcess is a running flashbrowse command whose standard streams are
// pipes the caller owns.
type ChildProcess struct {
	// Cmd is the child process.
	Cmd *exec.Cmd
	// Stdin writes to the child; it is nil when the child inherited this
	// process's standard streams.
	Stdin io.WriteCloser
	// Stdout reads the child's standard output.
	Stdout io.ReadCloser
	// Stderr reads the child's standard error.
	Stderr io.ReadCloser

	stdin *os.File
}

// Pid is the child's process id.
func (p *ChildProcess) Pid() int { return p.Cmd.Process.Pid }

// Wait waits for the child to exit.
func (p *ChildProcess) Wait() error { return p.Cmd.Wait() }

// Signal sends a signal to the child, and to its descendants before it.
//
// A caller that owns the child's streams owns its whole tree: the MCP server a
// caller starts runs the browser, and a stopped server that leaves the browser
// behind is the failure this is for.
func (p *ChildProcess) Signal(signal os.Signal) error {
	if p.Cmd.Process == nil {
		return nil
	}
	for _, descendant := range descendantsOf(p.Cmd.Process.Pid) {
		signalProcess(descendant, signal == os.Kill)
	}
	return p.Cmd.Process.Signal(signal)
}

// Kill ends the child immediately, and its descendants with it.
func (p *ChildProcess) Kill() error {
	if p.Cmd.Process == nil {
		return nil
	}
	for _, descendant := range descendantsOf(p.Cmd.Process.Pid) {
		signalProcess(descendant, true)
	}
	return p.Cmd.Process.Kill()
}

// Close releases the pipes this client opened for the child. It does not stop
// the child: call Kill or Signal, or cancel the context Spawn was given.
func (p *ChildProcess) Close() error {
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	if p.Stdout != nil {
		_ = p.Stdout.Close()
	}
	if p.Stderr != nil {
		_ = p.Stderr.Close()
	}
	return nil
}

// tail keeps the last few kilobytes of a stream, because stderr is reported
// rather than returned.
type tail struct {
	mu       sync.Mutex
	buffer   bytes.Buffer
	total    int64
	capacity int
}

func newTail(capacity int) *tail { return &tail{capacity: capacity} }

func (t *tail) Write(chunk []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.total += int64(len(chunk))
	t.buffer.Write(chunk)
	if t.buffer.Len() > t.capacity*2 {
		excess := t.buffer.Len() - t.capacity
		t.buffer.Next(excess)
	}
	return len(chunk), nil
}

// String is the excerpt, marked when earlier output was dropped.
func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := t.buffer.String()
	truncated := t.total > int64(len(text))
	if len(text) > t.capacity {
		text = text[len(text)-t.capacity:]
		truncated = true
	}
	if truncated {
		return truncatedPrefix + text
	}
	return text
}

// argv is the full argument list of one command: the global flags first, then
// the command and its own arguments.
func (c *Client) argv(args []string) ([]string, error) {
	global, err := c.options.globalArgs()
	if err != nil {
		return nil, err
	}
	argv := make([]string, 0, len(global)+len(args))
	argv = append(argv, global...)
	return append(argv, args...), nil
}

// Run runs one CLI command and returns its standard output exactly as the
// binary wrote it, without trimming or parsing.
func (c *Client) Run(ctx context.Context, args []string, options *RunOptions) (string, error) {
	settings := RunOptions{}
	if options != nil {
		settings = *options
	}
	return c.run(ctx, args, settings)
}

func (c *Client) run(ctx context.Context, args []string, settings RunOptions) (string, error) {
	argv, err := c.argv(args)
	if err != nil {
		return "", err
	}
	if settings.MaxOutputBytes < 0 {
		return "", fmt.Errorf("the MaxOutputBytes option must not be negative")
	}
	if settings.Timeout < 0 {
		return "", fmt.Errorf("the Timeout option must not be negative")
	}
	limit := settings.MaxOutputBytes
	if limit == 0 {
		limit = DefaultMaxOutputBytes
	}
	cwd := settings.Cwd
	if cwd == "" {
		cwd = c.options.Cwd
	}
	executable, err := c.resolver.resolve(ctx, cwd)
	if err != nil {
		return "", err
	}

	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		return "", c.spawnError(executable, argv, err)
	}
	stderrRead, stderrWrite, err := os.Pipe()
	if err != nil {
		stdoutRead.Close()
		stdoutWrite.Close()
		return "", c.spawnError(executable, argv, err)
	}

	command := exec.CommandContext(ctx, executable, argv...)
	command.Dir = cwd
	command.Env = c.resolver.childEnv(settings.Env)
	command.Stdout = stdoutWrite
	command.Stderr = stderrWrite

	startErr := command.Start()
	// The child holds its own ends now; the parent must drop theirs or the
	// readers would never see EOF.
	stdoutWrite.Close()
	stderrWrite.Close()
	if startErr != nil {
		stdoutRead.Close()
		stderrRead.Close()
		return "", c.spawnError(executable, argv, startErr)
	}

	output := &bytes.Buffer{}
	errTail := newTail(stderrExcerptBytes)
	stopped := &stoppedProcesses{}
	overflow := make(chan struct{}, 1)
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		drain(stdoutRead, limit, output, func() {
			select {
			case overflow <- struct{}{}:
			default:
			}
			terminate(command, false, stopped)
		})
	}()
	go func() {
		defer readers.Done()
		drain(stderrRead, 0, errTail, nil)
	}()

	waitCh := make(chan error, 1)
	go func() { waitCh <- command.Wait() }()

	var timerCh <-chan time.Time
	if settings.Timeout > 0 {
		timer := time.NewTimer(settings.Timeout)
		defer timer.Stop()
		timerCh = timer.C
	}

	var waitErr error
	timedOut := false
	overflowed := false
waiting:
	for {
		select {
		case waitErr = <-waitCh:
			break waiting
		case <-overflow:
			overflowed = true
			terminate(command, false, stopped)
			select {
			case waitErr = <-waitCh:
			case <-time.After(killGrace):
				terminate(command, true, stopped)
				waitErr = <-waitCh
			}
			break waiting
		case <-timerCh:
			timedOut = true
			terminate(command, false, stopped)
			select {
			case waitErr = <-waitCh:
			case <-time.After(killGrace):
				terminate(command, true, stopped)
				waitErr = <-waitCh
			}
			break waiting
		}
	}

	// A descendant that ignored SIGTERM outlives the child, and the child
	// exiting is what put it beyond the loop's reach: the recorded pids are
	// killed once the grace has passed.
	stopped.escalateOnClock(killGrace)

	// The readers end on their own: the child is gone and the parent's write
	// ends are closed. Closing the read ends before they finish would drop
	// whatever is still in the pipe, so that only happens if they overrun.
	drained := make(chan struct{})
	go func() {
		readers.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(drainWait):
		_ = stdoutRead.Close()
		_ = stderrRead.Close()
		<-drained
	}
	_ = stdoutRead.Close()
	_ = stderrRead.Close()

	stderr := errTail.String()
	if overflowed {
		failure := newOutputLimitError(fmt.Sprintf(
			"flashbrowse stdout exceeded the %d byte output limit", limit,
		))
		failure.Command = argv
		failure.BinaryPath = executable
		failure.ExitCode = exitCode(command)
		failure.Stderr = stderr
		return "", failure
	}

	if timedOut {
		failure := newTimeoutError(fmt.Sprintf(
			"flashbrowse %s did not finish within %s", strings.Join(argv, " "), settings.Timeout,
		))
		failure.Command = argv
		failure.BinaryPath = executable
		failure.Stderr = stderr
		return "", failure
	}
	if ctx.Err() != nil && waitErr != nil {
		failure := newError(fmt.Sprintf("flashbrowse %s was cancelled", strings.Join(argv, " ")))
		failure.Command = argv
		failure.BinaryPath = executable
		failure.Stderr = stderr
		failure.Cause = ctx.Err()
		return "", failure
	}
	if waitErr == nil {
		return output.String(), nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			failure := newError(fmt.Sprintf("flashbrowse terminated by signal %d", int(status.Signal())))
			failure.Command = argv
			failure.BinaryPath = executable
			failure.Signal = int(status.Signal())
			failure.Stderr = stderr
			return "", failure
		}
	}
	failure := newError(fmt.Sprintf("flashbrowse exited with code %d", exitCode(command)))
	failure.Command = argv
	failure.BinaryPath = executable
	failure.ExitCode = exitCode(command)
	failure.Stderr = stderr
	failure.Cause = waitErr
	return "", failure
}

// drain reads a pipe into sink, stopping the child when it writes past limit.
// A limit of 0 keeps everything.
func drain(reader io.Reader, limit int, sink io.Writer, overflow func()) {
	buffer := make([]byte, 64<<10)
	var written int
	for {
		read, err := reader.Read(buffer)
		if read > 0 {
			if limit > 0 && written+read > limit {
				remaining := limit - written
				if remaining > 0 {
					_, _ = sink.Write(buffer[:remaining])
				}
				if overflow != nil {
					overflow()
				}
				return
			}
			written += read
			_, _ = sink.Write(buffer[:read])
		}
		if err != nil {
			return
		}
	}
}

// terminate stops a child, and its descendants before it.
//
// The descendants are signalled first because the flashbrowse CLI exists to
// keep a browser alive, and a child that answers SIGTERM by exiting reparents
// its own children: anything named after it is gone is named too late. The
// list is recorded in stopped when the first signal is sent, so the escalation
// can still reach a descendant that ignored SIGTERM once the child has exited.
func terminate(command *exec.Cmd, force bool, stopped *stoppedProcesses) {
	if command.Process == nil {
		return
	}
	if !force {
		stopped.record(command.Process.Pid)
	}
	stopped.signal(force)
	if force {
		_ = command.Process.Kill()
		return
	}
	_ = command.Process.Signal(syscall.SIGTERM)
}

// exitCode is the child's exit code, or 0 when it did not exit normally.
func exitCode(command *exec.Cmd) int {
	if command.ProcessState == nil {
		return 0
	}
	return command.ProcessState.ExitCode()
}

// spawnError reports a child that could not be started.
func (c *Client) spawnError(executable string, argv []string, err error) error {
	configured := c.options.BinaryPath != "" || c.resolver.env["FLASHBROWSE_BIN"] != ""
	message := fmt.Sprintf("could not start the flashbrowse executable %s: %v", executable, err)
	if errors.Is(err, os.ErrNotExist) && !configured {
		message = fmt.Sprintf(
			"could not find a flashbrowse executable for %s/%s. Install one, or set ClientOptions.BinaryPath or FLASHBROWSE_BIN.",
			c.resolver.osName, c.resolver.arch,
		)
	}
	failure := newError(message)
	failure.Command = argv
	failure.BinaryPath = executable
	failure.Stderr = err.Error()
	failure.Cause = err
	return failure
}

// Spawn starts one CLI command and returns it with piped standard streams.
//
// The child is killed when ctx is cancelled. With SpawnOptions.Inherit it
// shares this process's own standard streams instead, and the pipes in the
// returned process are nil.
func (c *Client) Spawn(ctx context.Context, args []string, options *SpawnOptions) (*ChildProcess, error) {
	settings := SpawnOptions{}
	if options != nil {
		settings = *options
	}
	argv, err := c.argv(args)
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
	command := exec.CommandContext(ctx, executable, argv...)
	command.Dir = cwd
	command.Env = c.resolver.childEnv(settings.Env)
	process := &ChildProcess{Cmd: command}
	if settings.Inherit {
		command.Stdin = os.Stdin
		command.Stdout = os.Stdout
		command.Stderr = os.Stderr
		if err := command.Start(); err != nil {
			return nil, c.spawnError(executable, argv, err)
		}
		return process, nil
	}
	stdinRead, stdinWrite, err := os.Pipe()
	if err != nil {
		return nil, c.spawnError(executable, argv, err)
	}
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		stdinRead.Close()
		stdinWrite.Close()
		return nil, c.spawnError(executable, argv, err)
	}
	stderrRead, stderrWrite, err := os.Pipe()
	if err != nil {
		stdinRead.Close()
		stdinWrite.Close()
		stdoutRead.Close()
		stdoutWrite.Close()
		return nil, c.spawnError(executable, argv, err)
	}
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
		return nil, c.spawnError(executable, argv, startErr)
	}
	process.Stdin = stdinWrite
	process.Stdout = stdoutRead
	process.Stderr = stderrRead
	process.stdin = stdinWrite
	return process, nil
}
