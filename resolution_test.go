package flashbrowse

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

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
