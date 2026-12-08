package store

import (
	"context"
	"path"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type ProjectObservationCursor struct{ PackID, RootID, Path string }
type ProjectObservationCandidate struct {
	ProjectObservationCursor
	Entry ProjectFileEntryRecord
}

// ProjectObservationCandidates advances in stable keyset order over registered
// files only. Unregistered trees are never traversed by the reconciler.
func (r *Repository) ProjectObservationCandidates(ctx context.Context, after ProjectObservationCursor, limit int) ([]ProjectObservationCandidate, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT e.pack_id,e.root_id,`+projectFileEntryColumns+`
		FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id
		JOIN project_roots pr ON pr.pack_id=e.pack_id AND pr.id=e.root_id
		JOIN packs p ON p.id=e.pack_id
		WHERE (e.pack_id,e.root_id,e.path)>(?,?,?) AND p.status='active' AND pr.writable=1
		ORDER BY e.pack_id,e.root_id,e.path LIMIT ?`, after.PackID, after.RootID, after.Path, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []ProjectObservationCandidate
	for rows.Next() {
		var candidate ProjectObservationCandidate
		e := &candidate.Entry
		if err := rows.Scan(&candidate.PackID, &candidate.RootID, &e.Path, &e.EntryID, &e.FileID, &e.SourceID, &e.Revision, &e.Size, &e.Mode, &e.ModifiedAt, &e.OperationID, &e.Indexed); err != nil {
			return nil, err
		}
		candidate.Path = e.Path
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

// ObserveExternalProjectDelete retires a previously observed entry without
// asking the filesystem to delete anything. Both journal steps are committed
// together, so the scanner cannot create an orphan physical removal intent.
func (j *ProjectFileJournal) ObserveExternalProjectDelete(ctx context.Context, scope string, original ProjectFileEntryRecord, id, token string) error {
	return j.repo.WithTx(ctx, func(tx *Repository) error {
		if err := j.authorize(ctx, tx, scope, true); err != nil {
			return err
		}
		current, err := scanProjectFileEntry(tx.db.QueryRowContext(ctx, `SELECT `+projectFileEntryColumns+`
			FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id
			WHERE e.pack_id=? AND e.root_id=? AND e.path=?`, j.packID, j.rootID, original.Path))
		if err != nil {
			return err
		}
		if current.EntryID != original.EntryID || current.Revision != original.Revision || current.OperationID != original.OperationID {
			return resourcefs.ErrConflict
		}
		invocation := *j
		invocation.repo = tx
		intent := resourcefs.DeleteOperation{
			ID: id, Path: original.Path, Revision: original.Revision, Size: original.Size,
			Recovery: path.Join(path.Dir(original.Path), "."+path.Base(original.Path)+".resourcefs-"+token+".deleted"),
		}
		if err := invocation.PrepareDelete(ctx, scope, intent); err != nil {
			return err
		}
		return invocation.CompleteDelete(ctx, scope, intent, resourcefs.File{Path: intent.Path, Revision: intent.Revision, Size: intent.Size})
	})
}
