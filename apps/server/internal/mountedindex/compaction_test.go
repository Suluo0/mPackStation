package mountedindex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSelectedSegmentsStayBoundedAcrossArchiveReplacement(t *testing.T) {
	checkRepeatedSelection(t, 42, 15*time.Second)
}

func TestArchiveReplacementSoak(t *testing.T) {
	if os.Getenv("MPACK_ARCHIVE_SOAK") != "1" {
		t.Skip("opt-in sustained replacement")
	}
	checkRepeatedSelection(t, 1200, 4*time.Minute)
}

func checkRepeatedSelection(t *testing.T, rounds int, budget time.Duration) {
	root := t.TempDir()
	jar, file := filepath.Join(root, "source.jar"), filepath.Join(root, "cache", "main.midx")
	const itemPath = "assets/demo/models/item/diamond.json"
	const recipePath = "data/demo/recipe/diamond.json"
	manifest := Manifest{Inputs: []Input{{ModID: "demo", File: jar}}}
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	var largest int64
	started := time.Now()
	for i := 0; i < rounds; i++ {
		name := fmt.Sprintf("demo:cut_%d", i)
		writeRecipeRelationJar(t, jar, [][2]string{{itemPath, "{}"}, {recipePath, fmt.Sprintf(`{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"%s"}`, name)}})
		w, err := Open(manifest, file, nil)
		if err != nil {
			t.Fatal(i, err)
		}
		if err := w.EnsureFile(ctx, "demo", itemPath, 100); err != nil {
			t.Fatal(i, err)
		}
		if err := w.Ensure(ctx, "demo", 100); err != nil {
			t.Fatal(i, err)
		}
		if hit := waitRecipeRelations(t, ctx, w, name, "output"); !hit.Complete || hit.Total != 1 {
			t.Fatalf("revision %d: %+v", i, hit)
		}
		if stats := w.Stats(); stats.IndexBytes > largest {
			largest = stats.IndexBytes
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if (i+1)%300 == 0 {
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			t.Logf("rounds=%d elapsed=%s heap_bytes=%d goroutines=%d", i+1, time.Since(started), mem.HeapAlloc, runtime.NumGoroutine())
		}
	}
	w, err := Open(manifest, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Ensure(ctx, "demo", 100); err != nil {
		t.Fatal(err)
	}
	hit := waitRecipeRelations(t, ctx, w, fmt.Sprintf("demo:cut_%d", rounds-1), "output")
	if !hit.Complete || hit.Total != 1 || w.Search("diamond", "models/item", "", 10).Total != 1 {
		t.Fatal("active recipe or dependent item lost", hit, w.Search("diamond", "", "", 10))
	}
	stats := w.Stats()
	t.Logf("%d selections, max file %d, after reopen: %d bytes (%d segments)", rounds, largest, stats.IndexBytes, stats.Segments)
	if stats.Segments > 21 || stats.Reused != 1 || stats.RecipeRelationsReused != 1 {
		t.Fatalf("unbounded retention or rebuilt selection: %+v", stats)
	}
	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil || len(entries) != 1 {
		t.Fatal("unexpected extra index files", entries, err)
	}
}

func TestCompactionPreservesCommittedFramesAndWriter(t *testing.T) {
	name := filepath.Join(t.TempDir(), "main.midx")
	s, err := openContainer(name)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, key := range []string{"old", "kept", "part"} {
		idx := &Index{Version: workspaceIndexVersion, SHA256: key}
		if key == "kept" {
			idx.Dependencies = []string{"part"}
		}
		if _, _, err := s.Append(key, idx); err != nil {
			t.Fatal(err)
		}
	}
	read := func() ([]byte, error) {
		info, err := s.file.Stat()
		if err != nil {
			return nil, err
		}
		data := make([]byte, info.Size())
		_, err = s.file.ReadAt(data, 0)
		return data, err
	}
	before, err := read()
	if err != nil {
		t.Fatal(err)
	}
	_, off, _ := s.Lookup("kept")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	keep := map[string]bool{"kept": true}
	if _, err = s.compact(ctx, keep, s.revision, true); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
	unchanged, err := read()
	if err != nil || !bytes.Equal(before, unchanged) {
		t.Fatal("cancellation modified the index", err)
	}
	if dropped, err := s.compact(context.Background(), keep, s.revision, true); err != nil || dropped != 1 {
		t.Fatal("compact", dropped, err)
	}
	if second, err := openContainer(name); err == nil {
		second.Close()
		t.Fatal("lost exclusive lock")
	}
	after, err := read()
	if err != nil || !bytes.Equal(after[len(containerMagic):], before[off.Offset:]) {
		t.Fatal("live frames changed", err)
	}
	if _, _, err = s.Append("new", &Index{SHA256: "new"}); err != nil {
		t.Fatal(err)
	}

	decoded := s.decodedBytes
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := openContainer(name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.decodedBytes != decoded || len(r.indexes) != 3 || r.indexes["part"] == nil || r.indexes["old"] != nil || r.indexes["new"] == nil {
		t.Fatal("bad replay or budget", r.decodedBytes, decoded, r.indexes)
	}
}

func TestCompactionRejectsCorruptFrameAndStaleSnapshot(t *testing.T) {
	name := filepath.Join(t.TempDir(), "main.midx")
	s, err := openContainer(name)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, err = s.Append("old", &Index{SHA256: "old"}); err != nil {
		t.Fatal(err)
	}
	revision := s.revision
	frame, _, err := s.Append("new", &Index{SHA256: "new"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if dropped, err := s.compact(ctx, map[string]bool{"old": true}, revision, true); err != nil || dropped != 0 {
		t.Fatal("published a stale snapshot", dropped, err)
	}
	original := s.file
	live := map[string]bool{"new": true}
	for _, off := range []int64{7, 8, 40, frame.Bytes - 1} {
		pos := frame.Offset + off
		var b [1]byte
		if _, err = original.ReadAt(b[:], pos); err != nil {
			t.Fatal(err)
		}
		if _, err = original.WriteAt([]byte{b[0] ^ 0x80}, pos); err != nil {
			t.Fatal(err)
		}
		if dropped, err := s.compact(ctx, live, s.revision, true); err == nil || dropped != 0 || s.file != original {
			t.Fatalf("published corrupt frame at %d, dropped=%d err=%v", off, dropped, err)
		}
		if _, err = original.WriteAt(b[:], pos); err != nil {
			t.Fatal(err)
		}
	}
	stage := name + ".compacting"
	if err := os.WriteFile(stage, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.compact(ctx, live, s.revision, true); err == nil {
		t.Fatal("replaced unknown file")
	}
	if b, err := os.ReadFile(stage); err != nil || string(b) != "unrelated" {
		t.Fatal("modified unknown stage", err)
	}
	if err := os.WriteFile(stage, []byte(containerMagic+"incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	if dropped, err := s.compact(ctx, live, s.revision, true); err != nil || dropped != 1 {
		t.Fatal("failed to recover interrupted stage", dropped, err)
	}
}

func TestCompactionWaitsForAllSelectedArchivesAndRetriesCapacity(t *testing.T) {
	root := t.TempDir()
	selected := Input{ModID: "other", File: filepath.Join(root, "other.jar")}
	pending := &archiveSession{input: Input{ModID: "new", File: filepath.Join(root, "new.jar")}, sha: "new"}
	file := filepath.Join(root, "test.midx")
	w, err := Open(Manifest{Inputs: []Input{selected, pending.input}}, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx := context.Background()
	writeRecipeRelationJar(t, selected.File, [][2]string{{"assets/other/models/item/test.json", "{}"}})
	other, err := openArchiveSession(ctx, selected)
	if err != nil {
		t.Fatal(err)
	}
	other.file.Close()
	if _, _, err = w.store.Append("other", &Index{SHA256: other.sha}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < staleFrameThreshold; i++ {
		if _, _, err = w.store.Append(fmt.Sprint(i), &Index{SHA256: "stale"}); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.reclaim(ctx, nil); err != nil || len(w.store.indexes) != staleFrameThreshold+1 {
		t.Fatal("removed unverified source", err)
	}
	// Simulate the next append reaching the decoded resident cap without
	// allocating half a GiB of synthetic postings.
	w.store.decodedBytes = maxContainerBytes
	if _, built, err := w.appendSegment(ctx, pending, "new", &Index{SHA256: "new"}); err != nil || !built {
		t.Fatal("capacity retry", err, built)
	}
	if n, _, _ := w.store.Stats(); n != 2 || w.store.indexes["other"] == nil || w.store.indexes["new"] == nil {
		t.Fatal("dropped a selected source", n)
	}
}
