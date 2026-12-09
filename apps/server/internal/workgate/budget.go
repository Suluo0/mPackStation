package workgate

import (
	"context"
	"errors"
	"sync"
	"time"
)

type budgetKey struct{}

// WithWorkTimeout bounds active execution. Only a foreground checkpoint
// suspends this clock. Parent cancellation and deadlines still propagate.
func WithWorkTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	budget := &workBudget{remaining: timeout, cancel: cancel}
	budget.mu.Lock()
	budget.arm()
	budget.mu.Unlock()
	return workTimeoutContext{context.WithValue(ctx, budgetKey{}, budget)}, func() {
		cancel(context.Canceled)
		budget.mu.Lock()
		budget.timer.Stop()
		budget.mu.Unlock()
	}
}

type workTimeoutContext struct{ context.Context }

func (ctx workTimeoutContext) Err() error {
	if errors.Is(context.Cause(ctx.Context), context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ctx.Context.Err()
}

type workBudget struct {
	mu        sync.Mutex
	timer     *time.Timer
	remaining time.Duration
	started   time.Time
	epoch     uint64
	cancel    context.CancelCauseFunc
}

func (b *workBudget) arm() {
	b.epoch++
	epoch := b.epoch
	b.started = time.Now()
	b.timer = time.AfterFunc(b.remaining, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.epoch == epoch {
			b.cancel(context.DeadlineExceeded)
		}
	})
}

// pauseBudget is entered only by the coordinator at a quiescent work
// boundary. Parallel child jobs must finish before calling a checkpoint.
func pauseBudget(ctx context.Context) func() {
	b, ok := ctx.Value(budgetKey{}).(*workBudget)
	if !ok {
		return nil
	}
	b.mu.Lock()
	b.remaining -= time.Since(b.started)
	b.timer.Stop()
	b.epoch++
	if b.remaining <= 0 {
		b.cancel(context.DeadlineExceeded)
	}
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if ctx.Err() == nil {
			b.arm()
		}
	}
}
