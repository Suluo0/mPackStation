package mountedindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestOriginalReadSurvivesCanceledColdOpener(t *testing.T) {
	root := t.TempDir()
	jar := filepath.Join(root, "source.jar")
	fixtureArchive(t, jar, false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	firstStarted := make(chan struct{})
	var attempts atomic.Int32
	manifest := Manifest{Inputs: []Input{{ModID: "demo", File: jar}}}
	w, err := OpenLazy(manifest, filepath.Join(root, "cache", "main.midx"), func(ctx context.Context, in Input) (*os.File, error) {
		if attempts.Add(1) == 1 {
			close(firstStarted)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return os.Open(in.File)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	firstCtx, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	const path = "data/demo/recipe/diamond.json"
	go func() {
		_, _, err := w.ReadOriginal(firstCtx, "demo", path, "")
		firstDone <- err
	}()
	waitSignal(t, firstStarted)
	go func() {
		_, _, err := w.ReadOriginal(ctx, "demo", path, "")
		secondDone <- err
	}()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		w.pool.mu.Lock()
		future := w.pool.entries["demo"]
		joined := future != nil && future.refs == 2
		w.pool.mu.Unlock()
		if joined {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("second read did not join cold opener")
		}
	}
	cancelFirst()
	if err := <-firstDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected first request cancellation, got %v", err)
	}
	if err := <-secondDone; err != nil || attempts.Load() != 2 {
		t.Fatalf("second request did not reopen: %v (%d attempts)", err, attempts.Load())
	}
}
