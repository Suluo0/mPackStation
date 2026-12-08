package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

type PackImportOverride struct {
	Group       string
	ArchiveOnly bool
	Asset       PackAssetRecord
}

// RegisterPackImportOverride preserves side-specific inputs with the existing
// source/input/file identity tables. They are separate from editable assets.
func (r *Repository) RegisterPackImportOverride(ctx context.Context, v PackImportOverride) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		a := v.Asset
		if v.ArchiveOnly {
			var existing string
			err := tx.db.QueryRowContext(ctx, `SELECT file_id FROM source_inputs
				WHERE pack_id=? AND source_id=? AND input_no=0`, a.PackID, a.ID).Scan(&existing)
			if err == nil && existing != a.File.ID {
				return ErrConflict
			}
			if err != nil && err != sql.ErrNoRows {
				return err
			}
		}
		if err := tx.registerScopedFile(ctx, a.File, a.CreatedAt); err != nil {
			return err
		}
		info, err := json.Marshal(map[string]any{"import_override_group": v.Group, "archive_only": v.ArchiveOnly, "sha512": a.File.SHA512})
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO pack_content_sources(pack_id,id,kind,display_name,descriptor,created_at)
			VALUES(?,?,'runtime',?,?,?) ON CONFLICT(pack_id,id) DO UPDATE SET descriptor=excluded.descriptor`,
			a.PackID, a.ID, a.Name, string(info), a.CreatedAt); err != nil {
			return err
		}
		_, err = tx.db.ExecContext(ctx, `INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance)
			VALUES(?,?,0,?,'archive_override',?,'{"verified":true}')
			ON CONFLICT(pack_id,source_id,input_no) DO UPDATE SET file_id=excluded.file_id,logical_path=excluded.logical_path`,
			a.PackID, a.ID, a.File.ID, a.LogicalPath)
		return err
	})
}

func (r *Repository) ListPackImportOverrides(ctx context.Context, packID string) ([]PackImportOverride, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.display_name,i.logical_path,f.id,f.sha256,COALESCE(f.sha1,''),f.size_bytes,
		json_extract(s.descriptor,'$.sha512'),json_extract(s.descriptor,'$.import_override_group'),json_extract(s.descriptor,'$.archive_only')
		FROM pack_content_sources s JOIN source_inputs i ON i.pack_id=s.pack_id AND i.source_id=s.id AND i.role='archive_override'
		JOIN file_objects f ON f.id=i.file_id WHERE s.pack_id=? ORDER BY i.logical_path,s.id`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []PackImportOverride
	for rows.Next() {
		var v PackImportOverride
		a := &v.Asset
		a.PackID, a.File.Verified = packID, true
		if err := rows.Scan(&a.ID, &a.Name, &a.LogicalPath, &a.File.ID, &a.File.SHA256, &a.File.SHA1, &a.File.SizeBytes,
			&a.File.SHA512, &v.Group, &v.ArchiveOnly); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
