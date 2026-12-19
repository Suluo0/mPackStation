package mountedindex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/catalogtext"
)

func (w *workspace) RequestFile(source, name string, priority int) error {
	if err := resourcefs.ValidatePath(name); err != nil {
		return err
	}
	_, err := w.enqueueWork(source, name, priority)
	if err == nil {
		w.start()
	}
	return err
}
func (w *workspace) EnsureFile(ctx context.Context, source, name string, priority int) error {
	if err := resourcefs.ValidatePath(name); err != nil {
		return err
	}
	job, err := w.enqueueWork(source, name, priority)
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
func (w *workspace) resolveParts(idx *Index) ([]*Index, error) {
	parts := []*Index{idx}
	for _, key := range idx.Dependencies {
		part, _, exists := w.store.Lookup(key)
		if !exists || part.PartialPath == "" || len(part.Dependencies) != 0 || part.SHA256 != idx.SHA256 || part.Version != idx.Version || part.LanguageSHA256 != idx.LanguageSHA256 {
			return nil, errors.New("invalid main index file-segment dependency")
		}
		parts = append(parts, part)
	}
	return parts, nil
}
func (w *workspace) buildFile(ctx context.Context, job *indexJob, s *archiveSession, baseKey, languageSHA string, zh map[string]string, pinyinCache map[string]catalogtext.PinyinForm) (sourceBinding, bool, error) {
	input := w.inputs[job.source]
	wrap := func(idx *Index, key string, segment segmentInfo, built bool) (sourceBinding, bool, error) {
		return sourceBinding{Mounted: Mounted{input, idx}, Observed: s.info, Key: key, Segment: segment, Parts: []*Index{idx}}, built, nil
	}
	// A completed whole-source segment already contains this work. Expose a
	// one-document view; never append a duplicate file segment afterward.
	if full, segment, exists := w.store.Lookup(baseKey); exists {
		parts, err := w.resolveParts(full)
		if err != nil {
			return sourceBinding{}, false, err
		}
		for _, part := range parts {
			for _, doc := range part.Documents {
				if doc.Path == job.path {
					idx := &Index{Version: workspaceIndexVersion, SHA256: s.sha, LanguageSHA256: languageSHA, PartialPath: job.path, Documents: []Document{doc}, Postings: map[uint64][]uint32{}}
					for gram := range grams(doc.Search) {
						idx.Postings[gram] = []uint32{0}
					}
					return wrap(idx, baseKey, segment, false)
				}
			}
		}
		return sourceBinding{}, false, os.ErrNotExist
	}
	digest := sha256.Sum256([]byte(job.path))
	key := baseKey + "/file/" + hex.EncodeToString(digest[:])
	if idx, segment, exists := w.store.Lookup(key); exists {
		if idx.PartialPath != job.path || idx.SHA256 != s.sha || idx.Version != workspaceIndexVersion || idx.LanguageSHA256 != languageSHA {
			return sourceBinding{}, false, errors.New("file segment identity mismatch")
		}
		return wrap(idx, key, segment, false)
	}
	if s.ambiguous[job.path] {
		return sourceBinding{}, false, errors.New("ambiguous file index path")
	}
	if _, exists := s.entries[job.path]; !exists {
		return sourceBinding{}, false, os.ErrNotExist
	}
	var diagnostic Timing
	idx, err := buildIndexSelection(ctx, s.reader, "", zh, pinyinCache, &diagnostic, func(path string) bool { return path == job.path })
	if err != nil {
		return sourceBinding{}, false, err
	}
	if len(idx.Documents) != 1 {
		return sourceBinding{}, false, errors.New("file is not an indexable resource")
	}
	idx.Version, idx.SHA256, idx.LanguageSHA256, idx.PartialPath = workspaceIndexVersion, s.sha, languageSHA, job.path
	if err := s.validate(); err != nil {
		return sourceBinding{}, false, err
	}
	if err := w.ctx.Err(); err != nil {
		return sourceBinding{}, false, err
	}
	segment, built, err := w.appendSegment(ctx, s, key, idx)
	if err != nil {
		return sourceBinding{}, false, err
	}
	return wrap(idx, key, segment, built)
}
