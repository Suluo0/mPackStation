// Package mountedindex provides reusable archive locators, progressive search
// and immutable index segments. Original archive bodies remain in their JARs.
package mountedindex

import (
	"context"
	"errors"
	"os"
)

// Workspace owns one index container, its worker and bounded archive sessions.
type Workspace = workspace

// SearchResult describes the actual indexed coverage, including pending input.
type SearchResult = workspaceSearch

// Stats reports indexing progress independently of semantic parsing.
type Stats = workspaceStats

// DirectoryEntry locates a child inside the original archive.
type DirectoryEntry = directoryEntry

// ErrArchiveChanged refuses to combine locators with different archive bytes.
var ErrArchiveChanged = errArchiveChanged

// ErrAmbiguous refuses to choose arbitrarily between duplicate ZIP paths.
var ErrAmbiguous = errors.New("ambiguous archive path")

// ListOriginal accesses the ZIP directory before any search index is built.
func (w *workspace) ListOriginal(ctx context.Context, source, prefix string) ([]DirectoryEntry, string, error) {
	input, ok := w.inputs[source]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	s, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		return nil, "", err
	}
	defer release()
	items, err := s.list(prefix)
	if err == nil && len(items) == 0 && prefix != "" {
		entry := s.entries[prefix+"/"]
		if entry == nil || !entry.FileInfo().IsDir() {
			return nil, "", os.ErrNotExist
		}
	}
	if err == nil {
		err = s.validate()
	}
	return items, s.sha, err
}

// ReadOriginal reads exact original bytes, never an editor buffer or SQL copy.
// A supplied revision pins the request to the archive observed by its locator.
func (w *workspace) ReadOriginal(ctx context.Context, source, name, revision string) ([]byte, string, error) {
	input, ok := w.inputs[source]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	s, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		return nil, "", err
	}
	defer release()
	if revision != "" && revision != s.sha {
		return nil, "", ErrArchiveChanged
	}
	if s.ambiguous[name] {
		return nil, "", ErrAmbiguous
	}
	body, err := s.read(ctx, name)
	return body, s.sha, err
}

// SourceRevision pins a search locator to its source bytes.
func (w *workspace) SourceRevision(source string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if binding, ok := w.ready[source]; ok {
		return binding.Index.SHA256
	}
	for _, binding := range w.partial[source] {
		return binding.Index.SHA256
	}
	return ""
}

// ValidateSources checks observed file identities without reading or hashing
// every archive again on each search. A changed source invalidates old results.
func (w *workspace) ValidateSources(ctx context.Context) error {
	w.mu.Lock()
	bindings := make(map[string]sourceBinding, len(w.ready))
	for source, binding := range w.ready {
		bindings[source] = binding
	}
	for source, parts := range w.partial {
		for _, binding := range parts {
			bindings[source] = binding
			break
		}
	}
	w.mu.Unlock()
	for source, binding := range bindings {
		if err := ctx.Err(); err != nil {
			return err
		}
		now, err := os.Stat(binding.Input.File)
		if err != nil || binding.Observed == nil || !os.SameFile(binding.Observed, now) || now.Size() != binding.Observed.Size() || !now.ModTime().Equal(binding.Observed.ModTime()) {
			w.invalidate(source)
			return ErrArchiveChanged
		}
	}
	return nil
}
