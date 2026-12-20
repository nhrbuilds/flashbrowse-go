package flashbrowse

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Fault injection: the fake CLI and the fake release server misbehave on
// demand, and each case pins down what the client does about it.

// tarGzOf builds an archive from named members.
func tarGzOf(t *testing.T, members map[string][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	bundle := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(bundle)
	for name, data := range members {
		header := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}
		requireNoError(t, archive.WriteHeader(header), "write %s", name)
		_, err := archive.Write(data)
		requireNoError(t, err, "write %s", name)
	}
	requireNoError(t, archive.Close(), "close the archive")
	requireNoError(t, bundle.Close(), "close the archive")
	return buffer.Bytes()
}

// zipOf builds a zip archive from named members.
func zipOf(t *testing.T, members map[string][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, data := range members {
		writer, err := archive.Create(name)
		requireNoError(t, err, "write %s", name)
		_, err = writer.Write(data)
		requireNoError(t, err, "write %s", name)
	}
	requireNoError(t, archive.Close(), "close the archive")
	return buffer.Bytes()
}

// pinForArchive is a pin over arbitrary bytes, so a case can describe a bad
// release without building a good one first.
func pinForArchive(t *testing.T, archive []byte, name, format, executable, binaryDigest, minGlibc string) *Pin {
	t.Helper()
	digest := sha256.Sum256(archive)
	return &Pin{
		Schema: 1, Repository: "nhrbuilds/flashbrowse", Tag: "v0.0.1", Version: "0.0.1",
		ReleaseURL: "https://example.invalid/v0.0.1",
		Assets: []Asset{{
			Name: name, OS: hostOS, Arch: hostArch, Format: format, Executable: executable,
			Size: int64(len(archive)), SHA256: hex.EncodeToString(digest[:]), BinarySHA256: binaryDigest,
			MinGlibc: minGlibc,
		}},
	}
}

// serveFiles serves a fixed body for every request, with a status.
func serveFiles(t *testing.T, status int, body []byte) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if status == http.StatusOK {
			writer.Header().Set("content-length", fmt.Sprint(len(body)))
		}
		writer.WriteHeader(status)
		_, _ = writer.Write(body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// TestFaultArchiveCases is one case per way a release download can be wrong.
func TestFaultArchiveCases(t *testing.T) {
	realDigest := hex.EncodeToString(sha256Sum([]byte("a real executable")))

	cases := []struct {
		name          string
		build         func(t *testing.T) (pin *Pin, baseURL string, cacheRoot string)
		wantBinary    bool
		wantMessage   string
		wantLeftovers bool
	}{
		{
			name: "HTTP 404",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := testArchive(t)
				return testPin(t, archive, ""), serveFiles(t, http.StatusNotFound, nil), t.TempDir()
			},
			wantMessage: "HTTP 404",
		},
		{
			name: "HTTP 500",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := testArchive(t)
				return testPin(t, archive, ""), serveFiles(t, http.StatusInternalServerError, nil), t.TempDir()
			},
			wantMessage: "HTTP 500",
		},
		{
			name: "connection refused",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := testArchive(t)
				return testPin(t, archive, ""), "http://127.0.0.1:1", t.TempDir()
			},
			wantMessage: "could not download",
		},
		{
			name: "a declared length larger than the pin publishes",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := testArchive(t)
				pin := testPin(t, archive, "")
				pin.Assets[0].Size = int64(len(archive)) - 100
				return pin, serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)), t.TempDir()
			},
			wantMessage: "the pin says",
		},
		{
			name: "a chunked body larger than the pin publishes",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := testArchive(t)
				pin := testPin(t, archive, "")
				pin.Assets[0].Size = int64(len(archive)) - 100
				return pin, serveChunked(t, archive), t.TempDir()
			},
			wantMessage: "more than the pinned",
		},
		{
			name: "fewer bytes than the pin publishes",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := testArchive(t)
				pin := testPin(t, archive, "")
				pin.Assets[0].Size = int64(len(archive)) + 100
				return pin, serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)), t.TempDir()
			},
			wantMessage: "arrived with",
		},
		{
			name: "an archive with no executable inside",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := tarGzOf(t, map[string][]byte{"README.md": []byte("# nothing here\n")})
				pin := pinForArchive(t, archive, "flashbrowse-fixture.tar.gz", "tar.gz", executableName(hostOS), realDigest, "")
				return pin, serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)), t.TempDir()
			},
			wantMessage: "carries no file named",
		},
		{
			name: "bytes that are not a tar.gz",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := []byte("this is not an archive at all, just some bytes\n")
				pin := pinForArchive(t, archive, "flashbrowse-fixture.tar.gz", "tar.gz", executableName(hostOS), realDigest, "")
				return pin, serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)), t.TempDir()
			},
			wantMessage: "not a readable tar.gz",
		},
		{
			name: "an executable that does not match its pinned digest",
			build: func(t *testing.T) (*Pin, string, string) {
				archive := tarGzOf(t, map[string][]byte{executableName(hostOS): []byte("not the pinned executable")})
				pin := pinForArchive(t, archive, "flashbrowse-fixture.tar.gz", "tar.gz", executableName(hostOS), realDigest, "")
				return pin, serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)), t.TempDir()
			},
			wantMessage: "hashes to",
		},
	}

	for _, oneCase := range cases {
		t.Run(oneCase.name, func(t *testing.T) {
			pin, baseURL, cacheRoot := oneCase.build(t)
			client := NewClient(&ClientOptions{
				Env: isolatedEnv(t), Pin: pin, CacheDir: cacheRoot,
				DownloadBaseURL: baseURL, DownloadTimeout: 5 * time.Second,
			})
			_, err := client.EnsureBinary(t.Context())
			var binaryErr *BinaryError
			if !errors.As(err, &binaryErr) {
				t.Fatalf("err = %v, want a *BinaryError", err)
			}
			if !strings.Contains(err.Error(), oneCase.wantMessage) {
				t.Fatalf("message %q does not mention %q", err.Error(), oneCase.wantMessage)
			}
			if found, _ := filepath.Glob(filepath.Join(cacheRoot, "*", "*", executableName(hostOS))); len(found) != 0 {
				t.Fatalf("a refused install left an executable behind: %v", found)
			}
		})
	}
}

// serveChunked serves a body with no declared length, so the client has to
// notice the overflow while it streams.
func serveChunked(t *testing.T, body []byte) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
		flusher, ok := writer.(http.Flusher)
		if ok {
			flusher.Flush()
		}
		_, _ = writer.Write(body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// writeArchive puts an archive in a served directory and returns it.
func writeArchive(t *testing.T, name string, archive []byte) string {
	t.Helper()
	directory := t.TempDir()
	requireNoError(t, os.WriteFile(filepath.Join(directory, name), archive, 0o644), "serve %s", name)
	return directory
}

// TestFaultZipArchiveWorks is the positive control for the archive cases: the
// zip path of the resolver is exercised, not only the tar.gz one. The Windows
// release ships a zip, so a tar.gz-only client would break there.
func TestFaultZipArchiveWorks(t *testing.T) {
	payload, err := os.ReadFile(os.Args[0])
	requireNoError(t, err, "read the test binary")
	archive := zipOf(t, map[string][]byte{executableName(hostOS): payload})
	pin := pinForArchive(t, archive, "flashbrowse-fixture.zip", "zip",
		executableName(hostOS), hex.EncodeToString(sha256Sum(payload)), "")
	cacheRoot := t.TempDir()
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, CacheDir: cacheRoot,
		DownloadBaseURL: serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)),
	})
	installed, err := client.EnsureBinary(t.Context())
	requireNoError(t, err, "install from a zip archive")
	digest, err := fileSHA256(installed)
	requireNoError(t, err, "hash the installed executable")
	if digest != pin.Assets[0].BinarySHA256 {
		t.Fatalf("the installed executable does not match the pin")
	}
}

// TestFaultExitCodes maps a child exit code onto the client's error, one case
// per code an agent is likely to meet.
func TestFaultExitCodes(t *testing.T) {
	codes := []int{1, 2, 64, 126, 127, 130, 137}
	for _, code := range codes {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			env := isolatedEnv(t)
			env[fakeModeEnv] = "exit"
			env["FAKE_EXIT"] = fmt.Sprint(code)
			client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
			_, err := client.Run(t.Context(), []string{"--version"}, nil)
			var failure *Error
			if !errors.As(err, &failure) {
				t.Fatalf("err = %v, want a *Error", err)
			}
			if failure.ExitCode != code {
				t.Fatalf("ExitCode = %d, want %d", failure.ExitCode, code)
			}
			if failure.Signal != 0 {
				t.Fatalf("Signal = %d, want 0 for an exit code", failure.Signal)
			}
			if !strings.Contains(failure.Stderr, "failing on purpose") {
				t.Fatalf("Stderr = %q, want the child's own message", failure.Stderr)
			}
			if !strings.Contains(failure.Message, fmt.Sprint(code)) {
				t.Fatalf("message %q does not name the code", failure.Message)
			}
		})
	}
}

// TestFaultMissingExecutable is the missing binary case: the client names the
// path it tried and does not hide the reason.
func TestFaultMissingExecutable(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-here")
	client := NewClient(&ClientOptions{BinaryPath: missing, Env: isolatedEnv(t)})
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if !strings.Contains(err.Error(), missing) {
		t.Fatalf("the refusal does not name the path: %v", err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the failure does not carry the underlying cause: %v", err)
	}
	if failure.BinaryPath != missing {
		t.Fatalf("BinaryPath = %q, want %q", failure.BinaryPath, missing)
	}
}

// TestFaultNonExecutableFile is the non-executable case: a file that is not
// runnable fails with a start error, not a silent empty result.
func TestFaultNonExecutableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flashbrowse")
	requireNoError(t, os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o644), "write the file")
	client := NewClient(&ClientOptions{BinaryPath: path, Env: isolatedEnv(t)})
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	if err == nil {
		t.Fatalf("a non-executable file was run")
	}
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("the refusal does not name the path: %v", err)
	}
}

// TestFaultDirectoryAsExecutable is the same fault with a directory: the client
// must report a start failure rather than recurse or hang.
func TestFaultDirectoryAsExecutable(t *testing.T) {
	client := NewClient(&ClientOptions{BinaryPath: t.TempDir(), Env: isolatedEnv(t)})
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
}

// TestFaultUnexpectedVersionOutput is the wrong --version case: the client
// returns what the binary wrote, because it does not own that string.
func TestFaultUnexpectedVersionOutput(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "custom-version"
	env["FAKE_VERSION"] = "flashbrowse 0.0.0-dev\n"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	output, err := client.Run(t.Context(), []string{"--version"}, nil)
	requireNoError(t, err, "run")
	if output != "flashbrowse 0.0.0-dev\n" {
		t.Fatalf("output = %q, want the binary's own bytes", output)
	}
}

// TestFaultStderrFloodKeepsTheTail is the stderr flood case: the client reports
// a bounded excerpt of what a chatty child wrote, and still reports its code.
func TestFaultStderrFloodKeepsTheTail(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "stderr-flood"
	env["FAKE_BYTES"] = fmt.Sprint(4 << 20)
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if failure.ExitCode != 3 {
		t.Fatalf("ExitCode = %d, want 3", failure.ExitCode)
	}
	if len(failure.Stderr) > stderrExcerptBytes+len(truncatedPrefix)+16 {
		t.Fatalf("Stderr is %d bytes, want an excerpt", len(failure.Stderr))
	}
	if !strings.Contains(failure.Stderr, "END-OF-STDERR") {
		t.Fatalf("the excerpt dropped the last line: %q", failure.Stderr)
	}
}

// TestFaultSignalDeathIsReported is the signalled case: a child killed by a
// signal reports the signal, not an exit code.
func TestFaultSignalDeathIsReported(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "self-signal"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if failure.Signal != int(syscall.SIGTERM) {
		t.Fatalf("Signal = %d, want %d", failure.Signal, int(syscall.SIGTERM))
	}
	if failure.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0 for a signalled child", failure.ExitCode)
	}
}

// TestFaultIgnoredTerminationIsEscalated is the child that refuses to stop: a
// SIGTERM it ignores must not hang the call, and the process must be gone.
func TestFaultIgnoredTerminationIsEscalated(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	env[fakeModeEnv] = "ignore-term"
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	started := time.Now()
	_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{Timeout: 400 * time.Millisecond})
	var timeoutErr *TimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *TimeoutError", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the escalation took %s", elapsed)
	}
	entries := invocations(t, record)
	if len(entries) == 0 {
		t.Fatalf("the fake CLI recorded no invocation")
	}
	if !waitGone(t, entries[0].PID, 5*time.Second) {
		t.Fatalf("pid %d survived the escalation", entries[0].PID)
	}
}

// TestFaultUnwritableCacheIsADependencyError is the "cannot install" case: the
// client names the cache it could not write instead of failing obscurely.
func TestFaultUnwritableCacheIsADependencyError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	requireNoError(t, os.WriteFile(blocker, []byte("not a directory\n"), 0o644), "write the blocker")
	archive := testArchive(t)
	pin := testPin(t, archive, "")
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, CacheDir: filepath.Join(blocker, "cache"),
		DownloadBaseURL: serveDirectory(t, writeArchive(t, pin.Assets[0].Name, archive)),
	})
	_, err := client.EnsureBinary(t.Context())
	var dependencyErr *DependencyError
	if !errors.As(err, &dependencyErr) {
		t.Fatalf("err = %v, want a *DependencyError", err)
	}
	if !strings.Contains(err.Error(), "cache") {
		t.Fatalf("the refusal does not name the cache: %v", err)
	}
}
