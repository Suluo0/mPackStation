package workgate

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Gate admits work after a quiet window and tracks overlapping foreground operations.
type Gate struct {
	mu            sync.Mutex
	grace         time.Duration
	active        int
	until         time.Time
	changed       chan struct{}
	interruptible map[*context.CancelCauseFunc]struct{}
}

func New(grace time.Duration) *Gate {
	return &Gate{grace: grace, until: time.Now().Add(grace), changed: make(chan struct{})}
}

func (g *Gate) signal() {
	close(g.changed)
	g.changed = make(chan struct{})
}

func (g *Gate) Begin() func() {
	g.mu.Lock()
	g.active++
	for cancel := range g.interruptible {
		(*cancel)(errForeground)
	}
	g.signal()
	g.mu.Unlock()
	return sync.OnceFunc(func() {
		g.mu.Lock()
		g.active--
		g.until = time.Now().Add(g.grace)
		g.signal()
		g.mu.Unlock()
	})
}

func (g *Gate) Wait(ctx context.Context) error {
	var resume func()
	defer func() {
		if resume != nil {
			resume()
		}
	}()
	for {
		g.mu.Lock()
		delay := time.Until(g.until)
		active, changed := g.active, g.changed
		g.mu.Unlock()
		if active == 0 && delay <= 0 {
			return ctx.Err()
		}
		if resume == nil {
			resume = pauseBudget(ctx)
		}
		if active > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-changed:
			}
			continue
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
		case <-changed:
		case <-timer.C:
		}
		timer.Stop()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}

type contextKey struct{}

func (g *Gate) Bind(ctx context.Context) context.Context {
	return context.WithValue(ctx, contextKey{}, g)
}

// Checkpoint may wait for foreground work. Call only outside transactions and
// before acquiring shared resources needed by foreground operations.
func Checkpoint(ctx context.Context) error {
	if g, ok := ctx.Value(contextKey{}).(*Gate); ok {
		return g.Wait(ctx)
	}
	return ctx.Err()
}

var errForeground = errors.New("foreground work interrupted a background transaction")

// RetryWhenIdle repeats an atomic operation after foreground work interrupted
// its context. The operation must roll back on cancellation. A completed
// operation is preserved even if the activity signal races its return.
func RetryWhenIdle(ctx context.Context, run func(context.Context) error) error {
	g, ok := ctx.Value(contextKey{}).(*Gate)
	if !ok {
		return run(ctx)
	}
	for {
		if err := g.Wait(ctx); err != nil {
			return err
		}
		g.mu.Lock()
		if g.active != 0 || time.Now().Before(g.until) {
			g.mu.Unlock()
			continue
		}
		operation, cancel := context.WithCancelCause(ctx)
		if g.interruptible == nil {
			g.interruptible = make(map[*context.CancelCauseFunc]struct{})
		}
		g.interruptible[&cancel] = struct{}{}
		g.mu.Unlock()

		err := func() error {
			defer func() {
				g.mu.Lock()
				delete(g.interruptible, &cancel)
				g.mu.Unlock()
			}()
			return run(operation)
		}()
		cause := context.Cause(operation)
		cancel(nil)
		if err == nil || !errors.Is(cause, errForeground) {
			return err
		}
	}
}
