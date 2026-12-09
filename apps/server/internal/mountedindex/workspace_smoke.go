package mountedindex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type workspaceSmokeResult struct {
	Pass                                                bool
	Resume                                              bool
	Archives, Documents                                 int
	ResourceDocuments                                   int
	FirstReadBeforeIndexMS, PriorityReadyMS, AllReadyMS float64
	ForegroundReadMaxMS, ForegroundSearchMaxMS          float64
	ForegroundReads                                     int
	ConcurrentPriorityRequests                          int
	InitialSegments                                     int
	PrioritySegmentUnchanged                            bool
	PriorityFileSegmentUnchanged                        bool
	FileIndexMergedWithoutDuplicate                     bool
	SnapshotStable                                      bool
	SingleIndexFile                                     bool
	Queries                                             map[string]int
	Checks                                              []string
	Stats                                               workspaceStats
}

func runWorkspaceSmoke(ctx context.Context, manifest, cache string, resume bool) (result workspaceSmokeResult, err error) {
	result.Resume = resume
	result.Queries = map[string]int{}
	if cache == "" {
		return result, errors.New("disposable workspace cache required")
	}
	started := time.Now()
	w, err := newWorkspace(manifest, filepath.Join(cache, "main.midx"))
	if err != nil {
		return result, err
	}
	defer w.Close()
	result.InitialSegments, _, _ = w.store.Stats()
	if !resume && result.InitialSegments != 0 {
		return result, errors.New("cold workspace smoke requires an empty index file")
	}
	if resume && result.InitialSegments == 0 {
		return result, errors.New("resume smoke requires an existing main index")
	}
	if len(w.inputs) != 195 {
		return result, fmt.Errorf("real smoke expects 194 mods + Minecraft, got %d", len(w.inputs))
	}
	const source = "minecraft"
	const rawPath = "assets/minecraft/models/item/diamond.json"
	const editPath = rawPath
	const foregroundPath = "assets/minecraft/models/item/diamond_axe.json"
	if _, err := w.List(ctx, source, "assets/minecraft/models/item"); err != nil {
		return result, err
	}
	body, err := w.Read(ctx, source, rawPath)
	if err != nil {
		return result, err
	}
	if !json.Valid(body) {
		return result, errors.New("unindexed raw read failed JSON validation")
	}
	result.FirstReadBeforeIndexMS = ms(time.Since(started))
	if w.Stats().Ready != 0 || w.Search("diamond", "", "", 5).Complete {
		return result, errors.New("raw content access silently indexed the pack")
	}
	if count, _, _ := w.store.Stats(); count != result.InitialSegments {
		return result, errors.New("raw access wrote an index")
	}
	result.Checks = append(result.Checks, "browse/read before any source is indexed; no index write")

	var originalPriority segmentInfo
	var originalFile sourceBinding
	var partial workspaceSearch
	var partialMounts []Mounted
	if !resume {
		published, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		w.afterPublish = func(ctx context.Context, mod string) {
			if mod == "mekanism" {
				once.Do(func() { close(published) })
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
		}
		if err := w.queueAll(true); err != nil {
			return result, err
		}
		if _, err := w.enqueue("mekanism", 100); err != nil {
			return result, err
		}
		if _, err := w.enqueueWork(source, rawPath, 200); err != nil {
			return result, err
		}
		priorityAt := time.Now()
		w.start()
		var waiters sync.WaitGroup
		failures := make(chan error, 16)
		for i := 0; i < 16; i++ {
			waiters.Add(1)
			go func() { defer waiters.Done(); failures <- w.Ensure(ctx, "mekanism", 100) }()
		}
		waiters.Wait()
		close(failures)
		for err := range failures {
			if err != nil {
				return result, err
			}
		}
		select {
		case <-published:
		case <-ctx.Done():
			return result, ctx.Err()
		}
		result.PriorityReadyMS = ms(time.Since(priorityAt))
		result.ConcurrentPriorityRequests = 16
		partial, partialMounts, _ = w.snapshot()
		if partial.Complete || len(partial.ReadySources) != 1 || partial.ReadySources[0] != "mekanism" {
			return result, errors.New("priority job did not publish ahead of queued background sources")
		}
		w.mu.Lock()
		originalPriority = w.ready["mekanism"].Segment
		originalFile = w.partial[source][rawPath]
		w.mu.Unlock()
		if w.Stats().Built != 1 || w.Stats().BuildsBySource["mekanism"] != 1 || w.Stats().FileBuilt != 1 {
			return result, errors.New("concurrent priority requests duplicated a build")
		}
		if answer := w.Search("", "", "mekanism", 5); answer.Complete || answer.Total == 0 {
			return result, errors.New("partial source search not usable")
		}
		at := time.Now()
		if _, err := w.Read(ctx, source, foregroundPath); err != nil {
			return result, err
		}
		result.ForegroundReadMaxMS = ms(time.Since(at))
		preview, err := w.SetBuffer(ctx, source, editPath, []byte(`{"type":"demo:smoke_preview","ingredients":[],"result":{"id":"minecraft:diamond"}}`))
		if err != nil {
			return result, err
		}
		if !preview.SyntaxValid || w.Search("smoke_preview", "", "", 5).Total != 1 {
			return result, errors.New("unindexed edit buffer is not immediately readable/searchable")
		}
		if _, err := w.Read(ctx, source, editPath); err != nil {
			return result, err
		}
		result.Checks = append(result.Checks, "16 priority requests share one build; pending-source coverage is explicit", "read/search/edit preview works while global indexing is paused")
		close(release)
	} else {
		if err := w.StartBackground(); err != nil {
			return result, err
		}
	}

	finished := make(chan error, 1)
	go func() { finished <- w.WaitAll(ctx) }()
loop:
	for {
		select {
		case err := <-finished:
			if err != nil {
				return result, err
			}
			break loop
		case <-ctx.Done():
			return result, ctx.Err()
		default:
		}
		at := time.Now()
		if _, err := w.Read(ctx, source, foregroundPath); err != nil {
			return result, err
		}
		elapsed := ms(time.Since(at))
		if elapsed > result.ForegroundReadMaxMS {
			result.ForegroundReadMaxMS = elapsed
		}
		at = time.Now()
		w.Search("钻石", "", "", 5)
		elapsed = ms(time.Since(at))
		if elapsed > result.ForegroundSearchMaxMS {
			result.ForegroundSearchMaxMS = elapsed
		}
		result.ForegroundReads++
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	result.AllReadyMS = ms(time.Since(started))
	if result.AllReadyMS > 60000 {
		return result, errors.New("workspace basic search exceeded 60-second smoke gate")
	}
	if result.ForegroundReadMaxMS > 2000 || result.ForegroundSearchMaxMS > 2000 {
		return result, errors.New("foreground access blocked for more than two seconds")
	}
	if !resume {
		w.mu.Lock()
		current := w.ready["mekanism"].Segment
		w.mu.Unlock()
		result.PrioritySegmentUnchanged = current == originalPriority
		result.SnapshotStable = !partial.Complete && len(partialMounts) == 2 && len(partial.ReadySources) == 1
		if !result.PrioritySegmentUnchanged || !result.SnapshotStable {
			return result, errors.New("background work replaced priority segment or mutated an old snapshot")
		}
		_, sameFile, exists := w.store.Lookup(originalFile.Key)
		result.PriorityFileSegmentUnchanged = exists && sameFile == originalFile.Segment
		w.mu.Lock()
		main := w.ready[source]
		w.mu.Unlock()
		occurrences := 0
		for _, part := range main.Parts {
			for _, doc := range part.Documents {
				if doc.Path == rawPath {
					occurrences++
				}
			}
		}
		for _, doc := range main.Index.Documents {
			if doc.Path == rawPath {
				return result, errors.New("whole-source builder duplicated the priority file document")
			}
		}
		result.FileIndexMergedWithoutDuplicate = occurrences == 1 && len(main.Index.Dependencies) == 1 && main.Index.Dependencies[0] == originalFile.Key
		if !result.PriorityFileSegmentUnchanged || !result.FileIndexMergedWithoutDuplicate {
			return result, errors.New("single-file index was copied/rebuilt instead of referenced by the main segment")
		}
		if w.Search("smoke_preview", "", "", 5).Total != 1 {
			return result, errors.New("background publication overwrote the edit buffer")
		}
		_, allParts, _ := w.snapshot()
		expectedNames := 0
		for _, part := range allParts {
			if part.Input.ModID == source {
				for _, doc := range part.Index.Documents {
					if strings.Contains(doc.Search, "钻石") {
						expectedNames++
					}
				}
			}
		}
		if answer := w.Search("钻石", "", source, 5); answer.Total != expectedNames {
			return result, errors.New("priority-file edit lost names after main index composition")
		}
		w.RevertBuffer(source, editPath)
		if w.Search("smoke_preview", "", "", 5).Total != 0 {
			return result, errors.New("reverted buffer still appears in search")
		}
		if b, err := w.Read(ctx, source, editPath); err != nil || bytes.Contains(b, []byte("smoke_preview")) {
			return result, errors.New("buffer modified original JAR contents")
		}
		result.Checks = append(result.Checks, "background reuses the same committed priority segment", "old partial snapshot stays stable; edit survives publication and reverts without touching JAR")
		result.Checks = append(result.Checks, "priority single-file index is referenced by the main source segment; file document built/stored exactly once")
	}
	full, mounts, _ := w.snapshot()
	if !full.Complete {
		return result, errors.New("complete basic index never became available")
	}
	for _, mounted := range mounts {
		result.Documents += len(mounted.Index.Documents)
		for _, doc := range mounted.Index.Documents {
			if strings.HasPrefix(doc.Path, "assets/") || strings.HasPrefix(doc.Path, "data/") {
				result.ResourceDocuments++
			}
		}
	}
	result.Archives = len(full.ReadySources)
	for _, q := range []struct{ text, kind, source string }{{"minecraft:diamond", "", ""}, {"钻石", "", ""}, {"diamond", "", ""}, {"zuanshi", "", ""}, {"zs", "", ""}, {"recipe", "recipe", ""}, {"", "", "mekanism"}, {"missing_resource_92828", "", ""}, {"diamond", "recipe", "minecraft"}} {
		want := 0
		for _, mounted := range mounts {
			if q.source != "" && mounted.Input.ModID != q.source {
				continue
			}
			for _, doc := range mounted.Index.Documents {
				if q.kind != "" && doc.Kind != q.kind {
					continue
				}
				for _, field := range []string{doc.ID, doc.Path, mounted.Input.ModID, doc.Kind, doc.NameEN, doc.NameZH, doc.Pinyin, doc.Initials} {
					if strings.Contains(strings.ToLower(field), q.text) {
						want++
						break
					}
				}
			}
		}
		got := w.Search(q.text, q.kind, q.source, 5)
		if !got.Complete || got.Total != want {
			return result, fmt.Errorf("real search/full-scan mismatch for %q: %d/%d", q.text, got.Total, want)
		}
		result.Queries[q.text+"|"+q.kind+"|"+q.source] = got.Total
	}
	result.Stats = w.Stats()
	if result.ResourceDocuments != 360529 || result.Documents < result.ResourceDocuments || result.Stats.Ready != 195 {
		return result, errors.New("real archive coverage mismatch")
	}
	if resume {
		if result.Stats.Built != 0 || result.Stats.Reused != 195 || result.Stats.Segments != result.InitialSegments {
			return result, errors.New("restart rebuilt or duplicated cached segments")
		}
		result.Checks = append(result.Checks, "new process validates/reuses all 195 segments with zero builds/appends")
	} else {
		if result.Stats.Built != 195 || result.Stats.FileBuilt != 1 || result.Stats.Segments != 196 {
			return result, errors.New("each unique real archive must build once")
		}
		for key, n := range result.Stats.BuildsByIdentity {
			if n != 1 {
				return result, fmt.Errorf("duplicate build for %s", key)
			}
		}
	}
	files, err := os.ReadDir(cache)
	if err != nil {
		return result, err
	}
	result.SingleIndexFile = len(files) == 1 && files[0].Name() == "main.midx"
	if !result.SingleIndexFile {
		return result, errors.New("workspace created extra index files")
	}
	result.Checks = append(result.Checks, "9 real searches equal independent full scans", "one physical main.midx contains all source segments; foreground remains responsive")
	result.Pass = true
	return result, nil
}
