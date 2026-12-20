//go:build integration

package flashbrowse

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These cases drive the published native release itself, which is what proves
// the client works rather than only that its fakes agree with it. They need the
// network on the first run, and the release's own digest checks after that.
//
//	go test -tags integration -run TestIntegration -v ./

func integrationClient(t *testing.T) *Client {
	t.Helper()
	env := map[string]string{}
	for _, name := range []string{"HOME", "PATH", "XDG_CACHE_HOME"} {
		if value := os.Getenv(name); value != "" {
			env[name] = value
		}
	}
	options := &ClientOptions{Env: env}
	if cache := os.Getenv("FLASHBROWSE_INTEGRATION_CACHE"); cache != "" {
		options.CacheDir = cache
	} else {
		options.CacheDir = filepath.Join(t.TempDir(), "cache")
	}
	if binary := os.Getenv("FLASHBROWSE_TEST_BINARY"); binary != "" {
		options.BinaryPath = binary
	}
	return NewClient(options)
}

func TestIntegrationPinnedRelease(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	client := integrationClient(t)
	pin := client.Pin()
	t.Logf("pinned release: %s (%s) at %s", pin.Tag, pin.Version, pin.ReleaseURL)

	started := time.Now()
	executable, err := client.EnsureBinary(ctx)
	requireNoError(t, err, "download, verify, and install %s", pin.Tag)
	info, err := os.Stat(executable)
	requireNoError(t, err, "stat the installed executable")
	t.Logf("installed %s (%d bytes) in %s", executable, info.Size(), time.Since(started).Round(time.Millisecond))

	version, err := client.Run(ctx, []string{"--version"}, &RunOptions{Timeout: 30 * time.Second})
	requireNoError(t, err, "run --version")
	want := "flashbrowse " + pin.Version
	if strings.TrimSpace(version) != want {
		t.Fatalf("--version printed %q, want %q", version, want)
	}
	t.Logf("--version: %q", version)

	report, err := client.Doctor(ctx, &DoctorOptions{JSON: true, RunOptions: RunOptions{Timeout: 120 * time.Second}})
	requireNoError(t, err, "run doctor --json")
	var parsed struct {
		Checks []struct {
			Check string `json:"check"`
			Level string `json:"level"`
		} `json:"checks"`
	}
	requireNoError(t, json.Unmarshal([]byte(report), &parsed), "parse the doctor report")
	if len(parsed.Checks) == 0 {
		t.Fatalf("doctor reported no checks: %s", report)
	}
	levels := make([]string, 0, len(parsed.Checks))
	for _, check := range parsed.Checks {
		levels = append(levels, check.Check+"="+check.Level)
	}
	t.Logf("doctor --json: %d checks: %s", len(parsed.Checks), strings.Join(levels, ", "))

	started = time.Now()
	mcp, err := client.StartMCPClient(ctx, nil, &MCPClientOptions{RequestTimeout: 60 * time.Second})
	requireNoError(t, err, "start the MCP server")
	defer func() { _ = mcp.Close() }()
	info2 := mcp.ServerInfo()
	if mcp.ProtocolVersion() != "2025-06-18" {
		t.Fatalf("negotiated %q, want 2025-06-18", mcp.ProtocolVersion())
	}
	if info2 == nil || info2.Name != "flashbrowse" || info2.Version != pin.Version {
		t.Fatalf("server info = %+v, want flashbrowse %s", info2, pin.Version)
	}
	listing, err := mcp.ListTools(ctx)
	requireNoError(t, err, "list the MCP tools")
	names := make([]string, 0, len(listing.Tools))
	for _, tool := range listing.Tools {
		names = append(names, tool.Name)
	}
	if len(names) != 25 {
		t.Fatalf("%d tools, want the 25 the spec lists: %v", len(names), names)
	}
	for _, required := range []string{"browser_open", "browser_act", "browser_screenshot"} {
		if !hasArg(names, required) {
			t.Fatalf("the tool surface has no %s", required)
		}
	}
	t.Logf("MCP initialize + tools/list: protocol %s, server %s %s, %d tools in %s",
		mcp.ProtocolVersion(), info2.Name, info2.Version, len(names),
		time.Since(started).Round(time.Millisecond))

	if err := mcp.Notify(ctx, "notifications/progress", map[string]any{"progressToken": "integration", "progress": 1}); err != nil {
		t.Fatalf("the server refused a notification: %v", err)
	}
	if err := mcp.Close(); err != nil {
		t.Fatalf("closing the MCP client: %v", err)
	}

	again, err := client.ResolveBinary(ctx)
	requireNoError(t, err, "resolve the verified copy again")
	if again != executable {
		t.Fatalf("resolved %s, want the verified copy %s", again, executable)
	}
	t.Logf("cache reuse: %s without downloading", again)
}

// TestIntegrationSpecMatchesTheRelease runs the repository's own generator
// against the pinned binary, so this client is checked against the same surface
// every other client reads.
func TestIntegrationSpecMatchesTheRelease(t *testing.T) {
	binary := os.Getenv("FLASHBROWSE_TEST_BINARY")
	if binary == "" {
		client := integrationClient(t)
		resolved, err := client.EnsureBinary(t.Context())
		requireNoError(t, err, "install the pinned release")
		binary = resolved
	}
	root := repoRoot(t)
	for _, arguments := range [][]string{
		{"--binary", binary, "--check", "--skip-tools"},
		{"--binary", binary, "--check"},
	} {
		command := exec.Command("python3", append([]string{filepath.Join(root, "tools", "generate_spec.py")}, arguments...)...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("spec drift: %v\n%s", err, output)
		}
	}
}
