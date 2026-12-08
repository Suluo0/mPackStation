package service

// Regression test for R-11 (2026-10-13): launcher work must name its pack.
// Pack-scoped guards — including the active-task check that runs before a pack
// is deleted — only see tasks whose row carries pack_id. The pre-fix submit
// left it NULL while the payload still mentioned the pack, so a running launch
// was invisible to the guard.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestLauncherSubmitCarriesPackScope(t *testing.T) {
	// The submit path refuses to queue work when the launcher binary is absent;
	// point it at any real file so the assertion stays about pack scope.
	t.Setenv("MPACK_LAUNCHER_BIN", os.Args[0])

	db, err := store.Open(filepath.Join(t.TempDir(), "launcher-scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	api := New(db, db)
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	api.SetTaskQueue(queue)

	ctx := context.Background()
	pack, err := api.CreatePack(ctx, CreatePackInput{Name: "Launcher Scope", MCVersion: "1.21.1", Loader: "fabric"}, "launcher-scope")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	install, _, err := api.SubmitLauncherInstall(ctx, LauncherInstallPayload{
		PackID: pack.ID, Version: "1.21.1", MinecraftDir: dir,
	})
	if err != nil {
		t.Fatalf("submit install: %v", err)
	}
	if install.PackID == nil || *install.PackID != pack.ID {
		t.Fatalf("install task pack scope = %v, want %q", install.PackID, pack.ID)
	}

	launch, _, err := api.SubmitLauncherLaunch(ctx, LauncherLaunchPayload{
		PackID: pack.ID, Version: "1.21.1", Username: "tester", AccountType: "offline", MinecraftDir: dir,
	})
	if err != nil {
		t.Fatalf("submit launch: %v", err)
	}
	if launch.PackID == nil || *launch.PackID != pack.ID {
		t.Fatalf("launch task pack scope = %v, want %q", launch.PackID, pack.ID)
	}

	// The scope must be durable, not just present on the returned struct.
	for _, id := range []string{install.ID, launch.ID} {
		stored, err := queue.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if stored.PackID == nil || *stored.PackID != pack.ID {
			t.Fatalf("stored task %s pack scope = %v, want %q", id, stored.PackID, pack.ID)
		}
	}
}
