package flashbrowse

import (
	"encoding/json"
	"fmt"
)

// Failure is the detail every error of this package carries: the command that
// failed, the executable it ran, the exit code or signal that ended it, and the
// tail of its stderr.
//
// Every typed error below embeds a Failure, so `errors.As(err, &failure)` with
// `var failure *flashbrowse.Failure` matches all of them, and a caller that
// wants the specific kind matches that instead.
type Failure struct {
	// Message describes the failure in one sentence.
	Message string
	// Command is the argv the client ran, without the executable path.
	Command []string
	// BinaryPath is the executable the client ran, or tried to run.
	BinaryPath string
	// ExitCode is the child's exit code, or 0 when the child did not exit
	// normally: it was killed by a signal, by its timeout, or never started.
	ExitCode int
	// Signal is the signal that killed the child, or 0 when no signal did.
	Signal int
	// Stderr is the tail of what the child wrote to standard error.
	Stderr string
	// Cause is the underlying failure, when there is one.
	Cause error
}

// Error returns the failure's message.
func (f *Failure) Error() string { return f.Message }

// Unwrap returns the underlying cause, so errors.Is and errors.As reach it.
func (f *Failure) Unwrap() error { return f.Cause }

// String renders the failure with the context that makes it actionable.
func (f *Failure) String() string {
	detail := f.Message
	if len(f.Command) > 0 {
		detail = fmt.Sprintf("%s (command: %v)", detail, f.Command)
	}
	if f.ExitCode != 0 {
		detail = fmt.Sprintf("%s (exit code %d)", detail, f.ExitCode)
	}
	if f.Signal != 0 {
		detail = fmt.Sprintf("%s (signal %d)", detail, f.Signal)
	}
	if f.Stderr != "" {
		detail = fmt.Sprintf("%s (stderr: %s)", detail, f.Stderr)
	}
	return detail
}

// Error reports that a flashbrowse command failed: it exited non-zero, it was
// killed by a signal, or it could not be started.
type Error struct{ Failure }

// Unwrap returns the carried failure.
func (e *Error) Unwrap() error { return &e.Failure }

// BinaryError reports that the native executable could not be found, started,
// downloaded, or verified.
type BinaryError struct{ Failure }

// Unwrap returns the carried failure.
func (e *BinaryError) Unwrap() error { return &e.Failure }

// VerificationError reports that an archive or a cached executable did not
// match the size or the digest the pin publishes.
type VerificationError struct{ BinaryError }

// Unwrap returns the carried binary error.
func (e *VerificationError) Unwrap() error { return &e.BinaryError }

// TimeoutError reports that a command was still running when its timeout
// elapsed, and that the client ended it.
type TimeoutError struct{ Failure }

// Unwrap returns the carried failure.
func (e *TimeoutError) Unwrap() error { return &e.Failure }

// OutputLimitError reports that a command wrote more than the configured
// output limit, and that the client ended it instead of buffering the rest.
type OutputLimitError struct{ Failure }

// Unwrap returns the carried failure.
func (e *OutputLimitError) Unwrap() error { return &e.Failure }

// SessionError reports that a persistent session could not be opened, closed,
// or read.
type SessionError struct{ Failure }

// Unwrap returns the carried failure.
func (e *SessionError) Unwrap() error { return &e.Failure }

// DependencyError reports that a feature needs something this process does not
// provide, such as a writable cache directory for a download.
type DependencyError struct{ Failure }

// Unwrap returns the carried failure.
func (e *DependencyError) Unwrap() error { return &e.Failure }

// MCPError reports a JSON-RPC, framing, or transport failure of the MCP
// client. Code, Method, and Data are what the server sent when the failure was
// a JSON-RPC error response.
type MCPError struct {
	Failure
	// Code is the JSON-RPC error code, or 0 when the failure was not a
	// JSON-RPC error response.
	Code int
	// Method is the JSON-RPC method the client was calling.
	Method string
	// Data is the raw data payload the server attached to its error, or nil.
	Data json.RawMessage
}

// Unwrap returns the carried failure.
func (e *MCPError) Unwrap() error { return &e.Failure }

// MCPTimeoutError reports that an MCP request did not answer within its
// timeout. It unwraps to both MCPError and TimeoutError, because it is both.
type MCPTimeoutError struct {
	MCPError
	timeout *TimeoutError
}

// Unwrap returns the two errors this one is made of.
func (e *MCPTimeoutError) Unwrap() []error { return []error{&e.MCPError, e.timeout} }

func newError(message string) *Error { return &Error{Failure{Message: message}} }

func newBinaryError(message string) *BinaryError { return &BinaryError{Failure{Message: message}} }

func newVerificationError(message string) *VerificationError {
	return &VerificationError{BinaryError{Failure{Message: message}}}
}

func newTimeoutError(message string) *TimeoutError { return &TimeoutError{Failure{Message: message}} }

func newOutputLimitError(message string) *OutputLimitError {
	return &OutputLimitError{Failure{Message: message}}
}

func newSessionError(message string) *SessionError { return &SessionError{Failure{Message: message}} }

func newMCPError(message string) *MCPError { return &MCPError{Failure: Failure{Message: message}} }

func newMCPTimeoutError(message, method string) *MCPTimeoutError {
	return &MCPTimeoutError{
		MCPError: MCPError{Failure: Failure{Message: message}, Method: method},
		timeout:  &TimeoutError{Failure{Message: message}},
	}
}
