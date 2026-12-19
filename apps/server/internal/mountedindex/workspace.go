package mountedindex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mpackstation/internal/catalogtext"
	"mpackstation/internal/workgate"
)

const workspaceIndexVersion = version + "-all-files-segment-v4"

type indexJob struct {
	source          string
	path            string
	recipeRelations bool
	recipeObserved  os.FileInfo
	priority        int
	order, epoch    uint64
	state           string
	done            chan struct{}
	cancelSweep     context.CancelFunc
	err             error
}
type sourceBinding struct {
	Mounted
	Observed os.FileInfo
	Key      string
	Segment  segmentInfo
	Parts    []*Index
}
type editBuffer struct {
	Body     []byte
	Document Document
	BaseSHA  string
	Revision uint64
	Preview  previewResult
	Conflict bool
}
type previewResult struct {
	SyntaxValid    bool
	Type           string
	Error          string
	SemanticStatus string
}
type workspaceStats struct {
	Ready, Total, Queued, Running               int
	Built, Reused                               int
	FileBuilt, FileReused                       int
	FileBuildsByPath                            map[string]int
	BuildsBySource                              map[string]int
	BuildsByIdentity                            map[string]int
	RecipeRelationsBuilt, RecipeRelationsReused int
	PublishOrder                                []string
	Revision                                    uint64
	Segments                                    int
	IndexBytes, RecoveredTailBytes              int64
	BufferParses                                int
}
type workspaceSearch struct {
	SourceRevisions              map[string]string
	Revision                     uint64
	Complete                     bool
	ReadySources, PendingSources []string
	PartialSources               []string
	FailedSources                map[string]string
	Total                        int
	Hits                         []Hit
	NextCursor                   string
}
type workspace struct {
	mu                 sync.Mutex
	inputs             map[string]Input
	order              []string
	store              *indexContainer
	pool               archivePool
	extraZH            map[string]string
	languageSHA        string
	languageSource     string
	languageFile       string
	ctx                context.Context
	cancel             context.CancelFunc
	wake               chan struct{}
	backgroundWake     chan struct{}
	backgroundContext  func(context.Context) context.Context
	backgroundPool     archivePool
	startOnce          sync.Once
	wg                 sync.WaitGroup
	jobs               map[string]*indexJob
	ready              map[string]sourceBinding
	partial            map[string]map[string]sourceBinding
	recipeProbes       map[string]immediateRecipeProbe
	recipeProbeClock   uint64
	relationReady      map[string]sourceBinding
	sourceNamespaces   map[string]string
	sourceSelections   map[string]string
	relationOrder      []string
	epoch              map[string]uint64
	buffers            map[string]editBuffer
	sequence, revision uint64
	relationRevision   uint64
	stats              workspaceStats
	// Smoke hooks are nil in the interactive demo. They pause real work at
	// boundaries to verify priority and foreground access deterministically.
	beforeBuild  func(context.Context, string) error
	afterPublish func(context.Context, string)
	indexFile    string
	storeInit    sync.Once
	storeErr     error
	languageInit sync.Once
	languageErr  error
}

func newWorkspace(manifestFile, indexFile string) (*workspace, error) {
	b, err := os.ReadFile(manifestFile)
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(b, &manifest); err != nil {
		return nil, err
	}
	return Open(manifest, indexFile, nil)
}

// Open mounts an index without starting background work. The optional opener
// owns path confinement and transfers a read-only file handle to the index.
func Open(manifest Manifest, indexFile string, openFile func(context.Context, Input) (*os.File, error)) (*Workspace, error) {
	return openWorkspace(manifest, indexFile, openFile, false)
}

// OpenLazy keeps original directory/byte access independent of index loading,
// recovery, corruption or a writer currently holding the search index.
func OpenLazy(manifest Manifest, indexFile string, openFile func(context.Context, Input) (*os.File, error)) (*Workspace, error) {
	return openWorkspace(manifest, indexFile, openFile, true)
}

func openWorkspace(manifest Manifest, indexFile string, openFile func(context.Context, Input) (*os.File, error), lazy bool) (*Workspace, error) {
	if len(manifest.Missing) != 0 {
		return nil, errors.New("complete input manifest required")
	}
	if manifest.MinecraftJar != "" {
		manifest.Inputs = append(manifest.Inputs, Input{ModID: "minecraft", File: manifest.MinecraftJar})
	}
	w := &workspace{inputs: map[string]Input{}, jobs: map[string]*indexJob{}, ready: map[string]sourceBinding{}, epoch: map[string]uint64{}, buffers: map[string]editBuffer{}, wake: make(chan struct{}, 1)}
	w.pool.openFile = openFile
	w.relationReady = make(map[string]sourceBinding)
	w.sourceNamespaces = manifest.SourceNamespaces
	w.sourceSelections = manifest.SourceSelections
	w.languageSource = manifest.MinecraftSource
	if w.languageSource == "" {
		w.languageSource = "minecraft"
	}
	w.stats.BuildsBySource = map[string]int{}
	w.stats.BuildsByIdentity = map[string]int{}
	for _, input := range manifest.Inputs {
		if input.ModID == "" || input.File == "" {
			return nil, errors.New("invalid source input")
		}
		if _, duplicate := w.inputs[input.ModID]; duplicate {
			return nil, errors.New("duplicate source binding")
		}
		w.inputs[input.ModID] = input
		w.order = append(w.order, input.ModID)
	}
	w.relationOrder = append([]string(nil), w.order...)
	sort.Strings(w.relationOrder)
	w.languageFile = manifest.MinecraftLanguage
	w.indexFile = indexFile
	if !lazy {
		if err := w.ensureLanguage(); err != nil {
			return nil, err
		}
		if err := w.ensureStore(); err != nil {
			return nil, err
		}
	}
	w.ctx, w.cancel = context.WithCancel(context.Background())
	return w, nil
}
func (w *workspace) ensureStore() error {
	w.storeInit.Do(func() {
		var store *indexContainer
		err := os.MkdirAll(filepath.Dir(w.indexFile), 0700)
		if err == nil {
			store, err = openContainer(w.indexFile)
		}
		w.mu.Lock()
		w.store, w.storeErr = store, err
		w.mu.Unlock()
	})
	return w.storeErr
}

func (w *workspace) ensureLanguage() error {
	w.languageInit.Do(func() { w.languageErr = w.loadLanguage() })
	return w.languageErr
}

func (w *workspace) loadLanguage() error {
	if w.languageFile == "" {
		return nil
	}
	language, err := os.ReadFile(w.languageFile)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(language, &w.extraZH); err != nil {
		return err
	}
	sum := sha256.Sum256(language)
	w.languageSHA = hex.EncodeToString(sum[:])
	return nil
}

// SetBackgroundContext partitions source sweeps from explicit source/file
// requests. Call before publishing the workspace or starting either worker.
func (w *workspace) SetBackgroundContext(bind func(context.Context) context.Context) {
	w.backgroundContext = bind
	w.backgroundWake = make(chan struct{}, 1)
	w.backgroundPool.openFile = w.pool.openFile
}

func (w *workspace) start() {
	w.startOnce.Do(func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.ctx.Err() != nil {
			return
		}
		w.wg.Add(1)
		go w.worker(w.ctx, false)
		if w.backgroundContext != nil {
			w.wg.Add(1)
			go w.worker(w.backgroundContext(w.ctx), true)
		}
	})
}
func (w *workspace) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
	if w.backgroundWake != nil {
		select {
		case w.backgroundWake <- struct{}{}:
		default:
		}
	}
}
func (w *workspace) enqueue(source string, priority int) (*indexJob, error) {
	return w.enqueueWork(source, "", priority)
}
func (w *workspace) enqueueWork(source, name string, priority int) (*indexJob, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	job, err := w.enqueueLocked(source, name, priority)
	if err == nil {
		w.signal()
	}
	return job, err
}

func (w *workspace) enqueueLocked(source, name string, priority int) (*indexJob, error) {
	if err := w.ctx.Err(); err != nil {
		return nil, err
	}
	if _, ok := w.inputs[source]; !ok {
		return nil, os.ErrNotExist
	}
	jobKey := source
	if name != "" {
		jobKey += "\x00" + name
	}
	if prior := w.jobs[jobKey]; prior != nil && (prior.state == "queued" || prior.state == "running" || prior.state == "ready") {
		if priority > prior.priority && (prior.state == "queued" || prior.cancelSweep != nil) {
			prior.priority = priority
			if prior.cancelSweep != nil && priority > 0 {
				prior.cancelSweep()
			}
		}
		return prior, nil
	}
	w.sequence++
	job := &indexJob{source: source, path: name, priority: priority, order: w.sequence, epoch: w.epoch[source], state: "queued", done: make(chan struct{})}
	w.jobs[jobKey] = job
	return job, nil
}
func (w *workspace) queueAll(retry bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	changed := false
	for _, source := range w.order {
		prior := w.jobs[source]
		if _, ready := w.ready[source]; ready || prior != nil && (!retry || prior.state != "failed") {
			continue
		}
		if _, err := w.enqueueLocked(source, "", -100); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		w.signal()
	}
	return nil
}
func (w *workspace) StartBackground() error {
	return w.startBackground(true)
}

// StartProgressive schedules missing source jobs without retrying failed inputs on polls.
func (w *workspace) StartProgressive() error {
	return w.startBackground(false)
}

func (w *workspace) startBackground(retry bool) error {
	if err := w.queueAll(retry); err != nil {
		return err
	}
	w.start()
	return nil
}

// RequestSourceInIdle gives selected sources precedence within the idle lane.
// Only an explicit request retries a failed source.
func (w *workspace) RequestSourceInIdle(source string, retry bool) error {
	w.mu.Lock()
	prior := w.jobs[source]
	_, ready := w.ready[source]
	if !ready && (prior == nil || retry || prior.state != "failed") {
		_, err := w.enqueueLocked(source, "", 0)
		if err != nil {
			w.mu.Unlock()
			return err
		}
		w.signal()
	}
	w.mu.Unlock()
	w.start()
	return nil
}

func (w *workspace) Request(source string, priority int) error {
	_, err := w.enqueue(source, priority)
	if err == nil {
		w.start()
	}
	return err
}
func (w *workspace) Ensure(ctx context.Context, source string, priority int) error {
	job, err := w.enqueue(source, priority)
	if err != nil {
		return err
	}
	w.start()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.ctx.Done():
		return w.ctx.Err()
	case <-job.done:
		return job.err
	}
}
func (w *workspace) worker(ctx context.Context, background bool) {
	defer w.wg.Done()
	wake := w.wake
	if background {
		wake = w.backgroundWake
	}
	pinyinCache := map[string]catalogtext.PinyinForm{}
	for {
		if w.ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		var chosen *indexJob
		for _, job := range w.jobs {
			if job.state == "queued" && (w.backgroundWake == nil || background == (job.priority <= 0)) && (chosen == nil || job.priority > chosen.priority || job.priority == chosen.priority && job.order < chosen.order) {
				chosen = job
			}
		}
		jobCtx := ctx
		cancelJob := func() {}
		if chosen != nil {
			chosen.state = "running"
			if background {
				jobCtx, cancelJob = context.WithCancel(ctx)
				chosen.cancelSweep = cancelJob
			}
		}
		w.mu.Unlock()
		if chosen == nil {
			if background || w.backgroundWake == nil {
				// Optional maintenance must never fail a published search result.
				// Failed attempts are retried when the next batch becomes idle.
				_ = w.reclaim(ctx, nil)
			}
			select {
			case <-w.ctx.Done():
				return
			case <-wake:
				continue
			}
		}
		err := workgate.Checkpoint(jobCtx)
		if err == nil && w.beforeBuild != nil {
			err = w.beforeBuild(jobCtx, chosen.source)
		}
		var binding sourceBinding
		var built bool
		var recipeObserved os.FileInfo
		if err == nil && chosen.recipeRelations {
			recipeObserved, _ = os.Stat(w.inputs[chosen.source].File)
		}
		if err == nil {
			binding, built, err = w.build(jobCtx, chosen, pinyinCache, background)
		}
		cancelJob()
		w.mu.Lock()
		chosen.cancelSweep = nil
		if err != nil && background && chosen.priority > 0 && chosen.epoch == w.epoch[chosen.source] && w.ctx.Err() == nil {
			// A selected-source request must not wait for the global sweep.
			// Hand the same job to the foreground worker once the old attempt
			// has released its resources. Existing Wait callers stay attached.
			chosen.state = "queued"
			w.signal()
			w.mu.Unlock()
			continue
		}
		if err == nil && chosen.epoch != w.epoch[chosen.source] {
			err = errArchiveChanged
		}
		if err == nil && w.ctx.Err() != nil {
			err = w.ctx.Err()
		}
		if chosen.recipeRelations && w.relationReady[chosen.source].Index != nil {
			// A verified foreground cache hit may have mounted the same source
			// while this background job was queued or checking the archive.
			chosen.state = "ready"
			err = nil
		} else if err == nil && chosen.recipeRelations {
			w.relationReady[chosen.source] = binding
			w.relationRevision++
			chosen.state = "ready"
			if built {
				w.stats.RecipeRelationsBuilt++
			} else {
				w.stats.RecipeRelationsReused++
			}
		} else if err == nil {
			if chosen.path == "" {
				w.ready[chosen.source] = binding
			} else {
				if w.partial == nil {
					w.partial = map[string]map[string]sourceBinding{}
				}
				if w.partial[chosen.source] == nil {
					w.partial[chosen.source] = map[string]sourceBinding{}
				}
				w.partial[chosen.source][chosen.path] = binding
			}
			chosen.state = "ready"
			w.revision++
			if chosen.path != "" {
				if built {
					w.stats.FileBuilt++
					if w.stats.FileBuildsByPath == nil {
						w.stats.FileBuildsByPath = map[string]int{}
					}
					w.stats.FileBuildsByPath[chosen.source+"::"+chosen.path]++
				} else {
					w.stats.FileReused++
				}
			} else if built {
				w.stats.Built++
				w.stats.BuildsBySource[chosen.source]++
			} else {
				w.stats.Reused++
			}
			if built {
				w.stats.BuildsByIdentity[binding.Key]++
			}
			event := chosen.source
			if chosen.path != "" {
				event += "::" + chosen.path
			}
			w.stats.PublishOrder = append(w.stats.PublishOrder, event)
		} else {
			chosen.state = "failed"
			if chosen.recipeRelations {
				chosen.recipeObserved = recipeObserved
				w.relationRevision++
			}
		}
		chosen.err = err
		close(chosen.done)
		w.mu.Unlock()
		if !background && w.backgroundWake != nil && err == nil {
			select {
			case w.backgroundWake <- struct{}{}:
			default:
			}
		}
		if err == nil && !chosen.recipeRelations && w.afterPublish != nil {
			w.afterPublish(w.ctx, chosen.source)
		}
	}
}
func (w *workspace) build(ctx context.Context, job *indexJob, pinyinCache map[string]catalogtext.PinyinForm, background bool) (sourceBinding, bool, error) {
	if err := w.ensureStore(); err != nil {
		return sourceBinding{}, false, err
	}
	input := w.inputs[job.source]
	pool := &w.pool
	if background {
		pool = &w.backgroundPool
	}
	s, release, err := pool.acquire(ctx, input)
	if job.recipeRelations && errors.Is(err, errArchiveChanged) && ctx.Err() == nil {
		// acquire drops a pinned handle when its archive was replaced.
		s, release, err = pool.acquire(ctx, input)
	}
	if err != nil {
		return sourceBinding{}, false, err
	}
	defer release()
	if job.recipeRelations {
		return w.buildRecipeRelations(ctx, s)
	}
	if err := w.ensureLanguage(); err != nil {
		return sourceBinding{}, false, err
	}
	key, langSHA, zh := w.segmentIdentity(job.source, s.sha)
	if job.path != "" {
		return w.buildFile(ctx, job, s, key, langSHA, zh, pinyinCache)
	}
	idx, segment, reused := w.store.Lookup(key)
	built := false
	if !reused {
		for path := range s.ambiguous {
			if strings.HasPrefix(path, "assets/") || strings.HasPrefix(path, "data/") {
				return sourceBinding{}, false, fmt.Errorf("ambiguous indexed resource path: %s", path)
			}
		}
		var diagnostic Timing
		parts := w.store.Parts(key + "/file/")
		skip := map[string]bool{}
		for _, part := range parts {
			skip[part.Index.PartialPath] = true
		}
		idx, err = buildIndexSelection(ctx, s.reader, "", zh, pinyinCache, &diagnostic, func(path string) bool { return !skip[path] && !s.ambiguous[path] })
		if err != nil {
			return sourceBinding{}, false, err
		}
		idx.Version, idx.SHA256, idx.LanguageSHA256 = workspaceIndexVersion, s.sha, langSHA
		for _, part := range parts {
			idx.Dependencies = append(idx.Dependencies, part.Key)
		}
		if err := s.validate(); err != nil {
			return sourceBinding{}, false, err
		}
		if err := workgate.Checkpoint(ctx); err != nil {
			return sourceBinding{}, false, err
		}
		segment, built, err = w.appendSegment(ctx, s, key, idx)
		if err != nil {
			return sourceBinding{}, false, err
		}
	} else if idx.SHA256 != s.sha || idx.Version != workspaceIndexVersion || idx.LanguageSHA256 != langSHA {
		return sourceBinding{}, false, errors.New("cached segment identity mismatch")
	}
	if err := s.validate(); err != nil {
		return sourceBinding{}, false, err
	}
	parts, err := w.resolveParts(idx)
	if err != nil {
		return sourceBinding{}, false, err
	}
	return sourceBinding{Mounted: Mounted{input, idx}, Observed: s.info, Key: key, Segment: segment, Parts: parts}, built, nil
}
func (w *workspace) segmentIdentity(source, archiveSHA string) (key, langSHA string, zh map[string]string) {
	if source == w.languageSource {
		langSHA = w.languageSHA
		zh = w.extraZH
	}
	identity := sha256.Sum256([]byte(workspaceIndexVersion + "\x00" + archiveSHA + "\x00" + langSHA))
	key = hex.EncodeToString(identity[:])
	return key, langSHA, zh
}

func (w *workspace) WaitAll(ctx context.Context) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		w.mu.Lock()
		ready := len(w.ready)
		var failed error
		for source, job := range w.jobs {
			if job.state == "failed" && job.path == "" && !job.recipeRelations {
				failed = fmt.Errorf("%s: %w", source, job.err)
				break
			}
		}
		w.mu.Unlock()
		if failed != nil {
			return failed
		}
		if ready == len(w.inputs) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-w.ctx.Done():
			return w.ctx.Err()
		case <-ticker.C:
		}
	}
}
func (w *workspace) invalidate(source string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.invalidateLocked(source)
}

func (w *workspace) invalidateLocked(source string) {
	w.epoch[source]++
	delete(w.ready, source)
	if w.relationReady[source].Index != nil || w.jobs[source+recipeRelationJobSuffix] != nil {
		delete(w.relationReady, source)
		w.relationRevision++
	}
	for key, job := range w.jobs {
		if key == source || strings.HasPrefix(key, source+"\x00") {
			if job.cancelSweep != nil {
				job.cancelSweep()
			}
			if job.state == "queued" {
				job.err = errArchiveChanged
				job.state = "failed"
				close(job.done)
			}
			delete(w.jobs, key)
		}
	}
	delete(w.partial, source)
	for key, buffer := range w.buffers {
		if strings.HasPrefix(key, source+"\x00") {
			buffer.Conflict = true
			w.buffers[key] = buffer
		}
	}
	w.revision++
}
func (w *workspace) Refresh(source string) error {
	if _, ok := w.inputs[source]; !ok {
		return os.ErrNotExist
	}
	if err := w.pool.drop(source); err != nil {
		return err
	}
	w.invalidate(source)
	return w.Request(source, 100)
}
func (w *workspace) List(ctx context.Context, source, prefix string) ([]directoryEntry, error) {
	input, ok := w.inputs[source]
	if !ok {
		return nil, os.ErrNotExist
	}
	s, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		if errors.Is(err, errArchiveChanged) {
			w.invalidate(source)
		}
		return nil, err
	}
	defer release()
	return s.list(prefix)
}
func (w *workspace) Read(ctx context.Context, source, name string) ([]byte, error) {
	input, ok := w.inputs[source]
	if !ok {
		return nil, os.ErrNotExist
	}
	s, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		if errors.Is(err, errArchiveChanged) {
			w.invalidate(source)
		}
		return nil, err
	}
	defer release()
	w.mu.Lock()
	buffer, exists := w.buffers[source+"\x00"+name]
	w.mu.Unlock()
	if exists {
		if buffer.Conflict || buffer.BaseSHA != s.sha {
			return nil, errArchiveChanged
		}
		return append([]byte(nil), buffer.Body...), nil
	}
	body, err := s.read(ctx, name)
	if errors.Is(err, errArchiveChanged) {
		w.invalidate(source)
	}
	return body, err
}
func (w *workspace) SetBuffer(ctx context.Context, source, name string, body []byte) (previewResult, error) {
	if len(body) > 2<<20 {
		return previewResult{}, errors.New("edit exceeds 2MiB demo buffer budget")
	}
	input, ok := w.inputs[source]
	if !ok {
		return previewResult{}, os.ErrNotExist
	}
	s, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		return previewResult{}, err
	}
	defer release()
	if _, err := s.read(ctx, name); err != nil {
		return previewResult{}, err
	}
	id, kind, _, ok := identity(name)
	if !ok {
		return previewResult{}, errors.New("buffer is not a resource entry")
	}
	preview := previewJSON(body)
	doc := Document{ID: id, Kind: kind, Path: name, Ordinal: -1}
	w.mu.Lock()
	defer w.mu.Unlock()
	if binding, ok := w.ready[source]; ok {
		found := false
		for _, part := range binding.Parts {
			for _, base := range part.Documents {
				if base.Path == name {
					doc = base
					found = true
					break
				}
			}
			if found {
				break
			}
		}
	}
	doc.Search = strings.ToLower(strings.Join([]string{doc.ID, doc.Path, doc.Kind, doc.NameEN, doc.NameZH, doc.Pinyin, doc.Initials, preview.Type}, "\x00"))
	w.revision++
	w.stats.BufferParses++
	w.buffers[source+"\x00"+name] = editBuffer{Body: append([]byte(nil), body...), Document: doc, BaseSHA: s.sha, Revision: w.revision, Preview: preview}
	return preview, nil
}
func previewJSON(body []byte) previewResult {
	if !json.Valid(body) {
		var value any
		err := json.Unmarshal(body, &value)
		return previewResult{Error: err.Error(), SemanticStatus: "not evaluated"}
	}
	var value map[string]json.RawMessage
	_ = json.Unmarshal(body, &value)
	var kind string
	_ = json.Unmarshal(value["type"], &kind)
	return previewResult{SyntaxValid: true, Type: kind, SemanticStatus: "syntax preview only; runtime and cross-source semantics not evaluated"}
}
func (w *workspace) RevertBuffer(source, name string) {
	w.mu.Lock()
	delete(w.buffers, source+"\x00"+name)
	w.revision++
	w.mu.Unlock()
}

func (w *workspace) snapshot() (workspaceSearch, []Mounted, map[string]editBuffer) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := workspaceSearch{Revision: w.revision, FailedSources: map[string]string{}, SourceRevisions: map[string]string{}, Hits: []Hit{}}
	mounts := make([]Mounted, 0, len(w.ready))
	buffers := make(map[string]editBuffer, len(w.buffers))
	for _, source := range w.order {
		if binding, ok := w.ready[source]; ok {
			out.SourceRevisions[source] = binding.Index.SHA256
			out.ReadySources = append(out.ReadySources, source)
			for _, part := range binding.Parts {
				mounts = append(mounts, Mounted{binding.Input, part})
			}
		} else {
			out.PendingSources = append(out.PendingSources, source)
			if parts := w.partial[source]; len(parts) > 0 {
				out.PartialSources = append(out.PartialSources, source)
				paths := make([]string, 0, len(parts))
				for path := range parts {
					paths = append(paths, path)
				}
				sort.Strings(paths)
				for _, path := range paths {
					out.SourceRevisions[source] = parts[path].Index.SHA256
					mounts = append(mounts, parts[path].Mounted)
				}
			}
		}
		if job := w.jobs[source]; job != nil && job.state == "failed" {
			out.FailedSources[source] = job.err.Error()
		}
	}
	for key, buffer := range w.buffers {
		buffers[key] = buffer
	}
	out.Complete = len(out.ReadySources) == len(w.order)
	return out, mounts, buffers
}
func (w *workspace) Search(text, kind, source string, limit int) workspaceSearch {
	text = strings.ToLower(strings.TrimSpace(text))
	if limit < 1 || limit > 200 {
		limit = 60
	}
	out, mounts, buffers := w.snapshot()
	queryGrams := grams(text)
	add := func(source string, doc Document) {
		if kind != "" && doc.Kind != kind {
			return
		}
		if !strings.Contains(doc.Search, text) && !strings.Contains(strings.ToLower(source), text) {
			return
		}
		out.Total++
		if len(out.Hits) < limit {
			out.Hits = append(out.Hits, Hit{source, doc.ID, doc.Kind, doc.Path, doc.NameEN, doc.NameZH})
		}
	}
	for _, mounted := range mounts {
		mod := mounted.Input.ModID
		if source != "" && source != mod {
			continue
		}
		idx := mounted.Index
		var candidates []uint32
		indexed := len(queryGrams) > 0 && !strings.Contains(strings.ToLower(mod), text)
		if indexed {
			for gram := range queryGrams {
				posting := idx.Postings[gram]
				if candidates == nil || len(posting) < len(candidates) {
					candidates = posting
				}
				if len(posting) == 0 {
					candidates = []uint32{}
					break
				}
			}
		}
		check := func(no uint32) {
			doc := idx.Documents[no]
			if _, edited := buffers[mod+"\x00"+doc.Path]; !edited {
				add(mod, doc)
			}
		}
		if indexed {
			for _, no := range candidates {
				check(no)
			}
		} else {
			for no := range idx.Documents {
				check(uint32(no))
			}
		}
	}
	keys := make([]string, 0, len(buffers))
	for key := range buffers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		mod, _, _ := strings.Cut(key, "\x00")
		if source != "" && source != mod {
			continue
		}
		buffer := buffers[key]
		if buffer.Conflict {
			continue
		}
		doc := buffer.Document
		found := false
		for _, mounted := range mounts {
			if mounted.Input.ModID == mod {
				for _, base := range mounted.Index.Documents {
					if base.Path == doc.Path {
						doc = base
						doc.Search = base.Search + "\x00" + strings.ToLower(buffer.Preview.Type)
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
		add(mod, doc)
	}
	return out
}
func (w *workspace) Stats() workspaceStats {
	w.mu.Lock()
	out := w.stats
	out.Ready = len(w.ready)
	out.Total = len(w.inputs)
	out.Revision = w.revision
	out.BuildsBySource = map[string]int{}
	for key, n := range w.stats.BuildsBySource {
		out.BuildsBySource[key] = n
	}
	out.BuildsByIdentity = map[string]int{}
	for key, n := range w.stats.BuildsByIdentity {
		out.BuildsByIdentity[key] = n
	}
	out.FileBuildsByPath = map[string]int{}
	for key, n := range w.stats.FileBuildsByPath {
		out.FileBuildsByPath[key] = n
	}
	out.PublishOrder = append([]string(nil), w.stats.PublishOrder...)
	for _, job := range w.jobs {
		if job.state == "queued" {
			out.Queued++
		}
		if job.state == "running" {
			out.Running++
		}
	}
	store := w.store
	w.mu.Unlock()
	if store != nil {
		out.Segments, out.IndexBytes, out.RecoveredTailBytes = store.Stats()
	}
	return out
}
func (w *workspace) Close() error {
	w.mu.Lock()
	w.cancel()
	w.mu.Unlock()
	w.signal()
	w.wg.Wait()
	w.pool.close()
	w.backgroundPool.close()
	if w.store == nil {
		return nil
	}
	return w.store.Close()
}
