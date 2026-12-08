package blobstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotConflictDecisionStaleAndReplay(t *testing.T) {
	ctx := context.Background()
	dir, private, backups := t.TempDir(), t.TempDir(), t.TempDir()
	key := strings.Repeat("a", 64)
	files := map[string][]byte{"a.json": []byte("original"), "content/b.json": []byte("original")}
	if err := SyncSnapshots(ctx, dir, private, key, files); err != nil {
		t.Fatal(err)
	}
	snapshotTestFile(t, dir, "a.json", "external")
	if err := os.Remove(filepath.Join(dir, "content/b.json")); err != nil {
		t.Fatal(err)
	}
	conflicts, err := InspectSnapshotConflicts(ctx, dir, private, key, files)
	if err != nil || len(conflicts) != 2 || conflicts[1].DiskExists {
		t.Fatalf("preview %#v %v", conflicts, err)
	}
	digest, err := BackupSnapshot(ctx, backups, conflicts[0].Disk)
	if err != nil || snapshotTestRead(t, backups, digest+".bin") != "external" {
		t.Fatal("backup bytes missing", err)
	}
	snapshotTestFile(t, dir, "a.json", "newer external")
	var conflict *SnapshotConflictError
	targets := map[string]string{"a.json": conflicts[0].DiskHash, "content/b.json": ""}
	if err := AuthorizeSnapshotResolution(ctx, dir, private, key, targets, files); !errors.As(err, &conflict) {
		t.Fatal("stale approval accepted", err)
	}
	if err := SyncSnapshots(ctx, dir, private, key, files); !errors.As(err, &conflict) || len(conflict.Paths) != 2 {
		t.Fatal("partial approval wrote baseline", err)
	}
	snapshotTestFile(t, dir, "a.json", "external")
	if err := AuthorizeSnapshotResolution(ctx, dir, private, key, targets, files); err != nil {
		t.Fatal(err)
	}
	if snapshotTestRead(t, dir, "a.json") != "external" {
		t.Fatal("approval exported early")
	}
	if err := SyncSnapshots(ctx, dir, private, key, files); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeSnapshotResolution(ctx, dir, private, key, targets, files); err != nil {
		t.Fatal("replay rejected completed export", err)
	}
	if snapshotTestRead(t, dir, "content/b.json") != "original" {
		t.Fatal("approved recreation failed")
	}
	if err := AuthorizeSnapshotResolution(ctx, dir, private, key, map[string]string{"../escape": ""}, files); err == nil {
		t.Fatal("unknown path approved")
	}
	if err := os.WriteFile(filepath.Join(backups, digest+".bin"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := BackupSnapshot(ctx, backups, []byte("external")); !errors.Is(err, ErrSnapshotState) {
		t.Fatal("corrupt backup reused", err)
	}
}

func TestSnapshotConflictPreviewIsReadOnlyAndBounded(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	private := filepath.Join(parent, "absent")
	key := strings.Repeat("b", 64)
	snapshotTestFile(t, dir, "a.json", "legacy")
	if c, err := InspectSnapshotConflicts(context.Background(), dir, private, key, map[string][]byte{"a.json": []byte("workspace")}); err != nil || len(c) != 1 {
		t.Fatal(c, err)
	}
	if _, err := os.Stat(private); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview created state directory")
	}
	for _, path := range []string{"../escape", "content/deep/a.json", "C:/absolute", "content/../a.json"} {
		if _, _, err := ReadSnapshot(context.Background(), dir, path); !errors.Is(err, ErrSnapshotPath) {
			t.Fatal("invalid path accepted", path, err)
		}
	}
	f, err := os.Create(filepath.Join(dir, "large.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(snapshotLimit + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, _, err := ReadSnapshot(context.Background(), dir, "large.json"); !errors.Is(err, ErrSnapshotPath) {
		t.Fatal("oversized file read", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ReadSnapshot(ctx, dir, "a.json"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
}
