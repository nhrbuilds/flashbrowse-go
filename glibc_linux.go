//go:build linux

package flashbrowse

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// libcRelease matches the version a glibc shared object names about itself.
var libcRelease = regexp.MustCompile(`release version (\d+\.\d+)`)

// muslInterpreter matches the loader a musl host installs.
var muslInterpreter = "ld-musl-*.so.1"

// detectGlibc reports the glibc this host provides, as "2.39", and what the
// probe found, or could not find.
//
// It asks `ldd --version` first, because that answers for the C library the
// host actually resolves for a dynamically linked program, which is the
// question a pinned Linux archive raises. A PATH that holds no ldd is ordinary
// in a minimal container and is not an answer about the C library, so the
// absolute paths are tried and the C library file itself is read as a last
// resort. A musl host answers with its own name and no glibc version and is
// reported as absent; a host that no probe could read is reported as unknown,
// which the caller must not treat as absence.
func detectGlibc() (string, glibcState) {
	for _, ldd := range []string{"ldd", "/usr/bin/ldd", "/bin/ldd"} {
		if version := glibcFromLdd(ldd); version != "" {
			return version, glibcPresent
		}
	}
	if version, found := glibcFromLibrary(); found {
		if version != "" {
			return version, glibcPresent
		}

		return "", glibcUnknown
	}
	if hasMuslInterpreter() {
		return "", glibcAbsent
	}

	return "", glibcUnknown
}

// glibcFromLdd is the version one `ldd` reports, or "" when it cannot answer.
func glibcFromLdd(ldd string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, ldd, "--version").Output()
	if err != nil {
		return ""
	}
	firstLine, _, _ := strings.Cut(string(output), "\n")
	fields := strings.Fields(firstLine)
	if len(fields) == 0 {
		return ""
	}
	// "ldd (Ubuntu GLIBC 2.39-0ubuntu8.6) 2.39"
	candidate := fields[len(fields)-1]
	if !looksLikeVersion(candidate) {
		return ""
	}

	return candidate
}

// glibcFromLibrary reads the version out of the C library file, for a host
// whose PATH reaches no ldd. It reports whether a library file was there at
// all, so a readable file with no version in it is not mistaken for absence.
func glibcFromLibrary() (string, bool) {
	for _, path := range glibcLibraryPaths() {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		prefix := make([]byte, 1<<20)
		read, err := io.ReadFull(file, prefix)
		file.Close()
		if read == 0 && err != nil {
			continue
		}
		if match := libcRelease.FindSubmatch(prefix[:read]); match != nil {
			return string(match[1]), true
		}

		return "", true
	}

	return "", false
}

// glibcLibraryPaths are where a Linux host keeps its C library.
func glibcLibraryPaths() []string {
	multiarch := map[string]string{"amd64": "x86_64-linux-gnu", "arm64": "aarch64-linux-gnu"}[runtime.GOARCH]
	paths := []string{"/lib64/libc.so.6", "/lib/libc.so.6"}
	if multiarch != "" {
		paths = append([]string{
			filepath.Join("/lib", multiarch, "libc.so.6"),
			filepath.Join("/usr/lib", multiarch, "libc.so.6"),
		}, paths...)
	}

	return paths
}

// hasMuslInterpreter reports whether this host's C library is musl.
func hasMuslInterpreter() bool {
	for _, directory := range []string{"/lib", "/lib64", "/usr/lib"} {
		matches, err := filepath.Glob(filepath.Join(directory, muslInterpreter))
		if err == nil && len(matches) > 0 {
			return true
		}
	}

	return false
}

// looksLikeVersion reports whether a token is a dotted numeric version.
func looksLikeVersion(token string) bool {
	digits, dots := 0, 0
	for _, character := range token {
		switch {
		case character >= '0' && character <= '9':
			digits++
		case character == '.':
			dots++
		default:
			return false
		}
	}

	return digits > 0 && dots > 0
}
