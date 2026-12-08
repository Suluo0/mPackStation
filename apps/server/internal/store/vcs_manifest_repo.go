package store

import (
	"context"
	"database/sql"
	"errors"
)

// ListVCSModIdentities includes removed rows so history restores the same member.
func (r *Repository) ListVCSModIdentities(ctx context.Context, packID string) ([]PackModRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,pack_id,source,COALESCE(project_id,''),COALESCE(version_id,''),display_name,file_name,COALESCE(sha1,''),status,required,added_at,updated_at,mirror_source,COALESCE(mirror_project_id,''),COALESCE(mirror_version_id,''),origin,COALESCE(mod_id,''),COALESCE(current_selection_id,''),COALESCE(category,''),COALESCE(description,'') FROM pack_mods WHERE pack_id=? AND origin<>'builtin' ORDER BY id`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PackModRecord{}
	for rows.Next() {
		v, err := scanPackMod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VCSManifestSelection finds a previously verified complete immutable input set.
// The selected primary pin must match the platform release as well as the bytes.
func (r *Repository) VCSManifestSelection(ctx context.Context, m PackModRecord, selectionID string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT s.id FROM pack_mod_selections s JOIN mod_versions v ON v.id=s.version_id
 WHERE s.pack_id=? AND s.pack_mod_id=? AND s.mod_id=? AND s.acquisition=? AND s.status='ready' AND v.status='ready'
 AND (?='' OR s.id=?) AND EXISTS(SELECT 1 FROM version_files vf JOIN file_objects f ON f.id=vf.file_id WHERE vf.version_id=v.id AND lower(f.sha1)=?)
 AND (?='local' OR EXISTS(SELECT 1 FROM selection_platform_pins pin JOIN platform_release_files rf ON rf.id=pin.release_file_id
 JOIN platform_releases rel ON rel.id=rf.release_id JOIN platform_projects p ON p.id=rel.project_id
 WHERE pin.pack_id=s.pack_id AND pin.selection_id=s.id AND pin.role='primary' AND p.platform=? AND p.external_project_id=? AND rel.external_version_id=?))
 ORDER BY s.created_at DESC,s.id DESC LIMIT 1`, m.PackID, m.ID, m.ModID, m.Source, selectionID, selectionID, m.SHA1, m.Source, m.Source, m.ProjectID, m.VersionID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// VerifyVCSManifestSelection checks the measured strong hash against the frozen
// primary input before a historical selection is reused.
func (r *Repository) VerifyVCSManifestSelection(ctx context.Context, packID, modID, selectionID, sha256 string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pack_mod_selections s JOIN version_files vf ON vf.version_id=s.version_id JOIN file_objects f ON f.id=vf.file_id WHERE s.pack_id=? AND s.pack_mod_id=? AND s.id=? AND f.sha256=?`, packID, modID, selectionID, sha256).Scan(&n)
	return n > 0, err
}

// ReplaceVCSManifestMembers restores only non-builtin members. Historical rows
// and selections are retained; all SQL and evidence run in the caller's transaction.
func (r *Repository) ReplaceVCSManifestMembers(ctx context.Context, packID string, mods []PackModRecord, at int64) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return errors.New("manifest restore requires transaction")
	}
	var active int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE pack_id=? AND status IN ('queued','leased','running','paused')`, packID).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return ErrPackHasActiveTasks
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET status='removed',updated_at=? WHERE pack_id=? AND origin<>'builtin' AND status<>'removed'`, at, packID); err != nil {
		return err
	}
	for _, m := range mods {
		if m.PackID != packID || m.ModID == "minecraft" || m.Origin == "builtin" {
			return ErrInvalidArgument
		}
		if err := r.EnsureModFolder(ctx, packID, m.Category, at); err != nil {
			return err
		}
		if m.ModID != "" {
			if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO mods(mod_id,display_name,kind) VALUES(?,?,'normal')`, m.ModID, m.DisplayName); err != nil {
				return err
			}
		}
		var owner, identity string
		err := r.db.QueryRowContext(ctx, `SELECT pack_id,COALESCE(mod_id,'') FROM pack_mods WHERE id=?`, m.ID).Scan(&owner, &identity)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && (owner != packID || (identity != "" && identity != m.ModID)) {
			return ErrConflict
		}
		_, err = r.db.ExecContext(ctx, `INSERT INTO pack_mods(id,pack_id,source,project_id,version_id,display_name,file_name,sha1,status,required,added_at,updated_at,mirror_source,mirror_project_id,mirror_version_id,origin,mod_id,category,description)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET source=excluded.source,project_id=excluded.project_id,version_id=excluded.version_id,display_name=excluded.display_name,file_name=excluded.file_name,sha1=excluded.sha1,status=excluded.status,required=excluded.required,updated_at=excluded.updated_at,mirror_source=excluded.mirror_source,mirror_project_id=excluded.mirror_project_id,mirror_version_id=excluded.mirror_version_id,origin=excluded.origin,mod_id=excluded.mod_id,current_selection_id=NULL,category=excluded.category,description=excluded.description WHERE pack_mods.pack_id=excluded.pack_id`,
			m.ID, packID, m.Source, nullString(m.ProjectID), nullString(m.VersionID), m.DisplayName, m.FileName, nullString(m.SHA1), m.Status, boolInt(m.Required), m.AddedAt, at, m.MirrorSource, nullString(m.MirrorProjectID), nullString(m.MirrorVersionID), m.Origin, nullString(m.ModID), m.Category, m.Description)
		if err != nil {
			return err
		}
	}
	return nil
}

// SetVCSManifestSelection restores an already verified selection pointer without
// changing immutable versions, inputs, platform pins or parse history.
func (r *Repository) SetVCSManifestSelection(ctx context.Context, packID, modID, selectionID, status string, at int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET current_selection_id=?,status=?,updated_at=? WHERE pack_id=? AND id=? AND origin<>'builtin'`, nullString(selectionID), status, at, packID, modID)
	return err
}
