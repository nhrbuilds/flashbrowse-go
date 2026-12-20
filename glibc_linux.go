//go:build linux

package flashbrowse

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// detectGlibc reports the glibc this host provides, as "2.39", or false when it
// has none.
//
// It asks `ldd --version`, because that answers for the C library the host
// actually resolves for a dynamically linked program, which is the question a
// pinned Linux archive raises. A musl host answers with its own name and no
// glibc version, and is reported as having none.
func detectGlibc() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "ldd", "--version").Output()
	if err != nil {
		return "", false
	}
	firstLine, _, _ := strings.Cut(string(output), "\n")
	fields := strings.Fields(firstLine)
	if len(fields) == 0 {
		return "", false
	}
	// "ldd (Ubuntu GLIBC 2.39-0ubuntu8.6) 2.39"
	candidate := fields[len(fields)-1]
	if !looksLikeVersion(candidate) {
		return "", false
	}
	return candidate, true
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
