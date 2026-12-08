//go:build !windows

package platform

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"time"
)

func openDirectory(ctx context.Context, dir string) error {
	var command string
	switch runtime.GOOS {
	case "darwin":
		command = "open"
	case "linux":
		command = "xdg-open"
	default:
		return fmt.Errorf("file manager unsupported on %s", runtime.GOOS)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, command, dir).Run()
}
