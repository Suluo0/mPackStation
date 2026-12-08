package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type DirectoryCreateIntent struct {
	PackID, RootID, ID, Path, Payload, Proof, Status string
	CreatedAt                                        int64
}

const directoryCreateColumns = `pack_id,root_id,id,path,payload_sha256,proof,status,created_at`

func scanDirectoryCreate(scanner interface{ Scan(...any) error }) (DirectoryCreateIntent, error) {
	var d DirectoryCreateIntent
	err := scanner.Scan(&d.PackID, &d.RootID, &d.ID, &d.Path, &d.Payload, &d.Proof, &d.Status, &d.CreatedAt)
	return d, err
}
func (j *ProjectFileJournal) PrepareDirectoryCreate(ctx context.Context, scope, id, path, payload, proof string) (DirectoryCreateIntent, bool, error) {
	var stored DirectoryCreateIntent
	reused := false
	if len(id) == 0 || len(id) > 128 || resourcefs.ValidatePath(path) != nil || len(payload) != 64 || !isLowerHex(payload) || len(proof) != 32 || !isLowerHex(proof) {
		return stored, false, ErrInvalidArgument
	}
	err := j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		if err := j.recoveryGate(ctx, tx); err != nil {
			return err
		}
		previous, err := scanDirectoryCreate(tx.db.QueryRowContext(ctx, `SELECT `+directoryCreateColumns+` FROM project_file_directory_creates WHERE pack_id=? AND root_id=? AND id=?`, j.packID, j.rootID, id))
		if err == nil {
			if previous.Path != path || previous.Payload != payload {
				return ErrProjectFileDirectoryConflict
			}
			stored, reused = previous, true
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		key := strings.ToLower(path)
		pending, err := j.unfinishedPaths(ctx, tx, key, key)
		if err != nil {
			return err
		}
		if pending != 0 {
			return resourcefs.ErrConflict
		}
		if _, known, err := j.entryAt(ctx, tx, path); err != nil {
			return err
		} else if known {
			return resourcefs.ErrConflict
		}
		stored = DirectoryCreateIntent{PackID: j.packID, RootID: j.rootID, ID: id, Path: path, Payload: payload, Proof: proof, Status: "prepared", CreatedAt: j.now().UnixMilli()}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_directory_creates(pack_id,root_id,id,path,path_key,payload_sha256,proof,status,created_at)
			VALUES(?,?,?,?,?,?,?,'prepared',?)`, stored.PackID, stored.RootID, stored.ID, stored.Path, key, stored.Payload, stored.Proof, stored.CreatedAt)
		return err
	})
	return stored, reused, err
}

func (j *ProjectFileJournal) FinishDirectoryCreate(ctx context.Context, intent DirectoryCreateIntent) (ProjectFileDirectoryRecord, error) {
	var result ProjectFileDirectoryRecord
	err := j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, intent.RootID, true); err != nil {
			return err
		}
		current, err := scanDirectoryCreate(tx.db.QueryRowContext(ctx, `SELECT `+directoryCreateColumns+` FROM project_file_directory_creates WHERE pack_id=? AND root_id=? AND id=?`, j.packID, j.rootID, intent.ID))
		if err != nil {
			return err
		}
		if current.Path != intent.Path || current.Payload != intent.Payload || current.Proof != intent.Proof || current.Status == "conflict" {
			return resourcefs.ErrConflict
		}
		if current.Status == "complete" {
			result, err = tx.ProjectFileDirectoryByPath(ctx, j.packID, j.rootID, intent.Path)
			return err
		}
		result, _, err = tx.RegisterProjectFileDirectory(ctx, ProjectFileDirectoryRecord{
			PackID: j.packID, RootID: j.rootID, DirectoryID: NewProjectFileDirectoryID(j.packID, j.rootID, intent.Path),
			Path: intent.Path, OriginKey: intent.ID, PayloadSHA256: intent.Payload, CreatedAt: intent.CreatedAt,
		})
		if err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `UPDATE project_file_directory_creates SET status='complete' WHERE pack_id=? AND root_id=? AND id=? AND status='prepared'`, j.packID, j.rootID, intent.ID)
		return err
	})
	return result, err
}

func (j *ProjectFileJournal) ConflictDirectoryCreate(ctx context.Context, intent DirectoryCreateIntent) error {
	_, err := j.repo.db.ExecContext(ctx, `UPDATE project_file_directory_creates SET status='conflict'
		WHERE pack_id=? AND root_id=? AND id=? AND proof=? AND status='prepared'`, j.packID, j.rootID, intent.ID, intent.Proof)
	return err
}

func (r *Repository) PendingDirectoryCreates(ctx context.Context) ([]DirectoryCreateIntent, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+directoryCreateColumns+` FROM project_file_directory_creates WHERE status='prepared' ORDER BY created_at,pack_id,root_id,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []DirectoryCreateIntent
	for rows.Next() {
		intent, err := scanDirectoryCreate(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, intent)
	}
	return found, rows.Err()
}
