package resourcefs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sort"
	"strings"
)

// Page bounds for a single directory level. An out-of-range page is refused the same
// way Project.Query refuses one: the package reports "this request will not be acted
// on" with ErrPath, so adding a second error class for the same mistake would split
// one refusal across two sentinels.
const (
	defaultDirectoryPageLimit = 200
	maxDirectoryPageLimit     = 500
)

// DirectoryPage is one bounded window over a single directory level. Entries keeps the
// same stable name order as List, and NextCursor is the last name in the page: it is
// empty exactly when the level is exhausted, so a caller pages by passing the cursor
// back until it gets none.
//
// Total is how many entries the level holds, taken from the same one-pass scan that
// produced the window, so it is a size the caller can plan against without a second
// read. It differs from Query's optional *int total on purpose: a directory level is
// always counted here because it is always scanned whole.
type DirectoryPage struct {
	Parent     string
	Entries    []Entry
	NextCursor string
	Total      int
}

// requireDirectory is the rule the directory APIs use for a directory the caller named:
// it must already exist as a real directory under this root. A missing parent, a file,
// and a symlink all become ErrPath rather than the platform's own errno text, because
// "no such directory" and "not a directory" are the same answer for a caller — and the
// two machines would otherwise report it in two different words.
//
// A prepared move deliberately does not use this: ApplyRename has to tell a vanished
// destination directory apart from an unusable one, since only the first can make an
// intent unperformable rather than merely wrong.
func (r *Root) requireDirectory(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if name == "." {
		// OpenRoot only accepts an existing directory, so the authorized root is one.
		return nil
	}
	info, err := r.dir.Lstat(name)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrPath
		}
		return err
	}
	if isLink(info) || !info.IsDir() {
		return ErrPath
	}
	return nil
}

// CreateDirectory makes exactly one directory beneath an existing parent.
//
// It is not a resource grouping and it is not recursive: a path with a missing
// intermediate is refused, so one call always has one effect the caller can name. An
// existing entry at that path — file or directory — is ErrConflict rather than a silent
// "already done", because a caller that asked for a directory where content already
// lives has a decision to make, not a success to be handed.
//
// Nothing is journaled. An empty directory carries no bytes to recover and no content
// revision to expect, so a durable intent could only claim work this call has already
// finished; the created directory is instead what the next List reports.
func (r *Root) CreateDirectory(ctx context.Context, name string) (Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dir == nil {
		return Entry{}, ErrClosed
	}
	if err := ValidatePath(name); err != nil {
		return Entry{}, err
	}
	// The write policy comes before the parent's absence: "you may not create here" is
	// the caller's fact, while a missing parent would describe a retryable path.
	if !r.options.Writable || (r.options.WriteAllowed != nil && !r.options.WriteAllowed(name)) {
		return Entry{}, ErrReadOnly
	}
	if err := r.requireDirectory(ctx, parentOf(name)); err != nil {
		return Entry{}, err
	}
	// Every prefix is re-checked for a symlink, including ones the parent itself is
	// not: only the immediate parent has been observed so far.
	if err := r.check(name, false); err != nil {
		return Entry{}, err
	}
	info, err := r.dir.Lstat(name)
	if err == nil {
		if isLink(info) {
			return Entry{}, ErrPath
		}
		return Entry{}, ErrConflict
	} else if !os.IsNotExist(err) {
		return Entry{}, err
	}
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if err := r.dir.Mkdir(name, 0o755); err != nil {
		// Only an external writer can have made this path in between, and it is the
		// same refusal the caller would have got from the check above.
		if errors.Is(err, fs.ErrExist) {
			return Entry{}, ErrConflict
		}
		return Entry{}, err
	}
	info, err = r.dir.Lstat(name)
	if err != nil {
		return Entry{}, err
	}
	return entryOf(name, info), nil
}

// ListDirectory reads one bounded page of one directory level. It never descends, never
// reads a file body, and never reports a name the project cannot address — staged
// recovery bytes stay hidden exactly as List hides them.
//
// limit bounds the response. A page of 0 uses the default; a page over
// maxDirectoryPageLimit is refused. The level itself is still scanned in one pass,
// because os.Root offers no seekable directory cursor: what paging buys here is that a
// caller never receives a whole level at once, not that a huge level is cheap to read.
func (r *Root) ListDirectory(ctx context.Context, parent, cursor string, limit int) (DirectoryPage, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if limit == 0 {
		limit = defaultDirectoryPageLimit
	}
	if limit < 1 || limit > maxDirectoryPageLimit {
		return DirectoryPage{}, ErrPath
	}
	if err := r.check(parent, true); err != nil {
		return DirectoryPage{}, err
	}
	// A cursor names one entry within this level, so it can never be a path.
	if cursor != "" {
		if strings.ContainsRune(cursor, '/') || ValidatePath(cursor) != nil {
			return DirectoryPage{}, ErrPath
		}
	}
	if err := r.requireDirectory(ctx, parent); err != nil {
		return DirectoryPage{}, err
	}
	entries, err := r.listLevel(ctx, parent)
	if err != nil {
		return DirectoryPage{}, err
	}
	// Entries are sorted by name, so the first name strictly after the cursor is where
	// this page starts; a cursor no longer in the level just resumes past it.
	at := 0
	if cursor != "" {
		at = sort.Search(len(entries), func(i int) bool { return entries[i].Name > cursor })
	}
	page := DirectoryPage{Parent: parent, Total: len(entries)}
	if rest := entries[at:]; len(rest) > limit {
		page.Entries = append([]Entry(nil), rest[:limit]...)
		page.NextCursor = page.Entries[limit-1].Name
	} else {
		// Copied so the page cannot keep the whole level's backing array alive.
		page.Entries = append([]Entry(nil), rest...)
	}
	return page, nil
}

// CreateDirectory makes one real directory under the project's authorized root. It
// starts no scan, records no journal intent, and publishes nothing: a directory becomes
// visible to the host through the listings that follow it.
func (p *Project) CreateDirectory(ctx context.Context, name string) (Entry, error) {
	if p.closed.Load() {
		return Entry{}, ErrClosed
	}
	return p.files.CreateDirectory(ctx, name)
}

// ListDirectory reads one bounded page of one level of the project's real files. Like
// List it never parses, indexes, or reads a body; unlike List it hands back at most
// limit entries and a cursor, so a wide level is never delivered whole.
func (p *Project) ListDirectory(ctx context.Context, parent, cursor string, limit int) (DirectoryPage, error) {
	if p.closed.Load() {
		return DirectoryPage{}, ErrClosed
	}
	return p.files.ListDirectory(ctx, parent, cursor, limit)
}
