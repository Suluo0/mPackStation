//go:build windows

package instlock

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWindowsExitedProcessWithRetainedHandleDoesNotBlockLock(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/c", "exit", "0")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	h, err := syscall.OpenProcess(0x1000|0x00100000, false, uint32(pid))
	if err != nil {
		_ = cmd.Wait()
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	// Retaining h keeps the exited process object openable. This reproduced the
	// false "another server is running" after the standard dev stop/start.
	probe, err := syscall.OpenProcess(0x1000, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseHandle(probe)
	if processAlive(pid) {
		t.Fatal("exited process reported alive")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LockFileName), []byte(fmt.Sprintf("%d\n", pid)), 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := Acquire(dir)
	if err != nil {
		t.Fatalf("stale process prevented startup: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsLiveProcessStillProtectsSingleInstance(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Fatal("current process reported exited")
	}
	dir := t.TempDir()
	lock, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := Acquire(dir); err == nil {
		t.Fatal("accepted another live owner")
	}
}
