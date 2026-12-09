package mountedindex

import (
	"context"
	"os"
	"sort"
)

// ScanOriginal visits unique regular entries from one pinned JAR, ordered by
// rank and then path. It opens bodies on request without using the search index.
func (w *workspace) ScanOriginal(ctx context.Context, source, after, revision string, include func(string) bool, rank func(string) int, visit func(string, uint64, func() ([]byte, error)) (bool, error)) (string, error) {
	input, ok := w.inputs[source]
	if !ok {
		return "", os.ErrNotExist
	}
	s, release, err := w.pool.acquire(ctx, input)
	if err != nil {
		return "", err
	}
	defer release()
	if revision != "" && revision != s.sha {
		return "", ErrArchiveChanged
	}
	type rankedEntry struct {
		name string
		rank int
	}
	paths := make([]rankedEntry, 0)
	afterEntry := rankedEntry{name: after, rank: rank(after)}
	before := func(left, right rankedEntry) bool {
		if left.rank != right.rank {
			return left.rank < right.rank
		}
		return left.name < right.name
	}
	for name, entry := range s.entries {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !include(name) || s.ambiguous[name] || entry.FileInfo().IsDir() {
			continue
		}
		candidate := rankedEntry{name: name, rank: rank(name)}
		if after == "" || before(afterEntry, candidate) {
			paths = append(paths, candidate)
		}
	}
	sort.Slice(paths, func(i, j int) bool { return before(paths[i], paths[j]) })
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		entry := s.entries[path.name]
		more, err := visit(path.name, entry.UncompressedSize64, func() ([]byte, error) { return readArchiveEntry(ctx, entry) })
		if err != nil {
			return "", err
		}
		if !more {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return s.sha, s.validate()
}
