package flashbrowse

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestMCPClientLeavesNoGoroutines starts and closes the MCP client repeatedly
// and requires the goroutine count to come back to where it started. goleak
// checks the whole suite; this checks the one part that owns a process, a
// reader, and a stderr drain all at once.
func TestMCPClientLeavesNoGoroutines(t *testing.T) {
	env := withHelper(isolatedEnv(t), "mcp")
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: env})

	// One warm-up cycle, so lazily started runtime goroutines are not counted.
	warm, err := client.StartMCPClient(t.Context(), nil, nil)
	requireNoError(t, err, "warm up the MCP client")
	if _, err := warm.ListTools(t.Context()); err != nil {
		t.Fatalf("list tools: %v", err)
	}
	requireNoError(t, warm.Close(), "close the warm-up client")
	settle()
	baseline := runtime.NumGoroutine()

	for cycle := 0; cycle < 4; cycle++ {
		mcp, err := client.StartMCPClient(t.Context(), nil, nil)
		requireNoError(t, err, "start the MCP client")
		if _, err := mcp.CallTool(t.Context(), "echo", map[string]any{}); err != nil {
			t.Fatalf("call echo: %v", err)
		}
		requireNoError(t, mcp.Close(), "close the MCP client")
	}
	settle()
	if after := runtime.NumGoroutine(); after > baseline {
		buffer := make([]byte, 1<<16)
		buffer = buffer[:runtime.Stack(buffer, true)]
		t.Fatalf("%d goroutines after four start/close cycles, %d before\n%s", after, baseline, buffer)
	}
}

// settle gives the runtime a moment to reap the goroutines a closed child
// leaves behind.
func settle() {
	for attempt := 0; attempt < 10; attempt++ {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
}

// TestLifecycleCloseDuringRequest closes the client while a request is in
// flight: the request has to end, and the server must not outlive the client.
func TestLifecycleCloseDuringRequest(t *testing.T) {
	env := withHelper(isolatedEnv(t), "mcp")
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: env})
	mcp, err := client.StartMCPClient(t.Context(), nil, &MCPClientOptions{
		RequestTimeout: 30 * time.Second, ShutdownTimeout: 300 * time.Millisecond,
	})
	requireNoError(t, err, "start the MCP client")
	pid := mcp.Pid()
	settle()
	baseline := runtime.NumGoroutine()

	done := make(chan error, 1)
	go func() {
		_, callErr := mcp.CallTool(t.Context(), "slow", map[string]any{"seconds": 30})
		done <- callErr
	}()
	time.Sleep(100 * time.Millisecond)

	closed := make(chan error, 1)
	go func() { closed <- mcp.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("close during a request: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("close blocked behind the in-flight request")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("the in-flight request reported a result after the client closed")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the in-flight request never returned")
	}
	if !waitGone(t, pid, 5*time.Second) {
		t.Fatalf("the server survived a close during a request")
	}
	settle()
	if after := runtime.NumGoroutine(); after > baseline {
		t.Fatalf("%d goroutines after closing mid-request, %d before", after, baseline)
	}
}

// TestLifecycleSpawnThenKill is the raw child surface: a spawned process can be
// stopped, and its pipes do not leak.
func TestLifecycleSpawnThenKill(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "hang"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	settle()
	baseline := runtime.NumGoroutine()

	child, err := client.Spawn(t.Context(), []string{"--version"}, nil)
	requireNoError(t, err, "spawn")
	if child.Stdin == nil || child.Stdout == nil || child.Stderr == nil {
		t.Fatalf("a spawned child has no pipes: %+v", child)
	}
	requireNoError(t, child.Kill(), "kill the child")
	_ = child.Wait()
	requireNoError(t, child.Close(), "close the child's pipes")
	if !waitGone(t, child.Pid(), 5*time.Second) {
		t.Fatalf("pid %d survived Kill", child.Pid())
	}
	settle()
	if after := runtime.NumGoroutine(); after > baseline {
		t.Fatalf("%d goroutines after spawn/kill, %d before", after, baseline)
	}
}

// TestLifecycleStartMCPReturnsAUsableChild is the raw MCP surface: StartMCP
// hands back a process whose streams are the protocol's, and stopping it stops
// the server.
func TestLifecycleStartMCPReturnsAUsableChild(t *testing.T) {
	env := withHelper(isolatedEnv(t), "mcp")
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: env})
	child, err := client.StartMCP(t.Context(), nil)
	requireNoError(t, err, "start the MCP server")
	if child.Stdin == nil || child.Stdout == nil {
		t.Fatalf("the MCP server has no pipes: %+v", child)
	}
	request := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}` + "\n"
	_, err = child.Stdin.Write([]byte(request))
	requireNoError(t, err, "write the initialize request")
	buffer := make([]byte, 4096)
	read, err := child.Stdout.Read(buffer)
	requireNoError(t, err, "read the initialize answer")
	if !strings.Contains(string(buffer[:read]), "2025-06-18") {
		t.Fatalf("the server answered %q", buffer[:read])
	}
	pid := child.Pid()
	requireNoError(t, child.Kill(), "kill the MCP server")
	_ = child.Wait()
	requireNoError(t, child.Close(), "close the pipes")
	if !waitGone(t, pid, 5*time.Second) {
		t.Fatalf("pid %d survived Kill", pid)
	}
}

// TestLifecycleRepeatedRunsDoNotLeak runs the same command several times and
// requires the goroutine count to come back, because every run starts readers.
func TestLifecycleRepeatedRunsDoNotLeak(t *testing.T) {
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), recorderPath(t))))
	if _, err := client.Run(t.Context(), []string{"--version"}, nil); err != nil {
		t.Fatalf("warm-up run: %v", err)
	}
	settle()
	baseline := runtime.NumGoroutine()
	for cycle := 0; cycle < 5; cycle++ {
		if _, err := client.Run(t.Context(), []string{"--version"}, nil); err != nil {
			t.Fatalf("run %d: %v", cycle, err)
		}
	}
	settle()
	if after := runtime.NumGoroutine(); after > baseline {
		t.Fatalf("%d goroutines after five runs, %d before", after, baseline)
	}
}
