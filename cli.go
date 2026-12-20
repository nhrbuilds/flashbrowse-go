package flashbrowse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// commands are the subcommands the native CLI defines.
var commands = map[string]bool{
	"mcp": true, "open": true, "act": true, "dump": true, "bench": true,
	"setup": true, "doctor": true, "stats": true, "update": true, "close": true,
}

// valueFlags are the global flags that consume the following argument. The scan
// below only runs before the command word, so only global flags matter: a value
// such as "firefox" must not be mistaken for the command.
var valueFlags = map[string]bool{
	"--engine":          true,
	"--chrome-path":     true,
	"--firefox-path":    true,
	"--chrome-variant":  true,
	"--resource-policy": true,
	"--stealth-profile": true,
	"--log-format":      true,
	"--tree-format":     true,
	"--wss-ca-file":     true,
}

// Main is the flashbrowse-go command line: a passthrough to the native CLI.
//
// It forwards its arguments unchanged, gives the child this process's own
// standard streams, and returns the child's exit code. `update` without
// --check is refused, because the client owns the binary it installed.
func Main(ctx context.Context, args []string, stderr io.Writer) int {
	if isUpdateCommand(args) && !requestsHelp(args) && !contains(args, "--check") {
		fmt.Fprintf(stderr, "flashbrowse: %s\n", updateHint)
		return 1
	}
	client := NewClient(nil)
	child, err := client.Spawn(ctx, args, &SpawnOptions{Inherit: true})
	if err != nil {
		fmt.Fprintf(stderr, "flashbrowse: %s\n", err)
		return 1
	}

	signals := make(chan os.Signal, 4)
	stop := make(chan struct{})
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	forwarded := make(chan struct{})
	go func() {
		defer close(forwarded)
		for {
			select {
			case received := <-signals:
				_ = child.Signal(received)
			case <-stop:
				return
			}
		}
	}()

	waitErr := child.Wait()
	signal.Stop(signals)
	close(stop)
	<-forwarded

	if waitErr == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exitErr.ExitCode()
	}
	fmt.Fprintf(stderr, "flashbrowse: %s\n", waitErr)
	return 1
}

// isUpdateCommand reports whether the command word of these arguments is
// `update`.
func isUpdateCommand(args []string) bool {
	for index := 0; index < len(args); index++ {
		argument := args[index]
		if commands[argument] {
			return argument == "update"
		}
		if valueFlags[argument] {
			index++
			continue
		}
		if len(argument) == 0 || argument[0] != '-' {
			return false
		}
	}
	return false
}

// requestsHelp reports whether the argument list asks the CLI for its help,
// which is forwarded rather than refused.
func requestsHelp(args []string) bool {
	return contains(args, "--help") || contains(args, "-h")
}

func contains(args []string, wanted string) bool {
	for _, argument := range args {
		if argument == wanted {
			return true
		}
	}
	return false
}
