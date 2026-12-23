//go:build !windows

package flashbrowse

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// descendantsOf lists every live process below one pid, nearest first.
//
// Linux is read from /proc, because the hosts that matter most here (a
// container, a minimal image) carry no ps; everything else asks ps. An empty
// list is returned where neither can be read, never an error: a client that
// cannot see the tree must still stop the child it does see.
func descendantsOf(pid int) []int {
	if pid <= 0 {
		return nil
	}
	children := childrenByParent()
	if children == nil {
		return nil
	}
	found := make([]int, 0, 4)
	queue := []int{pid}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, child := range children[current] {
			known := false
			for _, seen := range found {
				if seen == child {
					known = true
					break
				}
			}
			if !known {
				found = append(found, child)
				queue = append(queue, child)
			}
		}
	}
	return found
}

// childrenByParent reads the whole process table as parent pid to child pids.
func childrenByParent() map[int][]int {
	if entries, err := os.ReadDir("/proc"); err == nil {
		children := make(map[int][]int, len(entries))
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			content, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
			if err != nil {
				continue
			}
			// The command name is in parentheses and can hold spaces, so the
			// fields are counted from the last ")".
			end := bytes.LastIndexByte(content, ')')
			if end < 0 || end+1 >= len(content) {
				continue
			}
			fields := bytes.Fields(content[end+1:])
			if len(fields) < 2 {
				continue
			}
			parent, err := strconv.Atoi(string(fields[1]))
			if err != nil || parent <= 0 {
				continue
			}
			children[parent] = append(children[parent], pid)
		}
		return children
	}
	output, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil || len(output) == 0 {
		return nil
	}
	children := make(map[int][]int)
	for _, line := range bytes.Split(output, []byte("\n")) {
		fields := bytes.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, pidErr := strconv.Atoi(string(fields[0]))
		parent, parentErr := strconv.Atoi(string(fields[1]))
		if pidErr != nil || parentErr != nil || parent <= 0 {
			continue
		}
		children[parent] = append(children[parent], pid)
	}
	return children
}

// signalProcess sends SIGTERM, or SIGKILL when force is set, to a process this
// client did not start.
func signalProcess(pid int, force bool) {
	if pid <= 0 {
		return
	}
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	_ = syscall.Kill(pid, signal)
}
