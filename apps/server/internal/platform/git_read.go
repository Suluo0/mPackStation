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

// ErrGitOutputLimit rejects oversized repository objects before allocating them.
var ErrGitOutputLimit = errors.New("Git output limit exceeded")

type gitReadBuffer struct {
	buffer   bytes.Buffer
	limit    int
	cancel   context.CancelFunc
	overflow bool
}

func (b *gitReadBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		b.overflow = true
		b.cancel()
		return 0, ErrGitOutputLimit
	}
	return b.buffer.Write(p)
}

// ReadGit reads bounded stdout, retaining stderr only for execution diagnostics.
// It shares the caller's cancellation and never invokes a shell or prompts.
func ReadGit(ctx context.Context, dir string, limit int, args ...string) ([]byte, error) {
	if limit <= 0 || limit > 32<<20 {
		return nil, ErrGitOutputLimit
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out := &gitReadBuffer{limit: limit, cancel: cancel}
	diagnostic := &gitReadBuffer{limit: 64 << 10, cancel: cancel}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	cmd.Stdout, cmd.Stderr = out, diagnostic
	err := cmd.Run()
	if out.overflow || diagnostic.overflow {
		return nil, ErrGitOutputLimit
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(diagnostic.buffer.String()))
	}
	return out.buffer.Bytes(), nil
}
