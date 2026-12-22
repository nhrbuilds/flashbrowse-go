package flashbrowse

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Every case below is one promise of spec/conformance.json, named after its id.
// TestTheContractIsFullyImplemented fails when the contract and this file
// disagree, so a case cannot be dropped without noticing.

// -- C01..C10: binary resolution ------------------------------------------------

func TestC01ConfiguredExecutableWins(t *testing.T) {
	ctx := t.Context()
	record := recorderPath(t)
	competitor := t.TempDir()
	copyExecutable(t, competitor, executableName(hostOS))
	env := isolatedEnv(t)
	env["PATH"] = competitor + string(os.PathListSeparator) + env["PATH"]

	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	output, err := client.Run(ctx, []string{"--version"}, nil)
	requireNoError(t, err, "run")
	if output != `["--version"]` {
		t.Fatalf("the configured executable did not run: %q", output)
	}
	if argv := lastArgv(t, record); !reflect.DeepEqual(argv, []string{"--version"}) {
		t.Fatalf("argv = %v, want [--version]", argv)
	}
}

func TestC02EnvironmentVariableIsTheFallback(t *testing.T) {
	ctx := t.Context()
	record := recorderPath(t)
	first := copyExecutable(t, t.TempDir(), "first")
	second := copyExecutable(t, t.TempDir(), "second")
	env := isolatedEnv(t)
	env["FLASHBROWSE_BIN"] = first
	env[fakeRecordEnv] = record
	env[helperEnv] = "cli"

	fromEnv := NewClient(&ClientOptions{Env: env})
	_, err := fromEnv.Run(ctx, []string{"--version"}, nil)
	requireNoError(t, err, "run through FLASHBROWSE_BIN")
	if len(invocations(t, record)) != 1 {
		t.Fatalf("FLASHBROWSE_BIN did not run the configured executable")
	}

	explicit := NewClient(&ClientOptions{BinaryPath: second, Env: env})
	_, err = explicit.Run(ctx, []string{"--version"}, nil)
	requireNoError(t, err, "run through the configured path")
	entries := invocations(t, record)
	if len(entries) != 2 {
		t.Fatalf("the explicit path did not win over the variable: %d invocations", len(entries))
	}
}

func TestC03PathIsSearchedForTheRealExecutable(t *testing.T) {
	skipped := t.TempDir()
	blocked := filepath.Join(skipped, executableName(hostOS))
	if err := os.WriteFile(blocked, []byte("#!/bin/sh\nexit 1\n"), 0o644); err != nil {
		t.Fatalf("could not write the non-executable: %v", err)
	}
	executable := copyExecutable(t, t.TempDir(), executableName(hostOS))
	env := isolatedEnv(t)
	env["PATH"] = skipped + string(os.PathListSeparator) + filepath.Dir(executable)

	client := NewClient(&ClientOptions{Env: withHelper(env, "cli")})
	resolved, err := client.ResolveBinary(t.Context())
	requireNoError(t, err, "resolve")
	if resolved != executable {
		t.Fatalf("resolved %s, want %s", resolved, executable)
	}
}

func TestC04AJavaScriptShimIsRefused(t *testing.T) {
	directory := t.TempDir()
	shim := filepath.Join(directory, executableName(hostOS))
	if err := os.WriteFile(shim, []byte("#!/usr/bin/env node\nconsole.log('shim')\n"), 0o755); err != nil {
		t.Fatalf("could not write the shim: %v", err)
	}
	env := isolatedEnv(t)
	env["PATH"] = directory

	client := NewClient(&ClientOptions{Env: withHelper(env, "cli")})
	_, err := client.ResolveBinary(t.Context())
	var binaryErr *BinaryError
	if !errors.As(err, &binaryErr) {
		t.Fatalf("err = %v, want a *BinaryError", err)
	}
	message := err.Error()
	if !strings.Contains(message, "shim") || !strings.Contains(message, "FLASHBROWSE_BIN") {
		t.Fatalf("the refusal names neither remedy: %s", message)
	}
}

func TestC05AVerifiedCacheIsReusedWithoutDownload(t *testing.T) {
	ctx := t.Context()
	record := recorderPath(t)
	archive := testArchive(t)
	pin := testPin(t, archive, "")
	asset := pin.AssetFor(hostOS, hostArch)
	if asset == nil {
		t.Fatalf("the test pin publishes no asset for %s/%s", hostOS, hostArch)
	}
	cache := t.TempDir()
	cacheRoot := filepath.Join(cache, "flashbrowse-go")
	cached := cacheExecutable(cacheRoot, pin, asset)
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatalf("could not create the cache: %v", err)
	}
	copyExecutable(t, filepath.Dir(cached), asset.Executable)

	env := isolatedEnv(t)
	env[fakeRecordEnv] = record
	env[helperEnv] = "cli"
	client := NewClient(&ClientOptions{
		Env: withHelper(env, "cli"), Pin: pin, CacheDir: cacheRoot,
		DownloadBaseURL: "http://127.0.0.1:1", DownloadTimeout: time.Second,
	})
	output, err := client.Run(ctx, []string{"--version"}, nil)
	requireNoError(t, err, "run from the verified cache")
	if output != `["--version"]` {
		t.Fatalf("the cached executable did not run: %q", output)
	}
	if argv := lastArgv(t, record); !reflect.DeepEqual(argv, []string{"--version"}) {
		t.Fatalf("argv = %v, want [--version]", argv)
	}
}

func TestC06ACorruptedCacheIsReplaced(t *testing.T) {
	archive := testArchive(t)
	pin := testPin(t, archive, "")
	asset := pin.AssetFor(hostOS, hostArch)
	cacheRoot := filepath.Join(t.TempDir(), "flashbrowse-go")
	cached := cacheExecutable(cacheRoot, pin, asset)
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatalf("could not create the cache: %v", err)
	}
	if err := os.WriteFile(cached, []byte("#!/bin/sh\necho tampered\n"), 0o755); err != nil {
		t.Fatalf("could not plant the corrupted cache: %v", err)
	}
	served := t.TempDir()
	if err := os.WriteFile(filepath.Join(served, asset.Name), archive, 0o644); err != nil {
		t.Fatalf("could not write the served archive: %v", err)
	}
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, CacheDir: cacheRoot,
		DownloadBaseURL: serveDirectory(t, served),
	})
	resolved, err := client.ResolveBinary(t.Context())
	requireNoError(t, err, "resolve with a corrupted cache")
	if resolved != cached {
		t.Fatalf("resolved %s, want the cache entry %s", resolved, cached)
	}
	digest, err := fileSHA256(resolved)
	requireNoError(t, err, "hash the replaced cache entry")
	if digest != asset.BinarySHA256 {
		t.Fatalf("the cache entry still holds the tampered bytes")
	}
}

func TestC07AnArchiveWithTheWrongDigestIsRefused(t *testing.T) {
	archive := testArchive(t)
	pin := testPin(t, archive, "")
	asset := pin.AssetFor(hostOS, hostArch)
	corrupted := make([]byte, len(archive))
	copy(corrupted, archive)
	corrupted[len(corrupted)-1] ^= 0xff
	served := t.TempDir()
	if err := os.WriteFile(filepath.Join(served, asset.Name), corrupted, 0o644); err != nil {
		t.Fatalf("could not write the served archive: %v", err)
	}
	cacheRoot := filepath.Join(t.TempDir(), "flashbrowse-go")
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, CacheDir: cacheRoot,
		DownloadBaseURL: serveDirectory(t, served),
	})
	_, err := client.EnsureBinary(t.Context())
	var verificationErr *VerificationError
	if !errors.As(err, &verificationErr) {
		t.Fatalf("err = %v, want a *VerificationError", err)
	}
	if found, _ := filepath.Glob(filepath.Join(cacheRoot, "*", "*", asset.Executable)); len(found) != 0 {
		t.Fatalf("a refused archive left an executable behind: %v", found)
	}
}

func TestC08AnArchiveOfTheWrongLengthIsRefusedBeforeExtraction(t *testing.T) {
	archive := testArchive(t)
	pin := testPin(t, archive, "")
	asset := pin.AssetFor(hostOS, hostArch)
	served := t.TempDir()
	if err := os.WriteFile(filepath.Join(served, asset.Name), archive[:len(archive)-10], 0o644); err != nil {
		t.Fatalf("could not write the truncated archive: %v", err)
	}
	cacheRoot := filepath.Join(t.TempDir(), "flashbrowse-go")
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, CacheDir: cacheRoot,
		DownloadBaseURL: serveDirectory(t, served),
	})
	_, err := client.EnsureBinary(t.Context())
	var verificationErr *VerificationError
	if !errors.As(err, &verificationErr) {
		t.Fatalf("err = %v, want a *VerificationError", err)
	}
	if found, _ := filepath.Glob(filepath.Join(cacheRoot, "*", "*", asset.Executable)); len(found) != 0 {
		t.Fatalf("a refused archive was extracted: %v", found)
	}
}

func TestC09AnUnsupportedPlatformIsNamed(t *testing.T) {
	client := NewClient(&ClientOptions{Env: isolatedEnv(t)})
	client.resolver.osName = "solaris"
	client.resolver.arch = "sparc"
	_, err := client.EnsureBinary(t.Context())
	var binaryErr *BinaryError
	if !errors.As(err, &binaryErr) {
		t.Fatalf("err = %v, want a *BinaryError", err)
	}
	message := err.Error()
	if !strings.Contains(message, "solaris") || !strings.Contains(message, "sparc") {
		t.Fatalf("the refusal names neither the os nor the arch: %s", message)
	}
}

func TestC10AnOldGlibcIsRefusedWithBothVersions(t *testing.T) {
	archive := testArchive(t)
	pin := testPin(t, archive, "2.39")
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, DownloadBaseURL: "http://127.0.0.1:1", DownloadTimeout: time.Second,
	})
	client.resolver.glibc = func() (string, glibcState) { return "2.17", glibcPresent }
	_, err := client.EnsureBinary(t.Context())
	var binaryErr *BinaryError
	if !errors.As(err, &binaryErr) {
		t.Fatalf("err = %v, want a *BinaryError", err)
	}
	message := err.Error()
	if !strings.Contains(message, "2.39") || !strings.Contains(message, "2.17") {
		t.Fatalf("the refusal names only one version: %s", message)
	}
}

// -- C11..C14: the process layer ------------------------------------------------

func TestC11StdoutIsReturnedUntouched(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "raw"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	output, err := client.Run(t.Context(), []string{"--version"}, nil)
	requireNoError(t, err, "run")
	if output != "flashbrowse 1.13.0 \n\n" {
		t.Fatalf("stdout was altered: %q", output)
	}
}

func TestC12AFailingCommandReportsItsExitCode(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "fail"
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if failure.ExitCode != 3 {
		t.Fatalf("ExitCode = %d, want 3", failure.ExitCode)
	}
	if !strings.Contains(failure.Stderr, "boom") {
		t.Fatalf("Stderr = %q, want the child's stderr", failure.Stderr)
	}
	if !reflect.DeepEqual(failure.Command, []string{"--version"}) {
		t.Fatalf("Command = %v, want [--version]", failure.Command)
	}
}

func TestC13OutputPastTheLimitStopsTheChild(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "flood"
	env["FAKE_BYTES"] = fmt.Sprint(8 << 20)
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))
	started := time.Now()
	_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{MaxOutputBytes: 4096})
	var limitErr *OutputLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("err = %v, want an *OutputLimitError", err)
	}
	if elapsed := time.Since(started); elapsed > 20*time.Second {
		t.Fatalf("the child was drained instead of stopped: %s", elapsed)
	}
}

func TestC14ATimeoutEndsTheProcess(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	env[fakeModeEnv] = "hang"
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	_, err := client.Run(t.Context(), []string{"--version"}, &RunOptions{Timeout: 500 * time.Millisecond})
	var timeoutErr *TimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *TimeoutError", err)
	}
	entries := invocations(t, record)
	if len(entries) == 0 {
		t.Fatalf("the fake CLI recorded no invocation")
	}
	if !waitGone(t, entries[0].PID, 5*time.Second) {
		t.Fatalf("pid %d is still running after its timeout", entries[0].PID)
	}
}

// -- C15..C21: the typed surface ------------------------------------------------

func TestC15GlobalFlagsPrecedeTheCommandWord(t *testing.T) {
	record := recorderPath(t)
	options := fakeCLIOptions(t, isolatedEnv(t), record)
	options.Engine = EngineFirefox
	client := NewClient(&options)
	_, err := client.Run(t.Context(), []string{"open", "example.com"}, nil)
	requireNoError(t, err, "run")
	argv := lastArgv(t, record)
	if len(argv) < 3 || !reflect.DeepEqual(argv[:3], []string{"--engine", "firefox", "open"}) {
		t.Fatalf("argv = %v, want the engine flags before the command", argv)
	}
	_ = record
}

func TestC16ValuesThatReadAsFlagsAreJoined(t *testing.T) {
	record := recorderPath(t)
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), record)))
	_, err := client.Open(t.Context(), "example.com", &OpenOptions{
		TreeOptions: TreeOptions{Out: Ptr(""), OutlineOptions: OutlineOptions{Section: Ptr("-odd")}},
	})
	requireNoError(t, err, "open")
	argv := lastArgv(t, record)
	if !hasArg(argv, "--out=") {
		t.Fatalf("an empty value was not joined: %v", argv)
	}
	if !hasArg(argv, "--section=-odd") {
		t.Fatalf("a value that reads as a flag was not joined: %v", argv)
	}
}

func TestC17OptionalBooleansAreAlwaysExplicit(t *testing.T) {
	record := recorderPath(t)
	options := fakeCLIOptions(t, isolatedEnv(t), record)
	options.NoSandbox = Ptr(true)
	options.AllowFile = Ptr(false)
	client := NewClient(&options)
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	requireNoError(t, err, "run")
	argv := lastArgv(t, record)
	if !hasArg(argv, "--no-sandbox=true") || !hasArg(argv, "--allow-file=false") {
		t.Fatalf("an explicit boolean was not spelled out: %v", argv)
	}

	plain := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), record)))
	_, err = plain.Run(t.Context(), []string{"--version"}, nil)
	requireNoError(t, err, "run")
	for _, argument := range lastArgv(t, record) {
		if strings.HasPrefix(argument, "--no-sandbox") || strings.HasPrefix(argument, "--allow-file") {
			t.Fatalf("an unset boolean was rendered: %v", lastArgv(t, record))
		}
	}
}

func TestC18OpenRendersItsArgumentsInOrder(t *testing.T) {
	record := recorderPath(t)
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), record)))
	_, err := client.Open(t.Context(), "example.com", &OpenOptions{
		SessionID:   Ptr("demo"),
		CDPURL:      Ptr("ws://127.0.0.1:9222/devtools/browser/x"),
		BidiURL:     Ptr("ws://127.0.0.1:9223"),
		UserDataDir: Ptr("/tmp/profile"),
		TreeOptions: TreeOptions{
			Geometry: true, MaxDepth: Ptr(3), Target: Ptr(5), Out: Ptr("/tmp/tree.txt"),
			OutlineOptions: OutlineOptions{AutoOutlineTokens: Ptr(100), Section: Ptr("s2"), Outline: true},
		},
	})
	requireNoError(t, err, "open")
	want := []string{
		"open", "example.com",
		"--session-id", "demo",
		"--cdp-url", "ws://127.0.0.1:9222/devtools/browser/x",
		"--bidi-url", "ws://127.0.0.1:9223",
		"--user-data-dir", "/tmp/profile",
		"--geometry", "--max-depth", "3", "--target", "5", "--out", "/tmp/tree.txt",
		"--auto-outline-tokens", "100", "--section", "s2", "--outline",
	}
	if argv := lastArgv(t, record); !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv =\n%v\nwant\n%v", argv, want)
	}
}

func TestC19ActTakesTheActionIDPositionally(t *testing.T) {
	record := recorderPath(t)
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), record)))
	_, err := client.Act(t.Context(), 7, &ActOptions{
		SessionID: "demo", Action: ActionFill, Value: Ptr("text"),
		OutlineOptions: OutlineOptions{AutoOutlineTokens: Ptr(100), Section: Ptr("s2"), Outline: true},
	})
	requireNoError(t, err, "act")
	want := []string{
		"act", "7", "--session-id", "demo", "--action", "fill", "--value", "text",
		"--auto-outline-tokens", "100", "--section", "s2", "--outline",
	}
	if argv := lastArgv(t, record); !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv =\n%v\nwant\n%v", argv, want)
	}
	for _, forbidden := range []string{"--geometry", "--max-depth", "--target", "--out"} {
		if hasArg(lastArgv(t, record), forbidden) {
			t.Fatalf("act rendered a flag it does not accept: %s", forbidden)
		}
	}
}

func TestC20UpdateOnlyChecks(t *testing.T) {
	record := recorderPath(t)
	client := NewClient(Ptr(fakeCLIOptions(t, isolatedEnv(t), record)))
	_, err := client.Update(t.Context(), nil)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if len(invocations(t, record)) != 0 {
		t.Fatalf("update without check spawned the binary")
	}
	_, err = client.Update(t.Context(), &UpdateOptions{Check: true})
	requireNoError(t, err, "update --check")
	if argv := lastArgv(t, record); !reflect.DeepEqual(argv, []string{"update", "--check"}) {
		t.Fatalf("argv = %v, want [update --check]", argv)
	}
}

func TestC21AnInvalidChoiceIsRefusedBeforeSpawning(t *testing.T) {
	record := recorderPath(t)
	options := fakeCLIOptions(t, isolatedEnv(t), record)
	options.Engine = Engine("webkit")
	client := NewClient(&options)
	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	if err == nil {
		t.Fatalf("an invalid engine was accepted")
	}
	if !strings.Contains(err.Error(), "chrome, chromium, firefox") {
		t.Fatalf("the refusal does not list the allowed values: %v", err)
	}
	if len(invocations(t, record)) != 0 {
		t.Fatalf("an invalid option still spawned the binary")
	}
}

// -- C22..C27: sessions ---------------------------------------------------------

func TestC22AnUnusableSessionIDIsPassedThrough(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	_, err := client.Open(t.Context(), "example.com", &OpenOptions{SessionID: Ptr("not a session id")})
	requireNoError(t, err, "open")
	argv := lastArgv(t, record)
	index := -1
	for position, argument := range argv {
		if argument == "--session-id" {
			index = position
		}
	}
	if index < 0 || argv[index+1] != "not a session id" {
		t.Fatalf("the unusable session id was not passed through: %v", argv)
	}
	sessions := filepath.Join(env["XDG_CACHE_HOME"], "flashbrowse", "sessions")
	if found, _ := filepath.Glob(filepath.Join(sessions, "*.open.lock")); len(found) != 0 {
		t.Fatalf("an unusable session id was locked: %v", found)
	}
}

func TestC23ALiveSessionRefusesASecondOpen(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	sessionPath := persistentSessionPath("demo", client.resolver.env, "")
	if sessionPath == "" {
		t.Fatalf("no session path for a valid id")
	}
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		t.Fatalf("could not create the session directory: %v", err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"schema":4,"engine":"chrome","pid":4242}`), 0o644); err != nil {
		t.Fatalf("could not write the session record: %v", err)
	}
	previous := sessionRecordLive
	sessionRecordLive = func(*sessionRecord) bool { return true }
	t.Cleanup(func() { sessionRecordLive = previous })

	_, err := client.Open(t.Context(), "example.com", &OpenOptions{SessionID: Ptr("demo")})
	var sessionErr *SessionError
	if !errors.As(err, &sessionErr) {
		t.Fatalf("err = %v, want a *SessionError", err)
	}
	if len(invocations(t, record)) != 0 {
		t.Fatalf("a taken session still spawned the binary")
	}
}

func TestC24ALockLeftByADeadProcessIsStolen(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	sessionPath := persistentSessionPath("demo", client.resolver.env, "")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		t.Fatalf("could not create the session directory: %v", err)
	}
	lock := sessionPath + ".open.lock"
	staleRecord := fmt.Sprintf(`{"pid":%d,"token":"stale"}`, deadPID(t))
	if err := os.WriteFile(lock, []byte(staleRecord), 0o644); err != nil {
		t.Fatalf("could not write the stale lock: %v", err)
	}
	_, err := client.Open(t.Context(), "example.com", &OpenOptions{SessionID: Ptr("demo")})
	requireNoError(t, err, "open with a stale lock")
	argv := lastArgv(t, record)
	if len(argv) < 2 || argv[0] != "open" || argv[1] != "example.com" {
		t.Fatalf("argv = %v, want the open command", argv)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stolen lock was left behind")
	}
}

func TestC25AnUnreadableRecordIsAnError(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	sessionPath := persistentSessionPath("demo", client.resolver.env, "")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		t.Fatalf("could not create the session directory: %v", err)
	}
	if err := os.WriteFile(sessionPath, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("could not write the unreadable record: %v", err)
	}
	_, err := client.Open(t.Context(), "example.com", &OpenOptions{SessionID: Ptr("demo")})
	var sessionErr *SessionError
	if !errors.As(err, &sessionErr) {
		t.Fatalf("err = %v, want a *SessionError", err)
	}
	if !strings.Contains(err.Error(), sessionPath) {
		t.Fatalf("the refusal does not name the record path: %v", err)
	}
	if len(invocations(t, record)) != 0 {
		t.Fatalf("an unreadable record still spawned the binary")
	}
}

func TestC26CloseRemovesTheRecordAndClosesAnAttachedTab(t *testing.T) {
	record := recorderPath(t)
	seen := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		seen <- request.URL.Path
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("ok"))
	}))
	defer server.Close()

	env := isolatedEnv(t)
	env["FAKE_DELETE_SESSION"] = "1"
	client := NewClient(Ptr(fakeCLIOptions(t, env, record)))
	sessionPath := persistentSessionPath("demo", client.resolver.env, "")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		t.Fatalf("could not create the session directory: %v", err)
	}
	payload := fmt.Sprintf(
		`{"schema":4,"engine":"chrome","pid":0,"browser_ws_url":"ws://127.0.0.1:%s/devtools/browser/abc","target_id":"T1"}`,
		loopbackPort(t, server),
	)
	if err := os.WriteFile(sessionPath, []byte(payload), 0o644); err != nil {
		t.Fatalf("could not write the attached record: %v", err)
	}
	_, err := client.Close(t.Context(), &CloseOptions{SessionID: "demo"})
	requireNoError(t, err, "close")
	select {
	case path := <-seen:
		if path != "/json/close/T1" {
			t.Fatalf("the client asked for %q, want /json/close/T1", path)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("the attached tab was never closed")
	}
	if argv := lastArgv(t, record); !reflect.DeepEqual(argv, []string{"close", "--session-id", "demo"}) {
		t.Fatalf("argv = %v, want the close command", argv)
	}
	if _, err := os.Stat(sessionPath + ".open.lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the session lock was left behind")
	}
	if sessionReservation(sessionPath) != "" {
		t.Fatalf("the session is still reserved")
	}
}

func TestC27RecordsLiveWhereTheCLIPutsThem(t *testing.T) {
	env := isolatedEnv(t)
	want := filepath.Join(env["XDG_CACHE_HOME"], "flashbrowse", "sessions", "demo.json")
	if got := persistentSessionPath("demo", env, "/"); got != want {
		t.Fatalf("session path = %s, want %s", got, want)
	}
	if got := persistentSessionPath("bad id", env, "/"); got != "" {
		t.Fatalf("an unusable id still produced a path: %s", got)
	}
}

// -- C28..C35: the MCP client ---------------------------------------------------

func TestC28InitializeNegotiatesARevision(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), nil)
	if got := client.ProtocolVersion(); got != "2025-06-18" {
		t.Fatalf("negotiated %q, want 2025-06-18", got)
	}
	info := client.ServerInfo()
	if info == nil || info.Name != "fake-flashbrowse" || info.Version != "9.9.9" {
		t.Fatalf("server info = %+v, want the fake server", info)
	}
	for _, version := range []string{"2025-03-26", "2024-11-05"} {
		env := isolatedEnv(t)
		env["FAKE_MCP_PROTOCOL"] = version
		other := startMCPClient(t, env, nil)
		if got := other.ProtocolVersion(); got != version {
			t.Fatalf("negotiated %q, want %q", got, version)
		}
	}
}

func TestC29ListToolsReturnsTheWholeSurface(t *testing.T) {
	ctx := t.Context()
	client := startMCPClient(t, isolatedEnv(t), nil)
	listing, err := client.ListTools(ctx)
	requireNoError(t, err, "list tools")
	if len(listing.Tools) != 6 {
		t.Fatalf("%d tools, want 6", len(listing.Tools))
	}
	for _, tool := range listing.Tools {
		if tool.Name == "" || tool.Description == "" || tool.InputSchema == nil {
			t.Fatalf("tool %q is incomplete", tool.Name)
		}
	}
	env := isolatedEnv(t)
	env["FAKE_MCP_PAGE_TOOLS"] = "1"
	paged := startMCPClient(t, env, nil)
	pagedListing, err := paged.ListTools(ctx)
	requireNoError(t, err, "list tools across pages")
	if len(pagedListing.Tools) != 6 {
		t.Fatalf("%d tools across two pages, want 6", len(pagedListing.Tools))
	}
}

func TestC30CallToolReturnsResultsIncludingFailures(t *testing.T) {
	ctx := t.Context()
	client := startMCPClient(t, isolatedEnv(t), nil)
	echoed, err := client.CallTool(ctx, "echo", map[string]any{"text": "hi"})
	requireNoError(t, err, "call echo")
	if len(echoed.Content) != 1 {
		t.Fatalf("echo returned %d content items", len(echoed.Content))
	}
	text, ok := echoed.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("echo returned %T, want text content", echoed.Content[0])
	}
	if text.Text != `{"text":"hi"}` {
		t.Fatalf("echo returned %q", text.Text)
	}
	failure, err := client.CallTool(ctx, "isfailure", nil)
	requireNoError(t, err, "call a failing tool")
	if !failure.IsError {
		t.Fatalf("a tool-level failure was swallowed")
	}
}

func TestC31AJSONRPCErrorCarriesCodeMethodAndData(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), nil)
	_, err := client.CallTool(t.Context(), "fail", nil)
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
	if mcpErr.Code != -32602 {
		t.Fatalf("Code = %d, want -32602", mcpErr.Code)
	}
	if mcpErr.Method != "tools/call" {
		t.Fatalf("Method = %q, want tools/call", mcpErr.Method)
	}
	var data map[string]any
	if err := json.Unmarshal(mcpErr.Data, &data); err != nil {
		t.Fatalf("Data is not JSON: %v", err)
	}
	if data["tool"] != "fail" || data["reason"] != "deliberate" {
		t.Fatalf("Data = %v, want the server's payload", data)
	}
	if !strings.Contains(err.Error(), "invalid params") {
		t.Fatalf("the message is not the server's: %v", err)
	}
}

func TestC32ARequestTimeoutRaisesTheMCPTimeout(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), &MCPClientOptions{
		RequestTimeout: 500 * time.Millisecond, ShutdownTimeout: 300 * time.Millisecond,
	})
	_, err := client.CallTool(t.Context(), "slow", map[string]any{"seconds": 2})
	var timeoutErr *MCPTimeoutError
	if !errors.As(err, &timeoutErr) {
		t.Fatalf("err = %v, want a *MCPTimeoutError", err)
	}
	if !strings.Contains(err.Error(), "tools/call") {
		t.Fatalf("the timeout does not name the method: %v", err)
	}
}

func TestC33AnOversizedLineFailsTheConnection(t *testing.T) {
	client := startMCPClient(t, isolatedEnv(t), &MCPClientOptions{
		MaxLineBytes: 1024, MaxResponseLineBytes: 1024,
	})
	_, err := client.CallTool(t.Context(), "big", map[string]any{"bytes": 65536})
	var mcpErr *MCPError
	if !errors.As(err, &mcpErr) {
		t.Fatalf("err = %v, want a *MCPError", err)
	}
	if !strings.Contains(err.Error(), "1024") {
		t.Fatalf("the failure does not name the byte limit: %v", err)
	}
}

func TestC34CloseIsIdempotentAndStopsTheServer(t *testing.T) {
	env := isolatedEnv(t)
	client := NewClient(&ClientOptions{BinaryPath: os.Args[0], Env: withHelper(env, "mcp")})
	mcp, err := client.StartMCPClient(t.Context(), nil, nil)
	requireNoError(t, err, "start the MCP client")
	pid := mcp.Pid()
	if pid == 0 {
		t.Fatalf("the MCP client reports no server pid")
	}
	if err := mcp.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := mcp.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if !waitGone(t, pid, 5*time.Second) {
		t.Fatalf("the MCP server is still running after close")
	}
}

func TestC35NotifyReachesTheServer(t *testing.T) {
	env := isolatedEnv(t)
	log := filepath.Join(t.TempDir(), "notifications.jsonl")
	env[fakeLogEnv] = log
	client := startMCPClient(t, env, nil)
	requireNoError(t, client.Notify(t.Context(), "notifications/progress", map[string]any{
		"progressToken": "t", "progress": 1,
	}), "notify")
	if _, err := client.CallTool(t.Context(), "echo", map[string]any{}); err != nil {
		t.Fatalf("the server stopped answering after the notification: %v", err)
	}
	contents, err := os.ReadFile(log)
	requireNoError(t, err, "read the notification log")
	if !strings.Contains(string(contents), "notifications/progress") {
		t.Fatalf("the server saw no notification: %s", contents)
	}
}

// -- C36..C41: spec and packaging ------------------------------------------------

func TestC36TheCLISurfaceMatchesTheBinary(t *testing.T) {
	binary := requireBinary(t)
	script := filepath.Join(repoRoot(t), "tools", "generate_spec.py")
	command := exec.Command("python3", script, "--binary", binary, "--check", "--skip-tools")
	command.Dir = repoRoot(t)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("the CLI surface drifted from the binary: %v\n%s", err, output)
	}
}

func TestC37TheToolSurfaceMatchesTheServer(t *testing.T) {
	binary := requireBinary(t)
	script := filepath.Join(repoRoot(t), "tools", "generate_spec.py")
	command := exec.Command("python3", script, "--binary", binary, "--check")
	command.Dir = repoRoot(t)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("the tool surface drifted from the server: %v\n%s", err, output)
	}
}

func TestC38ThePinIsThePublishedRelease(t *testing.T) {
	root := repoRoot(t)
	rootPin, err := os.ReadFile(filepath.Join(root, "pins", "native.json"))
	requireNoError(t, err, "read the root pin")
	packagePin, err := os.ReadFile(filepath.Join(root, "internal", "pins", "native.json"))
	requireNoError(t, err, "read the bundled pin")
	if string(rootPin) != string(packagePin) {
		t.Fatalf("the bundled pin differs from the repository pin")
	}
	parsed, err := loadPin(rootPin)
	requireNoError(t, err, "parse the pin")
	if parsed.Tag != "v"+parsed.Version {
		t.Fatalf("tag %q does not match version %q", parsed.Tag, parsed.Version)
	}
	if parsed.Repository != "nhrbuilds/flashbrowse" {
		t.Fatalf("repository = %q", parsed.Repository)
	}
	names := map[string]bool{}
	for _, asset := range parsed.Assets {
		switch asset.OS {
		case "linux", "macos", "windows":
		default:
			t.Fatalf("unknown os %q", asset.OS)
		}
		switch asset.Arch {
		case "x86_64", "aarch64":
		default:
			t.Fatalf("unknown arch %q", asset.Arch)
		}
		if len(asset.SHA256) != 64 || strings.ToLower(asset.SHA256) != asset.SHA256 {
			t.Fatalf("%s has a malformed archive digest", asset.Name)
		}
		if len(asset.BinarySHA256) != 64 || strings.ToLower(asset.BinarySHA256) != asset.BinarySHA256 {
			t.Fatalf("%s has a malformed executable digest", asset.Name)
		}
		if asset.Size <= 1000 {
			t.Fatalf("%s has a suspicious length", asset.Name)
		}
		names[asset.Name] = true
	}
	if len(names) != len(parsed.Assets) || len(parsed.Assets) != 5 {
		t.Fatalf("%d assets, %d distinct names, want 5", len(parsed.Assets), len(names))
	}
}

func TestC39EverySpecFlagIsReachable(t *testing.T) {
	if missing := missingTypedFlags(t); len(missing) != 0 {
		t.Fatalf("spec flags with no typed option: %v", missing)
	}
	if extra := unknownTypedFlags(t); len(extra) != 0 {
		t.Fatalf("typed options rendering flags the binary does not accept: %v", extra)
	}
}

func TestC40ThePackageShipsItsTypes(t *testing.T) {
	if undocumented := undocumentedExports(t); undocumented != "" {
		t.Fatalf("exported identifiers without documentation:\n%s", undocumented)
	}
}

func TestC41TheCommandForwardsAndPropagates(t *testing.T) {
	record := recorderPath(t)
	env := isolatedEnv(t)
	env["FLASHBROWSE_BIN"] = os.Args[0]
	env[fakeRecordEnv] = record
	env[helperEnv] = "cli"
	for key, value := range env {
		t.Setenv(key, value)
	}
	if code := Main(t.Context(), []string{"--engine", "firefox", "open", "example.com"}, os.Stderr); code != 0 {
		t.Fatalf("the passthrough exited %d", code)
	}
	argv := lastArgv(t, record)
	if len(argv) < 3 || !reflect.DeepEqual(argv[:3], []string{"--engine", "firefox", "open"}) {
		t.Fatalf("argv = %v, want the arguments forwarded unchanged", argv)
	}
	if code := Main(t.Context(), []string{"update"}, os.Stderr); code != 1 {
		t.Fatalf("update without --check exited %d, want 1", code)
	}

	failing := isolatedEnv(t)
	failing["FLASHBROWSE_BIN"] = os.Args[0]
	failing[fakeModeEnv] = "fail"
	failing[helperEnv] = "cli"
	for key, value := range failing {
		t.Setenv(key, value)
	}
	if code := Main(t.Context(), []string{"--version"}, os.Stderr); code != 3 {
		t.Fatalf("the passthrough exited %d, want the child's 3", code)
	}
}

// TestTheContractIsFullyImplemented fails when the contract has a case with no
// test named after it.
func TestTheContractIsFullyImplemented(t *testing.T) {
	contents, err := os.ReadFile(filepath.Join(repoRoot(t), "spec", "conformance.json"))
	requireNoError(t, err, "read the contract")
	var contract struct {
		Cases []struct {
			ID string `json:"id"`
		} `json:"cases"`
	}
	requireNoError(t, json.Unmarshal(contents, &contract), "parse the contract")

	source, err := os.ReadFile("conformance_test.go")
	requireNoError(t, err, "read this file")
	implemented := map[string]bool{}
	for _, line := range strings.Split(string(source), "\n") {
		if !strings.HasPrefix(line, "func TestC") {
			continue
		}
		id := strings.SplitN(strings.TrimPrefix(line, "func TestC"), "_", 2)[0]
		if len(id) >= 2 {
			implemented["C"+id[:2]] = true
		}
	}
	var missing []string
	for _, oneCase := range contract.Cases {
		if !implemented[oneCase.ID] {
			missing = append(missing, oneCase.ID)
		}
	}
	if len(missing) != 0 {
		t.Fatalf("conformance cases with no test: %v", missing)
	}
}

// contains reports whether an argument list holds a value.
func hasArg(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
