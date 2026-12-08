package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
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
	replacement := stage("replaced", name("108"), stale, true, true)
	if err := os.WriteFile(replacement.StagedPath, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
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
	for _, p := range []store.ImportPreviewRecord{failed, legacy, recent, live, alias} {
		if _, err := os.Lstat(p.StagedPath); err != nil {
			t.Fatalf("archived or live input lost: %s %v", p.ID, err)
		}
		record, err := f.app.repo.GetImportPreview(ctx, p.ID)
		if err != nil || record.StagedPath != p.StagedPath {
			t.Fatalf("retained receipt %s: %+v %v", p.ID, record, err)
		}
	}
	for _, p := range []store.ImportPreviewRecord{foreign, replacement} {
		if _, err := os.Lstat(p.StagedPath); err != nil {
			t.Fatalf("unowned file was removed: %s %v", p.ID, err)
		}
		record, err := f.app.repo.GetImportPreview(ctx, p.ID)
		if err != nil || record.StagedPath != "" {
			t.Fatalf("invalid stage remained in the collection queue: %+v %v", record, err)
		}
		projectIndexCount(t, f.db, `SELECT count(*) FROM audit_events WHERE action='import.stage_retained' AND request_id=?`, 1, p.ID)
	}

}

func TestCacheGCInvalidBatchDoesNotStarveNextPass(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	if err := f.queue.RegisterHandler(task.KindCacheGC, task.HandlerFunc(f.app.HandleCacheGCTask)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.iconBlobStore(); err != nil {
		t.Fatal(err)
	}
	stale := f.app.now().Add(-48 * time.Hour).UnixMilli()
	outside := t.TempDir()
	for i := range 64 {
		id := fmt.Sprintf("bad-%02d", i)
		newGCPreview(t, f, id, filepath.Join(outside, "mpack-import-"+fmt.Sprint(i)), stale)
	}
	owned := filepath.Join(f.app.dataDir, "tmp", "mpack-import-100")
	preview := newGCPreview(t, f, "z-owned", owned, stale)
	if err := os.WriteFile(owned, []byte(preview.ID), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.app.ScheduleCacheGC(ctx); err != nil {
			t.Fatal(err)
		}
		f.run(t, task.StatusSucceeded)
	}
	if _, err := os.Lstat(owned); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid first batch starved owned stage: %v", err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM audit_events WHERE action='import.stage_retained'`, 64)
}

func TestCacheGCRevalidatesReferencesAndFenceBeforeFileEffects(t *testing.T) {
	for _, scenario := range []string{"reference before move", "reference before unlink", "expired lease", "expired lease before unlink", "replacement during claim", "restart after move"} {
		t.Run(scenario, func(t *testing.T) {
			f := newProjectIndexFixture(t)
			ctx := t.Context()
			if _, err := f.app.iconBlobStore(); err != nil {
				t.Fatal(err)
			}
			stale := f.app.now().Add(-48 * time.Hour).UnixMilli()
			dir := importStageDirectory(f.app.dataDir)
			name := "mpack-import-314159"
			path := filepath.Join(dir, name)
			preview := newGCPreview(t, f, "source", path, stale)
			if err := os.WriteFile(path, []byte(preview.ID), 0o600); err != nil {
				t.Fatal(err)
			}
			if scenario == "restart after move" {
				vault := filepath.Join(dir, "."+store.NewScopedID("import-stage-gc", preview.ID, preview.InputHash))
				if err := os.Mkdir(vault, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path, filepath.Join(vault, "archive")); err != nil {
					t.Fatal(err)
				}
			}
			var handlerErr error
			handler := task.HandlerFunc(func(ctx context.Context, execution *task.Execution) error {
				const version = "fixture"
				authority, err := execution.Authorize(ctx, task.Operation{Kind: task.KindCacheGC, Key: execution.Task.ID}, task.StatusRunning, version)
				if err != nil {
					return err
				}
				cutoff := f.app.now().Add(-24 * time.Hour).UnixMilli()
				stages, err := f.app.repo.ListCollectibleImportStages(ctx, cutoff)
				if err != nil || len(stages) != 1 {
					t.Fatalf("select expired candidate: %+v %v", stages, err)
				}
				root, err := os.OpenRoot(dir)
				if err != nil {
					return err
				}
				defer root.Close()
				commit := f.app.importStageCommit(ctx, execution, authority, version, stages[0], cutoff)
				calls := 0
				_, handlerErr = f.app.collectImportStage(ctx, root, stages[0], cutoff,
					func(effect func(context.Context, *store.Repository) error, restore func() error) (bool, error) {
						calls++
						switch {
						case (scenario == "reference before move" && calls == 1) || (scenario == "reference before unlink" && calls == 2):
							newGCPreview(t, f, "new-reference", path, f.app.now().Add(time.Hour).UnixMilli())
						case (scenario == "expired lease" && calls == 1) || (scenario == "expired lease before unlink" && calls == 2):
							mustExec(t, f.db, `UPDATE tasks SET lease_expires_at=0 WHERE id=?`, execution.Task.ID)
						case scenario == "replacement during claim" && calls == 1:
							info, err := os.Stat(path)
							if err != nil {
								t.Fatal(err)
							}
							if err := os.WriteFile(path, []byte("change"), 0o600); err != nil {
								t.Fatal(err)
							}
							if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
								t.Fatal(err)
							}
						}
						return commit(effect, restore)
					})
				return handlerErr
			})
			if err := f.queue.RegisterHandler(task.KindCacheGC, handler); err != nil {
				t.Fatal(err)
			}
			if err := f.app.ScheduleCacheGC(ctx); err != nil {
				t.Fatal(err)
			}
			_, runErr := f.queue.RunOnce(ctx, "gc-fence-test")
			if scenario == "expired lease" || scenario == "expired lease before unlink" {
				if !errors.Is(handlerErr, task.ErrCommitNotAuthorized) {
					t.Fatalf("stale authority must be rejected: handler=%v queue=%v", handlerErr, runErr)
				}
			} else if runErr != nil || handlerErr != nil {
				t.Fatalf("cache maintenance: handler=%v queue=%v", handlerErr, runErr)
			}
			body, err := os.ReadFile(path)
			switch scenario {
			case "replacement during claim":
				if err != nil || string(body) != "change" {
					t.Fatalf("external replacement lost: %q %v", body, err)
				}
				projectIndexCount(t, f.db, `SELECT count(*) FROM audit_events WHERE action='import.stage_retained'`, 1)
			case "expired lease before unlink":
				vault := filepath.Join(dir, "."+store.NewScopedID("import-stage-gc", preview.ID, preview.InputHash), "archive")
				body, err := os.ReadFile(vault)
				if err != nil || string(body) != preview.ID {
					t.Fatalf("expired execution removed isolated archive: %q %v", body, err)
				}
			case "restart after move":
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("interrupted move not reclaimed: %q %v", body, err)
				}
				projectIndexCount(t, f.db, `SELECT count(*) FROM import_previews WHERE staged_path=''`, 1)
			default:
				if err != nil || string(body) != preview.ID {
					t.Fatalf("protected bytes lost: %q %v", body, err)
				}
			}
		})
	}
}

func newGCPreview(t *testing.T, f *projectIndexFixture, id, path string, expires int64) store.ImportPreviewRecord {
	t.Helper()
	p := store.ImportPreviewRecord{
		ID: id, TokenHash: hashToken("token-" + id), InputHash: sha256Hex([]byte(id)), Source: "local_zip",
		StagedPath: path, InputFixed: true,
		ExpiresAt: sql.NullInt64{Int64: expires, Valid: true},
		CreatedAt: sql.NullInt64{Int64: expires - 600_000, Valid: true},
	}
	if err := f.app.repo.CreateImportPreview(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return p
}
