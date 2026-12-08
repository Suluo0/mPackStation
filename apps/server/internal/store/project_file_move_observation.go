package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// recordMovedPathObservation records the verified location/version after a move,
// using the same observation/event protocol as initial file admission. This is
// called only inside CompleteRename's transaction: failure leaves the recoverable
// move intent unacknowledged, rather than losing re-index work after a disk move.
func (j *ProjectFileJournal) recordMovedPathObservation(ctx context.Context, tx *Repository, op resourcefs.RenameOperation, source projectFileEntry, at int64) (int64, error) {
	batchID := NewScopedID("pmove-index", j.packID, j.rootID+"\x00"+op.ID)
	observationID := NewScopedID("pobserve", j.packID, batchID+"\x00"+op.To)
	_, err := tx.db.ExecContext(ctx, `INSERT INTO project_file_observations(pack_id,root_id,id,batch_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?,?,?,?,?)`, j.packID, j.rootID, observationID, batchID, op.To, op.Revision, source.fileID, at)
	if err != nil {
		return 0, err
	}
	inserted, err := tx.db.ExecContext(ctx, `INSERT INTO project_file_changes(pack_id,root_id,observation_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?,?,?,?)`, j.packID, j.rootID, observationID, op.To, op.Revision, source.fileID, at)
	if err != nil {
		return 0, err
	}
	sequence, err := inserted.LastInsertId()
	if err != nil {
		return 0, err
	}
	row, err := scanProjectFileEntry(tx.db.QueryRowContext(ctx, `SELECT `+projectFileEntryColumns+` FROM project_file_entries e JOIN file_objects f ON f.id=e.file_id WHERE e.pack_id=? AND e.root_id=? AND e.path=?`, j.packID, j.rootID, op.To))
	if err != nil {
		return 0, err
	}
	receipt, err := json.Marshal(ProjectFileRegistrationReceipt{Files: []ProjectFileEntryRecord{row}, Directories: []ProjectFileDirectoryRecord{}, DirectoryModifiedAt: map[string]int64{}})
	if err != nil {
		return 0, err
	}
	payload, _ := json.Marshal([]any{"moved", op.ID, op.From, op.To, op.Revision})
	sum := sha256.Sum256(payload)
	_, err = tx.db.ExecContext(ctx, `INSERT INTO project_file_registration_batches(pack_id,root_id,id,payload_sha256,result_json,created_at) VALUES(?,?,?,?,?,?)`, j.packID, j.rootID, batchID, hex.EncodeToString(sum[:]), string(receipt), at)
	return sequence, err
}
