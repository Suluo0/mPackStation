package resourcefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// DeleteOperation is a serializable prepared removal of one existing regular file
// inside a single authorized root. Unlike a bare remove, it names the content version
// being deleted and the internal path holding its bytes, so recovery can tell "this
// file was deleted" apart from "some other file took its place" and apart from
// "nothing was ever staged here".
type DeleteOperation struct {
	ID, Path, Revision, Recovery string
	Size                         int64
}

// DeleteRecord is a persisted removal plus its completion acknowledgement.
type DeleteRecord struct {
	Operation DeleteOperation
	Complete  bool
}

// DeleteJournal is the optional durable intent log for removals. A host journal that
// does not implement it leaves Project.Delete returning ErrUnsupported instead of
// deleting a file it could not account for afterwards.
type DeleteJournal interface {
	Delete(context.Context, string, string) (DeleteRecord, bool, error)
	PrepareDelete(context.Context, string, DeleteOperation) error
	CompleteDelete(context.Context, string, DeleteOperation, File) error
	PendingDeletes(context.Context, string) ([]DeleteOperation, error)
}

// ValidateDeleteOperation checks a durable removal intent without accessing the disk.
// An intent that does not name the content it removes could not be told apart from an
// unrelated file that later appeared at the path, and an intent whose recovery name is
// not the internal shape this package stages would let a forged record delete arbitrary
// content.
func ValidateDeleteOperation(op DeleteOperation) error {
	if op.ID == "" || len(op.ID) > 128 || op.Size < 0 || op.Revision == "" || !validRevision(op.Revision) {
		return ErrPath
	}
	if err := ValidatePath(op.Path); err != nil {
		return err
	}
	prefix := "." + path.Base(op.Path) + ".resourcefs-"
	base := path.Base(op.Recovery)
	token := strings.TrimSuffix(strings.TrimPrefix(base, prefix), ".deleted")
	decoded, err := hex.DecodeString(token)
	if path.Dir(op.Recovery) != path.Dir(op.Path) || !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, ".deleted") || len(token) != 32 || err != nil || len(decoded) != 16 {
		return ErrPath
	}
	// The staged copy is the content the intent removes, so a recovery name that is a
	// different spelling of the path itself would make the removal and its copy the
	// same file on a case-insensitive filesystem.
	if strings.EqualFold(op.Recovery, op.Path) || path.Clean(op.Recovery) != op.Recovery {
		return ErrPath
	}
	return nil
}

// deleteAccess reports whether this root may remove the path at all. The policy is
// consulted for the single path a removal names, exactly as a write consults it.
func (r *Root) deleteAccess(name string) error {
	if r.dir == nil {
		return ErrClosed
	}
	if err := r.check(name, false); err != nil {
		return err
	}
	if !r.options.Writable || (r.options.WriteAllowed != nil && !r.options.WriteAllowed(name)) {
		return ErrReadOnly
	}
	return nil
}

// internalFacts hashes a staged internal copy without consulting path policy: internal
// names are validated by shape in ValidateDeleteOperation, and ValidatePath rejects them
// on purpose so they can never be addressed as project files.
func (r *Root) internalFacts(ctx context.Context, name string) (string, int64, error) {
	info, err := r.dir.Lstat(name)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, ErrPath
	}
	f, err := r.dir.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(contextReader{ctx, f}, r.options.MaxFileBytes+1))
	if err != nil {
		return "", 0, err
	}
	if n > r.options.MaxFileBytes {
		return "", 0, ErrTooLarge
	}
	return hex.EncodeToString(digest.Sum(nil)), n, nil
}

// PrepareDelete observes the file a removal would delete and reports the content
// version it holds. It changes nothing on disk: the staged recovery copy appears only
// when the removal is applied, so a prepared intent leaves the tree exactly as the
// caller described it.
func (r *Root) PrepareDelete(ctx context.Context, id, name, expected string) (DeleteOperation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == "" || len(id) > 128 || !validRevision(expected) {
		return DeleteOperation{}, ErrPath
	}
	if err := r.deleteAccess(name); err != nil {
		return DeleteOperation{}, err
	}
	source, err := r.inspect(ctx, name)
	if err != nil {
		// Absent and not-a-regular-file are the operating system's facts. A removal of a
		// directory stays refused rather than becoming an unbounded recursive delete.
		return DeleteOperation{}, err
	}
	if expected != "" && source.Revision != expected {
		return DeleteOperation{}, ErrConflict
	}
	suffix, err := randomSuffix()
	if err != nil {
		return DeleteOperation{}, err
	}
	op := DeleteOperation{ID: id, Path: name, Revision: source.Revision, Size: source.Size, Recovery: path.Join(path.Dir(name), "."+path.Base(name)+".resourcefs-"+suffix+".deleted")}
	if err = ValidateDeleteOperation(op); err != nil {
		return DeleteOperation{}, err
	}
	if _, err = r.dir.Lstat(op.Recovery); err == nil {
		// A fresh token cannot collide, and if it somehow did the removal would be
		// unprovable, so refuse before an intent exists rather than after.
		return DeleteOperation{}, ErrConflict
	} else if !os.IsNotExist(err) {
		return DeleteOperation{}, err
	}
	return op, nil
}

// ApplyDelete relocates a journaled file's bytes to the recovery name and reports the
// removed content. It completes an already-applied removal instead of failing, so a
// caller may retry after a lost acknowledgement.
func (r *Root) ApplyDelete(ctx context.Context, op DeleteOperation) (File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ValidateDeleteOperation(op); err != nil {
		return File{}, err
	}
	if err := r.deleteAccess(op.Path); err != nil {
		return File{}, err
	}
	source, sourceExists, err := r.observeFile(ctx, op.Path)
	if err != nil {
		return File{}, err
	}
	staged, stagedExists, err := r.observeInternal(ctx, op.Recovery)
	if err != nil {
		return File{}, err
	}
	switch {
	case sourceExists && stagedExists:
		// Either the path was restored from elsewhere or the removal was applied twice.
		// Both copies stay: choosing one would destroy content the intent never named.
		return File{}, ErrConflict
	case !sourceExists && !stagedExists:
		// The content the intent named is gone from both paths. Recovery must not invent
		// a completion for a removal whose bytes it can no longer verify.
		return File{}, ErrConflict
	case !sourceExists && stagedExists:
		if staged.Revision != op.Revision || staged.Size != op.Size {
			return File{}, ErrConflict
		}
		return File{Path: op.Path, Revision: op.Revision, Size: op.Size}, nil
	default:
		if source.Revision != op.Revision || source.Size != op.Size {
			return File{}, ErrConflict
		}
		if err = r.dir.Rename(op.Path, op.Recovery); err != nil {
			return File{}, fmt.Errorf("stage deletion: %w", err)
		}
		if _, still, err := r.observeFile(ctx, op.Path); err != nil {
			return File{}, err
		} else if still {
			// A removal that left the file in place did not remove anything; it duplicated
			// content under a name the intent never recorded.
			return File{}, ErrConflict
		}
		moved, exists, err := r.observeInternal(ctx, op.Recovery)
		if err != nil {
			return File{}, err
		}
		if !exists || moved.Revision != op.Revision || moved.Size != op.Size {
			return File{}, ErrConflict
		}
		if err = ctx.Err(); err != nil {
			return File{}, err
		}
		return File{Path: op.Path, Revision: op.Revision, Size: op.Size}, nil
	}
}

// observeInternal reports the staged copy of a removal. Internal names are excluded
// from path policy by design, so this is the only way to look at one, and it is the
// same shape the write path uses for its own staged bytes.
func (r *Root) observeInternal(ctx context.Context, name string) (File, bool, error) {
	if r.dir == nil {
		return File{}, false, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return File{}, false, err
	}
	info, err := r.dir.Lstat(name)
	if os.IsNotExist(err) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	if !info.Mode().IsRegular() {
		return File{}, true, ErrPath
	}
	revision, size, err := r.internalFacts(ctx, name)
	if err != nil {
		return File{}, true, err
	}
	return File{Path: name, Revision: revision, Size: size}, true, nil
}

// RecoverDelete inspects both the path and the staged copy before retrying. A content
// that vanished from both, or a path occupied again alongside a staged copy, is
// retained and reported rather than resolved by guessing.
func (r *Root) RecoverDelete(ctx context.Context, op DeleteOperation) (File, error) {
	f, err := r.ApplyDelete(ctx, op)
	if errors.Is(err, ErrConflict) {
		return File{}, ErrRecoveryConflict
	}
	return f, err
}

// FinishDelete collects the recovery copy after the journal is complete. Until that
// acknowledgement the bytes stay reachable, which is what makes an interrupted removal
// decidable instead of a silent data loss.
func (r *Root) FinishDelete(op DeleteOperation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ValidateDeleteOperation(op); err != nil {
		return err
	}
	if err := r.dir.Remove(op.Recovery); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Delete removes one existing file within the authorized root. Like Save it persists
// its intent before touching the disk, stages the removed bytes for recovery, and
// acknowledges the result; the collection of the staged copy is the last step, so an
// interrupted removal is always resolvable from the journal.
func (p *Project) Delete(ctx context.Context, id, name, expected string) (File, error) {
	if p.closed.Load() {
		return File{}, ErrClosed
	}
	if id == "" || !validRevision(expected) {
		return File{}, ErrPath
	}
	if err := ValidatePath(name); err != nil {
		return File{}, err
	}
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	log, ok := p.journal.(DeleteJournal)
	if !ok {
		return File{}, ErrUnsupported
	}
	record, found, err := log.Delete(ctx, p.scope, id)
	if err != nil {
		return File{}, err
	}
	if found {
		op := record.Operation
		if op.Path != name {
			return File{}, ErrConflict
		}
		if expected != "" && op.Revision != expected {
			return File{}, ErrConflict
		}
		if record.Complete {
			return File{Path: op.Path, Revision: op.Revision, Size: op.Size}, nil
		}
		return p.completeDelete(ctx, log, op, true)
	}
	op, err := p.files.PrepareDelete(ctx, id, name, expected)
	if err != nil {
		return File{}, err
	}
	if err = log.PrepareDelete(ctx, p.scope, op); err != nil {
		// A failed acknowledgement may still have persisted the intent. The removal is
		// recoverable from the journal, so nothing here deletes it.
		return File{}, err
	}
	accepted, found, err := log.Delete(ctx, p.scope, id)
	if err != nil {
		return File{}, err
	}
	if !found {
		return File{}, ErrNotReady
	}
	actual := accepted.Operation
	if actual.Path != op.Path || actual.Revision != op.Revision || actual.Size != op.Size || actual.Recovery != op.Recovery {
		return File{}, ErrConflict
	}
	if accepted.Complete {
		return File{Path: actual.Path, Revision: actual.Revision, Size: actual.Size}, nil
	}
	return p.completeDelete(ctx, log, actual, false)
}

func (p *Project) completeDelete(ctx context.Context, log DeleteJournal, op DeleteOperation, recovering bool) (File, error) {
	var f File
	var err error
	if recovering {
		f, err = p.files.RecoverDelete(ctx, op)
	} else {
		f, err = p.files.ApplyDelete(ctx, op)
	}
	if err != nil {
		return File{}, err
	}
	if err = log.CompleteDelete(ctx, p.scope, op, f); err != nil {
		return File{}, err
	}
	// Failure to collect the recovery copy must not turn a committed deletion into a
	// failed one; the host keeps the record and can retry collection separately.
	_ = p.files.FinishDelete(op)
	return f, nil
}
