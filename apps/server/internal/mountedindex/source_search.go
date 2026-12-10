package mountedindex

import (
	"context"
	"errors"
	"os"
	"strings"
)

// SearchSource uses a verified locator segment when available. On a miss it
// matches original ZIP paths and resource IDs, without extracting language
// data or constructing a persistent index during the request.
func (w *workspace) SearchSource(ctx context.Context, source, text, kind string, limit int) (SearchResult, error) {
	input, ok := w.inputs[source]
	if !ok {
		return SearchResult{}, os.ErrNotExist
	}
	session, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		return SearchResult{}, err
	}
	defer release()
	w.mu.Lock()
	epoch := w.epoch[source]
	binding, ready := w.ready[source]
	w.mu.Unlock()
	if ready && binding.Index.SHA256 != session.sha {
		w.invalidate(source)
		return SearchResult{}, ErrArchiveChanged
	}
	if !ready {
		ready, err = w.mountCachedSource(session, source, epoch)
		// A broken cache still permits filename search. The idle job records
		// its cache failure; a changed source must invalidate its locator.
		if errors.Is(err, ErrArchiveChanged) {
			return SearchResult{}, err
		}
	}
	if ready {
		return w.Search(text, kind, source, limit), nil
	}
	if err := w.RequestSourceInIdle(source, false); err != nil {
		return SearchResult{}, err
	}
	result, _, _ := w.snapshot()
	text = strings.ToLower(strings.TrimSpace(text))
	for _, file := range session.reader.File {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		if session.ambiguous[file.Name] || file.FileInfo().IsDir() {
			continue
		}
		id, fileKind, _, ok := identity(file.Name)
		if !ok || (kind != "" && kind != fileKind) {
			continue
		}
		if text != "" && !strings.Contains(strings.ToLower(strings.Join([]string{id, file.Name, source, fileKind}, "\x00")), text) {
			continue
		}
		result.Total++
		if len(result.Hits) < limit {
			result.Hits = append(result.Hits, Hit{source, id, fileKind, file.Name, "", ""})
		}
	}
	if err := session.validate(); err != nil {
		return SearchResult{}, err
	}
	w.mu.Lock()
	_, published := w.ready[source]
	changed := w.epoch[source] != epoch
	w.mu.Unlock()
	if changed {
		return SearchResult{}, ErrArchiveChanged
	}
	if published {
		return w.Search(text, kind, source, limit), nil
	}
	result.SourceRevisions[source] = session.sha
	return result, nil
}

func (w *workspace) mountCachedSource(session *archiveSession, source string, epoch uint64) (bool, error) {
	if _, err := os.Stat(w.indexFile); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := w.ensureStore(); err != nil {
		return false, err
	}
	if err := w.ensureLanguage(); err != nil {
		return false, err
	}
	key, language, _ := w.segmentIdentity(source, session.sha)
	index, segment, exists := w.store.Lookup(key)
	if !exists {
		return false, nil
	}
	if index.SHA256 != session.sha || index.Version != workspaceIndexVersion || index.LanguageSHA256 != language {
		return false, errors.New("cached segment identity mismatch")
	}
	parts, err := w.resolveParts(index)
	if err != nil {
		return false, err
	}
	if err := session.validate(); err != nil {
		return false, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.epoch[source] != epoch {
		return false, ErrArchiveChanged
	}
	if _, exists := w.ready[source]; !exists {
		w.ready[source] = sourceBinding{Mounted: Mounted{session.input, index}, Observed: session.info, Key: key, Segment: segment, Parts: parts}
		w.revision++
		w.stats.Reused++
		w.stats.PublishOrder = append(w.stats.PublishOrder, source)
	}
	return true, nil
}
