package blobstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	IconPackPrefix   = "blobs/icons/"
	MaxIconPackBytes = 16 << 20
	iconPackTemp     = "icon-pack-"
)

var iconPackHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var iconPackStageName = regexp.MustCompile(`^icon-pack-[A-Z2-7]{26}$`)
var ErrInvalidIconPack = errors.New("invalid icon pack extent")

// PutIconPack syncs all bytes before making a new immutable, content-addressed
// pack visible. An existing pack is verified before it is reused.
func (s *Store) PutIconPack(ctx context.Context, data []byte) (string, bool, error) {
	if len(data) == 0 || len(data) > MaxIconPackBytes {
		return "", false, ErrInvalidIconPack
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	digest := sha256.Sum256(data)
	location := IconPackPrefix + hex.EncodeToString(digest[:])
	dest := filepath.FromSlash(location)
	exists, err := verifyIconPack(root, dest, data)
	if err != nil || exists {
		return location, false, err
	}
	if err = root.MkdirAll(filepath.FromSlash(IconPackPrefix), 0755); err != nil {
		return "", false, err
	}
	temp := filepath.Join("tmp", iconPackTemp+rand.Text())
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", false, err
	}
	defer root.Remove(temp)
	_, writeErr := file.Write(data)
	var syncErr error
	if writeErr == nil {
		syncErr = file.Sync()
	}
	if err := errors.Join(writeErr, syncErr, file.Close(), ctx.Err()); err != nil {
		return "", false, err
	}
	if err = root.Rename(temp, dest); err != nil {
		if exists, verifyErr := verifyIconPack(root, dest, data); verifyErr == nil && exists {
			return location, false, nil
		}
		return "", false, err
	}
	return location, true, nil
}

func verifyIconPack(root *os.Root, relative string, expected []byte) (bool, error) {
	info, err := root.Lstat(relative)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
		return false, ErrInvalidIconPack
	}
	file, err := root.Open(relative)
	if err != nil {
		return false, err
	}
	defer file.Close()
	var buffer [32 << 10]byte
	for len(expected) > 0 {
		read := buffer[:min(len(buffer), len(expected))]
		if _, err := io.ReadFull(file, read); err != nil {
			return false, err
		}
		if !bytes.Equal(read, expected[:len(read)]) {
			return false, ErrInvalidIconPack
		}
		expected = expected[len(read):]
	}
	return true, nil
}

// ReadIconPackExtent reads exactly one published extent. Callers validate the
// individual file's published digest; reading one icon never hashes the pack.
func (s *Store) ReadIconPackExtent(location string, size int64) ([]byte, error) {
	suffix, ok := strings.CutPrefix(location, IconPackPrefix)
	digest, rawOffset, separated := strings.Cut(suffix, "/")
	offset, err := strconv.ParseInt(rawOffset, 10, 64)
	if !ok || !separated || !iconPackHash.MatchString(digest) || err != nil || strconv.FormatInt(offset, 10) != rawOffset ||
		offset < 0 || size <= 0 || size > MaxIconPackBytes || offset > MaxIconPackBytes-size {
		return nil, ErrInvalidIconPack
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.FromSlash(IconPackPrefix + digest)
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxIconPackBytes || info.Size() < offset+size {
		return nil, ErrInvalidIconPack
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data := make([]byte, int(size))
	if _, err := file.ReadAt(data, offset); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidIconPack, err)
	}
	return data, nil
}

// PruneIconPackStages removes only abandoned, private staging files left by
// interrupted writes. A published pack lives outside this directory.
func (s *Store) PruneIconPackStages(ctx context.Context, cutoff time.Time, limit int) (int, error) {
	if limit <= 0 {
		return 0, ErrInvalidIconPack
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dir, err := root.Open("tmp")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	count := 0
	for count < limit {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		entries, err := dir.ReadDir(256)
		if err != nil && !errors.Is(err, io.EOF) {
			return count, err
		}
		for _, entry := range entries {
			if !iconPackStageName.MatchString(entry.Name()) {
				continue
			}
			info, infoErr := entry.Info()
			if errors.Is(infoErr, os.ErrNotExist) {
				continue
			}
			if infoErr != nil {
				return count, infoErr
			}
			if info.Mode().IsRegular() && !info.ModTime().After(cutoff) {
				if err := root.Remove(filepath.Join("tmp", entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
					return count, err
				}
				count++
				if count == limit {
					break
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	return count, nil
}
