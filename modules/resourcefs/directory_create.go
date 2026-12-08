package resourcefs

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

func directoryReceiptName(proof string) (string, error) {
	if len(proof) != 32 {
		return "", ErrPath
	}
	raw, err := hex.DecodeString(proof)
	if err != nil || hex.EncodeToString(raw) != proof {
		return "", ErrPath
	}
	return ".resourcefs-" + proof + ".directory", nil
}

// CreateDirectoryWithReceipt resumes only a directory carrying the proof of
// the caller's persisted intent. Direct creation remains exclusive.
func (r *Root) CreateDirectoryWithReceipt(ctx context.Context, name, proof string) (Entry, error) {
	marker, err := directoryReceiptName(proof)
	if err != nil {
		return Entry{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dir == nil {
		return Entry{}, ErrClosed
	}
	if err := ValidatePath(name); err != nil {
		return Entry{}, err
	}
	if !r.options.Writable || (r.options.WriteAllowed != nil && !r.options.WriteAllowed(name)) {
		return Entry{}, ErrReadOnly
	}
	if err := r.requireDirectory(ctx, parentOf(name)); err != nil {
		return Entry{}, err
	}
	if err := r.check(name, false); err != nil {
		return Entry{}, err
	}
	info, err := r.dir.Lstat(name)
	if err == nil {
		if !info.IsDir() {
			return Entry{}, ErrConflict
		}
		if err := r.verifyDirectoryReceipt(name, marker, proof); err != nil {
			return Entry{}, err
		}
		return entryOf(name, info), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Entry{}, err
	}
	if err := r.dir.Mkdir(name, 0755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return Entry{}, ErrConflict
		}
		return Entry{}, err
	}
	info, err = r.dir.Lstat(name)
	if err != nil || isLink(info) || !info.IsDir() {
		return Entry{}, errors.Join(ErrConflict, err)
	}
	created, err := r.dir.OpenRoot(name)
	if err != nil {
		return Entry{}, err
	}
	defer created.Close()
	captured, err := created.Stat(".")
	if err != nil || !os.SameFile(info, captured) {
		return Entry{}, errors.Join(ErrConflict, err)
	}
	file, err := created.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Entry{}, err
	}
	_, err = io.WriteString(file, proof)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		_ = created.Remove(marker)
		return Entry{}, err
	}
	return entryOf(name, info), nil
}

func (r *Root) verifyDirectoryReceipt(name, marker, proof string) error {
	markerPath := name + "/" + marker
	info, err := r.dir.Lstat(markerPath)
	if errors.Is(err, os.ErrNotExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if isLink(info) || !info.Mode().IsRegular() || info.Size() != int64(len(proof)) {
		return ErrConflict
	}
	file, err := r.dir.Open(markerPath)
	if err != nil {
		return err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, int64(len(proof)+1)))
	if err != nil {
		return err
	}
	if string(body) != proof {
		return ErrConflict
	}
	return nil
}

// RemoveDirectoryReceipt is called only after the host has durably recorded
// completion. A lost cleanup can safely leave the internal marker hidden.
func (r *Root) RemoveDirectoryReceipt(name, proof string) error {
	marker, err := directoryReceiptName(proof)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.check(name, false); err != nil {
		return err
	}
	if err := r.verifyDirectoryReceipt(name, marker, proof); err != nil {
		return err
	}
	return r.dir.Remove(name + "/" + marker)
}
