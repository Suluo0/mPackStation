package resourcefs

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"runtime"
	"strings"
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
	parentName := parentOf(name)
	expected, err := r.dir.Lstat(parentName)
	if err != nil {
		return Entry{}, err
	}
	parent, err := r.dir.OpenRoot(parentName)
	if err != nil {
		return Entry{}, err
	}
	defer parent.Close()
	pinned, err := parent.Open(".")
	if err != nil {
		return Entry{}, err
	}
	defer pinned.Close()
	captured, err := pinned.Stat()
	if err != nil || isLink(expected) || !os.SameFile(expected, captured) {
		return Entry{}, errors.Join(ErrConflict, err)
	}
	target := path.Base(name)
	if info, err := parent.Lstat(target); err == nil {
		if isLink(info) || !info.IsDir() {
			return Entry{}, ErrConflict
		}
		if err := verifyDirectoryReceipt(parent, target, marker, proof); err != nil {
			return Entry{}, err
		}
		if err := syncDirectory(pinned); err != nil {
			return Entry{}, err
		}
		return entryOf(name, info), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Entry{}, err
	}

	stage := marker + "-stage"
	if err := prepareDirectoryStage(parent, stage, marker, proof); err != nil {
		return Entry{}, err
	}
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if err := renameDirectoryNoReplace(pinned, stage, target); err != nil {
		if errors.Is(err, os.ErrExist) {
			return Entry{}, ErrConflict
		}
		// Some filesystems report access denied when the target is a directory.
		if _, statErr := parent.Lstat(target); statErr == nil {
			return Entry{}, ErrConflict
		}
		return Entry{}, err
	}
	if err := syncDirectory(pinned); err != nil {
		return Entry{}, err
	}
	info, err := parent.Lstat(target)
	if err != nil || isLink(info) || !info.IsDir() {
		return Entry{}, errors.Join(ErrConflict, err)
	}
	if err := verifyDirectoryReceipt(parent, target, marker, proof); err != nil {
		return Entry{}, err
	}
	// A detached or replaced parent must never be acknowledged as the requested path.
	current, err := r.dir.Lstat(parentName)
	if err != nil || isLink(current) || !os.SameFile(captured, current) {
		return Entry{}, errors.Join(ErrConflict, err)
	}
	return entryOf(name, info), nil
}

func prepareDirectoryStage(parent *os.Root, stage, marker, proof string) error {
	if err := parent.Mkdir(stage, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := parent.Lstat(stage)
	if err != nil || isLink(info) || !info.IsDir() {
		return errors.Join(ErrConflict, err)
	}
	staged, err := parent.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer staged.Close()
	dir, err := staged.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	captured, err := dir.Stat()
	if err != nil || !os.SameFile(info, captured) {
		return errors.Join(ErrConflict, err)
	}
	entries, err := dir.ReadDir(2)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(entries) > 1 || (len(entries) == 1 && entries[0].Name() != marker) {
		return ErrConflict
	}
	if len(entries) == 1 {
		markerInfo, err := entries[0].Info()
		if err != nil || isLink(markerInfo) || !markerInfo.Mode().IsRegular() || markerInfo.Size() > int64(len(proof)) {
			return errors.Join(ErrConflict, err)
		}
		file, err := staged.Open(marker)
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(file, int64(len(proof)+1)))
		if err := errors.Join(readErr, file.Close()); err != nil {
			return err
		}
		if !strings.HasPrefix(proof, string(body)) {
			return ErrConflict
		}
		if string(body) == proof {
			return syncDirectory(dir)
		}
		// Only this intent's private staging entry can contain an incomplete receipt.
		if err := staged.Remove(marker); err != nil {
			return err
		}
	}
	file, err := staged.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(file, proof)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func syncDirectory(directory *os.File) error {
	// Windows does not support FlushFileBuffers on directory handles.
	if runtime.GOOS == "windows" {
		return nil
	}
	return directory.Sync()
}

func verifyDirectoryReceipt(root *os.Root, name, marker, proof string) error {
	markerPath := name + "/" + marker
	info, err := root.Lstat(markerPath)
	if errors.Is(err, os.ErrNotExist) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if isLink(info) || !info.Mode().IsRegular() || info.Size() != int64(len(proof)) {
		return ErrConflict
	}
	file, err := root.Open(markerPath)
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
	if err := verifyDirectoryReceipt(r.dir, name, marker, proof); err != nil {
		return err
	}
	return r.dir.Remove(name + "/" + marker)
}
