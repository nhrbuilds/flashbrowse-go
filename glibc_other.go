//go:build !linux

package flashbrowse

// detectGlibc reports no glibc on platforms whose binaries do not link
// against it.
func detectGlibc() (string, glibcState) { return "", glibcAbsent }
