package blobstore

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var ownedCachePath = regexp.MustCompile(`^(blobs/icons/[0-9a-f]{64}|blobs/[0-9a-f]{2}/[0-9a-f]{40}|provider-cache/(modrinth|curseforge)/[0-9a-f]{64})$`)

// OpenCacheDirectory returns a rooted handle for an exact managed address.
// A database path alone cannot authorize following a symlink or junction.
func (s *Store) OpenCacheDirectory(path string) (*os.Root, error) {
	if !ownedCachePath.MatchString(path) {
		return nil, errors.New("unmanaged cache address")
	}
	if strings.HasPrefix(path, "blobs/") && !strings.HasPrefix(path, IconPackPrefix) {
		canonical, err := s.Location(filepath.Base(path))
		if err != nil || canonical != path {
			return nil, errors.New("noncanonical blob address")
		}
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(path, "/")[:2] {
		info, err := root.Lstat(part)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			root.Close()
			if err != nil {
				return nil, err
			}
			return nil, errors.New("unsafe cache directory")
		}
		child, err := root.OpenRoot(part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}
