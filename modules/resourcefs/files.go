package resourcefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// File identifies an observed immutable content version at a mutable path.
type File struct {
	Path       string
	Revision   string
	Size       int64
	ModifiedAt time.Time
	Mode       os.FileMode
}

// Entry is directory metadata; listing never reads file bodies.
type Entry struct {
	Name, Path string
	Directory  bool
	Size       int64
	ModifiedAt time.Time
}

// StatEntry observes one confined regular file or directory without listing siblings.
func (r *Root) StatEntry(ctx context.Context, name string) (Entry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if err := r.check(name, false); err != nil {
		return Entry{}, err
	}
	info, err := r.dir.Lstat(name)
	if err != nil {
		return Entry{}, err
	}
	if isLink(info) || (!info.IsDir() && !info.Mode().IsRegular()) {
		return Entry{}, ErrPath
	}
	parts := strings.Split(name, "/")
	return Entry{Name: parts[len(parts)-1], Path: name, Directory: info.IsDir(), Size: info.Size(), ModifiedAt: info.ModTime()}, nil
}

// Options bounds a root's access. Writable access is opt-in.
type Options struct {
	Writable     bool
	MaxFileBytes int64
	// WriteAllowed optionally narrows the writable root. It must be a fast,
	// deterministic policy over a validated relative path, without disk I/O.
	WriteAllowed func(string) bool
}

// Root owns an OS-rooted handle. Internal operations are serialized; rooted OS
// access also confines a concurrent external symlink change beneath this root.
type Root struct {
	mu      sync.RWMutex
	dir     *os.Root
	options Options
}

// OpenRoot opens an existing, explicitly authorized project directory.
func OpenRoot(directory string, options Options) (*Root, error) {
	if options.MaxFileBytes < 0 || options.MaxFileBytes == math.MaxInt64 {
		return nil, ErrTooLarge
	}
	if options.MaxFileBytes == 0 {
		options.MaxFileBytes = 200 * 1024 * 1024
	}
	dir, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	return &Root{dir: dir, options: options}, nil
}

// Close releases the handle and rejects subsequent operations.
func (r *Root) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dir == nil {
		return nil
	}
	err := r.dir.Close()
	r.dir = nil
	return err
}

func (r *Root) check(name string, allowRoot bool) error {
	if r.dir == nil {
		return ErrClosed
	}
	if name == "." && allowRoot {
		return nil
	}
	if err := ValidatePath(name); err != nil {
		return err
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := r.dir.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if isLink(info) {
			return ErrPath
		}
	}
	return nil
}

// List reads one directory level and returns a stable name order.
func (r *Root) List(ctx context.Context, parent string) ([]Entry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.listLevel(ctx, parent)
}

// listLevel reads one level under the caller's held lock. List returns the whole level;
// ListDirectory windows it. Keeping one reader is deliberate: a page must not disagree
// with a listing about which names a project can address.
func (r *Root) listLevel(ctx context.Context, parent string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := r.check(parent, true); err != nil {
		return nil, err
	}
	dir, err := r.dir.Open(parent)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return r.readDirectoryEntries(ctx, dir, parent, 0, 0)
}

func (r *Root) readDirectoryEntries(ctx context.Context, dir *os.File, parent string, maxEntries, maxBytes int) ([]Entry, error) {
	out := make([]Entry, 0, 256)
	bytes := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entries, err := dir.ReadDir(256)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if strings.Contains(entry.Name(), ".resourcefs-") {
				continue
			}
			name := entry.Name()
			if parent != "." {
				name = parent + "/" + name
			}
			bytes += len(name) + len(entry.Name())
			if (maxEntries > 0 && len(out) >= maxEntries) || (maxBytes > 0 && bytes > maxBytes) {
				return nil, ErrDirectoryObservationTooLarge
			}
			if err := r.check(name, false); err != nil {
				return nil, err
			}
			info, err := entry.Info()
			if err != nil {
				return nil, err
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return nil, ErrPath
			}
			out = append(out, entryOf(name, info))
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// entryOf describes one observed path as a directory entry. A listing and a freshly
// created directory are reported through it, so the two cannot disagree about what the
// same name on disk means.
func entryOf(name string, info os.FileInfo) Entry {
	base := name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		base = name[i+1:]
	}
	return Entry{Name: base, Path: name, Directory: info.IsDir(), Size: info.Size(), ModifiedAt: info.ModTime()}
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(b)
}

func (r *Root) read(ctx context.Context, name string) (File, []byte, error) {
	return r.readLimit(ctx, name, r.options.MaxFileBytes)
}

func (r *Root) readLimit(ctx context.Context, name string, limit int64) (File, []byte, error) {
	if err := ctx.Err(); err != nil {
		return File{}, nil, err
	}
	if err := r.check(name, false); err != nil {
		return File{}, nil, err
	}
	f, err := r.dir.Open(name)
	if err != nil {
		return File{}, nil, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return File{}, nil, err
	}
	if !before.Mode().IsRegular() {
		return File{}, nil, ErrPath
	}
	if before.Size() > limit {
		return File{}, nil, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, f}, limit+1))
	if err != nil {
		return File{}, nil, err
	}
	if int64(len(data)) > limit {
		return File{}, nil, ErrTooLarge
	}
	after, err := f.Stat()
	if err != nil {
		return File{}, nil, err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || int64(len(data)) != before.Size() {
		return File{}, nil, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return File{}, nil, err
	}
	digest := sha256.Sum256(data)
	return File{Path: name, Revision: hex.EncodeToString(digest[:]), Size: int64(len(data)), ModifiedAt: after.ModTime(), Mode: after.Mode().Perm()}, data, nil
}

// Read verifies an optional expected content revision. Empty means any version.
func (r *Root) Read(ctx context.Context, name, expected string) (File, []byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, data, err := r.read(ctx, name)
	if err == nil && expected != "" && f.Revision != expected {
		return File{}, nil, ErrConflict
	}
	return f, data, err
}

// ReadBounded applies a caller's smaller body budget before allocating content.
func (r *Root) ReadBounded(ctx context.Context, name, expected string, limit int64) (File, []byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if limit <= 0 || limit == math.MaxInt64 {
		return File{}, nil, ErrTooLarge
	}
	limit = min(limit, r.options.MaxFileBytes)
	f, data, err := r.readLimit(ctx, name, limit)
	if err == nil && expected != "" && f.Revision != expected {
		return File{}, nil, ErrConflict
	}
	return f, data, err
}

// Inspect verifies a content version using a bounded streaming buffer. It never
// retains the body, so metadata-only jobs need not allocate an entire file.
func (r *Root) Inspect(ctx context.Context, name, expected string) (File, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, err := r.inspect(ctx, name)
	if err == nil && expected != "" && f.Revision != expected {
		return File{}, ErrConflict
	}
	return f, err
}

func (r *Root) inspect(ctx context.Context, name string) (File, error) {
	return r.inspectLimit(ctx, name, r.options.MaxFileBytes)
}

// InspectBounded hashes one file without retaining its body and with a caller's
// narrower budget. Growth during the read is checked against the same limit.
func (r *Root) InspectBounded(ctx context.Context, name, expected string, limit int64) (File, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if limit <= 0 || limit == math.MaxInt64 {
		return File{}, ErrTooLarge
	}
	f, err := r.inspectLimit(ctx, name, min(limit, r.options.MaxFileBytes))
	if err == nil && expected != "" && f.Revision != expected {
		return File{}, ErrConflict
	}
	return f, err
}

func (r *Root) inspectLimit(ctx context.Context, name string, limit int64) (File, error) {
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	if err := r.check(name, false); err != nil {
		return File{}, err
	}
	f, err := r.dir.Open(name)
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	if !before.Mode().IsRegular() {
		return File{}, ErrPath
	}
	if before.Size() > limit {
		return File{}, ErrTooLarge
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(contextReader{ctx, f}, limit+1))
	if err != nil {
		return File{}, err
	}
	if n > limit {
		return File{}, ErrTooLarge
	}
	after, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || n != before.Size() {
		return File{}, ErrConflict
	}
	named, err := r.dir.Lstat(name)
	if err != nil || isLink(named) || !os.SameFile(after, named) {
		return File{}, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	return File{Path: name, Revision: hex.EncodeToString(digest.Sum(nil)), Size: n, ModifiedAt: after.ModTime(), Mode: after.Mode().Perm()}, nil
}

// Revision hashes current content. Nonexistence is the empty revision.
func (r *Root) Revision(ctx context.Context, name string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.revision(ctx, name)
}
func (r *Root) revision(ctx context.Context, name string) (string, error) {
	f, err := r.inspect(ctx, name)
	if os.IsNotExist(err) {
		return "", nil
	}
	return f.Revision, err
}

// Mkdir creates one actual directory, not a resource grouping. It is the older single
// error surface of CreateDirectory, which also requires the parent to exist already and
// reports an occupied path as a conflict; keeping it a wrapper avoids a second, unchecked
// way to make a directory.
func (r *Root) Mkdir(ctx context.Context, name string) error {
	_, err := r.CreateDirectory(ctx, name)
	return err
}

func validRevision(v string) bool {
	if v == "" {
		return true
	}
	if len(v) != 64 {
		return false
	}
	raw, err := hex.DecodeString(v)
	return err == nil && len(raw) == 32 && strings.ToLower(v) == v
}
