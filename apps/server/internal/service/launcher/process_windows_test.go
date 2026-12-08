//go:build windows

package launcher

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestStartProcessTreeAssignsJobBeforeDescendantCanSpawn(t *testing.T) {
	for attempt := 0; attempt < 5; attempt++ {
		marker := filepath.Join(t.TempDir(), "child.pid")
		cmd := exec.Command(os.Args[0], "-test.run=^TestLauncherWindowsTreeChildHelper$")
		cmd.Env = append(os.Environ(),
			"MPACK_LAUNCHER_TEST_HELPER=tree-root",
			"MPACK_CHILD_PID_FILE="+marker,
		)
		tree, err := startProcessTree(cmd)
		if err != nil {
			t.Fatalf("attempt %d start suspended process tree: %v", attempt, err)
		}
		childPID, err := waitForChildPID(marker)
		if err != nil {
			tree.terminate()
			_ = cmd.Wait()
			tree.close()
			t.Fatalf("attempt %d child did not start after job assignment: %v", attempt, err)
		}

		tree.terminate()
		if err := cmd.Wait(); err == nil {
			t.Fatalf("attempt %d launcher unexpectedly exited cleanly after job termination", attempt)
		}
		tree.close()
		assertProcessStopped(t, childPID)
	}
}

// This test is also the self-contained helper selected by the parent process.
// The test binary's init helper blocks before entering this function when it is
// launched in tree-root/tree-child mode.
func TestLauncherWindowsTreeChildHelper(t *testing.T) {}

// waitForChildPID polls the marker until it holds a complete PID. An empty or
// half-written file is "not ready yet", not a failure: the writer publishes the
// marker through a rename, and a reader must not treat a transient observation
// as the final content.
func waitForChildPID(path string) (uint32, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			value, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 32)
			if err == nil && value != 0 {
				return uint32(value), nil
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0, errors.New("timed out waiting for child PID marker")
}

func assertProcessStopped(t *testing.T, pid uint32) {
	t.Helper()
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return // the process object has already been reaped by the OS
		}
		t.Fatalf("open child process %d after job termination: %v", pid, err)
	}
	defer windows.CloseHandle(process)
	state, err := windows.WaitForSingleObject(process, 3000)
	if err != nil {
		t.Fatalf("wait for child process %d: %v", pid, err)
	}
	if state != windows.WAIT_OBJECT_0 {
		t.Fatalf("child process %d survived job termination (wait state %#x)", pid, state)
	}
}
