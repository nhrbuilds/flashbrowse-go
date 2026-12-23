package flashbrowse

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeInvocation is one line of the recorder file.
type fakeInvocation struct {
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
	PID  int      `json:"pid"`
}

// repoRoot is the checkout these tests read spec/ and pins/ from, which is the
// module's own directory: the package sits at the repository root.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("could not locate the repository root: %v", err)
	}
	return root
}

// isolatedEnv is an environment with its own cache and home, and this
// process's PATH, so nothing from the machine leaks into a case.
func isolatedEnv(t *testing.T) map[string]string {
	t.Helper()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	cache := filepath.Join(base, "cache")
	for _, directory := range []string{home, cache} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatalf("could not create %s: %v", directory, err)
		}
	}
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/bin:/bin"
	}
	return map[string]string{"PATH": path, "HOME": home, "XDG_CACHE_HOME": cache}
}

// withHelper makes the test binary act as the fake CLI or the fake MCP server.
func withHelper(env map[string]string, role string) map[string]string {
	merged := make(map[string]string, len(env)+2)
	for key, value := range env {
		merged[key] = value
	}
	merged[helperEnv] = role
	return merged
}

// recorderPath is where the fake CLI appends its invocations.
func recorderPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "records.jsonl")
}

// fakeCLIOptions is a client pointed at the test binary as the CLI.
func fakeCLIOptions(t *testing.T, env map[string]string, record string) ClientOptions {
	t.Helper()
	withRecorder := map[string]string{fakeRecordEnv: record}
	for key, value := range env {
		withRecorder[key] = value
	}
	return ClientOptions{BinaryPath: os.Args[0], Env: withHelper(withRecorder, "cli")}
}

// invocations reads everything the fake CLI recorded.
func invocations(t *testing.T, path string) []fakeInvocation {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatalf("could not read %s: %v", path, err)
	}
	var entries []fakeInvocation
	for _, line := range strings.Split(strings.TrimSpace(string(contents)), "\n") {
		if line == "" {
			continue
		}
		var entry fakeInvocation
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("could not parse a recorded invocation %q: %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}

// lastArgv is the argv of the most recent invocation.
func lastArgv(t *testing.T, path string) []string {
	t.Helper()
	entries := invocations(t, path)
	if len(entries) == 0 {
		t.Fatalf("the fake CLI recorded no invocation in %s", path)
	}
	return entries[len(entries)-1].Argv
}

// copyExecutable installs a runnable copy of the test binary under a name.
func copyExecutable(t *testing.T, directory, name string) string {
	t.Helper()
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("could not create %s: %v", directory, err)
	}
	destination := filepath.Join(directory, name)
	source, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatalf("could not read the test binary: %v", err)
	}
	defer source.Close()
	target, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatalf("could not create %s: %v", destination, err)
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		t.Fatalf("could not copy %s: %v", destination, err)
	}
	if err := target.Close(); err != nil {
		t.Fatalf("could not close %s: %v", destination, err)
	}
	return destination
}

// testArchive is a tar.gz shaped like a published archive, holding this test
// binary as the executable so a downloaded copy can run and record.
func testArchive(t *testing.T) []byte {
	t.Helper()
	payload, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatalf("could not read the test binary: %v", err)
	}
	var buffer bytes.Buffer
	bundle := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(bundle)
	executable := executableName(hostOS)
	for _, member := range []struct {
		name string
		data []byte
	}{{executable, payload}, {"README.md", []byte("# flashbrowse\n")}} {
		header := &tar.Header{
			Name: member.name, Mode: 0o755, Size: int64(len(member.data)),
			Typeflag: tar.TypeReg, Format: tar.FormatPAX,
		}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatalf("could not write the test archive: %v", err)
		}
		if _, err := archive.Write(member.data); err != nil {
			t.Fatalf("could not write the test archive: %v", err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatalf("could not close the test archive: %v", err)
	}
	if err := bundle.Close(); err != nil {
		t.Fatalf("could not close the test archive: %v", err)
	}
	return buffer.Bytes()
}

// testPin is a pin describing one archive for this platform.
func testPin(t *testing.T, archive []byte, minGlibc string) *Pin {
	t.Helper()
	executable := executableName(hostOS)
	payload, err := extractFromArchive(t, archive, executable)
	if err != nil {
		t.Fatalf("could not extract the test executable: %v", err)
	}
	digest := sha256.Sum256(archive)
	binaryDigest := sha256.Sum256(payload)
	return &Pin{
		Schema:     1,
		Repository: "nhrbuilds/flashbrowse",
		Tag:        "v0.0.1",
		Version:    "0.0.1",
		ReleaseURL: "https://example.invalid/v0.0.1",
		Assets: []Asset{{
			Name: "flashbrowse-fixture.tar.gz", OS: hostOS, Arch: hostArch,
			Format: "tar.gz", Executable: executable,
			Size:   int64(len(archive)),
			SHA256: hex.EncodeToString(digest[:]), BinarySHA256: hex.EncodeToString(binaryDigest[:]),
			MinGlibc: minGlibc,
		}},
	}
}

// extractFromArchive reads one file out of a tar.gz without the resolver, so a
// test can build a pin independently of the code it is testing.
func extractFromArchive(t *testing.T, archive []byte, name string) ([]byte, error) {
	t.Helper()
	bundle, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer bundle.Close()
	members := tar.NewReader(bundle)
	for {
		header, err := members.Next()
		if err != nil {
			return nil, err
		}
		if filepath.Base(header.Name) == name {
			return io.ReadAll(members)
		}
	}
}

// serveDirectory serves a directory over loopback HTTP and returns its base URL.
func serveDirectory(t *testing.T, directory string) string {
	t.Helper()
	server := httptest.NewServer(http.FileServer(http.Dir(directory)))
	t.Cleanup(server.Close)
	return server.URL
}

// cacheExecutable is where a managed copy of an asset lives under a cache root.
func cacheExecutable(cacheRoot string, pin *Pin, asset *Asset) string {
	return filepath.Join(cacheRoot, pin.Tag, asset.OS+"-"+asset.Arch, asset.Executable)
}

// waitAlive polls a pid until it is gone, and reports whether it went.
func waitGone(t *testing.T, pid int, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return !processAlive(pid)
}

// deadPID is the process id of a process that has already exited.
func deadPID(t *testing.T) int {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=TestNoSuchTest", "-test.timeout=1s")
	command.Env = append(os.Environ(), helperEnv+"=cli", fakeModeEnv+"=version")
	if err := command.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("could not run the throwaway process: %v", err)
		}
	}
	return command.Process.Pid
}

// loopbackPort is the port an httptest server listens on.
func loopbackPort(t *testing.T, server *httptest.Server) string {
	t.Helper()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatalf("could not read the test server port: %v", err)
	}
	return port
}

// requireBinary is the native binary the binary-needing cases check the spec
// against. It reports a skip when there is none, and a failure when
// FLASHBROWSE_REQUIRE_TEST_DEPS asks for one.
func requireBinary(t *testing.T) string {
	t.Helper()
	pin, err := LoadPin()
	if err != nil {
		t.Fatalf("could not read the pin: %v", err)
	}
	want := "flashbrowse " + pin.Version
	if candidate := os.Getenv("FLASHBROWSE_TEST_BINARY"); candidate != "" {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	if found, err := exec.LookPath(executableName(hostOS)); err == nil {
		// Whatever is on PATH has to be the release this package pins: an
		// older native binary would fail these cases for the wrong reason, and
		// the pin is what the specs are supposed to describe.
		if reported, err := exec.Command(found, "--version").Output(); err == nil {
			if strings.TrimSpace(string(reported)) == want {
				return found
			}
		}
		if os.Getenv("FLASHBROWSE_REQUIRE_TEST_DEPS") == "1" {
			t.Fatalf("%s on PATH is not %s, which the pin names: set FLASHBROWSE_TEST_BINARY", found, want)
		}
		t.Skipf("%s on PATH is not %s, which the pin names (set FLASHBROWSE_TEST_BINARY)", found, want)
	}
	if os.Getenv("FLASHBROWSE_REQUIRE_TEST_DEPS") == "1" {
		t.Fatalf("no flashbrowse binary available: set FLASHBROWSE_TEST_BINARY or put %s on PATH", want)
	}
	t.Skip("no flashbrowse binary available (set FLASHBROWSE_TEST_BINARY)")
	return ""
}

// startMCPClient is an initialized MCP client over the fake server.
func startMCPClient(t *testing.T, env map[string]string, options *MCPClientOptions) *MCPClient {
	t.Helper()
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: withHelper(env, "mcp")})
	mcp, err := client.StartMCPClient(t.Context(), nil, options)
	if err != nil {
		t.Fatalf("could not start the MCP client: %v", err)
	}
	t.Cleanup(func() { _ = mcp.Close() })
	return mcp
}

func requireNoError(t *testing.T, err error, format string, args ...any) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", fmt.Sprintf(format, args...), err)
	}
}
