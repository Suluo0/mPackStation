package blobstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func snapshotTestFile(t *testing.T, root, path, body string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func snapshotTestRead(t *testing.T, root, path string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestSnapshotsProtectExternalChangesBeforeAnyWrites(t *testing.T) {
	ctx := context.Background()
	dir, private := t.TempDir(), t.TempDir()
	key := strings.Repeat("a", 64)
	files := map[string][]byte{"a.json": []byte("first"), "content/b.json": []byte("first")}
	if err := SyncSnapshots(ctx, dir, private, key, files); err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(1700000000, 0)
	if err := os.Chtimes(filepath.Join(dir, "a.json"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := SyncSnapshots(ctx, dir, private, key, files); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(dir, "a.json"))
	if !info.ModTime().Equal(stamp) {
		t.Fatal("unchanged export rewrote bytes")
	}
	snapshotTestFile(t, dir, "content/b.json", "external draft")
	files["a.json"] = []byte("new DB save")
	files["content/b.json"] = []byte("new DB save")
	var conflict *SnapshotConflictError
	if err := SyncSnapshots(ctx, dir, private, key, files); !errors.As(err, &conflict) || strings.Join(conflict.Paths, ",") != "content/b.json" {
		t.Fatalf("missing conflict: %v", err)
	}
	if snapshotTestRead(t, dir, "a.json") != "first" || snapshotTestRead(t, dir, "content/b.json") != "external draft" {
		t.Fatal("preflight conflict modified exports")
	}
	// An externally deleted app-owned file must remain deleted.
	snapshotTestFile(t, dir, "content/b.json", "first")
	if err := os.Remove(filepath.Join(dir, "a.json")); err != nil {
		t.Fatal(err)
	}
	if err := SyncSnapshots(ctx, dir, private, key, files); !errors.As(err, &conflict) || strings.Join(conflict.Paths, ",") != "a.json" {
		t.Fatalf("missing deletion conflict: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("external deletion resurrected")
	}
}

func TestSnapshotsDoNotAdoptUnknownConflictingFiles(t *testing.T) {
	dir, private := t.TempDir(), t.TempDir()
	key := strings.Repeat("b", 64)
	snapshotTestFile(t, dir, "content/existing.json", "legacy or user payload")
	files := map[string][]byte{"pack-log.json": []byte("new"), "content/existing.json": []byte("DB payload")}
	var conflict *SnapshotConflictError
	if err := SyncSnapshots(context.Background(), dir, private, key, files); !errors.As(err, &conflict) {
		t.Fatalf("unknown conflicting export adopted: %v", err)
	}
	if snapshotTestRead(t, dir, "content/existing.json") != "legacy or user payload" {
		t.Fatal("existing file overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "pack-log.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("new export written despite conflict")
	}
	// Matching preexisting bytes need no overwrite and can establish a baseline.
	files["content/existing.json"] = []byte("legacy or user payload")
	if err := SyncSnapshots(context.Background(), dir, private, key, files); err != nil {
		t.Fatal(err)
	}
	snapshotTestFile(t, dir, "content/foreign.json", "not owned")
	delete(files, "content/existing.json")
	if err := SyncSnapshots(context.Background(), dir, private, key, files); err != nil {
		t.Fatal(err)
	}
	if snapshotTestRead(t, dir, "content/existing.json") == "" || snapshotTestRead(t, dir, "content/foreign.json") != "not owned" {
		t.Fatal("absent snapshots deleted files")
	}
}

func TestSnapshotsResumeInterruptedBatchAndProtectLaterEdit(t *testing.T) {
	dir, private := t.TempDir(), t.TempDir()
	key := strings.Repeat("c", 64)
	// Simulate persisted pre-write journal plus just the first completed rename.
	state := snapshotState{Format: 1, Files: map[string]snapshotRecord{
		"a.json":   {Hash: snapshotHash([]byte("old")), Pending: snapshotHash([]byte("next"))},
		"b.json":   {Hash: snapshotHash([]byte("old")), Pending: snapshotHash([]byte("next"))},
		"new.json": {Pending: snapshotHash([]byte("next"))},
	}}
	if err := writeSnapshotState(filepath.Join(private, key+".json"), state); err != nil {
		t.Fatal(err)
	}
	snapshotTestFile(t, dir, "a.json", "next")
	snapshotTestFile(t, dir, "b.json", "old")
	files := map[string][]byte{"a.json": []byte("latest"), "b.json": []byte("latest"), "new.json": []byte("latest")}
	if err := SyncSnapshots(context.Background(), dir, private, key, files); err != nil {
		t.Fatalf("interrupted own export treated as conflict: %v", err)
	}
	for path := range files {
		if snapshotTestRead(t, dir, path) != "latest" {
			t.Fatalf("resume did not synchronize %s", path)
		}
	}
	finished, err := readSnapshotState(filepath.Join(private, key+".json"))
	if err != nil || finished.Files["a.json"].Pending != "" {
		t.Fatalf("pending journal not finalized: %#v %v", finished, err)
	}
	snapshotTestFile(t, dir, "a.json", "external after restart")
	var conflict *SnapshotConflictError
	if err := SyncSnapshots(context.Background(), dir, private, key, files); !errors.As(err, &conflict) {
		t.Fatalf("later external edit overwritten: %v", err)
	}
}

func TestSnapshotsRejectCorruptStateUnsafePathsAndCancellation(t *testing.T) {
	dir, private := t.TempDir(), t.TempDir()
	key := strings.Repeat("d", 64)
	snapshotTestFile(t, private, key+".json", `{"format":1,"files":{"../outside":{"hash":"bad"}}}`)
	if err := SyncSnapshots(context.Background(), dir, private, key, map[string][]byte{"a.json": []byte("new")}); !errors.Is(err, ErrSnapshotState) {
		t.Fatalf("corrupt state accepted: %v", err)
	}
	if err := os.Remove(filepath.Join(private, key+".json")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../outside", "/outside", "content/../../outside", "content\\escape", "C:/escape"} {
		if err := SyncSnapshots(context.Background(), dir, private, key, map[string][]byte{path: []byte("new")}); !errors.Is(err, ErrSnapshotPath) {
			t.Fatalf("unsafe path accepted %q: %v", path, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := SyncSnapshots(ctx, dir, private, key, map[string][]byte{"a.json": []byte("new")}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("canceled request wrote export")
	}
	snapshotTestFile(t, dir, "content", "not a directory")
	if err := SyncSnapshots(context.Background(), dir, private, key, map[string][]byte{"a.json": []byte("new"), "content/b.json": []byte("new")}); !errors.Is(err, ErrSnapshotPath) {
		t.Fatalf("occupied directory accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid later parent left earlier write")
	}
}
