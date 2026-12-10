package mountedindex

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/workgate"
)

var errArchiveChanged = errors.New("archive input changed; refresh this source")

type archiveSession struct {
	file      *os.File
	reader    *zip.Reader
	info      os.FileInfo
	input     Input
	sha, sha1 string
	entries   map[string]*zip.File
	ambiguous map[string]bool
}
type archiveFuture struct {
	done     chan struct{}
	session  *archiveSession
	err      error
	refs     int
	finished bool
	used     time.Time
}
type archivePool struct {
	mu       sync.Mutex
	entries  map[string]*archiveFuture
	closed   bool
	openFile func(context.Context, Input) (*os.File, error)
}
type archiveContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r archiveContextReader) Read(b []byte) (int, error) {
	if err := workgate.Checkpoint(r.ctx); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

func openArchiveSession(ctx context.Context, input Input) (*archiveSession, error) {
	f, err := os.Open(input.File)
	if err != nil {
		return nil, err
	}
	return archiveSessionFromFile(ctx, input, f)
}

func archiveSessionFromFile(ctx context.Context, input Input, f *os.File) (*archiveSession, error) {
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 512<<20 {
		return nil, errors.New("archive exceeds demo input policy")
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, err
	}
	if len(zr.File) > 100000 {
		return nil, errors.New("too many archive entries")
	}
	entries := map[string]*zip.File{}
	ambiguous := map[string]bool{}
	var declared uint64
	for _, entry := range zr.File {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(entry.Name, "/")
		if err := resourcefs.ValidatePath(name); err != nil {
			return nil, err
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("archive symlink rejected")
		}
		if _, duplicate := entries[entry.Name]; duplicate {
			ambiguous[entry.Name] = true
		}
		if entry.UncompressedSize64 > 32<<20 || entry.UncompressedSize64 > (1<<30)-declared {
			return nil, errors.New("archive decompression budget exceeded")
		}
		declared += entry.UncompressedSize64
		if entries[entry.Name] == nil {
			entries[entry.Name] = entry
		}
	}
	h256, h1 := sha256.New(), sha1.New()
	if _, err := io.Copy(io.MultiWriter(h256, h1), archiveContextReader{ctx, f}); err != nil {
		return nil, err
	}
	observedSHA1 := hex.EncodeToString(h1.Sum(nil))
	if input.SHA1 != "" && observedSHA1 != input.SHA1 {
		return nil, errors.New("selected archive SHA1 mismatch")
	}
	s := &archiveSession{file: f, reader: zr, info: info, input: input, sha: hex.EncodeToString(h256.Sum(nil)), sha1: observedSHA1, entries: entries, ambiguous: ambiguous}
	if err := s.validate(); err != nil {
		return nil, err
	}
	ok = true
	return s, nil
}
func (s *archiveSession) validate() error {
	current, err := os.Stat(s.input.File)
	if err != nil {
		return errArchiveChanged
	}
	held, err := s.file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(s.info, current) || s.info.Size() != current.Size() || !s.info.ModTime().Equal(current.ModTime()) || held.Size() != s.info.Size() || !held.ModTime().Equal(s.info.ModTime()) {
		return errArchiveChanged
	}
	return nil
}
func (s *archiveSession) read(ctx context.Context, name string) ([]byte, error) {
	if err := resourcefs.ValidatePath(name); err != nil {
		return nil, err
	}
	if err := s.validate(); err != nil {
		return nil, err
	}
	if s.ambiguous[name] {
		return nil, errors.New("ambiguous duplicate archive path; exact entry selection required")
	}
	entry := s.entries[name]
	if entry == nil || entry.FileInfo().IsDir() {
		return nil, os.ErrNotExist
	}
	b, err := readArchiveEntry(ctx, entry)
	if err != nil {
		return nil, err
	}
	if err := s.validate(); err != nil {
		return nil, err
	}
	return b, nil
}

func readArchiveEntry(ctx context.Context, entry *zip.File) ([]byte, error) {
	return readArchiveEntryLimit(ctx, entry, 32<<20)
}

func readArchiveEntryLimit(ctx context.Context, entry *zip.File, limit int64) ([]byte, error) {
	r, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(archiveContextReader{ctx, r}, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("entry exceeds demo read budget")
	}
	return b, nil
}

func (p *archivePool) acquire(ctx context.Context, input Input) (*archiveSession, func(), error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, nil, os.ErrClosed
	}
	if p.entries == nil {
		p.entries = map[string]*archiveFuture{}
	}
	future := p.entries[input.ModID]
	creator := future == nil
	if creator {
		if len(p.entries) >= 8 {
			var oldestKey string
			var oldest *archiveFuture
			for key, candidate := range p.entries {
				if candidate.refs == 0 && candidate.finished && (oldest == nil || candidate.used.Before(oldest.used)) {
					oldestKey, oldest = key, candidate
				}
			}
			if oldest == nil {
				p.mu.Unlock()
				return nil, nil, errors.New("all eight archive sessions busy")
			}
			if oldest.session != nil {
				oldest.session.file.Close()
			}
			delete(p.entries, oldestKey)
		}
		future = &archiveFuture{done: make(chan struct{})}
		p.entries[input.ModID] = future
	}
	future.refs++
	p.mu.Unlock()
	release := func() {
		p.mu.Lock()
		future.refs--
		future.used = time.Now()
		if future.refs == 0 && future.finished && future.err != nil && p.entries[input.ModID] == future {
			delete(p.entries, input.ModID)
		}
		p.mu.Unlock()
	}
	if creator {
		var s *archiveSession
		var err error
		if p.openFile == nil {
			s, err = openArchiveSession(ctx, input)
		} else {
			var file *os.File
			file, err = p.openFile(ctx, input)
			if err == nil {
				s, err = archiveSessionFromFile(ctx, input, file)
			}
		}
		p.mu.Lock()
		if p.closed && s != nil {
			s.file.Close()
			s = nil
			err = os.ErrClosed
		}
		future.session, future.err, future.finished = s, err, true
		close(future.done)
		p.mu.Unlock()
	}
	select {
	case <-ctx.Done():
		release()
		return nil, nil, ctx.Err()
	case <-future.done:
	}
	if future.err != nil {
		release()
		// A newer search may have joined a cold open that was canceled by a
		// superseded request. The canceled opener must not fail this search.
		if !creator && ctx.Err() == nil && (errors.Is(future.err, context.Canceled) || errors.Is(future.err, context.DeadlineExceeded)) {
			p.mu.Lock()
			if p.entries[input.ModID] == future {
				delete(p.entries, input.ModID)
			}
			p.mu.Unlock()
			return p.acquire(ctx, input)
		}
		return nil, nil, future.err
	}
	if err := future.session.validate(); err != nil {
		release()
		// Do not keep a permanently stale handle after a changed file has
		// been observed. A later read reopens and rechecks the selected hash.
		_ = p.drop(input.ModID)
		return nil, nil, err
	}
	return future.session, release, nil
}
func (p *archivePool) drop(source string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if future := p.entries[source]; future != nil {
		if future.refs != 0 {
			return errors.New("archive source is busy")
		}
		if future.session != nil {
			future.session.file.Close()
		}
		delete(p.entries, source)
	}
	return nil
}
func (p *archivePool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for _, future := range p.entries {
		if future.session != nil {
			future.session.file.Close()
		}
	}
}

type directoryEntry struct {
	Path, Name string
	Directory  bool
	Ambiguous  bool
}

func (s *archiveSession) list(prefix string) ([]directoryEntry, error) {
	if prefix != "" {
		if err := resourcefs.ValidatePath(prefix); err != nil {
			return nil, err
		}
		prefix = strings.TrimSuffix(prefix, "/") + "/"
	}
	if err := s.validate(); err != nil {
		return nil, err
	}
	seen := map[string]directoryEntry{}
	for name, file := range s.entries {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := strings.TrimPrefix(name, prefix)
		if rest == "" {
			continue
		}
		part, _, nested := strings.Cut(rest, "/")
		if part == "" {
			continue
		}
		seen[part] = directoryEntry{Path: prefix + part, Name: part, Directory: nested || file.FileInfo().IsDir(), Ambiguous: s.ambiguous[name] && !nested}
	}
	result := make([]directoryEntry, 0, len(seen))
	for _, entry := range seen {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result, nil
}
