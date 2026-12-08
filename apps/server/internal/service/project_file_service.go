package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// These are the eight methods docs/active/api/project-files.md 前置第 5 条 asks for. Every one that needs
// the disk reaches it through openBoundProject, the host's only entry, and closes the project before it
// returns, so no request leaves a file handle behind. The two that answer purely from the record — a
// metadata read by entry id and the change sequence — open nothing, because the rule that sentence states
// is about who may touch the disk, and these never do.
//
// Their second job is the translation the contract exists for. resourcefs reports several different facts
// with one sentinel (ErrPath covers a bad name, a missing parent, a file standing where a directory was
// named and a link in the path; ErrConflict covers a stale expectation, an occupied name, a busy path and
// a vanished destination directory), and the contract promises each of those its own status and code. So
// the methods ask the disk and the journal which fact they are looking at instead of forwarding a sentinel
// that would leave the caller guessing, and they hand back *DomainError, which httpapi picks up as the
// first branch of writeHTTPError — no new case in that switch is needed.

const (
	projectFileDefaultPageLimit = 20
	projectFileMaxPageLimit     = 100
	projectFileMaxKeyLength     = 128
)

// The reasons the contract puts in details.reason. Nothing here invents a value: parent_missing,
// not_a_directory and symlink_in_path are the three shapes of a path the module refuses, target_exists
// and target_parent_missing are the two ways a move's destination can be unusable.
const (
	projectPathMissing      = "parent_missing"
	projectPathNotDirectory = "not_a_directory"
	projectPathSymlink      = "symlink_in_path"
	projectTargetExists     = "target_exists"
	projectTargetParentGone = "target_parent_missing"
	projectRecoveryReason   = "startup_recovery"
)

// ProjectFileEntry is one project file or directory as the contract describes it. A listed name nobody
// registered, a registered file and a registered directory share this shape so a listing and a metadata
// read cannot disagree about the same path; the keys with no evidence behind them are null rather than
// absent (standards §4.3).
type ProjectFileEntry struct {
	Kind        string  `json:"kind"`
	EntryID     *string `json:"entryId"`
	DirectoryID *string `json:"directoryId"`
	Path        string  `json:"path"`
	Name        string  `json:"name"`
	Size        int64   `json:"size"`
	Mode        *int64  `json:"mode"`
	Revision    *string `json:"revision"`
	Indexed     *bool   `json:"indexed"`
	ModifiedAt  string  `json:"modifiedAt"`
	Writable    bool    `json:"writable"`
	SourceID    string  `json:"sourceId,omitempty"`
	OperationID string  `json:"operationId,omitempty"`
}

// ProjectFilePage is one bounded level: the page the caller asked for, the cursor that continues it, and
// the count of the whole level. The scan already covered the level to sort it, so the count is not a
// second pass — what is bounded is the response, not the work.
type ProjectFilePage struct {
	Items      []ProjectFileEntry `json:"items"`
	NextCursor *string            `json:"next_cursor"`
	Total      int                `json:"total"`
}

// ProjectFileChange is one row of the durable change sequence, which is this project's only progress
// mechanism. Status keeps the three values the schema allows, and pending means "not yet replaced by a
// newer version at the same path" — it is not an index-readiness claim.
type ProjectFileChange struct {
	Sequence     int64  `json:"sequence"`
	Path         string `json:"path"`
	OperationID  string `json:"operationId"`
	BeforeSHA256 string `json:"beforeSha256"`
	Revision     string `json:"revision"`
	Status       string `json:"status"`
	CreatedAt    string `json:"createdAt"`
}

type ProjectFileChangePage struct {
	Items      []ProjectFileChange `json:"items"`
	NextCursor *string             `json:"next_cursor"`
	Total      int                 `json:"total"`
}

// CreateProjectFileInput is one POST …/project-files request: one entry, one effect.
type CreateProjectFileInput struct {
	IdempotencyKey    string
	Kind              string
	Name              string
	ParentDirectoryID string
	Content           []byte
}

// projectBinding is what a pack's selected instance directory resolves to: the one root id this host binds
// and the absolute directory the module is asked to open. Resolution is separate from opening because two
// of the eight methods answer entirely from the record and must not open a handle to find out.
type projectBinding struct {
	packID, rootID, instance string
}

// projectBinding resolves a pack and refuses one that has no selected instance directory yet — not_ready
// rather than an empty listing, because there is no root to answer from and that is not the caller's
// mistake to fix.
func (a *API) projectBinding(ctx context.Context, packID string) (projectBinding, error) {
	if a == nil || a.repo == nil {
		return projectBinding{}, ErrUnavailable
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return projectBinding{}, projectFileFailure(err)
	}
	if pack.InstanceDir == "" {
		return projectBinding{}, &DomainError{Status: 503, Code: "not_ready", Message: "这个包还没有选定项目目录", Wrapped: ErrUnavailable}
	}
	return projectBinding{packID: packID, rootID: projectRootID(packID), instance: filepath.Clean(pack.InstanceDir)}, nil
}

// boundProjectFiles owns one request's access to one pack's bound project root: the staging surface, the
// project that performs the mutations, and the journal the pre-reads come from. Close releases the file
// handle both the Root and the Project share.
type boundProjectFiles struct {
	packID   string
	rootID   string
	instance string
	repo     *store.Repository
	journal  *store.ProjectFileJournal
	root     *resourcefs.Root
	project  *resourcefs.Project
	now      func() time.Time
}

func (b *boundProjectFiles) Close() { _ = b.project.Close() }

// boundProjectFiles obtains file access only through openBoundProject, which re-registers the binding it is
// about to use, so a directory that no longer matches the pack's selected instance is refused before any
// byte is read.
func (a *API) boundProjectFiles(ctx context.Context, packID string) (*boundProjectFiles, error) {
	binding, err := a.projectBinding(ctx, packID)
	if err != nil {
		return nil, err
	}
	root, project, err := a.openBoundProject(ctx, binding.packID, binding.rootID, binding.instance, true)
	if err != nil {
		return nil, projectFileFailure(err)
	}
	journal, err := store.NewProjectFileJournal(a.repo, binding.packID, binding.rootID, a.now)
	if err != nil {
		_ = project.Close()
		return nil, projectFileFailure(err)
	}
	return &boundProjectFiles{packID: binding.packID, rootID: binding.rootID, instance: binding.instance, repo: a.repo, journal: journal, root: root, project: project, now: a.now}, nil
}

// projectFileEntry resolves one entry id and keeps the two questions the contract separates apart: an id
// this pack never had is 404, an id whose bytes the host removed is 410. The order is the whole rule — a
// path deleted and rebuilt with byte-identical content legitimately re-mints the same id, so the live row
// must be asked first or a living entry would be reported as gone.
func (a *API) projectFileEntry(ctx context.Context, packID, rootID, entryID string) (store.ProjectFileEntryRecord, error) {
	if err := projectFileIDError(entryID); err != nil {
		return store.ProjectFileEntryRecord{}, err
	}
	rec, err := a.repo.ProjectFileEntryByID(ctx, packID, rootID, entryID)
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, store.ErrProjectFileEntryNotFound) {
		return store.ProjectFileEntryRecord{}, projectFileFailure(err)
	}
	gone, hasGone, gerr := a.repo.ProjectFileGoneByEntryID(ctx, packID, rootID, entryID)
	if gerr != nil {
		return store.ProjectFileEntryRecord{}, projectFileFailure(gerr)
	}
	if hasGone {
		return store.ProjectFileEntryRecord{}, projectFileGone(gone.Path)
	}
	return store.ProjectFileEntryRecord{}, &DomainError{Status: 404, Code: "project_file_entry_not_found", Message: "这个包里没有用这个 ID 登记过的文件条目", Wrapped: err}
}

// ListProjectFiles reads one bounded level of the bound project root, or of one registered directory.
// Identities come from the rows in one batched pass, so a page of a hundred names is a hundred lookups in
// two queries rather than two hundred queries.
func (a *API) ListProjectFiles(ctx context.Context, packID, directoryID, cursor string, limit int) (ProjectFilePage, error) {
	var out ProjectFilePage
	if limit == 0 {
		limit = projectFileDefaultPageLimit
	}
	// The module's own budget is 200/500; the contract publishes 20/100, so the host polices it first
	// rather than trading an out-of-range limit for the module's ErrPath.
	if limit < 1 || limit > projectFileMaxPageLimit {
		return out, projectFileInvalidArgument("limit 必须是 1 到 100 之间的整数，省略则为 20")
	}
	if cursor != "" && (strings.ContainsRune(cursor, '/') || resourcefs.ValidatePath(cursor) != nil) {
		return out, projectFileInvalidArgument("cursor 只能是这一层里的一个条目名")
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return out, err
	}
	defer b.Close()

	parent, err := b.parentDirectory(ctx, directoryID)
	if err != nil {
		return out, err
	}
	page, err := b.project.ListDirectory(ctx, parent, cursor, limit)
	if err != nil {
		return out, projectFileFailure(err)
	}
	paths := make([]string, 0, len(page.Entries))
	for _, e := range page.Entries {
		paths = append(paths, e.Path)
	}
	files, dirs, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, paths)
	if err != nil {
		return out, projectFileFailure(err)
	}
	out.Items = make([]ProjectFileEntry, 0, len(page.Entries))
	out.Total = page.Total
	for _, e := range page.Entries {
		modified := iso(e.ModifiedAt.UnixMilli())
		if e.Directory {
			item := ProjectFileEntry{Kind: "directory", Path: e.Path, Name: e.Name, ModifiedAt: modified, Writable: projectFileWritable(e.Path)}
			if rec, found := dirs[e.Path]; found {
				id := rec.DirectoryID
				item.DirectoryID = &id
			}
			out.Items = append(out.Items, item)
			continue
		}
		if rec, found := files[e.Path]; found {
			out.Items = append(out.Items, projectFileEntryFromRecord(rec, e.Size, modified))
			continue
		}
		out.Items = append(out.Items, ProjectFileEntry{Kind: "file", Path: e.Path, Name: e.Name, Size: e.Size, ModifiedAt: modified, Writable: projectFileWritable(e.Path)})
	}
	if page.NextCursor != "" {
		next := page.NextCursor
		out.NextCursor = &next
	}
	return out, nil
}

// GetProjectFile answers the metadata question from the record alone: the revision the contract puts in
// the ETag is the registered file_objects.sha256, not a fresh hash of whatever the disk holds now. A
// caller that wants the current bytes asks the content endpoint.
func (a *API) GetProjectFile(ctx context.Context, packID, entryID string) (ProjectFileEntry, error) {
	binding, err := a.projectBinding(ctx, packID)
	if err != nil {
		return ProjectFileEntry{}, err
	}
	rec, err := a.projectFileEntry(ctx, binding.packID, binding.rootID, entryID)
	if err != nil {
		return ProjectFileEntry{}, err
	}
	return projectFileEntryFromRecord(rec, rec.Size, iso(rec.ModifiedAt)), nil
}

// ReadProjectFileContent serves the bytes an entry id addresses. An If-Match is a precondition here, so the
// module's ErrConflict on a read means one thing only: the caller's expectation did not match, which is
// 412 rather than the 409 a write conflict earns.
func (a *API) ReadProjectFileContent(ctx context.Context, packID, entryID, ifMatch string) (ProjectFileEntry, []byte, error) {
	if ifMatch != "" && !isProjectFileFingerprint(ifMatch) {
		return ProjectFileEntry{}, nil, projectFileInvalidArgument("If-Match 必须是 64 位小写十六进制内容指纹")
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return ProjectFileEntry{}, nil, err
	}
	defer b.Close()
	rec, err := a.projectFileEntry(ctx, b.packID, b.rootID, entryID)
	if err != nil {
		return ProjectFileEntry{}, nil, err
	}
	file, body, err := b.project.Read(ctx, rec.Path, ifMatch)
	switch {
	case err == nil:
		// Content identifies the bytes just read, rather than the last journalled
		// version. External edits must not receive an old ETag or claim to be indexed.
		if rec.Revision != file.Revision {
			rec.Indexed = false
		}
		rec.Revision = file.Revision
		return projectFileEntryFromRecord(rec, file.Size, iso(file.ModifiedAt.UnixMilli())), body, nil
	case errors.Is(err, resourcefs.ErrConflict):
		return ProjectFileEntry{}, nil, projectFileRevisionConflict(ifMatch)
	case errors.Is(err, resourcefs.ErrPath):
		// The record still claims a path the disk no longer holds as a regular file, and the host has no
		// removal record for it either: this is the record being wrong about the disk, not a 410.
		return ProjectFileEntry{}, nil, projectFileExternalConflict(rec.Revision, "")
	default:
		return ProjectFileEntry{}, nil, projectFileFailure(err)
	}
}

// CreateProjectFile makes one entry: a file whose name must not be taken yet, or a directory.
//
// The two branches record their idempotency differently because only one of them has an intent to key on.
// A file's key is the write intent's primary key, so the journal answers a replay. A directory is created
// without any intent at all (an empty directory has no bytes to recover and no revision to expect), so the
// directory row's own origin key and payload fingerprint answer the replay — and they are consulted before
// the disk is touched, which is what lets a replay return a directory the disk no longer holds without
// silently re-creating it.
func (a *API) CreateProjectFile(ctx context.Context, packID string, in CreateProjectFileInput) (ProjectFileEntry, bool, error) {
	if err := projectFileKeyError(in.IdempotencyKey); err != nil {
		return ProjectFileEntry{}, false, err
	}
	if in.Kind != "file" && in.Kind != "directory" {
		return ProjectFileEntry{}, false, projectFileInvalidArgument("kind 只能是 file 或 directory")
	}
	if err := projectFileNameError(in.Name); err != nil {
		return ProjectFileEntry{}, false, err
	}
	if in.Kind == "file" && in.Content == nil {
		return ProjectFileEntry{}, false, projectFileInvalidArgument("kind=file 必须带 contentBase64")
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	defer b.Close()

	parent, err := b.parentDirectory(ctx, in.ParentDirectoryID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	target := projectChildPath(parent, in.Name)
	// The write policy is judged on the whole target path, which is the one spelling the module's own
	// policy function sees; it is answered before any path state, because "you may not write here" is a
	// fact the caller brought while a missing parent is a retryable condition of the disk.
	if !projectFileWritable(target) {
		return ProjectFileEntry{}, false, projectFileReadOnly(target)
	}
	if in.Kind == "directory" {
		return a.createProjectDirectory(ctx, b, target, in)
	}
	return a.createProjectFileEntry(ctx, b, target, in)
}

// createProjectDirectory makes one directory and registers its identity. The registration is deliberately
// last: the store port writes one row and touches no filesystem, so a refused INSERT cannot undo the disk
// change, and the next replay of the same key fills the row in.
func (a *API) createProjectDirectory(ctx context.Context, b *boundProjectFiles, target string, in CreateProjectFileInput) (ProjectFileEntry, bool, error) {
	payload := projectFileFingerprint([]byte("directory\x00" + target))
	stored, ambiguous, err := b.repo.ProjectFileDirectoryByOrigin(ctx, b.packID, b.rootID, in.IdempotencyKey)
	if err != nil {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}
	if ambiguous || (stored != nil && stored.PayloadSHA256 != payload) {
		return ProjectFileEntry{}, false, projectFileIdempotencyConflict(in.IdempotencyKey)
	}
	if stored != nil {
		return projectFileDirectoryEntry(*stored), true, nil
	}
	// A directory the host registered under another key already answers for this path; a second id is not
	// possible (the id is a function of root+path) and creating on disk again is not wanted.
	if existing, err := b.repo.ProjectFileDirectoryByPath(ctx, b.packID, b.rootID, target); err == nil {
		return projectFileDirectoryEntry(existing), true, nil
	} else if !errors.Is(err, store.ErrProjectFileDirectoryNotFound) {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}
	if _, err = b.project.CreateDirectory(ctx, target); err != nil {
		return ProjectFileEntry{}, false, b.writeFailure(ctx, target, "", err)
	}
	rec, reused, err := b.repo.RegisterProjectFileDirectory(ctx, store.ProjectFileDirectoryRecord{
		PackID: b.packID, RootID: b.rootID,
		DirectoryID: store.NewProjectFileDirectoryID(b.packID, b.rootID, target),
		Path:        target, OriginKey: in.IdempotencyKey, PayloadSHA256: payload,
		CreatedAt: b.now().UnixMilli(),
	})
	if err != nil {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}
	return projectFileDirectoryEntry(rec), reused, nil
}

func (a *API) createProjectFileEntry(ctx context.Context, b *boundProjectFiles, target string, in CreateProjectFileInput) (ProjectFileEntry, bool, error) {
	record, found, err := b.journal.Operation(ctx, b.rootID, in.IdempotencyKey)
	if err != nil {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}
	if found {
		if record.Operation.Path != target || record.Operation.Before != "" || record.Operation.After != projectFileFingerprint(in.Content) {
			return ProjectFileEntry{}, false, projectFileIdempotencyConflict(in.IdempotencyKey)
		}
	} else {
		if files, dirs, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, []string{target}); err != nil {
			return ProjectFileEntry{}, false, projectFileFailure(err)
		} else if _, taken := files[target]; taken {
			return ProjectFileEntry{}, false, projectFileTargetConflict(projectTargetExists)
		} else if _, taken := dirs[target]; taken {
			return ProjectFileEntry{}, false, projectFileTargetConflict(projectTargetExists)
		}
		if reason, err := b.parentState(ctx, path.Dir(target)); err != nil {
			return ProjectFileEntry{}, false, err
		} else if reason != "" {
			return ProjectFileEntry{}, false, projectFilePathUnusable(reason, target)
		}
		if busy, err := b.pendingOn(ctx, target, target); err != nil {
			return ProjectFileEntry{}, false, err
		} else if busy {
			return ProjectFileEntry{}, false, projectFileOperationPending()
		}
	}
	// An empty expectation is the module's own "must not exist yet" rule, so a replayed key that matched
	// field for field above is finished or acknowledged by the same call and never re-stages bytes.
	if _, err = b.project.Save(ctx, in.IdempotencyKey, target, "", in.Content); err != nil {
		return ProjectFileEntry{}, false, b.writeFailure(ctx, target, "", err)
	}
	rec, err := b.entryByPath(ctx, target)
	if err != nil {
		// A replay whose row no longer answers is the case the tombstone exists for: this key wrote the
		// file, and something removed it afterwards.
		if found && record.Complete {
			return ProjectFileEntry{}, false, projectFileGone(target)
		}
		return ProjectFileEntry{}, false, err
	}
	return rec, found, nil
}

// SaveProjectFile replaces one registered file's bytes.
//
// The replay verdict comes from the journal before the module is asked to do anything: the module's own
// replay comparison also answers ErrConflict, but that sentinel is the same one it uses for a stale
// expectation and an occupied name, and the contract gives those three situations three different
// statuses. Reading the intent first is what lets a key reused for other work be 422 while the file it
// would have touched stays exactly as it was.
func (a *API) SaveProjectFile(ctx context.Context, packID, entryID, key, ifMatch string, content []byte) (ProjectFileEntry, bool, error) {
	if err := projectFileKeyError(key); err != nil {
		return ProjectFileEntry{}, false, err
	}
	if !isProjectFileFingerprint(ifMatch) {
		return ProjectFileEntry{}, false, projectFileInvalidArgument("If-Match 必须是 64 位小写十六进制内容指纹")
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	defer b.Close()
	rec, err := a.projectFileEntry(ctx, b.packID, b.rootID, entryID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	found, err := b.replayWrite(ctx, key, rec.Path, ifMatch, content)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	if !found {
		if ifMatch != rec.Revision {
			return ProjectFileEntry{}, false, projectFileRevisionConflict(ifMatch)
		}
		if reason, err := b.parentState(ctx, path.Dir(rec.Path)); err != nil {
			return ProjectFileEntry{}, false, err
		} else if reason != "" {
			return ProjectFileEntry{}, false, projectFilePathUnusable(reason, rec.Path)
		}
		if busy, err := b.pendingOn(ctx, rec.Path, rec.Path); err != nil {
			return ProjectFileEntry{}, false, err
		} else if busy {
			return ProjectFileEntry{}, false, projectFileOperationPending()
		}
	}
	if _, err = b.project.Save(ctx, key, rec.Path, ifMatch, content); err != nil {
		return ProjectFileEntry{}, false, b.writeFailure(ctx, rec.Path, ifMatch, err)
	}
	updated, err := a.projectFileEntry(ctx, b.packID, b.rootID, entryID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	return projectFileEntryFromRecord(updated, updated.Size, iso(updated.ModifiedAt)), found, nil
}

// MoveProjectFile re-keys one registered file. The entry id is carried over by the store, not recomputed,
// which is the entire reason the contract can promise that a client's id survives a move.
func (a *API) MoveProjectFile(ctx context.Context, packID, entryID, key, ifMatch, parentDirectoryID, name string) (ProjectFileEntry, bool, error) {
	if err := projectFileKeyError(key); err != nil {
		return ProjectFileEntry{}, false, err
	}
	if !isProjectFileFingerprint(ifMatch) {
		return ProjectFileEntry{}, false, projectFileInvalidArgument("If-Match 必须是 64 位小写十六进制内容指纹")
	}
	if err := projectFileNameError(name); err != nil {
		return ProjectFileEntry{}, false, err
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	defer b.Close()
	rec, err := a.projectFileEntry(ctx, b.packID, b.rootID, entryID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	parent, err := b.parentDirectory(ctx, parentDirectoryID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	to := projectChildPath(parent, name)
	if !projectFileWritable(to) {
		return ProjectFileEntry{}, false, projectFileReadOnly(to)
	}

	record, found, err := b.journal.Rename(ctx, b.rootID, key)
	if err != nil {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}
	from := rec.Path
	if !found {
		if to == rec.Path {
			return ProjectFileEntry{}, false, projectFileInvalidArgument("目标位置就是这个条目现在所在的位置，这次请求不产生任何变化")
		}
		if ifMatch != rec.Revision {
			return ProjectFileEntry{}, false, projectFileRevisionConflict(ifMatch)
		}
		// A move whose destination directory has disappeared is unperformable rather than temporarily
		// blocked, so the host says so before writing an intent the recovery pass could only report.
		if reason, err := b.parentState(ctx, parent); err != nil {
			return ProjectFileEntry{}, false, err
		} else if reason == projectPathMissing {
			return ProjectFileEntry{}, false, projectFileTargetConflict(projectTargetParentGone)
		} else if reason != "" {
			return ProjectFileEntry{}, false, projectFilePathUnusable(reason, to)
		}
		if files, dirs, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, []string{to}); err != nil {
			return ProjectFileEntry{}, false, projectFileFailure(err)
		} else if _, taken := files[to]; taken {
			return ProjectFileEntry{}, false, projectFileTargetConflict(projectTargetExists)
		} else if _, taken := dirs[to]; taken {
			return ProjectFileEntry{}, false, projectFileTargetConflict(projectTargetExists)
		}
		if busy, err := b.pendingOn(ctx, rec.Path, to); err != nil {
			return ProjectFileEntry{}, false, err
		} else if busy {
			return ProjectFileEntry{}, false, projectFileOperationPending()
		}
	} else {
		// A replay is the same destination and the same expectation on the same entry, and the entry's live
		// row spells its own path two different ways depending on whether the intent was applied: an
		// unacknowledged one still has the entry at its origin, while a completed one has the entry sitting
		// exactly where the caller is asking to move it. Accepting only the first would turn a finished
		// move into a 422 about the caller's own key; the entry id is what keeps that apart from a key
		// reused for other work. The origin is then taken from the intent, which is the value the module
		// compares against.
		op := record.Operation
		if op.Revision != ifMatch || op.To != to || (op.From != rec.Path && rec.Path != op.To) {
			return ProjectFileEntry{}, false, projectFileIdempotencyConflict(key)
		}
		from = op.From
	}
	if _, err = b.project.Rename(ctx, key, from, to, ifMatch); err != nil {
		return ProjectFileEntry{}, false, b.moveFailure(ctx, rec, to, err)
	}
	moved, err := a.projectFileEntry(ctx, b.packID, b.rootID, entryID)
	if err != nil {
		return ProjectFileEntry{}, false, err
	}
	return projectFileEntryFromRecord(moved, moved.Size, iso(moved.ModifiedAt)), found, nil
}

// DeleteProjectFile removes one registered file's bytes and retires its identity. A completed removal
// replays as reused instead of 410, because the caller's own key is the evidence that this request already
// did its work; a fresh key against the same id is the case 410 exists for.
func (a *API) DeleteProjectFile(ctx context.Context, packID, entryID, key, ifMatch string) (bool, error) {
	if err := projectFileKeyError(key); err != nil {
		return false, err
	}
	if !isProjectFileFingerprint(ifMatch) {
		return false, projectFileInvalidArgument("If-Match 必须是 64 位小写十六进制内容指纹")
	}
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return false, err
	}
	defer b.Close()

	record, found, err := b.journal.Delete(ctx, b.rootID, key)
	if err != nil {
		return false, projectFileFailure(err)
	}
	if found && record.Complete {
		if gone, hasGone, err := b.repo.ProjectFileGoneByEntryID(ctx, b.packID, b.rootID, entryID); err != nil {
			return false, projectFileFailure(err)
		} else if hasGone && gone.OperationID == key {
			return true, nil
		}
	}
	rec, err := a.projectFileEntry(ctx, b.packID, b.rootID, entryID)
	if err != nil {
		return false, err
	}
	if found {
		if record.Operation.Path != rec.Path || record.Operation.Revision != ifMatch {
			return false, projectFileIdempotencyConflict(key)
		}
	} else {
		if ifMatch != rec.Revision {
			return false, projectFileRevisionConflict(ifMatch)
		}
		if busy, err := b.pendingOn(ctx, rec.Path, rec.Path); err != nil {
			return false, err
		} else if busy {
			return false, projectFileOperationPending()
		}
	}
	if _, err = b.project.Delete(ctx, key, rec.Path, ifMatch); err != nil {
		return false, b.writeFailure(ctx, rec.Path, ifMatch, err)
	}
	return found, nil
}

// ListProjectFileChanges exposes the durable change sequence, which is this project's only way to answer
// "what happened". total counts the rows still pending, so a reader polling the sequence can tell a backlog
// from history without the store claiming anything about index readiness.
func (a *API) ListProjectFileChanges(ctx context.Context, packID, cursor string, limit int) (ProjectFileChangePage, error) {
	var out ProjectFileChangePage
	if limit == 0 {
		limit = projectFileDefaultPageLimit
	}
	if limit < 1 || limit > projectFileMaxPageLimit {
		return out, projectFileInvalidArgument("limit 必须是 1 到 100 之间的整数，省略则为 20")
	}
	var after int64
	if cursor != "" {
		parsed, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || parsed < 0 {
			return out, projectFileInvalidArgument("cursor 必须是变更序列里的一个整数")
		}
		after = parsed
	}
	binding, err := a.projectBinding(ctx, packID)
	if err != nil {
		return out, err
	}
	rows, err := a.repo.ListProjectFileChanges(ctx, binding.packID, after, limit)
	if err != nil {
		return out, projectFileFailure(err)
	}
	total, err := a.repo.CountPendingProjectFileChanges(ctx, binding.packID)
	if err != nil {
		return out, projectFileFailure(err)
	}
	out.Items = make([]ProjectFileChange, 0, len(rows))
	for _, c := range rows {
		out.Items = append(out.Items, ProjectFileChange{
			Sequence: c.Sequence, Path: c.Path, OperationID: c.OperationID,
			BeforeSHA256: c.Before, Revision: c.Revision, Status: c.Status, CreatedAt: iso(c.CreatedAt),
		})
	}
	// The sequence reader carries no has-more flag, so a full page is the honest signal that another read
	// may return more; a short page ends the sequence.
	if len(rows) == limit {
		next := strconv.FormatInt(rows[len(rows)-1].Sequence, 10)
		out.NextCursor = &next
	}
	out.Total = total
	return out, nil
}

// ----------------------------------------------------------------------------- the judgement helpers

// replayWrite consults the intent log the module itself would consult and decides before any byte is
// staged whether this key already names this exact request. A key that names other work is misuse rather
// than a replay; a key that matches is reused, whether or not it was acknowledged, because the module's
// own replay path finishes an unacknowledged intent without re-staging it.
func (b *boundProjectFiles) replayWrite(ctx context.Context, key, target, ifMatch string, content []byte) (bool, error) {
	record, found, err := b.journal.Operation(ctx, b.rootID, key)
	if err != nil {
		return false, projectFileFailure(err)
	}
	if found && (record.Operation.Path != target || record.Operation.Before != ifMatch || record.Operation.After != projectFileFingerprint(content)) {
		return false, projectFileIdempotencyConflict(key)
	}
	return found, nil
}

// parentDirectory turns one registered directory id into the path the module reads, or reports the root.
func (b *boundProjectFiles) parentDirectory(ctx context.Context, directoryID string) (string, error) {
	if directoryID == "" {
		return ".", nil
	}
	dir, err := b.repo.ProjectFileDirectoryByID(ctx, b.packID, b.rootID, directoryID)
	if err != nil {
		return "", projectFileFailure(err)
	}
	return dir.Path, nil
}

// pendingOn reports whether a journaled write, move or removal still owns either path. It is asked before
// the module stages anything, both because a busy path should not leave recovery bytes behind and because
// a caller retrying is not the same situation as a caller whose expectation went stale.
func (b *boundProjectFiles) pendingOn(ctx context.Context, first, second string) (bool, error) {
	count, err := b.journal.UnfinishedPathsOn(ctx, b.rootID, first, second)
	if err != nil {
		return false, projectFileFailure(err)
	}
	return count > 0, nil
}

// occupation reports what a path currently holds: nothing at all, a regular file with its fingerprint, or
// a name that something else occupies. The module's own revision reader collapses the third case into the
// first, so the host keeps them apart for the conflict judgements below.
func (b *boundProjectFiles) occupation(ctx context.Context, name string) (bool, string, error) {
	revision, err := b.root.Revision(ctx, name)
	switch {
	case err == nil:
		return revision != "", revision, nil
	case errors.Is(err, resourcefs.ErrPath):
		return true, "", nil
	default:
		return false, "", projectFileFailure(err)
	}
}

// parentState splits the single sentinel requireDirectory collapses into the three disk shapes the
// contract names separately. It returns "" for a path the module will accept as a directory.
func (b *boundProjectFiles) parentState(ctx context.Context, parent string) (string, error) {
	if parent == "." {
		return "", nil
	}
	if _, err := b.root.ListDirectory(ctx, parent, "", 1); err == nil {
		return "", nil
	} else if !errors.Is(err, resourcefs.ErrPath) {
		return "", projectFileFailure(err)
	}
	taken, revision, err := b.occupation(ctx, parent)
	if err != nil {
		return "", err
	}
	switch {
	case !taken:
		return projectPathMissing, nil
	case revision != "":
		return projectPathNotDirectory, nil
	default:
		return projectPathSymlink, nil
	}
}

// writeFailure judges the module's bare ErrConflict and ErrPath after a write, creation or removal was
// refused. Only the host can do this: it is the one party that knows what the record claimed, what the
// disk holds, and whether an intent still owns the path.
func (b *boundProjectFiles) writeFailure(ctx context.Context, target, ifMatch string, err error) error {
	if errors.Is(err, resourcefs.ErrPath) {
		reason, perr := b.parentState(ctx, path.Dir(target))
		if perr != nil {
			return perr
		}
		if reason == "" {
			reason = projectPathSymlink
		}
		return projectFilePathUnusable(reason, target)
	}
	if !errors.Is(err, resourcefs.ErrConflict) {
		return projectFileFailure(err)
	}
	taken, revision, oerr := b.occupation(ctx, target)
	if oerr != nil {
		return oerr
	}
	if ifMatch == "" {
		// A creation or a directory whose target is occupied is about the name, not about a key or a
		// revision, and it is the answer the contract gives separately from a busy path.
		if taken {
			return projectFileTargetConflict(projectTargetExists)
		}
		if busy, berr := b.pendingOn(ctx, target, target); berr != nil {
			return berr
		} else if busy {
			return projectFileOperationPending()
		}
		return projectFileFailure(err)
	}
	if taken && revision != ifMatch {
		return projectFileExternalConflict(ifMatch, revision)
	}
	if busy, berr := b.pendingOn(ctx, target, target); berr != nil {
		return berr
	} else if busy {
		return projectFileOperationPending()
	}
	return projectFileFailure(err)
}

// moveFailure judges the module's bare ErrConflict after a refused move. The two destination facts are the
// ones the contract separates: a name someone else holds and a destination directory that is gone.
func (b *boundProjectFiles) moveFailure(ctx context.Context, rec store.ProjectFileEntryRecord, to string, err error) error {
	if !errors.Is(err, resourcefs.ErrConflict) {
		return projectFileFailure(err)
	}
	if taken, _, oerr := b.occupation(ctx, to); oerr != nil {
		return oerr
	} else if taken {
		return projectFileTargetConflict(projectTargetExists)
	}
	if reason, perr := b.parentState(ctx, path.Dir(to)); perr != nil {
		return perr
	} else if reason == projectPathMissing {
		return projectFileTargetConflict(projectTargetParentGone)
	}
	if busy, berr := b.pendingOn(ctx, rec.Path, to); berr != nil {
		return berr
	} else if busy {
		return projectFileOperationPending()
	}
	_, revision, oerr := b.occupation(ctx, rec.Path)
	if oerr != nil {
		return oerr
	}
	if revision != rec.Revision {
		return projectFileExternalConflict(rec.Revision, revision)
	}
	return projectFileFailure(err)
}

func (b *boundProjectFiles) entryByPath(ctx context.Context, target string) (ProjectFileEntry, error) {
	files, _, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, []string{target})
	if err != nil {
		return ProjectFileEntry{}, projectFileFailure(err)
	}
	rec, found := files[target]
	if !found {
		return ProjectFileEntry{}, &DomainError{Status: 404, Code: "project_file_entry_not_found", Message: "写入已经完成，但这一条目的登记行没有查到", Wrapped: store.ErrProjectFileEntryNotFound}
	}
	return projectFileEntryFromRecord(rec, rec.Size, iso(rec.ModifiedAt)), nil
}

// projectFileFailure translates the sentinels that need no further facts to judge. Anything it does not
// recognise is returned exactly as it arrived, so the boundary's own switch keeps its precedence over the
// families this domain does not define — a cancelled request still earns the documented 408.
func projectFileFailure(err error) error {
	if err == nil {
		return nil
	}
	var de *DomainError
	if errors.As(err, &de) {
		return err
	}
	switch {
	case errors.Is(err, store.ErrProjectFileEntryNotFound):
		return &DomainError{Status: 404, Code: "project_file_entry_not_found", Message: "这个包里没有用这个 ID 登记过的文件条目", Wrapped: err}
	case errors.Is(err, store.ErrProjectFileDirectoryNotFound):
		return &DomainError{Status: 404, Code: "project_file_directory_not_found", Message: "这个包里没有用这个 ID 登记过的目录", Wrapped: err}
	case errors.Is(err, store.ErrProjectFileRecoveryRequired):
		// The verdict is written by the startup sweep and cleared by the next startup, so a client that
		// retries reaches the same answer. Saying so is the difference between a stall and a dead end.
		return &DomainError{Status: 409, Code: "project_file_recovery_required", Message: "项目文件正在等待启动核对的结果，只有进程重启能清除这个判定", Details: map[string]any{"reason": projectRecoveryReason, "retryable": false}, Wrapped: err}
	case errors.Is(err, resourcefs.ErrRecoveryConflict):
		return &DomainError{Status: 409, Code: "project_file_external_conflict", Message: "启动核对在磁盘上发现了记录之外的改动", Wrapped: err}
	case errors.Is(err, store.ErrProjectFileDirectoryConflict):
		return projectFileIdempotencyConflict("")
	case errors.Is(err, resourcefs.ErrReadOnly):
		return projectFileReadOnly("")
	case errors.Is(err, resourcefs.ErrTooLarge):
		return &DomainError{Status: 413, Code: "payload_too_large", Message: "这个文件超出了宿主允许的单文件上限", Wrapped: err}
	case errors.Is(err, resourcefs.ErrClosed), errors.Is(err, resourcefs.ErrNotReady):
		return &DomainError{Status: 503, Code: "not_ready", Message: "项目文件访问暂时不可用", Wrapped: err}
	case errors.Is(err, store.ErrInvalidArgument):
		return projectFileInvalidArgument("参数不符合项目文件契约")
	case errors.Is(err, store.ErrNotFound):
		return &DomainError{Status: 404, Code: "pack_not_found", Message: "没有找到这个包", Wrapped: err}
	case errors.Is(err, store.ErrConflict):
		return &DomainError{Status: 409, Code: "project_file_conflict", Message: "这个请求与项目文件当前的状态冲突", Wrapped: err}
	default:
		return err
	}
}

// ----------------------------------------------------------------------------- the DTO builders

func projectFileEntryFromRecord(rec store.ProjectFileEntryRecord, size int64, modifiedAt string) ProjectFileEntry {
	revision := rec.Revision
	mode := rec.Mode
	indexed := rec.Indexed
	return ProjectFileEntry{
		Kind:        "file",
		EntryID:     projectFileOptionalString(rec.EntryID),
		Path:        rec.Path,
		Name:        path.Base(rec.Path),
		Size:        size,
		Mode:        &mode,
		Revision:    &revision,
		Indexed:     &indexed,
		ModifiedAt:  modifiedAt,
		SourceID:    rec.SourceID,
		OperationID: rec.OperationID,
		Writable:    projectFileWritable(rec.Path),
	}
}

func projectFileDirectoryEntry(rec store.ProjectFileDirectoryRecord) ProjectFileEntry {
	return ProjectFileEntry{
		Writable:    projectFileWritable(rec.Path),
		Kind:        "directory",
		DirectoryID: projectFileOptionalString(rec.DirectoryID),
		Path:        rec.Path,
		Name:        path.Base(rec.Path),
		ModifiedAt:  iso(rec.CreatedAt),
	}
}

func projectFileOptionalString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// ----------------------------------------------------------------------------- the error builders

func projectFileInvalidArgument(message string) error {
	return &DomainError{Status: 400, Code: "invalid_argument", Message: message}
}

func projectFileIDError(entryID string) error {
	if entryID == "" || len(entryID) > projectFileMaxKeyLength {
		return projectFileInvalidArgument("entryId 必须是一个非空的不透明 ID")
	}
	return nil
}

func projectFileKeyError(key string) error {
	if key == "" || len(key) > projectFileMaxKeyLength {
		return projectFileInvalidArgument("Idempotency-Key 长度必须在 1 到 128 之间")
	}
	return nil
}

// projectFileNameError keeps a name a single entry name. ValidatePath on its own would accept "a/b", and
// the contract asks for one name per call, so a path-shaped name is a structural error rather than a
// directory that will be created implicitly.
func projectFileNameError(name string) error {
	if name == "" || strings.ContainsRune(name, '/') || resourcefs.ValidatePath(name) != nil {
		return projectFileInvalidArgument("name 必须是这一层里的一个条目名，不能是路径")
	}
	return nil
}

// projectFileReadOnly never spells the refused location: the contract forbids echoing the absolute path of
// a directory the host will not write into.
func projectFileReadOnly(name string) error {
	details := map[string]any{}
	if name != "" {
		details["path"] = name
	}
	return &DomainError{Status: 403, Code: "project_file_read_only", Message: "这个位置不在本宿主可写的目录里", Details: details, Wrapped: resourcefs.ErrReadOnly}
}

func projectFileRevisionConflict(expected string) error {
	return &DomainError{Status: 412, Code: "revision_conflict", Message: "If-Match 与这个条目登记的修订不符", Details: map[string]any{"expected": expected}}
}

func projectFileExternalConflict(expected, actual string) error {
	return &DomainError{Status: 409, Code: "project_file_external_conflict", Message: "磁盘上的字节与记录或请求里的期望修订不符，需要先核对未决改动",
		Details: map[string]any{"expected": expected, "actual": actual}, Wrapped: resourcefs.ErrConflict}
}

func projectFileOperationPending() error {
	return &DomainError{Status: 409, Code: "project_file_operation_pending", Message: "这条路径上还有一笔未确认的写入、移动或删除，稍后重试", Details: map[string]any{"retryable": true}, Wrapped: resourcefs.ErrConflict}
}

func projectFileTargetConflict(reason string) error {
	return &DomainError{Status: 409, Code: "project_file_conflict", Message: "目标位置已经无法容纳这个条目", Details: map[string]any{"reason": reason}, Wrapped: resourcefs.ErrConflict}
}

func projectFilePathUnusable(reason, target string) error {
	return &DomainError{Status: 422, Code: "project_file_path_unusable", Message: "路径形状合法，但磁盘上的它不能这样使用", Details: map[string]any{"reason": reason, "path": target}, Wrapped: resourcefs.ErrPath}
}

func projectFileIdempotencyConflict(key string) error {
	details := map[string]any{}
	if key != "" {
		details["idempotencyKey"] = key
	}
	return &DomainError{Status: 422, Code: "idempotency_conflict", Message: "这把幂等键已经被另一个请求用过，重放必须带着一模一样的参数", Details: details, Wrapped: store.ErrConflict}
}

// projectFileGone reports a retired identity. The path is only known when the caller has one; the entry id
// is what the caller addressed, so it is never part of the answer.
func projectFileGone(target string) error {
	details := map[string]any{}
	if target != "" {
		details["path"] = target
	}
	return &DomainError{Status: 410, Code: "project_file_gone", Message: "这个条目已经被删除，ID 不再复用", Details: details, Wrapped: store.ErrNotFound}
}

// ----------------------------------------------------------------------------- the small pure helpers

// projectChildPath spells a project path the way the module does: slash-separated, with the root as ".".
func projectChildPath(parent, name string) string {
	if parent == "" || parent == "." {
		return name
	}
	return parent + "/" + name
}

func projectFileFingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// isProjectFileFingerprint is the hexadecimal half of the contract's If-Match rule: 64 lowercase hex
// characters and nothing else. parseIfMatch's integer form stays the other half, untouched.
func isProjectFileFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if !strings.ContainsRune("0123456789abcdef", rune(value[i])) {
			return false
		}
	}
	return true
}
