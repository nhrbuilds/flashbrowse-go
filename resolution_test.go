package flashbrowse

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestBareBinaryPathUsesTheClientPath is the documented environment rule: a
// configured name with no separator is the client's environment's to resolve,
// so a binary reachable only through ClientOptions.Env is the one that runs.
func TestBareBinaryPathUsesTheClientPath(t *testing.T) {
	directory := t.TempDir()
	stub := filepath.Join(directory, "flashbrowse")
	script := "#!/bin/sh\necho 'flashbrowse 1.13.0'\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatalf("could not write the stub: %v", err)
	}
	env := isolatedEnv(t)
	env["PATH"] = directory
	client := NewClient(&ClientOptions{BinaryPath: "flashbrowse", Env: env})

	output, err := client.Run(t.Context(), []string{"--version"}, nil)
	requireNoError(t, err, "run a bare configured name from the client PATH")
	if output != "flashbrowse 1.13.0\n" {
		t.Fatalf("output = %q, want the stub's own line", output)
	}
}

// TestBareBinaryPathOutsideTheClientPathFails is the other half: a name that is
// only on this process's PATH must not be run, because the environment the
// client promises for every command does not name it.
func TestBareBinaryPathOutsideTheClientPathFails(t *testing.T) {
	directory := t.TempDir()
	stub := filepath.Join(directory, "flashbrowse")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 'should not run'\n"), 0o755); err != nil {
		t.Fatalf("could not write the stub: %v", err)
	}
	env := isolatedEnv(t)
	env["PATH"] = t.TempDir()
	client := NewClient(&ClientOptions{BinaryPath: "flashbrowse", Env: env})

	_, err := client.Run(t.Context(), []string{"--version"}, nil)
	if err == nil {
		t.Fatalf("a name absent from the client PATH was run")
	}
	if !strings.Contains(err.Error(), "flashbrowse") {
		t.Fatalf("the failure does not name the executable: %v", err)
	}
}

// TestAHostWithoutGlibcIsRefused pins the absence case: only a host that is
// positively not glibc is told it has none.
func TestAHostWithoutGlibcIsRefused(t *testing.T) {
	client := NewClient(&ClientOptions{Env: isolatedEnv(t)})
	client.resolver.glibc = func() (string, glibcState) { return "", glibcAbsent }
	client.resolver.osName = "linux"

	_, err := client.EnsureBinary(t.Context())
	var binaryErr *BinaryError
	if !errors.As(err, &binaryErr) {
		t.Fatalf("err = %v, want a *BinaryError", err)
	}
	if !strings.Contains(err.Error(), "does not use glibc") {
		t.Fatalf("the refusal does not name the C library: %v", err)
	}
}

// TestAHostWhoseCLibraryCannotBeReadIsNotRefused is the difference the probe
// now carries: an unread version is not an absent one, so a minimal container
// with no ldd on PATH is not told it has no glibc. The install then fails on its
// own terms (here, the unreachable download server), never on the C library.
func TestAHostWhoseCLibraryCannotBeReadIsNotRefused(t *testing.T) {
	archive := testArchive(t)
	pin := testPin(t, archive, "2.39")
	client := NewClient(&ClientOptions{
		Env: isolatedEnv(t), Pin: pin, DownloadBaseURL: "http://127.0.0.1:1", DownloadTimeout: time.Second,
	})
	client.resolver.glibc = func() (string, glibcState) { return "", glibcUnknown }
	client.resolver.osName = "linux"

	_, err := client.EnsureBinary(t.Context())
	if err == nil {
		t.Fatalf("the install reported success with no reachable archive")
	}
	if strings.Contains(err.Error(), "glibc") {
		t.Fatalf("a host whose C library could not be read was refused for the C library: %v", err)
	}
}

// TestTheGlibcProbeReadsTheLibraryWithNoLddOnPath is the probe itself: a host
// whose PATH reaches no ldd still has a C library, and reading it is what keeps
// a minimal container from being told it has none.
func TestTheGlibcProbeReadsTheLibraryWithNoLddOnPath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the glibc probe is a Linux rule")
	}
	version, state := detectGlibc()
	if state != glibcPresent {
		t.Skipf("this host reports no glibc (%v), so the case cannot run", state)
	}

	t.Setenv("PATH", t.TempDir())
	detected, state := detectGlibc()
	if state != glibcPresent {
		t.Fatalf("state = %v with no ldd on PATH, want glibcPresent", state)
	}
	if detected != version {
		t.Fatalf("detected = %q with no ldd on PATH, want %q", detected, version)
	}
}
