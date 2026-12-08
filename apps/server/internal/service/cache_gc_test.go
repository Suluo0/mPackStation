package service

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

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
