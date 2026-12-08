package resourcefs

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
	"path"
	"strings"
)

// WriteOperation is a serializable prepared mutation. Internal paths must be
// persisted by the host before ApplyWrite. Recovery never blindly overwrites.
type WriteOperation struct {
	ID, Path, Before, After, Temp, Backup string
	Size                                  int64
	Mode                                  uint32
}

func operationFingerprint(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
func randomSuffix() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

func (r *Root) writeTemp(ctx context.Context, name string, data []byte) error {
	f, err := r.dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, contextReader{ctx, bytes.NewReader(data)})
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = r.dir.Remove(name)
	}
	return err
}

// PrepareWrite stages new bytes and an independent copy of old bytes. It does
// not change the target. Empty expected means the target must not exist.
func (r *Root) PrepareWrite(ctx context.Context, id, name, expected string, data []byte) (WriteOperation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == "" || len(id) > 128 || !validRevision(expected) {
		return WriteOperation{}, ErrPath
	}
	if err := ctx.Err(); err != nil {
		return WriteOperation{}, err
	}
	if err := r.check(name, false); err != nil {
		return WriteOperation{}, err
	}
	if !r.options.Writable || (r.options.WriteAllowed != nil && !r.options.WriteAllowed(name)) {
		return WriteOperation{}, ErrReadOnly
	}
	if int64(len(data)) > r.options.MaxFileBytes {
		return WriteOperation{}, ErrTooLarge
	}
	var old []byte
	before, old, err := r.read(ctx, name)
	if os.IsNotExist(err) {
		err = nil
		before = File{}
	}
	if err != nil {
		return WriteOperation{}, err
	}
	if before.Revision != expected {
		return WriteOperation{}, ErrConflict
	}
	suffix, err := randomSuffix()
	if err != nil {
		return WriteOperation{}, err
	}
	base := path.Join(path.Dir(name), "."+path.Base(name)+".resourcefs-"+suffix)
	mode := before.Mode.Perm()
	if expected == "" {
		mode = 0o644
	}
	op := WriteOperation{ID: id, Path: name, Before: expected, After: operationFingerprint(data), Temp: base + ".tmp", Size: int64(len(data)), Mode: uint32(mode)}
	if err = r.writeTemp(ctx, op.Temp, data); err != nil {
		return WriteOperation{}, err
	}
	if expected != "" {
		op.Backup = base + ".bak"
		if err = r.writeTemp(ctx, op.Backup, old); err != nil {
			_ = r.dir.Remove(op.Temp)
			return WriteOperation{}, err
		}
	}
	return op, nil
}

func (r *Root) validateOperation(op WriteOperation) error {
	if err := r.check(op.Path, false); err != nil {
		return err
	}
	if op.Size > r.options.MaxFileBytes {
		return ErrTooLarge
	}
	return ValidateWriteOperation(op)
}

// ValidateWriteOperation checks a durable intent without accessing the disk.
// Root.ApplyWrite additionally confines access and validates staged bytes.
func ValidateWriteOperation(op WriteOperation) error {
	if err := ValidatePath(op.Path); err != nil {
		return err
	}
	if op.ID == "" || len(op.ID) > 128 || !validRevision(op.Before) || op.After == "" || !validRevision(op.After) || op.Size < 0 || op.Mode > 0o777 {
		return ErrPath
	}
	prefix := "." + path.Base(op.Path) + ".resourcefs-"
	validInternal := func(name, suffix string) bool {
		base := path.Base(name)
		token := strings.TrimSuffix(strings.TrimPrefix(base, prefix), suffix)
		_, err := hex.DecodeString(token)
		return path.Dir(name) == path.Dir(op.Path) && strings.HasPrefix(base, prefix) && strings.HasSuffix(base, suffix) && len(token) == 32 && err == nil
	}
	if !validInternal(op.Temp, ".tmp") || (op.Before != "" && (!validInternal(op.Backup, ".bak") || strings.TrimSuffix(op.Temp, ".tmp") != strings.TrimSuffix(op.Backup, ".bak"))) || (op.Before == "" && op.Backup != "") {
		return ErrPath
	}
	return nil
}

// ApplyWrite applies only a journaled operation whose old content still matches.
// The host must complete its journal before calling FinishWrite.
func (r *Root) ApplyWrite(ctx context.Context, op WriteOperation) (File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	if err := r.validateOperation(op); err != nil {
		return File{}, err
	}
	if !r.options.Writable || (r.options.WriteAllowed != nil && !r.options.WriteAllowed(op.Path)) {
		return File{}, ErrReadOnly
	}
	current, _, err := r.read(ctx, op.Path)
	if os.IsNotExist(err) {
		current = File{}
		err = nil
	}
	if err != nil {
		return File{}, err
	}
	if current.Revision == op.After {
		if current.Size != op.Size {
			return File{}, ErrConflict
		}
		return current, nil
	}
	if current.Revision != op.Before {
		return File{}, ErrConflict
	}
	// Internal names are validated separately; opening remains OS-rooted.
	info, err := r.dir.Lstat(op.Temp)
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, ErrPath
	}
	f, err := r.dir.Open(op.Temp)
	if err != nil {
		return File{}, err
	}
	data, err := io.ReadAll(io.LimitReader(contextReader{ctx, f}, r.options.MaxFileBytes+1))
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return File{}, err
	}
	if int64(len(data)) != op.Size || operationFingerprint(data) != op.After {
		return File{}, ErrConflict
	}
	// Keep the immutable staged bytes until the durable journal is complete.
	// Renaming this copy means an external edit after replacement cannot destroy
	// the only copy of the user's intended new content.
	applyName := strings.TrimSuffix(op.Temp, ".tmp") + ".apply"
	if err = r.writeTemp(ctx, applyName, data); err != nil {
		if !os.IsExist(err) {
			return File{}, err
		}
		info, statErr := r.dir.Lstat(applyName)
		if statErr != nil {
			return File{}, statErr
		}
		if !info.Mode().IsRegular() {
			return File{}, ErrPath
		}
		copyFile, openErr := r.dir.Open(applyName)
		if openErr != nil {
			return File{}, openErr
		}
		copyBytes, readErr := io.ReadAll(io.LimitReader(contextReader{ctx, copyFile}, r.options.MaxFileBytes+1))
		closeErr := copyFile.Close()
		if readErr != nil {
			return File{}, readErr
		}
		if closeErr != nil {
			return File{}, closeErr
		}
		if int64(len(copyBytes)) != op.Size || operationFingerprint(copyBytes) != op.After {
			return File{}, ErrConflict
		}
	}
	if err = r.dir.Chmod(applyName, os.FileMode(op.Mode)); err != nil {
		return File{}, err
	}
	if err = ctx.Err(); err != nil {
		return File{}, err
	}
	latest, err := r.revision(ctx, op.Path)
	if err != nil {
		return File{}, err
	}
	if latest != op.Before {
		return File{}, ErrConflict
	}
	if err = r.dir.Rename(applyName, op.Path); err != nil {
		return File{}, fmt.Errorf("replace file: %w", err)
	}
	actual, _, err := r.read(ctx, op.Path)
	if err != nil {
		return File{}, err
	}
	if actual.Revision != op.After {
		return File{}, ErrConflict
	}
	return actual, nil
}

// RecoverWrite inspects bytes before retrying. Conflicting external content and
// recovery copies are retained for the host's conflict workflow.
func (r *Root) RecoverWrite(ctx context.Context, op WriteOperation) (File, error) {
	f, err := r.ApplyWrite(ctx, op)
	if errors.Is(err, ErrConflict) {
		return File{}, ErrRecoveryConflict
	}
	return f, err
}

// FinishWrite removes staged/recovery files only after the journal is complete.
func (r *Root) FinishWrite(op WriteOperation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validateOperation(op); err != nil {
		return err
	}
	for _, name := range []string{op.Temp, op.Backup, strings.TrimSuffix(op.Temp, ".tmp") + ".apply"} {
		if name == "" {
			continue
		}
		info, err := r.dir.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrConflict
		}
		if err := r.dir.Remove(name); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
