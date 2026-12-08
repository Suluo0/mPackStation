package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ErrProjectFileRegistrationKeyConflict rejects reuse for a different request.
var ErrProjectFileRegistrationKeyConflict = errors.New("project registration key conflict")

// ProjectObservedEntry is an observation made outside the database transaction.
// PreviousRevision is the registered version captured before inspecting disk.
type ProjectObservedEntry struct {
	Path             string
	Directory        bool
	File             resourcefs.File
	PreviousRevision string
}

// ProjectFileRegistrationReceipt is durable metadata from an atomic registration.
// It does not promise the mutable disk still contains those bytes when replayed.
type ProjectFileRegistrationReceipt struct {
	Files               []ProjectFileEntryRecord
	Directories         []ProjectFileDirectoryRecord
	DirectoryModifiedAt map[string]int64
}

func registrationReceipt(ctx context.Context, r *Repository, packID, rootID, id, payload string) (ProjectFileRegistrationReceipt, bool, error) {
	var result ProjectFileRegistrationReceipt
	var storedPayload, body string
	err := r.db.QueryRowContext(ctx, `SELECT payload_sha256,result_json FROM project_file_registration_batches WHERE pack_id=? AND root_id=? AND id=?`, packID, rootID, id).Scan(&storedPayload, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, nil
	}
	if err != nil {
		return result, false, err
	}
	if storedPayload != payload {
		return result, false, ErrProjectFileRegistrationKeyConflict
	}
	err = json.Unmarshal([]byte(body), &result)
	return result, err == nil, err
}

// RegistrationReceipt allows a replay to return without touching selected files.
func (j *ProjectFileJournal) RegistrationReceipt(ctx context.Context, scope, id, payload string) (ProjectFileRegistrationReceipt, bool, error) {
	if id == "" || len(id) > 128 || len(payload) != 64 || !isLowerHex(payload) {
		return ProjectFileRegistrationReceipt{}, false, ErrInvalidArgument
	}
	if err := j.authorize(ctx, j.repo, scope, true); err != nil {
		return ProjectFileRegistrationReceipt{}, false, err
	}
	if err := j.recoveryGate(ctx, j.repo); err != nil {
		return ProjectFileRegistrationReceipt{}, false, err
	}
	return registrationReceipt(ctx, j.repo, j.packID, j.rootID, id, payload)
}

// RegisterObservedEntries atomically admits observations and identities into the
// existing source/change workflow. It never reads, writes or stages disk content.
func (j *ProjectFileJournal) RegisterObservedEntries(ctx context.Context, scope, id, payload string, entries []ProjectObservedEntry) (ProjectFileRegistrationReceipt, bool, error) {
	result := ProjectFileRegistrationReceipt{Files: []ProjectFileEntryRecord{}, Directories: []ProjectFileDirectoryRecord{}, DirectoryModifiedAt: map[string]int64{}}
	reused := false
	if id == "" || len(id) > 128 || len(payload) != 64 || !isLowerHex(payload) || len(entries) < 1 || len(entries) > 20 {
		return result, false, ErrInvalidArgument
	}
	seen := map[string]bool{}
	var bytes int64
	for _, e := range entries {
		if err := resourcefs.ValidatePath(e.Path); err != nil {
			return result, false, ErrInvalidArgument
		}
		key := strings.ToLower(e.Path)
		if seen[key] {
			return result, false, ErrInvalidArgument
		}
		seen[key] = true
		if e.PreviousRevision != "" && (len(e.PreviousRevision) != 64 || !isLowerHex(e.PreviousRevision)) {
			return result, false, ErrInvalidArgument
		}
		if !e.Directory && (e.File.Path != e.Path || len(e.File.Revision) != 64 || !isLowerHex(e.File.Revision) || e.File.Size < 0 || e.File.Size > 16<<20 || e.File.Mode.Perm() != e.File.Mode) {
			return result, false, ErrInvalidArgument
		}
		if !e.Directory {
			bytes += e.File.Size
			if bytes > 64<<20 {
				return result, false, resourcefs.ErrTooLarge
			}
		}
	}
	err := j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		if err := j.recoveryGate(ctx, tx); err != nil {
			return err
		}
		old, found, err := registrationReceipt(ctx, tx, j.packID, j.rootID, id, payload)
		if err != nil {
			return err
		}
		if found {
			result = old
			reused = true
			return nil
		}
		at := j.now().UnixMilli()
		changed := false
		for _, e := range entries {
			count, err := j.unfinishedPaths(ctx, tx, strings.ToLower(e.Path), strings.ToLower(e.Path))
			if err != nil {
				return err
			}
			if count > 0 {
				return resourcefs.ErrConflict
			}
			if e.Directory {
				rec, err := tx.ProjectFileDirectoryByPath(ctx, j.packID, j.rootID, e.Path)
				if errors.Is(err, ErrProjectFileDirectoryNotFound) {
					rec, _, err = tx.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{PackID: j.packID, RootID: j.rootID, DirectoryID: NewProjectFileDirectoryID(j.packID, j.rootID, e.Path), Path: e.Path, CreatedAt: at})
				}
				if err != nil {
					return err
				}
				if rec.Path != e.Path {
					return resourcefs.ErrConflict
				}
				result.Directories = append(result.Directories, rec)
				result.DirectoryModifiedAt[e.Path] = e.File.ModifiedAt.UnixMilli()
				continue
			}
			before, known, err := j.current(ctx, tx, e.Path)
			if err != nil {
				return err
			}
			if before != e.PreviousRevision {
				return resourcefs.ErrConflict
			}
			if !known || before != e.File.Revision {
				fileID, err := tx.projectFileObject(ctx, e.File.Revision, e.File.Size, at)
				if err != nil {
					return err
				}
				sourceID, err := j.bindSource(ctx, tx, e.Path, fileID, at)
				if err != nil {
					return err
				}
				_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_entries(pack_id,root_id,path,path_key,file_id,source_id,mode,modified_at,updated_at,entry_id) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pack_id,root_id,path) DO UPDATE SET file_id=excluded.file_id,source_id=excluded.source_id,mode=excluded.mode,modified_at=excluded.modified_at,updated_at=excluded.updated_at,entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`, j.packID, j.rootID, e.Path, strings.ToLower(e.Path), fileID, sourceID, int64(e.File.Mode.Perm()), e.File.ModifiedAt.UnixMilli(), at, projectFileEntryID(j.packID, j.rootID, e.Path, e.File.Revision))
				if err != nil {
					return err
				}
				observationID := NewScopedID("pobserve", j.packID, j.rootID+"\x00"+id+"\x00"+e.Path)
				_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_observations(pack_id,root_id,id,batch_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?,?,?,?,?)`, j.packID, j.rootID, observationID, id, e.Path, before, fileID, at)
				if err != nil {
					return err
				}
				if _, err = tx.db.ExecContext(ctx, `UPDATE project_file_changes SET status='superseded' WHERE pack_id=? AND root_id=? AND path=? AND file_id<>? AND status='pending'`, j.packID, j.rootID, e.Path, fileID); err != nil {
					return err
				}
				inserted, err := tx.db.ExecContext(ctx, `INSERT INTO project_file_changes(pack_id,root_id,observation_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?,?,?,?)`, j.packID, j.rootID, observationID, e.Path, before, fileID, at)
				if err != nil {
					return err
				}
				sequence, err := inserted.LastInsertId()
				if err != nil {
					return err
				}
				if err = tx.AddOutbox(ctx, NewScopedID("project-observe-event", j.packID, observationID), j.packID, "project-file", sourceID, "project.file.observed", map[string]any{"rootId": j.rootID, "path": e.Path, "revision": e.File.Revision, "sequence": sequence}, at); err != nil {
					return err
				}
				changed = true
			} else {
				// Old schema rows can lack identity even when content is unchanged.
				_, err = tx.db.ExecContext(ctx, `UPDATE project_file_entries SET entry_id=COALESCE(entry_id,?),mode=?,modified_at=?,updated_at=? WHERE pack_id=? AND root_id=? AND path=?`, projectFileEntryID(j.packID, j.rootID, e.Path, e.File.Revision), int64(e.File.Mode.Perm()), e.File.ModifiedAt.UnixMilli(), at, j.packID, j.rootID, e.Path)
				if err != nil {
					return err
				}
			}
			row, err := scanProjectFileEntry(tx.db.QueryRowContext(ctx, `SELECT `+projectFileEntryColumns+` FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id WHERE e.pack_id=? AND e.root_id=? AND e.path=?`, j.packID, j.rootID, e.Path))
			if err != nil {
				return err
			}
			result.Files = append(result.Files, row)
		}
		if changed {
			if _, err = tx.db.ExecContext(ctx, `UPDATE packs SET config_revision=config_revision+1,last_edited_at=? WHERE id=?`, at, j.packID); err != nil {
				return err
			}
		}
		body, err := json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_registration_batches(pack_id,root_id,id,payload_sha256,result_json,created_at) VALUES(?,?,?,?,?,?)`, j.packID, j.rootID, id, payload, string(body), at)
		return err
	})
	if err != nil {
		return ProjectFileRegistrationReceipt{}, false, err
	}
	return result, reused, nil
}
