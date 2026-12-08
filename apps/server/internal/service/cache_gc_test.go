package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestCacheGCTaskPrunesOnlyExpiredStageAndAcknowledgedOutbox(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := context.Background()
	if err := f.queue.RegisterHandler(task.KindCacheGC, task.HandlerFunc(f.app.HandleCacheGCTask)); err != nil {
		t.Fatal(err)
	}
	blobs, err := f.app.iconBlobStore()
	if err != nil {
		t.Fatal(err)
	}
	location, _, err := blobs.PutIconPack(ctx, []byte("published"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	before := now.Add(-48 * time.Hour)
	old := filepath.Join(f.app.dataDir, "tmp", "icon-pack-"+rand.Text())
	active := filepath.Join(f.app.dataDir, "tmp", "icon-pack-"+rand.Text())
	unrelated := filepath.Join(f.app.dataDir, "tmp", "blob-unrelated")
	for _, path := range []string{old, active, unrelated} {
		if err := os.WriteFile(path, []byte("stage"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{old, unrelated} {
		if err := os.Chtimes(path, before, before); err != nil {
			t.Fatal(err)
		}
	}
	stale := now.AddDate(0, 0, -31).UnixMilli()
	if _, err := f.db.Exec(`INSERT INTO outbox_events(id,aggregate_type,aggregate_id,event_type,payload,next_attempt_at,delivered_at,created_at)
VALUES('old','project-file','none','project.file.changed','{}',?,?,?),
('undelivered','project-file','none','project.file.changed','{}',?,NULL,?),
('recent','project-file','none','project.file.changed','{}',?,?,?)`,
		stale, stale, stale, stale, stale, stale, now.UnixMilli(), stale); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.app.ScheduleCacheGC(ctx); err != nil {
			t.Fatal(err)
		}
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='cache_gc'`, 1)
	f.run(t, task.StatusSucceeded)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("abandoned staging file remained: %v", err)
	}
	for _, path := range []string{active, unrelated} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unowned file was removed: %v", err)
		}
	}
	content, err := blobs.ReadIconPackExtent(location+"/0", int64(len("published")))
	if err != nil || string(content) != "published" {
		t.Fatalf("published pack changed: %q %v", content, err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE id='old'`, 0)
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE id IN ('undelivered','recent')`, 2)
}

func TestCacheGCReclaimsOnlyOwnedExpiredOrCompletedImportStages(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	if err := f.queue.RegisterHandler(task.KindCacheGC, task.HandlerFunc(f.app.HandleCacheGCTask)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.iconBlobStore(); err != nil {
		t.Fatal(err)
	}
	now := f.app.now()
	stale := now.Add(-48 * time.Hour).UnixMilli()
	stage := func(id, filename string, expiry int64, fixed, write bool) store.ImportPreviewRecord {
		t.Helper()
		if write {
			if err := os.WriteFile(filename, []byte(id), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		p := store.ImportPreviewRecord{
			ID: id, TokenHash: hashToken("token-" + id), InputHash: sha256Hex([]byte(id)), Source: "local_zip",
			StagedPath: filename, InputFixed: fixed,
			ExpiresAt: sql.NullInt64{Int64: expiry, Valid: true},
			CreatedAt: sql.NullInt64{Int64: stale - 600_000, Valid: true},
		}
		if err := f.app.repo.CreateImportPreview(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	name := func(id string) string { return filepath.Join(f.app.dataDir, "tmp", "mpack-import-"+id) }
	expired := stage("expired", name("100"), stale, true, true)
	complete := stage("complete", name("101"), stale, true, true)
	failed := stage("incomplete", name("102"), stale, true, true)
	legacy := stage("legacy", name("103"), stale, false, true)
	missing := stage("already-removed", name("104"), stale, true, false)
	recent := stage("within-grace", name("105"), now.Add(-12*time.Hour).UnixMilli(), true, true)
	foreign := stage("outside-stage-dir", filepath.Join(t.TempDir(), "mpack-import-106"), stale, true, true)
	live := stage("live", name("107"), now.Add(time.Hour).UnixMilli(), true, true)
	alias := stage("expired-alias", live.StagedPath, stale, true, false)
	for _, p := range []store.ImportPreviewRecord{complete, failed} {
		if err := f.app.repo.BindImportPreviewTask(ctx, p.ID, p.TokenHash, p.InputHash, p.ID+"-task", stale-100); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.app.repo.BindImportResult(ctx, complete.ID, complete.ID+"-task", f.packID); err != nil {
		t.Fatal(err)
	}
	if err := f.app.repo.CompleteImportResult(ctx, complete.ID, complete.ID+"-task", f.packID, stale); err != nil {
		t.Fatal(err)
	}
	if err := f.app.ScheduleCacheGC(ctx); err != nil {
		t.Fatal(err)
	}
	f.run(t, task.StatusSucceeded)

	for _, p := range []store.ImportPreviewRecord{expired, complete, missing} {
		if _, err := os.Lstat(p.StagedPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("owned stale archive still present: %s %v", p.ID, err)
		}
		record, err := f.app.repo.GetImportPreview(ctx, p.ID)
		if err != nil || record.InputHash != p.InputHash || record.StagedPath != "" {
			t.Fatalf("collected receipt %s: %+v %v", p.ID, record, err)
		}
	}
	record, err := f.app.repo.GetImportPreview(ctx, complete.ID)
	if err != nil || record.ResultPackID != f.packID || !record.ResultCompletedAt.Valid {
		t.Fatalf("completed result lost: %+v %v", record, err)
	}
	for _, p := range []store.ImportPreviewRecord{failed, legacy, recent, foreign, live, alias} {
		if _, err := os.Lstat(p.StagedPath); err != nil {
			t.Fatalf("archived or live input lost: %s %v", p.ID, err)
		}
		record, err := f.app.repo.GetImportPreview(ctx, p.ID)
		if err != nil || record.StagedPath != p.StagedPath {
			t.Fatalf("retained receipt %s: %+v %v", p.ID, record, err)
		}
	}
}
