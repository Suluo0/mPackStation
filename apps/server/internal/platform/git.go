package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// GitAvailable reports whether the user's Git executable is on PATH.
func GitAvailable() bool { _, err := exec.LookPath("git"); return err == nil }

// RunGit executes argument arrays without a shell, with bounded, noninteractive execution.
func RunGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

type gitPreviewOutput struct {
	body  bytes.Buffer
	limit int
}

func (buffer *gitPreviewOutput) Write(p []byte) (int, error) {
	if len(p) > buffer.limit-buffer.body.Len() {
		return 0, errGitPreviewSize
	}
	return buffer.body.Write(p)
}

var errGitPreviewSize = errors.New("git output exceeded preview budget")

// RunGitPreview reads the user's repository without acquiring optional index
// locks, and bounds subprocess duration and captured output.
func RunGitPreview(ctx context.Context, dir string, limit int, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "--literal-pathspecs"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	output := &gitPreviewOutput{limit: limit}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return output.body.String(), nil
}
