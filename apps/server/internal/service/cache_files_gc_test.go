package service

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/store/storetest"
	"mpackstation/internal/task"
)

func TestCacheFileInterruptedMoveAndReferenceRace(t *testing.T) {
	for _, scenario := range []string{"cancel-and-resume", "reattach", "new-file"} {
		t.Run(scenario, func(t *testing.T) {
			f := newProjectIndexFixture(t)
			blobs, err := f.app.iconBlobStore()
			if err != nil {
				t.Fatal(err)
			}
			data := []byte("original")
			hash, err := blobs.PutBytes(data)
			if err != nil {
				t.Fatal(err)
			}
			address, err := blobs.Location(hash)
			if err != nil {
				t.Fatal(err)
			}
			root, err := blobs.OpenCacheDirectory(address)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			dir, name := filepath.Dir(address), filepath.Base(address)
			digest := sha256Hex(data)
			receipt := store.NewScopedID("cache-gc", "jar", hash+":"+digest)
			private := filepath.Join("."+receipt, "archive")
			detached := false
			detach := func(reason, path string) func(context.Context, *store.Repository) error {
				return func(context.Context, *store.Repository) error { detached = true; return nil }
			}
			commit := func(action func(context.Context, *store.Repository) error, restore func() error) (bool, error) {
				if restore == nil {
					if err := action(ctx, f.app.repo); err != nil {
						return false, err
					}
					if scenario == "cancel-and-resume" {
						cancel()
					}
					if scenario == "new-file" {
						if err := root.WriteFile(name, []byte("new"), 0600); err != nil {
							return false, err
						}
					}
					return true, nil
				}
				if scenario == "cancel-and-resume" {
					return true, action(t.Context(), f.app.repo)
				}
				return false, restore()
			}
			applied, err := collectVerifiedCacheEntry(ctx, root, dir, name, receipt, digest, int64(len(data)), commit, detach)
			if applied || detached {
				t.Fatal("removed live input")
			}
			if scenario == "cancel-and-resume" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if b, err := root.ReadFile(private); err != nil || string(b) != "original" {
					t.Fatal("lost recovery file", err)
				}
				applied, err = collectVerifiedCacheEntry(t.Context(), root, dir, name, receipt, digest, int64(len(data)), commit, detach)
				if err != nil || !applied || !detached {
					t.Fatal("did not resume", err)
				}
				if _, err := root.Lstat(private); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("resumed file left behind", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			original := name
			if scenario == "new-file" {
				if b, err := root.ReadFile(name); err != nil || string(b) != "new" {
					t.Fatal("replaced newer bytes", err)
				}
				original = private
			}
			if b, err := root.ReadFile(original); err != nil || string(b) != "original" {
				t.Fatal("lost original bytes", err)
			}
		})
	}
}

func TestCacheGCRespectsBlobGraceReferencesAndRemoteExpiry(t *testing.T) {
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
	files := map[string]string{}
	digest := map[string]string{}
	for _, id := range []string{"expired", "rebound", "changed", "linked"} {
		data := []byte(id)
		hash, err := blobs.PutBytes(data)
		check(err)
		digest[id] = hash
		path, err := blobs.Location(hash)
		check(err)
		files[id] = filepath.Join(f.app.dataDir, filepath.FromSlash(path))
		storetest.SeedJar(t, f.db, hash, sha256Hex(data), path, len(data))
	}
	link := func(id string) {
		storetest.SeedFile(t, f.db, id, digest[id], sha256Hex([]byte(id)), len(id))
	}
	link("linked")
	for _, id := range []string{"expired-remote", "stale-remote", "shared", "modified-remote", "foreign"} {
		data := []byte(id)
		sha := sha256Hex(data)
		path := "provider-cache/modrinth/" + sha
		if id == "foreign" {
			path = "other/" + sha
		}
		files[id] = filepath.Join(f.app.dataDir, filepath.FromSlash(path))
		check(os.MkdirAll(filepath.Dir(files[id]), 0700))
		check(os.WriteFile(files[id], data, 0600))
		stamp := now.Add(-48 * time.Hour)
		if id == "stale-remote" {
			stamp = now.Add(-2 * time.Hour)
		}
		insert := func(key string) {
			storetest.SeedRemoteCache(t, f.db, key, path, sha, len(data), stamp.UnixMilli())
		}
		insert(id)
		if id == "shared" {
			insert("other")
		}
	}
	assert := func(id string, want bool) {
		t.Helper()
		_, err := os.Stat(files[id])
		if want && err != nil || !want && !os.IsNotExist(err) {
			t.Fatalf("%s want present=%t: %v", id, want, err)
		}
	}
	check(os.WriteFile(files["modified-remote"], []byte("new file"), 0600))
	run()
	assert("expired-remote", false)
	for _, id := range []string{"expired", "stale-remote", "shared", "modified-remote", "foreign", "linked"} {
		assert(id, true)
	}
	storetest.RequireCount(t, f.db, storetest.BlobGrace, 3)
	link("rebound")
	storetest.RequireCount(t, f.db, storetest.BlobGrace, 2)
	check(os.WriteFile(files["changed"], []byte("Changed"), 0600))
	now = now.Add(8 * 24 * time.Hour)
	run()
	assert("expired", false)
	assert("stale-remote", false)
	for _, id := range []string{"changed", "rebound", "linked", "shared", "modified-remote", "foreign"} {
		assert(id, true)
	}
	storetest.RequireCount(t, f.db, storetest.JarIndex, 3)
	storetest.RequireCount(t, f.db, storetest.RetainedBlobErrors, 1)
	if _, err := blobs.OpenCacheDirectory(fmt.Sprintf("../blobs/aa/%x", sha1.Sum([]byte("foreign")))); err == nil {
		t.Fatal("accepted traversal")
	}
	run()
	storetest.RequireCount(t, f.db, storetest.JarIndex, 3)
}
