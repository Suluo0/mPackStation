package resourcefs

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// RenameOperation is a serializable prepared move of one existing regular file
// inside a single authorized root. It carries no bytes: the content version is named
// by its revision, so recovery can prove the file it moved is the file the caller
// observed without staging a second copy of content that never changes.
type RenameOperation struct {
	ID, From, To, Revision string
	Size                   int64
}

// RenameRecord is a persisted move plus its completion acknowledgement.
type RenameRecord struct {
	Operation RenameOperation
	Complete  bool
}

// RenameJournal is the optional durable intent log for moves. A host journal that
// does not implement it leaves Project.Rename returning ErrUnsupported instead of
// performing a move it could not recover after a crash.
type RenameJournal interface {
	Rename(context.Context, string, string) (RenameRecord, bool, error)
	PrepareRename(context.Context, string, RenameOperation) error
	CompleteRename(context.Context, string, RenameOperation, File) error
	PendingRenames(context.Context, string) ([]RenameOperation, error)
}

// ValidateRenameOperation checks a durable intent without accessing the disk.
// A move always names the content it is relocating, because an intent without a
// revision cannot be told apart from an unrelated file that later took the path.
func ValidateRenameOperation(op RenameOperation) error {
	if op.ID == "" || len(op.ID) > 128 || op.Size < 0 || !validRevision(op.Revision) || op.Revision == "" {
		return ErrPath
	}
	if err := ValidatePath(op.From); err != nil {
		return err
	}
	if err := ValidatePath(op.To); err != nil {
		return err
	}
	if op.From == op.To {
		return ErrPath
	}
	return nil
}

func (r *Root) observeFile(ctx context.Context, name string) (File, bool, error) {
	f, err := r.inspect(ctx, name)
	if os.IsNotExist(err) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	return f, true, nil
}

func (r *Root) renameAccess(from, to string) error {
	if r.dir == nil {
		return ErrClosed
	}
	if err := r.check(from, false); err != nil {
		return err
	}
	if err := r.check(to, false); err != nil {
		return err
	}
	// Both ends are policy-checked: a move out of a writable area and a move into
	// one are the same refusal, otherwise the destination's policy would be the
	// only one ever consulted.
	if !r.options.Writable || (r.options.WriteAllowed != nil && (!r.options.WriteAllowed(from) || !r.options.WriteAllowed(to))) {
		return ErrReadOnly
	}
	return nil
}

// renameTargetParent reports the operating system's fact about the directory a
// moved file would land in. A rename never creates a directory, so an absent
// parent is refused before an intent is written: a prepared move into a path that
// cannot exist would be replayed by every later recovery and never finish.
func (r *Root) renameTargetParent(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := parentOf(name)
	if parent == "." {
		return nil
	}
	info, err := r.dir.Lstat(parent)
	if err != nil {
		return err
	}
	if isLink(info) || !info.IsDir() {
		return ErrPath
	}
	return nil
}

// PrepareRename observes both ends of a prospective move and reports which content
// version would be relocated. It changes nothing on disk.
func (r *Root) PrepareRename(ctx context.Context, id, from, to, expected string) (RenameOperation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id == "" || len(id) > 128 || !validRevision(expected) || from == to {
		return RenameOperation{}, ErrPath
	}
	if err := ctx.Err(); err != nil {
		return RenameOperation{}, err
	}
	if err := r.renameAccess(from, to); err != nil {
		return RenameOperation{}, err
	}
	source, err := r.inspect(ctx, from)
	if err != nil {
		// A source that is not there is the operating system's fact, not a conflict
		// this package restates: the caller sees ErrNotExist either way.
		return RenameOperation{}, err
	}
	if expected != "" && source.Revision != expected {
		return RenameOperation{}, ErrConflict
	}
	if err := r.renameTargetParent(ctx, to); err != nil {
		return RenameOperation{}, err
	}
	_, exists, err := r.observeFile(ctx, to)
	if err != nil {
		return RenameOperation{}, err
	}
	// Any existing entry at the target is refused, including a second spelling of
	// the source on a case-insensitive filesystem: there the two names are one file,
	// so nothing moved and the recorded move could never be verified as one.
	if exists {
		return RenameOperation{}, ErrConflict
	}
	op := RenameOperation{ID: id, From: from, To: to, Revision: source.Revision, Size: source.Size}
	if err = ValidateRenameOperation(op); err != nil {
		return RenameOperation{}, err
	}
	return op, nil
}

// ApplyRename performs the move of a journaled operation whose content still
// matches the intent. It completes an already-applied move instead of failing,
// so a caller may retry after a lost acknowledgement.
func (r *Root) ApplyRename(ctx context.Context, op RenameOperation) (File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	if err := ValidateRenameOperation(op); err != nil {
		return File{}, err
	}
	if err := r.renameAccess(op.From, op.To); err != nil {
		return File{}, err
	}
	source, sourceExists, err := r.observeFile(ctx, op.From)
	if err != nil {
		return File{}, err
	}
	target, targetExists, err := r.observeFile(ctx, op.To)
	if err != nil {
		return File{}, err
	}
	if err = ctx.Err(); err != nil {
		return File{}, err
	}
	switch {
	case sourceExists && targetExists:
		// Something appeared at the target, or the source was duplicated. Neither
		// copy is touched: choosing one would destroy content the intent never named.
		return File{}, ErrConflict
	case !sourceExists && !targetExists:
		// The content the intent named is gone from both paths. Recovery must not
		// invent it, so the host reports the loss instead.
		return File{}, ErrConflict
	case !sourceExists && targetExists:
		if target.Revision != op.Revision || target.Size != op.Size {
			return File{}, ErrConflict
		}
		return target, nil
	default:
		if source.Revision != op.Revision || source.Size != op.Size {
			return File{}, ErrConflict
		}
		// The destination directory may have disappeared since the intent was written.
		// The move is then unperformable rather than transiently blocked, so the source
		// stays and recovery reports the conflict for the host to resolve.
		if err := r.renameTargetParent(ctx, op.To); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return File{}, ErrConflict
			}
			return File{}, err
		}
		if err = r.dir.Rename(op.From, op.To); err != nil {
			return File{}, fmt.Errorf("rename file: %w", err)
		}
		moved, exists, err := r.observeFile(ctx, op.To)
		if err != nil {
			return File{}, err
		}
		if !exists || moved.Revision != op.Revision || moved.Size != op.Size {
			return File{}, ErrConflict
		}
		// A move that left a copy behind at the source did not move anything; it
		// duplicated content under a name the intent never recorded.
		if _, still, err := r.observeFile(ctx, op.From); err != nil {
			return File{}, err
		} else if still {
			return File{}, ErrConflict
		}
		return moved, nil
	}
}

// RecoverRename inspects both paths before retrying. An occupied or vanished
// target is retained and reported, never overwritten.
func (r *Root) RecoverRename(ctx context.Context, op RenameOperation) (File, error) {
	f, err := r.ApplyRename(ctx, op)
	if errors.Is(err, ErrConflict) {
		return File{}, ErrRecoveryConflict
	}
	return f, err
}

// Rename moves one existing file within the authorized root. Like Save it persists
// its intent before touching the disk and acknowledges the result atomically; a
// completed move needs no cleanup step because no bytes were staged.
func (p *Project) Rename(ctx context.Context, id, from, to, expected string) (File, error) {
	if p.closed.Load() {
		return File{}, ErrClosed
	}
	if id == "" || !validRevision(expected) {
		return File{}, ErrPath
	}
	if err := ValidatePath(from); err != nil {
		return File{}, err
	}
	if err := ValidatePath(to); err != nil {
		return File{}, err
	}
	if from == to {
		return File{}, ErrPath
	}
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	log, ok := p.journal.(RenameJournal)
	if !ok {
		return File{}, ErrUnsupported
	}
	record, found, err := log.Rename(ctx, p.scope, id)
	if err != nil {
		return File{}, err
	}
	if found {
		op := record.Operation
		if op.From != from || op.To != to {
			return File{}, ErrConflict
		}
		if expected != "" && op.Revision != expected {
			return File{}, ErrConflict
		}
		if record.Complete {
			return File{Path: op.To, Revision: op.Revision, Size: op.Size}, nil
		}
		return p.completeRename(ctx, log, op, true)
	}
	op, err := p.files.PrepareRename(ctx, id, from, to, expected)
	if err != nil {
		return File{}, err
	}
	if err = log.PrepareRename(ctx, p.scope, op); err != nil {
		// A failed acknowledgement may still have persisted the intent. The move is
		// recoverable from the journal, so nothing here deletes it.
		return File{}, err
	}
	accepted, found, err := log.Rename(ctx, p.scope, id)
	if err != nil {
		return File{}, err
	}
	if !found {
		return File{}, ErrNotReady
	}
	actual := accepted.Operation
	if actual.From != op.From || actual.To != op.To || actual.Revision != op.Revision || actual.Size != op.Size {
		return File{}, ErrConflict
	}
	if accepted.Complete {
		return File{Path: actual.To, Revision: actual.Revision, Size: actual.Size}, nil
	}
	return p.completeRename(ctx, log, actual, false)
}

func (p *Project) completeRename(ctx context.Context, log RenameJournal, op RenameOperation, recovering bool) (File, error) {
	var f File
	var err error
	if recovering {
		f, err = p.files.RecoverRename(ctx, op)
	} else {
		f, err = p.files.ApplyRename(ctx, op)
	}
	if err != nil {
		return File{}, err
	}
	if err = log.CompleteRename(ctx, p.scope, op, f); err != nil {
		return File{}, err
	}
	return f, nil
}
