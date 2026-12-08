package blobstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedSnapshotsPruneOnlyOwnedExportsWithBackup(t *testing.T) {
	ctx, dir, stateDir, backups := context.Background(), t.TempDir(), t.TempDir(), t.TempDir()
	key := strings.Repeat("a", 64)
	initial := map[string][]byte{"content/a.json": []byte("recipe"), "quests/book.json": []byte("quest"), "pack-log.json": []byte("pack"), ".gitignore": []byte("ignore")}
	if err := SyncSnapshots(ctx, dir, stateDir, key, initial); err != nil {
		t.Fatal(err)
	}
	snapshotTestFile(t, dir, "content/foreign.json", "user-owned")
	wanted := map[string][]byte{"pack-log.json": []byte("pack")}
	if err := SyncSnapshots(ctx, dir, stateDir, key, wanted); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "content/a.json")); err != nil {
		t.Fatal("ordinary sync pruned", err)
	}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, wanted); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"content/a.json", "quests/book.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("not removed", path, err)
		}
		body := initial[path]
		if saved, err := os.ReadFile(filepath.Join(backups, snapshotHash(body)+".bin")); err != nil || string(saved) != string(body) {
			t.Fatal("missing backup", err)
		}
	}
	for _, path := range []string{".gitignore", "pack-log.json", "content/foreign.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); err != nil {
			t.Fatal("removed unowned/non-content", path, err)
		}
	}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, wanted); err != nil {
		t.Fatal("idempotent", err)
	}
}

func TestManagedSnapshotsExternalObsoleteChangeBlocksWholeBatch(t *testing.T) {
	ctx, dir, stateDir, backups := context.Background(), t.TempDir(), t.TempDir(), t.TempDir()
	key := strings.Repeat("b", 64)
	initial := map[string][]byte{"content/a.json": []byte("recipe"), "quests/book.json": []byte("quest"), "pack-log.json": []byte("old")}
	if err := SyncSnapshots(ctx, dir, stateDir, key, initial); err != nil {
		t.Fatal(err)
	}
	snapshotTestFile(t, dir, "content/a.json", "external")
	wanted := map[string][]byte{"pack-log.json": []byte("new")}
	var conflict *SnapshotConflictError
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, wanted); !errors.As(err, &conflict) || len(conflict.Paths) != 1 {
		t.Fatal(err)
	}
	for path, expected := range map[string]string{"content/a.json": "external", "quests/book.json": "quest", "pack-log.json": "old"} {
		if body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); err != nil || string(body) != expected {
			t.Fatal(path, string(body), err)
		}
	}
	preview, err := InspectManagedSnapshotConflicts(ctx, dir, stateDir, key, wanted)
	if err != nil || len(preview) != 1 || preview[0].WorkspaceHash != "" || string(preview[0].Disk) != "external" {
		t.Fatal(preview, err)
	}
	if err := AuthorizeManagedSnapshotResolution(ctx, dir, stateDir, key, map[string]string{"content/a.json": preview[0].DiskHash}, wanted); err != nil {
		t.Fatal(err)
	}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, wanted); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(filepath.Join(backups, snapshotHash([]byte("external"))+".bin")); err != nil || string(saved) != "external" {
		t.Fatal("approved external deletion not backed up", err)
	}
	if err := AuthorizeManagedSnapshotResolution(ctx, dir, stateDir, key, map[string]string{"content/unknown.json": ""}, wanted); !errors.As(err, &conflict) {
		t.Fatal("unknown file adopted", err)
	}
}

func TestManagedSnapshotsRecoverInterruptedDeletionAndRecreation(t *testing.T) {
	ctx, dir, stateDir, backups := context.Background(), t.TempDir(), t.TempDir(), t.TempDir()
	key := strings.Repeat("c", 64)
	state := snapshotState{Format: 1, Files: map[string]snapshotRecord{
		"content/a.json":   {Hash: snapshotHash([]byte("old-a")), Deleting: true},
		"quests/book.json": {Hash: snapshotHash([]byte("old-q")), Deleting: true},
	}}
	// Model exit after a.json was removed, before book.json was removed.
	snapshotTestFile(t, dir, "quests/book.json", "old-q")
	if err := writeSnapshotState(filepath.Join(stateDir, key+".json"), state); err != nil {
		t.Fatal(err)
	}
	// A new workspace draft can safely revive an interrupted app deletion.
	wanted := map[string][]byte{"content/a.json": []byte("revived")}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, wanted); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "content/a.json")); err != nil || string(body) != "revived" {
		t.Fatal(string(body), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "quests/book.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	state, err := readSnapshotState(filepath.Join(stateDir, key+".json"))
	if err != nil || len(state.Files) != 1 || state.Files["content/a.json"].Deleting {
		t.Fatal(state, err)
	}
}

func TestManagedSnapshotsPendingOwnershipAndUnsafeDeletion(t *testing.T) {
	ctx, dir, stateDir, backups := context.Background(), t.TempDir(), t.TempDir(), t.TempDir()
	key := strings.Repeat("d", 64)
	path := "content/a.json"
	state := snapshotState{Format: 1, Files: map[string]snapshotRecord{path: {Pending: snapshotHash([]byte("initial"))}}}
	if err := writeSnapshotState(filepath.Join(stateDir, key+".json"), state); err != nil {
		t.Fatal(err)
	}
	snapshotTestFile(t, dir, path, "external after interrupted first export")
	preview, err := InspectManagedSnapshotConflicts(ctx, dir, stateDir, key, map[string][]byte{})
	if err != nil || len(preview) != 1 {
		t.Fatal(preview, err)
	}
	if err := AuthorizeManagedSnapshotResolution(ctx, dir, stateDir, key, map[string]string{path: preview[0].DiskHash}, map[string][]byte{}); err != nil {
		t.Fatal("pending-only ownership rejected", err)
	}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, map[string][]byte{}); err != nil {
		t.Fatal(err)
	}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, map[string][]byte{path: []byte("initial"), "pack-log.json": []byte("old")}); err != nil {
		t.Fatal(err)
	}
	// An externally replaced directory is never passed to recursive deletion.
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(path))); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, filepath.FromSlash(path)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SyncManagedSnapshots(ctx, dir, stateDir, backups, key, map[string][]byte{"pack-log.json": []byte("new")}); !errors.Is(err, ErrSnapshotPath) {
		t.Fatal("unsafe obsolete path accepted", err)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "pack-log.json")); err != nil || string(body) != "old" {
		t.Fatal("unsafe path allowed partial write", string(body), err)
	}
}
