package flashbrowse

import (
	_ "embed"
	"runtime"
	"strings"
)

// nativePin is the repository pin, bundled so a client installed on its own
// still knows exactly which native release it drives.
//
//go:embed internal/pins/native.json
var nativePin []byte

// hostOS and hostArch are this process's platform, in the pin's vocabulary.
var (
	hostOS   = normalizeOS(runtime.GOOS)
	hostArch = normalizeArch(runtime.GOARCH)
)

// normalizeOS maps a Go platform name onto the pin's vocabulary.
func normalizeOS(name string) string {
	switch lower := strings.ToLower(name); {
	case strings.HasPrefix(lower, "linux"):
		return "linux"
	case strings.HasPrefix(lower, "darwin"), strings.HasPrefix(lower, "macos"), strings.HasPrefix(lower, "mac"):
		return "macos"
	case strings.HasPrefix(lower, "win"), strings.HasPrefix(lower, "cygwin"), strings.HasPrefix(lower, "msys"):
		return "windows"
	default:
		return lower
	}
}

// normalizeArch maps a Go machine name onto the pin's vocabulary.
func normalizeArch(name string) string {
	switch strings.ToLower(name) {
	case "amd64", "x86_64", "x64":
		return "x86_64"
	case "arm64", "aarch64":
		return "aarch64"
	default:
		return strings.ToLower(name)
	}
}

// executableName is what the pinned archive calls its executable.
func executableName(osName string) string {
	if osName == "windows" {
		return "flashbrowse.exe"
	}
	return "flashbrowse"
}
