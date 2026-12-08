package mountedindex

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func workspaceFixture(t *testing.T, sources ...string) (*workspace, string, string) {
	t.Helper()
	root := t.TempDir()
	archive := filepath.Join(root, "source.jar")
	fixtureArchive(t, archive, false)
	var manifest Manifest
	for _, source := range sources {
		manifest.Inputs = append(manifest.Inputs, Input{ModID: source, File: archive})
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestFile := filepath.Join(root, "manifest.json")
	if err := os.WriteFile(manifestFile, body, 0600); err != nil {
		t.Fatal(err)
	}
	indexFile := filepath.Join(root, "cache", "main.midx")
	w, err := newWorkspace(manifestFile, indexFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w, manifestFile, indexFile
}
func waitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for smoke boundary")
	}
}

func TestWorkspaceUnindexedAccessAndBufferSurvivesPublication(t *testing.T) {
	w, _, _ := workspaceFixture(t, "demo")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if entries, err := w.List(ctx, "demo", "assets/demo/models/item"); err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	path := "assets/demo/models/item/diamond.json"
	original, err := w.Read(ctx, "demo", path)
	if err != nil || !json.Valid(original) {
		t.Fatal(string(original), err)
	}
	if w.Stats().Segments != 0 || w.Stats().Ready != 0 {
		t.Fatal("unindexed reads started indexing")
	}
	if answer := w.Search("diamond", "", "", 10); answer.Complete || answer.Total != 0 {
		t.Fatal("missing index was reported complete", answer)
	}
	edited := []byte(`{"type":"demo:live_preview"}`)
	if preview, err := w.SetBuffer(ctx, "demo", path, edited); err != nil || !preview.SyntaxValid {
		t.Fatal(preview, err)
	}
	if got := w.Search("live_preview", "", "", 10); got.Total != 1 || got.Complete {
		t.Fatal("buffer not visible before indexing", got)
	}
	if err := w.Ensure(ctx, "demo", 100); err != nil {
		t.Fatal(err)
	}
	if got := w.Search("钻石", "", "", 10); got.Total != 2 || !got.Complete {
		t.Fatal("late base labels missing from edited resource", got)
	}
	if w.Search("live_preview", "", "", 10).Total != 1 {
		t.Fatal("publication overwrote editor delta")
	}
	if body, err := w.Read(ctx, "demo", path); err != nil || !bytes.Equal(body, edited) {
		t.Fatal("buffer read lost", string(body), err)
	}
	w.RevertBuffer("demo", path)
	if w.Search("live_preview", "", "", 10).Total != 0 {
		t.Fatal("reverted delta remained searchable")
	}
	if body, err := w.Read(ctx, "demo", path); err != nil || !bytes.Equal(body, original) {
		t.Fatal("original JAR was changed", err)
	}
	if previewJSON([]byte(`[1,2]`)).SyntaxValid != true || previewJSON([]byte(`{"type":`)).SyntaxValid {
		t.Fatal("JSON preview validation incorrect")
	}
}

func TestWorkspacePriorityDeduplicatesAndSharesPhysicalSegment(t *testing.T) {
	w, _, _ := workspaceFixture(t, "first", "second", "priority")
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.beforeBuild = func(ctx context.Context, source string) error {
		if source == "first" {
			once.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	if err := w.StartBackground(); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, started)
	if err := w.Request("priority", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Read(context.Background(), "second", "assets/demo/models/item/diamond.json"); err != nil {
		t.Fatal("foreground blocked by background job", err)
	}
	before, _, _ := w.snapshot()
	var group sync.WaitGroup
	failures := make(chan error, 16)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() { defer group.Done(); failures <- w.Ensure(ctx, "priority", 100) }()
	}
	close(release)
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.WaitAll(ctx); err != nil {
		t.Fatal(err)
	}
	stats := w.Stats()
	if strings.Join(stats.PublishOrder, ",") != "first,priority,second" {
		t.Fatal("priority order", stats.PublishOrder)
	}
	if stats.Built != 1 || stats.Reused != 2 || stats.Segments != 1 {
		t.Fatal("same archive was duplicated across bindings", stats)
	}
	if before.Complete || len(before.ReadySources) != 0 {
		t.Fatal("old snapshot mutated")
	}
	for _, source := range []string{"first", "second", "priority"} {
		if result := w.Search(source, "", source, 10); result.Total != 6 || !result.Complete {
			t.Fatal("shared artifact leaked source-specific terms", source, result)
		}
	}
}

func TestWorkspaceCloseCancelsOwnerAndWaitersAndReopens(t *testing.T) {
	w, manifest, file := workspaceFixture(t, "demo")
	started := make(chan struct{})
	w.beforeBuild = func(ctx context.Context, source string) error { close(started); <-ctx.Done(); return ctx.Err() }
	finished := make(chan error, 1)
	go func() { finished <- w.Ensure(context.Background(), "demo", 100) }()
	waitSignal(t, started)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter stuck after close")
	}
	if w.Stats().Segments != 0 || w.Stats().Ready != 0 {
		t.Fatal("canceled owner published")
	}
	reopened, err := newWorkspace(manifest, file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Ensure(context.Background(), "demo", 100); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceObservedReplacementInvalidatesIndexAndConflictsBuffer(t *testing.T) {
	w, _, _ := workspaceFixture(t, "demo")
	ctx := context.Background()
	if err := w.Ensure(ctx, "demo", 100); err != nil {
		t.Fatal(err)
	}
	path := "assets/demo/models/item/diamond.json"
	if _, err := w.SetBuffer(ctx, "demo", path, []byte(`{"type":"demo:edited"}`)); err != nil {
		t.Fatal(err)
	}
	oldKey := w.ready["demo"].Key
	fixtureArchive(t, w.inputs["demo"].File, true)
	if _, err := w.Read(ctx, "demo", path); !errors.Is(err, errArchiveChanged) {
		t.Fatal("replacement not detected", err)
	}
	if result := w.Search("edited", "", "", 10); result.Total != 0 || result.Complete {
		t.Fatal("stale buffer/index kept appearing", result)
	}
	if err := w.Refresh("demo"); err != nil {
		t.Fatal(err)
	}
	if err := w.Ensure(ctx, "demo", 100); err != nil {
		t.Fatal(err)
	}
	if w.ready["demo"].Key == oldKey {
		t.Fatal("replaced bytes reused old index identity")
	}
	if _, err := w.Read(ctx, "demo", path); !errors.Is(err, errArchiveChanged) {
		t.Fatal("conflicting unsaved buffer silently applied", err)
	}
	w.RevertBuffer("demo", path)
	if body, err := w.Read(ctx, "demo", path); err != nil || !bytes.Contains(body, []byte("changed")) {
		t.Fatal(string(body), err)
	}
}

func TestContainerCommitRecoveryChecksumAndSingleWriter(t *testing.T) {
	w, _, file := workspaceFixture(t, "demo")
	if err := w.Ensure(context.Background(), "demo", 100); err != nil {
		t.Fatal(err)
	}
	key := w.ready["demo"].Key
	before := w.ready["demo"].Segment
	if second, err := openContainer(file); err == nil {
		second.Close()
		t.Fatal("concurrent writer acquired main index")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("torn")); err != nil {
		t.Fatal(err)
	}
	f.Close()
	store, err := openContainer(file)
	if err != nil {
		t.Fatal(err)
	}
	idx, after, exists := store.Lookup(key)
	if count, _, tail := store.Stats(); count != 1 || tail != 4 || !exists || before != after {
		t.Fatal(count, tail, exists, before, after)
	}
	if _, appended, err := store.Append(key, idx); err != nil || appended {
		t.Fatal("reused segment rewritten", appended, err)
	}
	store.Close()
	f, err = os.OpenFile(file, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 1)
	if _, err := f.ReadAt(b, before.Offset+40); err != nil {
		t.Fatal(err)
	}
	b[0] ^= 0x80
	if _, err := f.WriteAt(b, before.Offset+40); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if broken, err := openContainer(file); err == nil {
		broken.Close()
		t.Fatal("committed corruption accepted")
	} else if !strings.Contains(err.Error(), "checksum") {
		t.Fatal(err)
	}
}

func TestInteractiveWorkspaceCommands(t *testing.T) {
	w, manifest, file := workspaceFixture(t, "demo")
	w.Close()
	requests := []workspaceCommand{{ID: 1, Op: "list", Source: "demo", Path: "assets/demo/models/item"}, {ID: 2, Op: "read", Source: "demo", Path: "assets/demo/models/item/diamond.json"}, {ID: 3, Op: "wait"}, {ID: 4, Op: "search", Text: "钻石"}, {ID: 5, Op: "edit", Source: "demo", Path: "data/demo/recipe/diamond.json", Body: `{"type":"demo:interactive_preview"}`}, {ID: 6, Op: "search", Text: "interactive_preview"}, {ID: 7, Op: "revert", Source: "demo", Path: "data/demo/recipe/diamond.json"}, {ID: 8, Op: "close"}}
	var input, output bytes.Buffer
	for _, request := range requests {
		if err := json.NewEncoder(&input).Encode(request); err != nil {
			t.Fatal(err)
		}
	}
	if err := runInteractive(manifest, filepath.Dir(file), &input, &output); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	var event map[string]any
	if err := decoder.Decode(&event); err != nil || event["event"] != "workspace_opened" {
		t.Fatal(event, err)
	}
	for range requests {
		var response struct {
			ID     int
			OK     bool
			Result json.RawMessage
			Error  string
		}
		if err := decoder.Decode(&response); err != nil || !response.OK {
			t.Fatal(response, err)
		}
		if response.ID == 6 {
			var result workspaceSearch
			if err := json.Unmarshal(response.Result, &result); err != nil || result.Total != 1 {
				t.Fatal(result, err)
			}
		}
	}
}

func TestWorkspaceSingleFileBecomesMainDependencyWithoutDuplicateBuild(t *testing.T) {
	w, manifest, file := workspaceFixture(t, "demo")
	ctx := context.Background()
	name := "assets/demo/models/item/diamond.json"
	if err := w.EnsureFile(ctx, "demo", name, 200); err != nil {
		t.Fatal(err)
	}
	partial := w.Search("钻石", "", "", 10)
	if partial.Complete || partial.Total != 1 || len(partial.PartialSources) != 1 || w.Stats().FileBuilt != 1 || w.Stats().Ready != 0 {
		t.Fatal("partial file unavailable", partial, w.Stats())
	}
	w.mu.Lock()
	prior := w.partial["demo"][name]
	w.mu.Unlock()
	if err := w.Ensure(ctx, "demo", 0); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	whole := w.ready["demo"]
	w.mu.Unlock()
	if len(whole.Index.Dependencies) != 1 || whole.Index.Dependencies[0] != prior.Key {
		t.Fatal("whole segment does not reference file segment")
	}
	for _, doc := range whole.Index.Documents {
		if doc.Path == name {
			t.Fatal("whole builder indexed file twice")
		}
	}
	_, after, _ := w.store.Lookup(prior.Key)
	if after != prior.Segment {
		t.Fatal("file segment rewritten")
	}
	if answer := w.Search("钻石", "", "", 10); !answer.Complete || answer.Total != 2 {
		t.Fatal("composite search duplicated or lost file", answer)
	}
	if _, err := w.SetBuffer(ctx, "demo", name, []byte(`{"type":"demo:edited_priority_file"}`)); err != nil {
		t.Fatal(err)
	}
	if answer := w.Search("钻石", "", "", 10); answer.Total != 2 {
		t.Fatal("editing priority file lost name metadata from its dependency segment", answer)
	}
	w.RevertBuffer("demo", name)
	if err := w.EnsureFile(ctx, "demo", "data/demo/recipe/diamond.json", 200); err != nil {
		t.Fatal(err)
	}
	if stats := w.Stats(); stats.Segments != 2 || stats.FileBuilt != 1 || stats.FileReused != 1 {
		t.Fatal("completed source did not satisfy new single-file request", stats)
	}
	w.Close()
	reopened, err := newWorkspace(manifest, file)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Ensure(ctx, "demo", 0); err != nil {
		t.Fatal(err)
	}
	if answer := reopened.Search("钻石", "", "", 10); answer.Total != 2 || !answer.Complete {
		t.Fatal("file dependency lost after reopen", answer)
	}
	if stats := reopened.Stats(); stats.Built != 0 || stats.Reused != 1 || stats.Segments != 2 {
		t.Fatal(stats)
	}
}

func TestDuplicateMetadataIsBrowseableButAmbiguousReadsAndResourcesAreRejected(t *testing.T) {
	for _, duplicate := range []string{"META-INF/LICENSE.txt", "assets/demo/models/item/diamond.json"} {
		t.Run(duplicate, func(t *testing.T) {
			w, _, _ := workspaceFixture(t, "demo")
			file := w.inputs["demo"].File
			f, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			for _, name := range []string{duplicate, duplicate, "assets/demo/models/item/unambiguous.json"} {
				dst, err := z.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := dst.Write([]byte(`{}`)); err != nil {
					t.Fatal(err)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			f.Close()
			if _, err := w.Read(context.Background(), "demo", duplicate); err == nil || !strings.Contains(err.Error(), "ambiguous") {
				t.Fatal("silently selected duplicate", err)
			}
			if _, err := w.Read(context.Background(), "demo", "assets/demo/models/item/unambiguous.json"); err != nil {
				t.Fatal("unrelated content blocked", err)
			}
			err = w.Ensure(context.Background(), "demo", 100)
			if strings.HasPrefix(duplicate, "META-INF/") {
				if err != nil {
					t.Fatal("metadata duplicate blocked unrelated index", err)
				}
				entries, err := w.List(context.Background(), "demo", "META-INF")
				if err != nil || len(entries) != 1 || !entries[0].Ambiguous {
					t.Fatal(entries, err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "ambiguous indexed") {
					t.Fatal("ambiguous resource indexed as an ordinary winner", err)
				}
			}
		})
	}
}

func TestContainerRecoversTornHeaderPayloadAndCommitBoundaries(t *testing.T) {
	w, _, file := workspaceFixture(t, "demo")
	if err := w.Ensure(context.Background(), "demo", 100); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	binding := w.ready["demo"]
	w.mu.Unlock()
	w.Close()
	complete, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, cut := range []int{len(containerMagic) + 1, len(containerMagic) + 39, len(complete) - 8, len(complete) - 1} {
		t.Run(fmt.Sprint(cut), func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "torn.midx")
			if err := os.WriteFile(file, complete[:cut], 0600); err != nil {
				t.Fatal(err)
			}
			store, err := openContainer(file)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			if count, size, tail := store.Stats(); count != 0 || size != int64(len(containerMagic)) || tail != int64(cut-len(containerMagic)) {
				t.Fatal(count, size, tail)
			}
			if _, written, err := store.Append(binding.Key, binding.Index); err != nil || !written {
				t.Fatal("recovery could not resume writes", written, err)
			}
		})
	}
}
