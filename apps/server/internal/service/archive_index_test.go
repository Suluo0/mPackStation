package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"mpackstation/internal/provider"
)

func originalArchiveFixture(t *testing.T) (*API, string, string, map[string][]byte) {
	t.Helper()
	files := map[string][]byte{
		"fabric.mod.json":                       []byte(`{"id":"testmod","version":"1.0.0"}`),
		"assets/testmod/models/item/thing.json": []byte(`{"parent":"item/generated"}`),
		"assets/testmod/lang/zh_cn.json":        []byte(`{"item.testmod.thing":"测试物品"}`),
		"data/testmod/recipe/invalid.json":      []byte("original invalid JSON must still be accessible"),
		"data/testmod/structure/test.nbt":       {0, 1, 255, 42, 0, 11},
		"testmod/Example.class":                 {202, 254, 186, 190, 0, 0},
		"LICENSE.txt":                           []byte("original license"),
	}
	for i := 0; i < 57; i++ {
		files[fmt.Sprintf("extra/%03d.txt", i)] = []byte("original")
	}
	var jar bytes.Buffer
	z := zip.NewWriter(&jar)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	a, pack, modID := modContentFixtureWithJar(t, jar.Bytes())
	mod, err := a.repo.GetPackModInPack(context.Background(), pack, modID)
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err = os.Mkdir(filepath.Join(instance, "mods"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(instance, "mods", mod.FileName), jar.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err = a.repo.SetPackInstanceDir(context.Background(), pack, instance); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry()) // no network fallback can mask missing original bytes
	t.Cleanup(a.CloseArchiveIndexes)
	return a, pack, modID, files
}

func TestOriginalArchiveAccessibleWithoutParsingOrIndexing(t *testing.T) {
	a, pack, mod, files := originalArchiveFixture(t)
	ctx := context.Background()
	root, err := a.ListArchiveDirectory(ctx, pack, mod, "", "", "", 50)
	if err != nil || root.Revision == "" || len(root.Items) == 0 {
		t.Fatalf("root before indexing: %+v %v", root, err)
	}
	for name, want := range files {
		got, err := a.ReadArchiveFile(ctx, pack, mod, name, root.Revision)
		if err != nil || !bytes.Equal(got.Body, want) {
			t.Fatalf("exact original %s: %v", name, err)
		}
	}
	w, release, err := a.archiveWorkspace(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	stats := w.Stats()
	release()
	if stats.Ready != 0 || stats.Segments != 0 || stats.Built != 0 {
		t.Fatalf("browse unexpectedly indexed: %+v", stats)
	}
	if _, err = a.repo.LatestModContentRun(ctx, mod); err == nil {
		t.Fatal("raw access unexpectedly created a semantic parse run")
	}
}

func TestOriginalArchivePaginationAndRevisionGuards(t *testing.T) {
	a, pack, mod, _ := originalArchiveFixture(t)
	ctx := context.Background()
	page, err := a.ListArchiveDirectory(ctx, pack, mod, "extra", "", "", 50)
	if err != nil || len(page.Items) != 50 || page.NextCursor == nil || page.Total != 57 {
		t.Fatalf("first page: %+v %v", page, err)
	}
	next, err := a.ListArchiveDirectory(ctx, pack, mod, "extra", *page.NextCursor, page.Revision, 50)
	if err != nil || len(next.Items) != 7 || next.NextCursor != nil || next.Items[0].Path <= page.Items[49].Path {
		t.Fatalf("next page: %+v %v", next, err)
	}
	if _, err = a.ReadArchiveFile(ctx, pack, mod, "LICENSE.txt", "wrong-revision"); err == nil {
		t.Fatal("stale locator accepted")
	}
	if _, err = a.ListArchiveDirectory(ctx, pack, mod, "extra", *page.NextCursor, "", 50); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("unpinned cursor: %v", err)
	}
	for _, name := range []string{"../secret", `..\secret`, "/secret"} {
		if _, err = a.ReadArchiveFile(ctx, pack, mod, name, ""); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("unsafe path %s: %v", name, err)
		}
	}
	if _, err = a.ListArchiveDirectory(ctx, pack, mod, "missing", "", "", 50); err == nil {
		t.Fatal("missing directory returned success")
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "Other", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.ReadArchiveFile(ctx, other.ID, mod, "LICENSE.txt", ""); err == nil {
		t.Fatal("cross-pack source accepted")
	}
}

func TestOriginalArchiveSearchIndexAndRestartReuse(t *testing.T) {
	a, pack, mod, files := originalArchiveFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	w, release, err := a.archiveWorkspace(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.EnsureFile(ctx, mod, "LICENSE.txt", 100); err != nil {
		release()
		t.Fatal(err)
	}
	before := w.Stats()
	if err = w.Ensure(ctx, mod, 10); err != nil {
		release()
		t.Fatal(err)
	}
	after := w.Stats()
	release()
	if before.FileBuilt != 1 || after.FileBuilt != 1 || after.Built != 1 || after.Segments != 2 {
		t.Fatalf("priority work not reused: before=%+v after=%+v", before, after)
	}
	for _, q := range []string{"LICENSE", "Example.class", "测试物品", "invalid.json"} {
		hits, err := a.SearchArchiveContent(ctx, pack, mod, q, "", 100)
		if err != nil || !hits.Complete || len(hits.Items) == 0 || len(hits.Pending) != 0 {
			t.Fatalf("search %s: %+v %v", q, hits, err)
		}
		for _, hit := range hits.Items {
			raw, err := a.ReadArchiveFile(ctx, pack, hit.Source, hit.Path, hit.Revision)
			if err != nil || !bytes.Equal(raw.Body, files[hit.Path]) {
				t.Fatalf("search locator round trip: %+v %v", hit, err)
			}
		}
	}
	if _, err = a.repo.LatestModContentRun(ctx, mod); err == nil {
		t.Fatal("lightweight search invoked legacy parser")
	}
	a.CloseArchiveIndexes()
	reopened := New(nil)
	reopened.repo = a.repo
	reopened.dataDir = a.dataDir
	t.Cleanup(reopened.CloseArchiveIndexes)
	w, release, err = reopened.archiveWorkspace(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err = w.Ensure(ctx, mod, 10); err != nil {
		t.Fatal(err)
	}
	if stats := w.Stats(); stats.Built != 0 || stats.Reused != 1 || stats.Segments != 2 {
		t.Fatalf("restart rewrote original index: %+v", stats)
	}
}

func TestOriginalArchiveParallelReadsAndChangedSource(t *testing.T) {
	a, pack, mod, files := originalArchiveFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := a.ReadArchiveFile(ctx, pack, mod, "testmod/Example.class", "")
			if err != nil || !bytes.Equal(got.Body, files["testmod/Example.class"]) {
				t.Errorf("parallel read: %v", err)
			}
		}()
	}
	wg.Wait()
	w, release, err := a.archiveWorkspace(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.Ensure(ctx, mod, 100); err != nil {
		release()
		t.Fatal(err)
	}
	release()
	record, err := a.repo.GetPackModInPack(ctx, pack, mod)
	if err != nil {
		t.Fatal(err)
	}
	f, err := a.openInstanceModArchive(ctx, record)
	if err != nil {
		t.Fatal(err)
	}
	name := f.Name()
	f.Close()
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(name, time.Now(), info.ModTime().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ReadArchiveFile(ctx, pack, mod, "LICENSE.txt", ""); err == nil {
		t.Fatal("changed source read accepted")
	}
	if _, err = a.SearchArchiveContent(ctx, pack, "", "LICENSE", "", 50); err == nil {
		t.Fatal("global search returned stale locator")
	}
}

func TestOriginalArchiveAccessSurvivesBrokenSearchIndex(t *testing.T) {
	a, pack, mod, files := originalArchiveFixture(t)
	key := sha256.Sum256([]byte(pack))
	file := filepath.Join(a.dataDir, "mounted-index", hex.EncodeToString(key[:]), "main.midx")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("broken search index"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := a.ListArchiveDirectory(context.Background(), pack, mod, "", "", "", 50)
	if err != nil {
		t.Fatalf("search cache corruption blocked original directory: %v", err)
	}
	got, err := a.ReadArchiveFile(context.Background(), pack, mod, "LICENSE.txt", root.Revision)
	if err != nil || !bytes.Equal(got.Body, files["LICENSE.txt"]) {
		t.Fatalf("search cache corruption blocked original bytes: %v", err)
	}
	w, release, err := a.archiveWorkspace(context.Background(), pack)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err = w.Ensure(context.Background(), mod, 100); err == nil {
		t.Fatal("corrupt index silently accepted")
	}
	if _, err = a.ReadArchiveFile(context.Background(), pack, mod, "LICENSE.txt", root.Revision); err != nil {
		t.Fatalf("index failure blocked later original read: %v", err)
	}
}
