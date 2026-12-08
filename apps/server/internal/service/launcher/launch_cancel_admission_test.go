package launcher

import (
	"context"
	"errors"
	"testing"
)

func TestCanceledLaunchDoesNotStartKernel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// This deliberately nonexistent path would produce an exec error if the
	// kernel were reached. A canceled admitted invocation must return first.
	r := &Runner{BinPath: "nonexistent-launcher-fixture"}
	_, err := r.LaunchManaged(ctx, LaunchSpec{}, ManagedHandlers{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled launch=%v, want context cancellation before process start", err)
	}
}
