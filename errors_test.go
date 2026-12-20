package flashbrowse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The error surface: each typed failure is matched by its own type, carries the
// fields a caller needs to act on it, and still matches the umbrella Failure.

// TestErrorFieldsFromExitCode checks every field an exit-code failure carries.
func TestErrorFieldsFromExitCode(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	env[fakeModeEnv] = "fail"
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	_, err := client.Run(t.Context(), []string{"open", "example.com"}, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if failure.ExitCode != 3 {
		t.Fatalf("ExitCode = %d, want 3", failure.ExitCode)
	}
	if !strings.Contains(failure.Stderr, "boom") {
		t.Fatalf("Stderr = %q", failure.Stderr)
	}
	if !strings.Contains(failure.Message, "exited with code 3") {
		t.Fatalf("Message = %q", failure.Message)
	}
	if len(failure.Command) != 2 || failure.Command[0] != "open" || failure.Command[1] != "example.com" {
		t.Fatalf("Command = %v, want the argv that ran", failure.Command)
	}
	if failure.BinaryPath != os.Args[0] {
		t.Fatalf("BinaryPath = %q, want %q", failure.BinaryPath, os.Args[0])
	}
	if failure.Cause == nil {
		t.Fatalf("Cause is nil, want the exit error")
	}
}

// TestVerificationErrorIsABinaryError checks the type hierarchy a caller relies
// on when it catches "any resolution problem".
func TestVerificationErrorIsABinaryError(t *testing.T) {
	archive := testArchive(t)
	pin := testPin(t, archive, "")
	asset := pin.AssetFor(hostOS, hostArch)
	corrupted := make([]byte, len(archive))
	copy(corrupted, archive)
	corrupted[0] ^= 0xff
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, CacheDir: t.TempDir(),
		DownloadBaseURL: serveDirectory(t, writeArchive(t, asset.Name, corrupted)),
	})
	_, err := client.EnsureBinary(t.Context())
	var verificationErr *VerificationError
	if !errors.As(err, &verificationErr) {
		t.Fatalf("err = %v, want a *VerificationError", err)
	}
	var binaryErr *BinaryError
	if !errors.As(err, &binaryErr) {
		t.Fatalf("a verification failure does not match *BinaryError")
	}
	var failure *Failure
	if !errors.As(err, &failure) {
		t.Fatalf("a verification failure does not match *Failure")
	}
	if !strings.Contains(failure.Message, asset.Name) {
		t.Fatalf("Message = %q, want the archive name", failure.Message)
	}
}

// TestTimeoutErrorCarriesTheBudget checks that a timeout says what it waited
// for and for how long.
func TestTimeoutErrorCarriesTheBudget(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "hang"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	_, err := client.Run(t.Context(), []string{"open", "example.com"}, &RunOptions{Timeout: 300 * time.Millisecond})
	var timeoutErr *TimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *TimeoutError", err)
	}
	if !strings.Contains(timeoutErr.Message, "300ms") {
		t.Fatalf("Message = %q, want the budget", timeoutErr.Message)
	}
	if len(timeoutErr.Command) != 2 {
		t.Fatalf("Command = %v, want the argv that ran", timeoutErr.Command)
	}
	if timeoutErr.ExitCode != 0 || timeoutErr.Signal != 0 {
		t.Fatalf("a timeout reports no exit code and no signal, got %d/%d", timeoutErr.ExitCode, timeoutErr.Signal)
	}
}

// TestOutputLimitErrorCarriesTheLimit checks the message names the limit the
// child crossed.
func TestOutputLimitErrorCarriesTheLimit(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "flood"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{MaxOutputBytes: 2048})
	var limitErr *OutputLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("err = %v, want an *OutputLimitError", err)
	}
	if !strings.Contains(limitErr.Message, "2048") {
		t.Fatalf("Message = %q, want the limit", limitErr.Message)
	}
}

// TestSessionErrorCarriesThePath checks the session failure names the record it
// could not read, because that is the file a user has to remove.
func TestSessionErrorCarriesThePath(t *testing.T) {
	env := isolatedEnv(t)
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	sessionPath := persistentSessionPath("demo", client.resolver.env, "")
	requireNoError(t, os.MkdirAll(filepath.Dir(sessionPath), 0o755), "create the session directory")
	requireNoError(t, os.WriteFile(sessionPath, []byte("{broken"), 0o644), "write the record")
	_, err := client.Open(t.Context(), "example.com", &OpenOptions{SessionID: Ptr("demo")})
	var sessionErr *SessionError
	if !errors.As(err, &sessionErr) {
		t.Fatalf("err = %v, want a *SessionError", err)
	}
	if !strings.Contains(sessionErr.Message, sessionPath) {
		t.Fatalf("Message = %q, want the record path", sessionErr.Message)
	}
	if sessionErr.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0: nothing ran", sessionErr.ExitCode)
	}
}

// TestMCPErrorFields checks the JSON-RPC fields a caller needs to handle a
// server-side rejection.
func TestMCPErrorFields(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), nil)
	_, err := client.CallTool(t.Context(), "fail", nil)
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
	if mcpErr.Code != -32602 || mcpErr.Method != "tools/call" {
		t.Fatalf("Code/Method = %d/%q", mcpErr.Code, mcpErr.Method)
	}
	if len(mcpErr.Data) == 0 {
		t.Fatalf("Data is empty, want the server's payload")
	}
	if !strings.Contains(mcpErr.Message, "invalid params") {
		t.Fatalf("Message = %q, want the server's message", mcpErr.Message)
	}
}

// TestMCPTimeoutErrorIsBothTypes checks the dual unwrap: an MCP timeout is an
// MCP error and a timeout, so either catch works.
func TestMCPTimeoutErrorIsBothTypes(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), &MCPClientOptions{
		RequestTimeout: 300 * time.Millisecond, ShutdownTimeout: 300 * time.Millisecond,
	})
	_, err := client.CallTool(t.Context(), "slow", map[string]any{"seconds": 2})
	var timeoutErr *MCPTimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *MCPTimeoutError", err)
	}
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("an MCP timeout does not match *MCPError")
	}
	var plainTimeout *TimeoutError
	if !errors.As(err, &plainTimeout) {
		t.Fatalf("an MCP timeout does not match *TimeoutError")
	}
	if mcpErr.Method != "tools/call" {
		t.Fatalf("Method = %q, want tools/call", mcpErr.Method)
	}
	if !strings.Contains(err.Error(), "300ms") {
		t.Fatalf("the message does not name the budget: %v", err)
	}
}

// TestEveryFailureMatchesTheUmbrella walks the whole error surface and requires
// every one of them to be readable as a *Failure, so a caller that only wants
// the details cannot miss one.
func TestEveryFailureMatchesTheUmbrella(t *testing.T) {
	instances := map[string]func(t *testing.T) error{
		"exit code": func(t *testing.T) error {
			env := isolatedEnv(t)
			env[fakeModeEnv] = "fail"
			client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
			_, err := client.Run(t.Context(), []string{"--version"}, nil)
			return err
		},
		"signal": func(t *testing.T) error {
			env := isolatedEnv(t)
			env[fakeModeEnv] = "self-signal"
			client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
			_, err := client.Run(t.Context(), []string{"--version"}, nil)
			return err
		},
		"timeout": func(t *testing.T) error {
			env := isolatedEnv(t)
			env[fakeModeEnv] = "hang"
			client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
			_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{Timeout: 200 * time.Millisecond})
			return err
		},
		"output limit": func(t *testing.T) error {
			env := isolatedEnv(t)
			env[fakeModeEnv] = "flood"
			client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
			_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{MaxOutputBytes: 1024})
			return err
		},
		"binary": func(t *testing.T) error {
			directory := t.TempDir()
			shim := filepath.Join(directory, executableName(hostOS))
			requireNoError(t, os.WriteFile(shim, []byte("#!/usr/bin/env node\n"), 0o755), "write the shim")
			env := isolatedEnv(t)
			env["PATH"] = directory
			client := NewClient(&ClientOptions{Env: withHelper(env, "cli")})
			_, err := client.ResolveBinary(t.Context())
			return err
		},
		"session": func(t *testing.T) error {
			env := isolatedEnv(t)
			client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
			sessionPath := persistentSessionPath("demo", client.resolver.env, "")
			requireNoError(t, os.MkdirAll(filepath.Dir(sessionPath), 0o755), "create the session directory")
			requireNoError(t, os.WriteFile(sessionPath, []byte("[]"), 0o644), "write the record")
			_, err := client.Open(t.Context(), "example.com", &OpenOptions{SessionID: Ptr("demo")})
			return err
		},
		"mcp": func(t *testing.T) error {
			client := startMCPClient(t, isolatedEnv(t), nil)
			_, err := client.CallTool(t.Context(), "fail", nil)
			return err
		},
		"mcp timeout": func(t *testing.T) error {
			client := startMCPClient(t, isolatedEnv(t), &MCPClientOptions{
				RequestTimeout: 200 * time.Millisecond, ShutdownTimeout: 200 * time.Millisecond,
			})
			_, err := client.CallTool(t.Context(), "slow", map[string]any{"seconds": 2})
			return err
		},
	}
	for name, build := range instances {
		t.Run(name, func(t *testing.T) {
			err := build(t)
			if err == nil {
				t.Fatalf("%s produced no error", name)
			}
			var failure *Failure
			if !errors.As(err, &failure) {
				t.Fatalf("%T does not match *Failure", err)
			}
			if failure.Message == "" {
				t.Fatalf("%T has no message", err)
			}
		})
	}
}

// TestCancelledCommandStopsTheChild is the cancellation case: a cancelled
// context ends the child and the error carries the cancellation.
func TestCancelledCommandStopsTheChild(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	env[fakeModeEnv] = "hang"
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := client.Run(ctx, []string{"--version"}, nil)
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(invocations(t, record)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("a cancelled command reported success")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want the cancellation to be reachable", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the cancelled command never returned")
	}
	entries := invocations(t, record)
	if len(entries) == 0 {
		t.Fatalf("the fake CLI recorded no invocation")
	}
	if !waitGone(t, entries[0].PID, 5*time.Second) {
		t.Fatalf("pid %d survived cancellation", entries[0].PID)
	}
}

// TestActAndCloseRequireASessionID is the argument guard: the two commands that
// cannot work without a session say so before anything is spawned.
func TestActAndCloseRequireASessionID(t *testing.T) {
	record := recorderPath(t)
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), record)))
	if _, err := client.Act(t.Context(), 1, nil); err == nil {
		t.Fatalf("act without a session id was accepted")
	}
	if _, err := client.Close(t.Context(), nil); err == nil {
		t.Fatalf("close without a session id was accepted")
	}
	if entries := invocations(t, record); len(entries) != 0 {
		t.Fatalf("a guarded command still spawned the binary: %v", entries)
	}
}

// TestEmptyToolNameIsRefused is the other guard the MCP client keeps: an empty
// tool name never reaches the wire.
func TestEmptyToolNameIsRefused(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), nil)
	_, err := client.CallTool(t.Context(), "   ", nil)
	if err == nil || !strings.Contains(err.Error(), "tool name") {
		t.Fatalf("err = %v, want a refusal naming the tool name", err)
	}
	if err := client.Notify(t.Context(), "", nil); err == nil {
		t.Fatalf("an empty notification method was accepted")
	}
}
