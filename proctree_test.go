package flashbrowse

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// grandchildPid waits for the fake CLI to record the process it started.
func grandchildPid(t *testing.T, marker string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if contents, err := os.ReadFile(marker); err == nil {
			if value := strings.TrimSpace(string(contents)); value != "" {
				pid, err := strconv.Atoi(strings.SplitN(value, "\n", 2)[0])
				if err == nil {
					return pid
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the fixture never recorded a grandchild")
	return 0
}

// TestATimeoutEndsTheWholeTree is the descendant case: the flashbrowse CLI
// exists to keep a browser alive, so a timed out command that leaves its own
// children running is the failure this guards.
func TestATimeoutEndsTheWholeTree(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "grandchild"
	marker := filepath.Join(t.TempDir(), "grandchild.pid")
	env["FAKE_MARKER"] = marker
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))

	_, err := client.Run(t.Context(), []string{"doctor"}, &RunOptions{Timeout: 500 * time.Millisecond})
	if err == nil {
		t.Fatalf("a command that never finishes was reported as done")
	}
	grandchild := grandchildPid(t, marker)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && processAlive(grandchild) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(grandchild) {
		t.Fatalf("the grandchild %d survived the timeout", grandchild)
	}
}

// TestADescendantThatIgnoresSigtermIsKilledAfterTheChildExits is the part the
// grace period used to miss: the child answers SIGTERM by exiting, which puts
// its own children beyond the loop that would have escalated them.
func TestADescendantThatIgnoresSigtermIsKilledAfterTheChildExits(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "stubborn-grandchild"
	marker := filepath.Join(t.TempDir(), "stubborn.pid")
	env["FAKE_MARKER"] = marker
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))

	_, err := client.Run(t.Context(), []string{"doctor"}, &RunOptions{Timeout: 500 * time.Millisecond})
	if err == nil {
		t.Fatalf("a command that never finishes was reported as done")
	}
	grandchild := grandchildPid(t, marker)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && processAlive(grandchild) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(grandchild) {
		t.Fatalf("the grandchild %d that ignored SIGTERM outlived the child", grandchild)
	}
}

// TestASpawnedChildIsKilledWithItsDescendants covers the other path a caller
// holds: Spawn hands back the child, so the caller's Kill must reach the tree.
func TestASpawnedChildIsKilledWithItsDescendants(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "stubborn-grandchild"
	marker := filepath.Join(t.TempDir(), "spawned.pid")
	env["FAKE_MARKER"] = marker
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))

	process, err := client.Spawn(t.Context(), []string{"doctor"}, nil)
	requireNoError(t, err, "spawn")
	grandchild := grandchildPid(t, marker)
	requireNoError(t, process.Kill(), "kill the spawned child")
	requireNoError(t, process.Close(), "release its pipes")
	_ = process.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && processAlive(grandchild) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(grandchild) {
		t.Fatalf("a spawned child left the descendant %d behind", grandchild)
	}
}

// TestDescendantsOfReadsTheLiveTree is the helper itself, so a tree that cannot
// be read is distinguishable from one that is empty.
func TestDescendantsOfReadsTheLiveTree(t *testing.T) {
	env := isolatedEnv(t)
	env[fakeModeEnv] = "grandchild"
	marker := filepath.Join(t.TempDir(), "tree.pid")
	env["FAKE_MARKER"] = marker
	client := NewClient(Ptr(fakeCLIOptions(t, env, recorderPath(t))))

	process, err := client.Spawn(t.Context(), []string{"doctor"}, nil)
	requireNoError(t, err, "spawn")
	grandchild := grandchildPid(t, marker)
	found := descendantsOf(process.Pid())
	process.Kill()
	requireNoError(t, process.Close(), "release its pipes")
	_ = process.Wait()

	if len(found) == 0 {
		t.Fatalf("the live tree below %d read as empty (grandchild %d)", process.Pid(), grandchild)
	}
	contains := false
	for _, pid := range found {
		if pid == grandchild {
			contains = true
		}
	}
	if !contains {
		t.Fatalf("descendantsOf returned %v, which does not name the grandchild %d: %s", found, grandchild, fmt.Sprint(process.Pid()))
	}
}
