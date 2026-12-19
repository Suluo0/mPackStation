package task

import (
	"context"
	"errors"
	"time"
)

// Worker drives a Queue from a single background goroutine. It deliberately
// contains no domain logic; handlers remain registered on the queue.
type Worker struct {
	queue   *Queue
	ID      string
	IdleMin time.Duration
	IdleMax time.Duration
	// Kinds restricts this worker to a queue partition. ExcludeKinds reverses
	// the filter for the ordinary worker sharing the same durable queue.
	Kinds        []Kind
	ExcludeKinds bool
	WaitForIdle  func(context.Context) error
	// AfterRun is a notification after the runner has recorded the outcome.
	// A handler returning is earlier than the durable transition.
	AfterRun func()
}

// NewWorker creates a safe, cancellable worker loop.
func NewWorker(queue *Queue, id string) *Worker {
	if id == "" {
		id = "worker-1"
	}
	return &Worker{queue: queue, ID: id, IdleMin: 100 * time.Millisecond, IdleMax: 5 * time.Second}
}

// Run executes tasks until ctx is cancelled. Idle polling uses bounded
// exponential backoff and cancellation always interrupts the wait.
func (w *Worker) Run(ctx context.Context) error {
	if w == nil || w.queue == nil {
		return errors.New("worker queue is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := w.queue.Recover(ctx); err != nil {
		return err
	}
	min, max := w.IdleMin, w.IdleMax
	if min <= 0 {
		min = 100 * time.Millisecond
	}
	if max < min {
		max = min
	}
	kinds := make([]string, len(w.Kinds))
	for i, kind := range w.Kinds {
		kinds[i] = string(kind)
	}
	delay := min
	for {
		if w.WaitForIdle != nil {
			if err := w.WaitForIdle(ctx); err != nil {
				return err
			}
		}
		// Subscribe before the claim to close the check/sleep race.
		w.queue.notifyMu.Lock()
		if w.queue.notify == nil {
			w.queue.notify = make(chan struct{})
		}
		notify := w.queue.notify
		w.queue.notifyMu.Unlock()
		job, err := w.queue.runOnce(ctx, w.ID, kinds, w.ExcludeKinds, w.WaitForIdle != nil)
		if job != nil && w.AfterRun != nil {
			w.AfterRun()
		}
		if err == nil {
			delay = min
			continue
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrNoTaskAvailable) {
			select {
			case <-notify:
				delay = min
				continue
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
			if delay < max {
				delay *= 2
				if delay > max {
					delay = max
				}
			}
			continue
		}
		// Transient queue/handler failures should not spin hot.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}
