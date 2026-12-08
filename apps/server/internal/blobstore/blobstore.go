// Package blobstore owns durable file writes and temporary objects.
package blobstore

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"mpackstation/internal/platform"
)

// sha1HexPattern is the only content address shape this store addresses files with. It is
// checked before a digest becomes a path so a value read back from a database cannot carry
// separators that walk out of the root.
var sha1HexPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Store is a content-addressed local filesystem store.
type Store struct {
	root, temp string
	policy     platform.PathPolicy
}

// New creates a store rooted at root, with a private temporary directory.
func New(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("blob root is empty")
	}
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o755); err != nil {
		return nil, fmt.Errorf("create blob root: %w", err)
	}
	return &Store{root: root, temp: filepath.Join(root, "tmp"), policy: platform.PathPolicy{Root: root}}, nil
}

// Location is where this store keeps one digest, relative to its root and
// slash-separated so a caller can record it verbatim in a database. Put writes this
// path and Open reads it back; taking it to the filesystem needs filepath.FromSlash.
func (s *Store) Location(digest string) (string, error) {
	if !sha1HexPattern.MatchString(digest) {
		return "", errors.New("invalid sha1 digest")
	}
	return "blobs/" + digest[:2] + "/" + digest, nil
}

// resolve turns a content address into the absolute path this store uses for it.
func (s *Store) resolve(digest string) (string, error) {
	rel, err := s.Location(digest)
	if err != nil {
		return "", err
	}
	return s.policy.Resolve(filepath.FromSlash(rel))
}

// Put writes data atomically and returns its SHA-1 content address.
func (s *Store) Put(r io.Reader) (string, int64, error) {
	f, err := os.CreateTemp(s.temp, "blob-")
	if err != nil {
		return "", 0, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	h := sha1.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if err != nil {
		f.Close()
		return "", 0, err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return "", 0, err
	}
	if err = f.Close(); err != nil {
		return "", 0, err
	}
	digest := hex.EncodeToString(h.Sum(nil))
	dest, err := s.resolve(digest)
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", 0, err
	}
	if _, err := os.Stat(dest); err == nil {
		return digest, n, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", 0, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		if _, statErr := os.Stat(dest); statErr == nil {
			return digest, n, nil
		}
		return "", 0, err
	}
	return digest, n, nil
}

// PutBytes reuses a complete verified blob without opening or syncing a
// temporary file. It is intended for callers that already hold bounded data.
func (s *Store) PutBytes(data []byte) (string, error) {
	sum := sha1.Sum(data)
	digest := hex.EncodeToString(sum[:])
	file, err := s.Open(digest)
	if errors.Is(err, os.ErrNotExist) {
		if _, _, err := s.Put(bytes.NewReader(data)); err != nil {
			return "", err
		}
		file, err = s.Open(digest)
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	existing, err := io.ReadAll(io.LimitReader(file, int64(len(data))+1))
	if err != nil {
		return "", err
	}
	if !bytes.Equal(data, existing) {
		return "", errors.New("stored blob does not match content address " + digest)
	}
	return digest, nil
}

// Open opens an addressed blob for reading.
func (s *Store) Open(digest string) (*os.File, error) {
	p, err := s.resolve(digest)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

// Remove deletes a blob after the caller has completed reference checks.
func (s *Store) Remove(digest string) error {
	p, err := s.resolve(digest)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
