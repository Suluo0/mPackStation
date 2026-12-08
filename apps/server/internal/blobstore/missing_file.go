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
	"strings"
)

// ErrExistingFile means the destination exists with different bytes. Recovery
// never replaces it, including when another writer wins the publication race.
var ErrExistingFile = errors.New("existing file differs from recovered input")

// PublishMissingFile atomically installs verified bytes in an existing directory.
// A directory handle prevents symlink/path races; hard-link publication creates
// the destination only if absent. Filesystems without hard links fail safely.
func PublishMissingFile(ctx context.Context, directory, name string, data []byte) (bool, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) || len(data) == 0 || len(data) > 200<<20 {
		return false, errors.New("invalid recovered file")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return false, err
	}
	defer root.Close()
	if _, err := root.Lstat(name); err == nil {
		return false, verifyExistingFile(ctx, root, name, data)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return false, err
	}
	temporary := ".mpack-recover-" + hex.EncodeToString(nonce[:]) + ".tmp"
	f, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false, err
	}
	defer root.Remove(temporary)
	if _, err = io.Copy(f, bytes.NewReader(data)); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return false, fmt.Errorf("prepare recovered file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := root.Link(temporary, name); err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, verifyExistingFile(ctx, root, name, data)
		}
		return false, fmt.Errorf("publish recovered file: %w", err)
	}
	return true, nil
}

func verifyExistingFile(ctx context.Context, root *os.Root, name string, data []byte) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
		return ErrExistingFile
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	var buffer [64 * 1024]byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := f.Read(buffer[:])
		if n > 0 {
			_, _ = h.Write(buffer[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	expected := sha256.Sum256(data)
	if !bytes.Equal(h.Sum(nil), expected[:]) {
		return ErrExistingFile
	}
	return nil
}
