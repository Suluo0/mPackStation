package store

import (
	"context"
	"database/sql"
	"errors"
)

// VCSBackupRecord identifies bytes authorized by a committed pack audit receipt.
// ID is a JSON tuple; service exposes an opaque encoding, never a filesystem path.
type VCSBackupRecord struct {
	ID, Path, Hash, Side, Origin, Label string
	CreatedAt                           int64
}

// Normalize old deletion receipts and both sides of conflict/recreation receipts.
// Backups written before a failed transaction are deliberately absent here.
const vcsBackupRowsSQL = `WITH backup_rows AS (
 SELECT json_array(a.id,b.key,s.key) AS id,a.pack_id,b.key AS path,s.value AS hash,s.key AS side,a.action AS origin,
 COALESCE(json_extract(b.value,'$.label'),b.key) AS label,a.created_at
 FROM audit_events a,json_each(a.detail,'$.backups') b,json_each(b.value) s
 WHERE a.action='vcs.resolve' AND s.key IN('workspace','external') AND s.type='text' AND s.value<>''
 UNION ALL
 SELECT json_array(a.id,CASE WHEN a.action='content.delete' THEN 'content/'||json_extract(a.detail,'$.document_id')||'.json' ELSE 'quests/book.json' END,'workspace'),a.pack_id,
 CASE WHEN a.action='content.delete' THEN 'content/'||json_extract(a.detail,'$.document_id')||'.json' ELSE 'quests/book.json' END,
 json_extract(a.detail,'$.backup'),'workspace',a.action,COALESCE(json_extract(a.detail,'$.label'),''),a.created_at
 FROM audit_events a WHERE a.action IN('content.delete','quest.delete') AND COALESCE(json_extract(a.detail,'$.backup'),'')<>''
 UNION ALL
 SELECT json_array(a.id,CASE WHEN a.action='content.delete' THEN 'content/'||json_extract(a.detail,'$.document_id')||'.json' ELSE 'quests/book.json' END,'external'),a.pack_id,
 CASE WHEN a.action='content.delete' THEN 'content/'||json_extract(a.detail,'$.document_id')||'.json' ELSE 'quests/book.json' END,
 json_extract(a.detail,'$.external_backup'),'external',a.action,COALESCE(json_extract(a.detail,'$.label'),''),a.created_at
 FROM audit_events a WHERE a.action IN('content.delete','quest.delete') AND COALESCE(json_extract(a.detail,'$.external_backup'),'')<>''
 UNION ALL
 SELECT json_array(a.id,json_extract(a.detail,'$.path'),'workspace'),a.pack_id,json_extract(a.detail,'$.path'),json_extract(a.detail,'$.backup'),'workspace',a.action,
 COALESCE(json_extract(a.detail,'$.label'),''),a.created_at
 FROM audit_events a WHERE a.action='vcs.backup_restore' AND COALESCE(json_extract(a.detail,'$.backup'),'')<>''
 ) `

// ListVCSBackups uses stable keyset pagination, scoped before filtering/limiting.
func (r *Repository) ListVCSBackups(ctx context.Context, packID, query string, beforeAt int64, beforeID string, limit int) ([]VCSBackupRecord, error) {
	rows, err := r.db.QueryContext(ctx, vcsBackupRowsSQL+`SELECT id,path,hash,side,origin,label,created_at FROM backup_rows
 WHERE pack_id=? AND instr(lower(path||' '||label),lower(?))>0 AND (?='' OR created_at<? OR (created_at=? AND id<?))
 ORDER BY created_at DESC,id DESC LIMIT ?`, packID, query, beforeID, beforeAt, beforeAt, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VCSBackupRecord{}
	for rows.Next() {
		var v VCSBackupRecord
		if err := rows.Scan(&v.ID, &v.Path, &v.Hash, &v.Side, &v.Origin, &v.Label, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetVCSBackup refuses hashes/receipts owned only by another pack.
func (r *Repository) GetVCSBackup(ctx context.Context, packID, id string) (VCSBackupRecord, error) {
	var v VCSBackupRecord
	err := r.db.QueryRowContext(ctx, vcsBackupRowsSQL+`SELECT id,path,hash,side,origin,label,created_at FROM backup_rows WHERE pack_id=? AND id=?`, packID, id).Scan(&v.ID, &v.Path, &v.Hash, &v.Side, &v.Origin, &v.Label, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// RecordVCSBackupRestore ties the source receipt and prior workspace bytes to
// the same transaction as the recovered draft.
func (r *Repository) RecordVCSBackupRestore(ctx context.Context, packID, sourceID, path, label, backup, requestID string, at int64) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return errors.New("backup restore requires transaction")
	}
	return addP6Evidence(ctx, r, packID, requestID, at, "content", "vcs.backup_restore", "pack", packID, "vcs.backup_restored", map[string]any{"source": sourceID, "path": path, "label": label, "backup": backup})
}
