package service

import (
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/task"
)

func TestIconPackReclaimedOnlyAfterAllExtentsExpire(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(f.queue.RegisterHandler(task.KindCacheGC, task.HandlerFunc(f.app.HandleCacheGCTask)))
	blobs, err := f.app.iconBlobStore()
	check(err)
	now := time.Now()
	f.app.now = func() time.Time { return now }
	run := func() { t.Helper(); check(f.app.ScheduleCacheGC(ctx)); f.run(t, task.StatusSucceeded) }
	parts := []string{"aaaa", "bbbb"}
	pack, _, err := blobs.PutIconPack(ctx, []byte(parts[0]+parts[1]))
	check(err)
	add := func(id, path string) {
		t.Helper()
		sha := fmt.Sprintf("%x", sha1.Sum([]byte(id)))
		mustExec(t, f.db, "INSERT INTO file_objects(id,sha1,sha256,size_bytes,created_at) VALUES(?,?,?,?,1)", id, sha, sha256Hex([]byte(id)), len(id))
		mustExec(t, f.db, "INSERT INTO file_locations(file_id,location,availability,verified_at) VALUES(?,?,'available',1)", id, path)
	}
	release := func(id string) {
		t.Helper()
		mustExec(t, f.db, "INSERT INTO released_icon_locations(file_id,location,released_at) SELECT file_id,location,? FROM file_locations WHERE file_id=?", now.UnixMilli(), id)
	}
	for i, part := range parts {
		add(part, fmt.Sprintf("%s/%d", pack, i*4))
	}
	loose, err := blobs.PutBytes([]byte("loose"))
	check(err)
	path, err := blobs.Location(loose)
	check(err)
	add("loose", path)
	release("loose")
	release(parts[0])
	assert := func(location string, present bool) {
		t.Helper()
		_, err := os.Stat(filepath.Join(f.app.dataDir, filepath.FromSlash(location)))
		if present && err != nil || !present && !os.IsNotExist(err) {
			t.Fatal(location, present, err)
		}
	}
	now = now.Add(8 * 24 * time.Hour)
	// A concurrent publisher can have verified a path but not yet registered it.
	func() {
		check(semanticWork.Acquire(ctx, semanticWorkBudget))
		defer semanticWork.Release(semanticWorkBudget)
		run()
		assert(path, true)
	}()
	run()
	assert(path, false)
	assert(pack, true)
	release(parts[1])
	run()
	assert(pack, true)
	now = now.Add(8 * 24 * time.Hour)
	run()
	assert(pack, false)
	projectIndexCount(t, f.db, "SELECT COUNT(*) FROM released_icon_locations", 0)
	projectIndexCount(t, f.db, "SELECT COUNT(*) FROM file_locations WHERE location LIKE 'blobs/%'", 0)
	run()
}
