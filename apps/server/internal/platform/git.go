package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

// GitAvailable reports whether the user's Git executable is on PATH.
func GitAvailable() bool { _, err := exec.LookPath("git"); return err == nil }

func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		// Scope long-path support to this invocation. Do not write Git config
		// in the repository, the user's home directory, or the system.
		args = append([]string{"-c", "core.longpaths=true"}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	return cmd
}

// RunGit executes argument arrays without a shell, with bounded, noninteractive execution.
func RunGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := gitCommand(ctx, dir, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), gitExecutionError(dir, err, string(out))
	}
	return string(out), nil
}

// ErrGitPathUnavailable marks a path rejected by the Windows Git backend.
var ErrGitPathUnavailable = errors.New("Windows Git could not access the requested path")

func gitExecutionError(dir string, err error, diagnostic string) error {
	diagnostic = strings.TrimSpace(diagnostic)
	if runtime.GOOS == "windows" {
		message := strings.ToLower(diagnostic)
		objectPath := filepath.Join(dir, ".git", "objects", "00", strings.Repeat("0", 38))
		longObjects := len(utf16.Encode([]rune(objectPath))) >= 260
		// Older Git for Windows can report other errors when a loose object
		// crosses MAX_PATH, even with its long-path option enabled.
		objectWriteFailed := strings.Contains(message, "unable to write file .git/objects/") &&
			(strings.Contains(message, "invalid argument") || strings.Contains(message, "no such file or directory"))
		if strings.Contains(message, "filename too long") || (longObjects && objectWriteFailed) {
			err = errors.Join(err, ErrGitPathUnavailable)
		}
	}
	return fmt.Errorf("%w: %s", err, diagnostic)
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
	cmd := gitCommand(ctx, dir, append([]string{"--no-optional-locks", "--literal-pathspecs"}, args...)...)
	output := &gitPreviewOutput{limit: limit}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return output.body.String(), nil
}
