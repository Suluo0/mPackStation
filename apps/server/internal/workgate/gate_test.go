package workgate

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestInterruptedOperationDoesNotFailOrRepeatCommittedWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	gate := New(0)
	began := make(chan struct{})
	interrupted := make(chan struct{})
	var attempts atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- RetryWhenIdle(gate.Bind(ctx), func(operation context.Context) error {
			if attempts.Add(1) == 1 {
				close(began)
				<-operation.Done()
				close(interrupted)
				return operation.Err()
			}
			return nil
		})
	}()
	select {
	case <-began:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	release := gate.Begin()
	defer release()
	select {
	case <-interrupted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case err := <-done:
		t.Fatalf("operation returned during foreground work: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	release()
	select {
	case err := <-done:
		if err != nil || attempts.Load() != 2 {
			t.Fatalf("result=%v attempts=%d", err, attempts.Load())
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	attempts.Store(0)
	if err := RetryWhenIdle(gate.Bind(ctx), func(context.Context) error {
		attempts.Add(1)
		gate.Begin()()
		return nil
	}); err != nil || attempts.Load() != 1 {
		t.Fatalf("successful operation reran: %d attempts, result %v", attempts.Load(), err)
	}
}
