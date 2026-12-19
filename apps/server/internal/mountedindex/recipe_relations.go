package mountedindex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"

	"mpackstation/internal/catalogrecipe"
	"mpackstation/internal/workgate"
)

// Increment the version when the accepted layouts or relation encoding change.
const recipeRelationsVersion = "archive-recipe-relations-v2"
const recipeRelationJobSuffix = "\x00\x00recipe-relations"

var recipeRelationPath = regexp.MustCompile(`^data/([a-z0-9_.-]+)/recipes?/([a-z0-9_./-]+)\.json$`)
var ErrInvalidRecipeRelationQuery = errors.New("invalid recipe relation query")

var recipeRelationItem = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)

// ValidRecipeRelationQuery requires one exact typed ID and role.
func ValidRecipeRelationQuery(item, role string) bool {
	if len(item) > 512 || (role != "input" && role != "output") {
		return false
	}
	if role == "input" {
		item = strings.TrimPrefix(item, "#")
	}
	return recipeRelationItem.MatchString(item)
}

type recipeRelationCursor struct {
	Scope   string `json:"s"`
	Source  string `json:"o"`
	Ordinal uint32 `json:"n"`
}

// SearchRecipeRelations uses only relation segments previously prepared in the
// idle lane. It queues missing sources without opening a JAR on the request.
func (w *workspace) SearchRecipeRelations(ctx context.Context, item, role string, limit int) (SearchResult, error) {
	return w.SearchRecipeRelationsPage(ctx, item, role, limit, "")
}

func (w *workspace) SearchRecipeRelationsPage(ctx context.Context, item, role string, limit int, cursor string) (SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	if !ValidRecipeRelationQuery(item, role) || limit < 1 || limit > 100 {
		return SearchResult{}, ErrInvalidRecipeRelationQuery
	}
	var after recipeRelationCursor
	if cursor != "" {
		if len(cursor) > 2048 {
			return SearchResult{}, ErrInvalidRecipeRelationQuery
		}
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(data, &after) != nil || len(after.Scope) != 64 || after.Source == "" {
			return SearchResult{}, ErrInvalidRecipeRelationQuery
		}
	}
	namespace, _, _ := strings.Cut(strings.TrimPrefix(item, "#"), ":")
	if err := w.validateRecipeRelationSources(ctx); err != nil {
		return SearchResult{}, err
	}
	result, ready, err := w.prepareRecipeRelationSources(namespace)
	if err != nil {
		return SearchResult{}, err
	}
	var scope string
	if len(result.PendingSources) == 0 {
		scope = w.recipeRelationCursorScope(item, role, result.SourceRevisions)
	}
	if cursor != "" && (scope != after.Scope || result.SourceRevisions[after.Source] == "") {
		return SearchResult{}, ErrArchiveChanged
	}
	var tags []string
	if result.Complete && role == "input" && !strings.HasPrefix(item, "#") {
		indices := make([]recipeRelationTagIndex, 0, len(ready))
		for _, binding := range ready {
			indices = append(indices, binding.Index.RecipeRelationTags)
		}
		tags, err = recipeRelationTagsContaining(ctx, indices, item)
		if err != nil {
			return SearchResult{}, err
		}
	}
	key := recipeRelationKey(role, item)
	var last recipeRelationCursor
	more := false
	for _, binding := range ready {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		source := binding.Input.ModID
		matches, err := recipeRelationPostingUnion(ctx, binding.Index.RecipeRelations, key, role, tags)
		if err != nil {
			return SearchResult{}, err
		}
		result.Total += len(matches)
		if cursor != "" && source < after.Source {
			continue
		}
		if source == after.Source {
			start := sort.Search(len(matches), func(i int) bool { return matches[i] >= after.Ordinal })
			if start == len(matches) || matches[start] != after.Ordinal {
				return SearchResult{}, ErrInvalidRecipeRelationQuery
			}
			matches = matches[start+1:]
		}
		remaining := limit - len(result.Hits)
		more = more || len(matches) > remaining
		for _, ordinal := range matches[:min(len(matches), remaining)] {
			doc := binding.Index.Documents[ordinal]
			result.Hits = append(result.Hits, Hit{Source: source, Path: doc.Path, ID: doc.ID, Kind: "recipe"})
			last = recipeRelationCursor{Scope: scope, Source: source, Ordinal: ordinal}
		}
	}
	if more && scope != "" {
		encoded, err := json.Marshal(last)
		if err != nil {
			return SearchResult{}, err
		}
		result.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
	}
	if role == "output" && cursor == "" && len(result.PendingSources) > 0 {
		w.appendImmediateRecipeHits(&result, item, limit)
	}
	return result, nil
}

const maxImmediateRecipeProbes = 64
const maxImmediateRecipeBytes = 1 << 20

type immediateRecipeProbe struct {
	source, revision string
	observed         os.FileInfo
	hits             []Hit
	epoch, used      uint64
}

// ProbeRecipeOutput checks only the two canonical recipe paths in one
// namespace's selected archive. The result is a provisional positive match,
// not evidence that the source has no other recipe producing the same item.
func (w *workspace) ProbeRecipeOutput(ctx context.Context, item string) error {
	if !ValidRecipeRelationQuery(item, "output") {
		return ErrInvalidRecipeRelationQuery
	}
	namespace, id, _ := strings.Cut(item, ":")
	paths := []string{"data/" + namespace + "/recipe/" + id + ".json", "data/" + namespace + "/recipes/" + id + ".json"}
	if resourcefs.ValidatePath(paths[0]) != nil || resourcefs.ValidatePath(paths[1]) != nil {
		return nil
	}
	w.mu.Lock()
	source := w.recipeNamespaceSource(namespace, false)
	if source == "" || w.relationReady[source].Index != nil {
		w.mu.Unlock()
		return nil
	}
	epoch := w.epoch[source]
	w.mu.Unlock()
	if _, ok := w.immediateRecipeProbe(item); ok {
		return ctx.Err()
	}
	session, release, err := w.pool.acquire(ctx, w.inputs[source])
	if err != nil {
		return ctx.Err()
	}
	defer release()
	probe := immediateRecipeProbe{source: source, revision: session.sha, observed: session.info, epoch: epoch}
	for _, path := range paths {
		entry := session.entries[path]
		if entry == nil || session.ambiguous[path] || entry.UncompressedSize64 > maxImmediateRecipeBytes || entry.FileInfo().IsDir() {
			continue
		}
		body, err := readArchiveEntryLimit(ctx, entry, maxImmediateRecipeBytes)
		if err != nil {
			continue
		}
		recipe, err := catalogrecipe.ParseArchiveRelations(body)
		if err != nil || (recipe.Status != "parsed" && recipe.Status != "partial") {
			continue
		}
		for _, ref := range recipe.References {
			if ref.Role == "output" && ref.Kind == "item" && ref.ID == item {
				probe.hits = append(probe.hits, Hit{Source: source, ID: item, Kind: "recipe", Path: path})
				break
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if session.validate() != nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.epoch[source] != epoch || w.relationReady[source].Index != nil {
		return nil
	}
	if w.recipeProbes == nil {
		w.recipeProbes = make(map[string]immediateRecipeProbe)
	}
	if _, exists := w.recipeProbes[item]; !exists && len(w.recipeProbes) >= maxImmediateRecipeProbes {
		var oldest string
		var oldestUse uint64
		for key, cached := range w.recipeProbes {
			if oldest == "" || cached.used < oldestUse {
				oldest, oldestUse = key, cached.used
			}
		}
		delete(w.recipeProbes, oldest)
	}
	w.recipeProbeClock++
	probe.used = w.recipeProbeClock
	w.recipeProbes[item] = probe
	return nil
}

func (w *workspace) immediateRecipeProbe(item string) (immediateRecipeProbe, bool) {
	w.mu.Lock()
	probe, ok := w.recipeProbes[item]
	ok = ok && w.epoch[probe.source] == probe.epoch
	w.mu.Unlock()
	if !ok {
		return immediateRecipeProbe{}, false
	}
	now, err := os.Stat(w.inputs[probe.source].File)
	if err != nil || !os.SameFile(probe.observed, now) || now.Size() != probe.observed.Size() || !now.ModTime().Equal(probe.observed.ModTime()) {
		return immediateRecipeProbe{}, false
	}
	return probe, true
}

func (w *workspace) appendImmediateRecipeHits(result *SearchResult, item string, limit int) {
	probe, ok := w.immediateRecipeProbe(item)
	if !ok || len(probe.hits) == 0 || !slices.Contains(result.PendingSources, probe.source) {
		return
	}
	result.SourceRevisions[probe.source] = probe.revision
	result.Total += len(probe.hits)
	result.Hits = append(result.Hits, probe.hits...)
	sort.Slice(result.Hits, func(i, j int) bool {
		left, right := result.Hits[i], result.Hits[j]
		if left.Source != right.Source {
			return left.Source < right.Source
		}
		return left.Path < right.Path
	})
	result.Hits = result.Hits[:min(len(result.Hits), limit)]
}

// Caller holds mu. Prefer the declared mod ID to a coincidentally named
// selection ID; fallback IDs also support local test and imported sources.
func (w *workspace) recipeNamespaceSource(namespace string, requireSHA bool) string {
	var fallback string
	for _, source := range w.relationOrder {
		if requireSHA && w.inputs[source].SHA1 == "" {
			continue
		}
		if w.sourceNamespaces[source] == namespace {
			return source
		}
		if source == namespace {
			fallback = source
		}
	}
	return fallback
}

// ReopenLazy replaces the caller's exclusively held workspace on a selection
// change. Close all old handles and workers, retaining only immutable relations
// for the very same selected files. Recompute tag expansion, paging scope and
// readiness against the new manifest. Never copy pending work or failures.
func ReopenLazy(previous *Workspace, manifest Manifest, indexFile string, openFile func(context.Context, Input) (*os.File, error)) (*Workspace, error) {
	if previous == nil {
		return OpenLazy(manifest, indexFile, openFile)
	}
	if err := previous.Close(); err != nil {
		return nil, err
	}
	w, err := OpenLazy(manifest, indexFile, openFile)
	if err != nil || indexFile == "" || previous.indexFile != indexFile {
		return w, err
	}
	for source, binding := range previous.relationReady {
		input, ok := w.inputs[source]
		if !ok || input != binding.Input || previous.sourceSelections[source] != w.sourceSelections[source] ||
			previous.sourceNamespaces[source] != w.sourceNamespaces[source] || binding.Observed == nil || binding.Index == nil {
			continue
		}
		now, err := os.Stat(input.File)
		if err != nil || !sameRelationFile(binding.Observed, now) {
			continue
		}
		w.relationReady[source] = binding
		w.stats.RecipeRelationsReused++
		w.relationRevision++
	}
	return w, nil
}

func sameRelationFile(prior, now os.FileInfo) bool {
	return prior == nil && now == nil || prior != nil && now != nil && os.SameFile(prior, now) && now.Size() == prior.Size() && now.ModTime().Equal(prior.ModTime())
}

func (w *workspace) validateRecipeRelationSources(ctx context.Context) error {
	type observedSource struct {
		file      os.FileInfo
		failedJob *indexJob
	}
	w.mu.Lock()
	observed := make(map[string]observedSource, len(w.relationReady))
	for source, binding := range w.relationReady {
		observed[source] = observedSource{file: binding.Observed}
	}
	for _, source := range w.relationOrder {
		if job := w.jobs[source+recipeRelationJobSuffix]; job != nil && job.state == "failed" {
			observed[source] = observedSource{file: job.recipeObserved, failedJob: job}
		}
	}
	w.mu.Unlock()
	for source, prior := range observed {
		if err := ctx.Err(); err != nil {
			return err
		}
		now, _ := os.Stat(w.inputs[source].File)
		if sameRelationFile(prior.file, now) {
			continue
		}
		w.mu.Lock()
		if prior.failedJob != nil {
			if w.jobs[source+recipeRelationJobSuffix] == prior.failedJob && w.relationReady[source].Index == nil {
				w.invalidateLocked(source)
			}
		} else if w.relationReady[source].Observed == prior.file {
			w.invalidateLocked(source)
		}
		w.mu.Unlock()
	}
	return nil
}

func (w *workspace) prepareRecipeRelationSources(namespace string) (SearchResult, []sourceBinding, error) {
	result := SearchResult{FailedSources: map[string]string{}, SourceRevisions: map[string]string{}, Hits: []Hit{}}
	w.mu.Lock()
	if err := w.ctx.Err(); err != nil {
		w.mu.Unlock()
		return SearchResult{}, nil, err
	}
	result.Revision = w.relationRevision
	ready := make([]sourceBinding, 0, len(w.relationReady))
	for _, source := range w.relationOrder {
		if binding, exists := w.relationReady[source]; exists {
			result.ReadySources = append(result.ReadySources, source)
			result.SourceRevisions[source] = binding.Index.SHA256
			ready = append(ready, binding)
			continue
		}
		jobKey := source + recipeRelationJobSuffix
		job := w.jobs[jobKey]
		if job != nil && job.state == "failed" {
			result.FailedSources[source] = job.err.Error()
			continue
		}
		result.PendingSources = append(result.PendingSources, source)
		priority := -50
		if source == namespace || w.sourceNamespaces[source] == namespace {
			priority = 0
		}
		if job == nil {
			w.sequence++
			w.jobs[jobKey] = &indexJob{source: source, recipeRelations: true, priority: priority, order: w.sequence, epoch: w.epoch[source], state: "queued", done: make(chan struct{})}
		} else if job.state == "queued" && job.priority < priority {
			job.priority = priority
		}
	}
	result.Complete = len(ready) == len(w.relationOrder)
	w.mu.Unlock()
	if len(result.PendingSources) > 0 {
		w.start()
		w.signal()
	}
	return result, ready, nil
}

func (w *workspace) recipeRelationCursorScope(item, role string, revisions map[string]string) string {
	hash := sha256.New()
	_, _ = io.WriteString(hash, recipeRelationsVersion+"\x00"+item+"\x00"+role)
	for _, source := range w.relationOrder {
		input := w.inputs[source]
		_, _ = io.WriteString(hash, "\x00"+source+"\x00"+input.SHA1+"\x00"+input.File+"\x00"+w.sourceSelections[source]+"\x00"+revisions[source])
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// MountCachedRecipeRelationSource verifies a persisted hit for the queried
// namespace, without parsing or foreground-opening sources lacking a segment
// for their selected SHA-1. Every other source is mounted in the idle lane.
func (w *workspace) MountCachedRecipeRelationSource(ctx context.Context, item string) error {
	namespace, _, _ := strings.Cut(strings.TrimPrefix(item, "#"), ":")
	var input Input
	var epoch uint64
	w.mu.Lock()
	source := w.recipeNamespaceSource(namespace, true)
	if source != "" && w.relationReady[source].Index == nil {
		input, epoch = w.inputs[source], w.epoch[source]
	}
	w.mu.Unlock()
	if input.ModID == "" {
		return nil
	}
	if _, err := os.Stat(w.indexFile); err != nil {
		return nil
	}
	if err := w.ensureStore(); err != nil {
		// The background job reports a broken index as a source failure.
		return ctx.Err()
	}
	key, index, segment := w.store.lookupRecipeArchive(input.SHA1)
	if index == nil || index.recipeRelationError != nil {
		return nil
	}
	session, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		return ctx.Err()
	}
	defer release()
	if key != recipeRelationsVersion+"/"+session.sha || index.SHA256 != session.sha {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.epoch[input.ModID] == epoch && w.relationReady[input.ModID].Index == nil {
		w.relationReady[input.ModID] = sourceBinding{Mounted: Mounted{input, index}, Observed: session.info, Key: key, Segment: segment}
		w.relationRevision++
		w.stats.RecipeRelationsReused++
	}
	return ctx.Err()
}

func recipeRelationKey(role, item string) string { return role + "\x00" + item }

func (w *workspace) buildRecipeRelations(ctx context.Context, session *archiveSession) (sourceBinding, bool, error) {
	key := recipeRelationsVersion + "/" + session.sha
	index, segment, cached := w.store.Lookup(key)
	built := false
	if !cached {
		var err error
		index, err = scanRecipeRelations(ctx, session)
		if err != nil {
			return sourceBinding{}, false, err
		}
		index.RecipeRelationTags, err = scanRecipeRelationTags(ctx, session)
		if err != nil {
			return sourceBinding{}, false, err
		}
		if err = session.validate(); err != nil {
			return sourceBinding{}, false, err
		}
		if err = workgate.Checkpoint(ctx); err != nil {
			return sourceBinding{}, false, err
		}
		segment, built, err = w.appendSegment(ctx, session, key, index)
		if err != nil {
			return sourceBinding{}, false, err
		}
	}
	if index.recipeRelationError != nil {
		return sourceBinding{}, false, index.recipeRelationError
	}
	if index.Version != recipeRelationsVersion || index.SHA256 != session.sha {
		return sourceBinding{}, false, errors.New("cached recipe relation identity mismatch")
	}
	if err := session.validate(); err != nil {
		return sourceBinding{}, false, err
	}
	return sourceBinding{Mounted: Mounted{session.input, index}, Observed: session.info, Key: key, Segment: segment}, built, nil
}

// A digest protects the frame bytes. This check also rejects a valid frame
// whose encoded recipe postings are unusable. Recovery records the error on
// that source segment so unrelated indexes can still mount.
func validateRecipeRelationPostings(index *Index) error {
	for _, posting := range index.RecipeRelations {
		for i, ordinal := range posting {
			if uint64(ordinal) >= uint64(len(index.Documents)) || (i > 0 && ordinal <= posting[i-1]) {
				return errors.New("invalid persisted recipe relation ordinal")
			}
		}
	}
	return nil
}

func scanRecipeRelations(ctx context.Context, session *archiveSession) (*Index, error) {
	paths := make([]string, 0)
	for name, entry := range session.entries {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		if entry.FileInfo().IsDir() || !recipeRelationPath.MatchString(name) {
			continue
		}
		if session.ambiguous[name] {
			return nil, ErrAmbiguous
		}
		paths = append(paths, name)
	}
	sort.Strings(paths)
	index := &Index{Version: recipeRelationsVersion, SHA256: session.sha, RecipeArchiveSHA1: session.sha1, RecipeRelations: map[string][]uint32{}}
	var bytes uint64
	var postings int
	for _, path := range paths {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		entry := session.entries[path]
		if entry.UncompressedSize64 > 16<<20 || entry.UncompressedSize64 > (128<<20)-bytes {
			return nil, catalogrecipe.ErrBudget
		}
		bytes += entry.UncompressedSize64
		body, err := readArchiveEntry(ctx, entry)
		if err != nil {
			return nil, err
		}
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		parsed, err := catalogrecipe.ParseArchiveRelations(body)
		if err != nil {
			return nil, err
		}
		if parsed.Status != "parsed" && parsed.Status != "partial" {
			continue
		}
		ordinal := uint32(len(index.Documents))
		for _, ref := range parsed.References {
			item := ref.ID
			if ref.Kind == "item_tag" && ref.Role == "input" {
				item = "#" + item
			} else if ref.Kind != "item" {
				continue
			}
			if len(item) > 512 {
				continue
			}
			key := recipeRelationKey(ref.Role, item)
			matches := index.RecipeRelations[key]
			if len(matches) > 0 && matches[len(matches)-1] == ordinal {
				continue
			}
			postings++
			if postings > 250000 {
				return nil, catalogrecipe.ErrBudget
			}
			index.RecipeRelations[key] = append(matches, ordinal)
		}
		// Keep a locator for each known-layout recipe, so posting ordinals match
		// the sorted path order and each hit can open the exact original file.
		parts := recipeRelationPath.FindStringSubmatch(path)
		index.Documents = append(index.Documents, Document{ID: parts[1] + ":" + parts[2], Path: path})
	}
	return index, nil
}
