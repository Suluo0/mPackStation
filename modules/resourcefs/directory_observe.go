package resourcefs

import (
	"context"
	"errors"
	"os"
)

var ErrDirectoryObservationTooLarge = errors.New("directory observation exceeds the scan budget")
var ErrDirectoryObservationChanged = errors.New("directory changed while it was being observed")

// ObserveDirectory obtains one bounded, sorted metadata snapshot of an
// authorized directory. The host can retain it briefly to resume pagination.
func (r *Root) ObserveDirectory(ctx context.Context, parent string, maxEntries, maxBytes int) ([]Entry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if maxEntries <= 0 || maxBytes <= 0 {
		return nil, ErrPath
	}
	if err := r.check(parent, true); err != nil {
		return nil, err
	}
	if err := r.requireDirectory(ctx, parent); err != nil {
		return nil, err
	}
	dir, err := r.dir.Open(parent)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	before, err := dir.Stat()
	if err != nil {
		return nil, err
	}
	out, err := r.readDirectoryEntries(ctx, dir, parent, maxEntries, maxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrDirectoryObservationChanged
	}
	if err != nil {
		return nil, err
	}
	after, err := r.dir.Lstat(parent)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrDirectoryObservationChanged
	}
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		return nil, ErrDirectoryObservationChanged
	}
	for i := 1; i < len(out); i++ {
		if out[i-1].Name == out[i].Name {
			return nil, ErrDirectoryObservationChanged
		}
	}
	return out, nil
}
