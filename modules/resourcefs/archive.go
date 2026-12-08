package resourcefs

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"sync"
)

// ArchiveLimits bounds declared and actual decompressed content.
type ArchiveLimits struct {
	MaxEntries                   int
	MaxEntryBytes, MaxTotalBytes uint64
}

// Archive owns a read-only file handle and its ZIP directory. Close releases it.
type Archive struct {
	mu       sync.Mutex
	file     *os.File
	info     os.FileInfo
	entries  map[string]*zip.File
	limits   ArchiveLimits
	revision string
}

// OpenArchive opens one rooted archive without allocating archive-sized bytes.
func (r *Root) OpenArchive(ctx context.Context, name string, limits ArchiveLimits) (*Archive, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := r.check(name, false); err != nil {
		return nil, err
	}
	if limits.MaxEntries == 0 {
		limits.MaxEntries = 100000
	}
	if limits.MaxEntries < 1 {
		return nil, ErrTooLarge
	}
	if limits.MaxEntryBytes == 0 {
		limits.MaxEntryBytes = 50 * 1024 * 1024
	}
	if limits.MaxTotalBytes == 0 {
		limits.MaxTotalBytes = 500 * 1024 * 1024
	}
	f, err := r.dir.Open(name)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrPath
	}
	if info.Size() > r.options.MaxFileBytes {
		return nil, ErrTooLarge
	}
	reader, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, err
	}
	if len(reader.File) > limits.MaxEntries {
		return nil, ErrTooLarge
	}
	entries := make(map[string]*zip.File, len(reader.File))
	var total uint64
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(entry.Name, "/")
		if err := ValidatePath(name); err != nil {
			return nil, err
		}
		if entry.Mode()&os.ModeSymlink != 0 || (!entry.FileInfo().IsDir() && !entry.Mode().IsRegular()) {
			return nil, ErrPath
		}
		if _, duplicate := entries[name]; duplicate {
			return nil, ErrConflict
		}
		if entry.UncompressedSize64 > limits.MaxEntryBytes || entry.UncompressedSize64 > limits.MaxTotalBytes-total {
			return nil, ErrTooLarge
		}
		total += entry.UncompressedSize64
		entries[name] = entry
	}
	h := sha256.New()
	if _, err = io.Copy(h, contextReader{ctx, f}); err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return nil, ErrConflict
	}
	ok = true
	return &Archive{file: f, info: info, entries: entries, limits: limits, revision: hex.EncodeToString(h.Sum(nil))}, nil
}

// Revision identifies the observed archive bytes, not its file name.
func (a *Archive) Revision() string { return a.revision }

// ReadEntry reads only the requested entry, checks CRC and rejects modification.
func (a *Archive) ReadEntry(ctx context.Context, name string) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a.file == nil {
		return nil, ErrClosed
	}
	if err := ValidatePath(name); err != nil {
		return nil, err
	}
	entry, ok := a.entries[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	if entry.FileInfo().IsDir() {
		return nil, ErrPath
	}
	check := func() error {
		now, err := a.file.Stat()
		if err != nil {
			return err
		}
		if now.Size() != a.info.Size() || !now.ModTime().Equal(a.info.ModTime()) {
			return ErrConflict
		}
		return nil
	}
	if err := check(); err != nil {
		return nil, err
	}
	r, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	limit := int64(entry.UncompressedSize64)
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, r}, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != limit {
		return nil, ErrConflict
	}
	if err := check(); err != nil {
		return nil, err
	}
	return data, nil
}

// Close releases the archive; it is safe to call more than once.
func (a *Archive) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == nil {
		return nil
	}
	err := a.file.Close()
	a.file = nil
	return err
}
