//go:build windows

package resourcefs_test

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func makeDirectoryLink(target, link string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference = 'Stop'; $null = New-Item -ItemType Junction -Path $env:RESOURCEFS_TEST_LINK -Target $env:RESOURCEFS_TEST_TARGET")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "RESOURCEFS_TEST_LINK="+link, "RESOURCEFS_TEST_TARGET="+target)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create test junction: %w: %s", err, output)
	}
	return nil
}
