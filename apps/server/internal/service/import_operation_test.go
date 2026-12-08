package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestImportInputAndResultRemainBoundAcrossFailureAndRetry(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "import.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewImportService(db)
	stager, err := blobstore.NewStager(t.TempDir(), blobstore.DefaultImportBudget())
	if err != nil {
		t.Fatal(err)
	}
	service.SetStager(stager)
	root := t.TempDir()
	service.projectRoot = func() (string, error) { return root, nil }
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	service.SetTaskQueue(queue)
	if err := service.RegisterTaskHandlerOnQueue(queue); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "source.mrpack")
	sample := "original override"
	writeZipEntry(t, src, map[string]string{
		"modrinth.index.json":           `{"formatVersion":1,"game":"minecraft","name":"Resume pack","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15"},"files":[]}`,
		"overrides/config/override.txt": sample,
		"overrides/mods/example.jar":    string(buildMinimalJar(t)),
	})
	preview, err := service.Inspect(ctx, ImportPreviewInput{Source: ImportSourceLocalZip, Path: src})
	if err != nil {
		t.Fatal(err)
	}
	// The task must use the previously previewed bytes from its private copy.
	if err := os.WriteFile(src, []byte("changed original outside staging"), 0600); err != nil {
		t.Fatal(err)
	}
	in := ImportConfirmInput{PreviewID: preview.ID, Token: preview.Token, InputHash: preview.InputHash, IdempotencyKey: "import-retry"}
	mustExec(t, db, `CREATE TRIGGER reject_preview_binding BEFORE UPDATE OF consumed_task_id ON import_previews BEGIN SELECT RAISE(ABORT,'injected binding failure'); END`)
	if _, _, err := service.Confirm(ctx, in); err == nil {
		t.Fatal("expected binding failure")
	}
	var submitted int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE kind='import'`).Scan(&submitted); err != nil || submitted != 0 {
		t.Fatalf("submit did not roll back: %d, %v", submitted, err)
	}
	mustExec(t, db, `DROP TRIGGER reject_preview_binding`)
	job, _, err := service.Confirm(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.IdempotencyKey = "different-key"
	replay, reused, err := service.Confirm(ctx, in)
	if err != nil || !reused || replay.ID != job.ID {
		t.Fatalf("confirm replay = %+v, %v, %v", replay, reused, err)
	}

	mustExec(t, db, `CREATE TRIGGER reject_import_completion BEFORE UPDATE OF result_completed_at ON import_previews
		BEGIN SELECT RAISE(ABORT,'injected completion failure'); END`)
	if _, err := queue.RunOnce(ctx, "worker-1"); err != nil {
		t.Fatal(err)
	}
	failed, err := queue.Get(ctx, job.ID)
	if err != nil || failed.Status != task.StatusQueued || failed.ErrorCode != "task_failed" {
		t.Fatalf("first attempt = %+v, %v", failed, err)
	}
	record, err := service.repo.GetImportPreview(ctx, preview.ID)
	if err != nil || record.ResultPackID == "" || record.ResultCompletedAt.Valid {
		t.Fatalf("preview record = %+v, %v", record, err)
	}
	if _, err := os.Stat(record.StagedPath); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `DROP TRIGGER reject_import_completion`)
	if err := queue.Cancel(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if err := queue.Retry(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.RunOnce(ctx, "worker-2"); err != nil {
		t.Fatal(err)
	}
	finished, err := queue.Get(ctx, job.ID)
	if err != nil || finished.Status != task.StatusSucceeded {
		t.Fatalf("retry = %+v, %v", finished, err)
	}
	after, err := service.repo.GetImportPreview(ctx, preview.ID)
	if err != nil || after.ResultPackID != record.ResultPackID || !after.ResultCompletedAt.Valid {
		t.Fatalf("result identity changed = %+v, %v", after, err)
	}
	pack, err := service.repo.GetPack(ctx, after.ResultPackID)
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(filepath.Join(pack.InstanceDir, "config", "override.txt"))
	if err != nil || string(bytes) != sample {
		t.Fatalf("fixed import bytes = %q, %v", bytes, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM packs`).Scan(&submitted); err != nil || submitted != 1 {
		t.Fatalf("retry created another pack: %d, %v", submitted, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM pack_mods WHERE origin='import'`).Scan(&submitted); err != nil || submitted != 1 {
		t.Fatalf("retry duplicated members: %d, %v", submitted, err)
	}
	if _, err := os.Stat(after.StagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("successful import did not remove its stage: %v", err)
	}
	if bytes, err := os.ReadFile(src); err != nil || string(bytes) != "changed original outside staging" {
		t.Fatal("original source was changed by the task")
	}
}
