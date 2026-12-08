package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Reference restore is part of the caller's atomic manifest transaction. Old
// sources/files remain as evidence; only their assembly membership is retired.
func (r *Repository) ReplaceVCSAssetReferences(ctx context.Context, packID string, assets []PackAssetRecord) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return ErrInvalidArgument
	}
	var active int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE pack_id=? AND status IN ('queued','leased','running','paused')`, packID).Scan(&active); err != nil {
		return err
	}
	if active > 0 {
		return ErrPackHasActiveTasks
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.assembly_asset',0) WHERE pack_id=? AND selection_id IS NULL AND json_extract(descriptor,'$.assembly_asset')=1 AND NOT (COALESCE(json_extract(descriptor,'$.project_root_id'),'')<>'' AND EXISTS(SELECT 1 FROM source_inputs i WHERE i.pack_id=pack_content_sources.pack_id AND i.source_id=pack_content_sources.id AND i.input_no=0 AND i.logical_path GLOB 'kubejs/data/*/recipe/*.json'))`, packID); err != nil {
		return err
	}
	for _, asset := range assets {
		if asset.PackID != packID {
			return ErrInvalidArgument
		}
		if err := r.RegisterPackAsset(ctx, asset); err != nil {
			return err
		}
	}
	return r.InvalidatePackGeneration(ctx, packID)
}

// PackAssetRecord is an explicitly registered non-mod assembly input. It uses
// the existing source/input/file model, rather than a synthetic pack_mods row.
type PackAssetRecord struct {
	ID, PackID, Kind, Name, LogicalPath, DownloadURL string
	File                                             PackScopedFile
	Required                                         bool
	Descriptor                                       json.RawMessage
	CreatedAt                                        int64
}

func (r *Repository) RegisterPackAsset(ctx context.Context, a PackAssetRecord) error {
	if a.Kind != "resourcepack" && a.Kind != "datapack" && a.Kind != "runtime" {
		return ErrInvalidArgument
	}
	if a.ID == "" || a.PackID == "" || a.LogicalPath == "" || !a.File.Verified {
		return ErrInvalidArgument
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.registerScopedFile(ctx, a.File, a.CreatedAt); err != nil {
			return err
		}
		desc, err := json.Marshal(map[string]any{"assembly_asset": true, "required": a.Required, "download_url": a.DownloadURL, "sha512": a.File.SHA512, "origin": json.RawMessage(a.Descriptor)})
		if err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO pack_content_sources(pack_id,id,kind,display_name,descriptor,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(pack_id,id) DO UPDATE SET kind=excluded.kind,display_name=excluded.display_name,descriptor=excluded.descriptor`, a.PackID, a.ID, a.Kind, a.Name, string(desc), a.CreatedAt); err != nil {
			return fmt.Errorf("register assembly asset: %w", err)
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance) VALUES(?,?,0,?,'primary',?,'{"verified":true}') ON CONFLICT(pack_id,source_id,input_no) DO UPDATE SET file_id=excluded.file_id,logical_path=excluded.logical_path,provenance=excluded.provenance`, a.PackID, a.ID, a.File.ID, a.LogicalPath); err != nil {
			return err
		}
		return tx.InvalidatePackGeneration(ctx, a.PackID)
	})
}

func (r *Repository) ListPackAssets(ctx context.Context, packID string) ([]PackAssetRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.kind,s.display_name,i.logical_path,COALESCE(json_extract(s.descriptor,'$.download_url'),''),COALESCE(json_extract(s.descriptor,'$.required'),1),s.descriptor,s.created_at,f.id,f.sha256,COALESCE(f.sha1,''),f.size_bytes,COALESCE(json_extract(s.descriptor,'$.sha512'),'') FROM pack_content_sources s JOIN source_inputs i ON i.pack_id=s.pack_id AND i.source_id=s.id AND i.input_no=0 JOIN file_objects f ON f.id=i.file_id WHERE s.pack_id=? AND s.selection_id IS NULL AND json_extract(s.descriptor,'$.assembly_asset')=1 ORDER BY i.logical_path`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PackAssetRecord, 0)
	for rows.Next() {
		var a PackAssetRecord
		var desc string
		var required int
		a.PackID = packID
		if err := rows.Scan(&a.ID, &a.Kind, &a.Name, &a.LogicalPath, &a.DownloadURL, &required, &desc, &a.CreatedAt, &a.File.ID, &a.File.SHA256, &a.File.SHA1, &a.File.SizeBytes, &a.File.SHA512); err != nil {
			return nil, err
		}
		a.Required = required != 0
		a.Descriptor = json.RawMessage(desc)
		a.File.Verified = true
		out = append(out, a)
	}
	return out, rows.Err()
}
