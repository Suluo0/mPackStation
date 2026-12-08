package blobstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestPublishMissingFilePreservesExistingAndCleansTemporary(t *testing.T) {
	dir := t.TempDir()
	data := []byte("verified archive")
	created, err := PublishMissingFile(context.Background(), dir, "mod.jar", data)
	if err != nil || !created {
		t.Fatalf("create: %v %v", created, err)
	}
	created, err = PublishMissingFile(context.Background(), dir, "mod.jar", data)
	if err != nil || created {
		t.Fatalf("idempotent: %v %v", created, err)
	}
	if _, err = PublishMissingFile(context.Background(), dir, "mod.jar", []byte("different bytes")); !errors.Is(err, ErrExistingFile) {
		t.Fatalf("overwrite accepted: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mod.jar"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("existing file altered: %q %v", got, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files remain: %v", entries)
	}
}

func TestPublishMissingFileRejectsUnsafeNamesAndCancellation(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"", ".", "..", "../outside.jar", `..\outside.jar`, "mod.jar:stream"} {
		if _, err := PublishMissingFile(context.Background(), dir, name, []byte("x")); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PublishMissingFile(ctx, dir, "mod.jar", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("rejected recovery wrote files: %v", entries)
	}
	if err := os.Mkdir(filepath.Join(dir, "mod.jar"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishMissingFile(context.Background(), dir, "mod.jar", []byte("x")); !errors.Is(err, ErrExistingFile) {
		t.Fatalf("directory: %v", err)
	}
}

func TestPublishMissingFileConcurrentWritersCannotReplaceWinner(t *testing.T) {
	dir := t.TempDir()
	inputs := [][]byte{bytes.Repeat([]byte("a"), 128*1024), bytes.Repeat([]byte("b"), 128*1024)}
	var created [2]bool
	var errs [2]error
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range inputs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			created[i], errs[i] = PublishMissingFile(context.Background(), dir, "mod.jar", inputs[i])
		}(i)
	}
	close(start)
	wg.Wait()
	winner := 0
	if created[1] {
		winner = 1
	}
	if created[0] == created[1] || errs[winner] != nil || !errors.Is(errs[1-winner], ErrExistingFile) {
		t.Fatalf("publication: %v %v", created, errs)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mod.jar"))
	if err != nil || !bytes.Equal(got, inputs[winner]) {
		t.Fatalf("partial/overwritten winner: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files remain: %v", entries)
	}
}
