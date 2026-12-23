//go:build windows

package flashbrowse

import (
	"os/exec"
	"strconv"
)

// descendantsOf lists every live process below one pid.
//
// Windows has no /proc to read, so the tree is asked of `wmic`/`tasklist`
// only when it is needed: stopping a child there uses taskkill /T, which walks
// the tree itself.
func descendantsOf(pid int) []int {
	return nil
}

// signalProcess ends a process and its descendants.
//
// taskkill /T is the only portable way to reach a child's own children on
// Windows, and /F is what makes it immediate.
func signalProcess(pid int, force bool) {
	if pid <= 0 {
		return
	}
	args := []string{"/PID", strconv.Itoa(pid), "/T"}
	if force {
		args = append(args, "/F")
	}
	_ = exec.Command("taskkill", args...).Run()
}
