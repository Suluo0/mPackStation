package store

import (
	"context"
	"database/sql"
	"errors"
)

// CacheFileReceipt identifies owned bytes, not a path supplied by a caller.
type CacheFileReceipt struct {
	Kind, Key, Path, SHA256 string
	Size, Stamp             int64
}

// Protect every file object, including indirect version, parser, project,
// icon and release references. Only dual-digest entries in our CAS qualify.
// In particular jar://, project paths and external archive paths are not CAS.
const unreferencedJar = `
 j.file_path='blobs/'||substr(j.sha1,1,2)||'/'||j.sha1
 AND j.sha1 NOT GLOB '*[^a-f0-9]*' AND length(j.sha256)=64 AND j.sha256 NOT GLOB '*[^a-f0-9]*'
 AND NOT EXISTS(SELECT 1 FROM pack_mods m WHERE m.sha1=j.sha1)
 AND NOT EXISTS(SELECT 1 FROM file_objects f WHERE f.sha1=j.sha1 OR f.sha256=j.sha256)
 AND NOT EXISTS(SELECT 1 FROM file_locations l WHERE l.location=j.file_path)
 AND NOT EXISTS(SELECT 1 FROM remote_cache c WHERE c.payload_path=j.file_path)
 AND NOT EXISTS(SELECT 1 FROM jar_index k WHERE k.file_path=j.file_path AND k.sha1<>j.sha1)
 AND NOT EXISTS(SELECT 1 FROM import_previews i WHERE i.input_hash=j.sha256 OR i.staged_path=j.file_path)
 AND NOT EXISTS(SELECT 1 FROM pack_locks l WHERE instr(lower(l.snapshot_json),j.sha1)>0 OR instr(lower(l.snapshot_json),j.sha256)>0)
 AND NOT EXISTS(SELECT 1 FROM pack_version_inputs v WHERE v.input_hash=j.sha256 OR instr(lower(v.payload),j.sha1)>0 OR instr(lower(v.payload),j.sha256)>0)
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.payload_path=j.file_path OR
    (t.status IN ('queued','leased','running','paused') AND (instr(lower(t.payload),j.sha1)>0 OR instr(lower(t.payload),j.sha256)>0)))
 AND NOT EXISTS(SELECT 1 FROM mod_content_runs m WHERE m.sha1=j.sha1)`

// ObserveBlobGrace starts or cancels the waiting period in the fenced GC task.
func (r *Repository) ObserveBlobGrace(ctx context.Context, now, deadline int64) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM blob_grace WHERE sha1 IN (
 SELECT j.sha1 FROM jar_index j JOIN blob_grace g ON g.sha1=j.sha1 WHERE NOT (`+unreferencedJar+`) LIMIT 128)`); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO blob_grace(sha1,first_unreferenced_at,delete_after)
 SELECT j.sha1,?,? FROM jar_index j WHERE NOT EXISTS(SELECT 1 FROM blob_grace g WHERE g.sha1=j.sha1)
 AND `+unreferencedJar+` ORDER BY j.sha1 LIMIT 128`, now, deadline)
	return err
}

const expiredJarFiles = `SELECT 'jar',j.sha1,j.file_path,j.sha256,j.size_bytes,g.delete_after FROM blob_grace g
 JOIN jar_index j ON j.sha1=g.sha1 WHERE g.delete_after<=? AND g.delete_after-g.first_unreferenced_at>=604800000 AND g.last_error='' AND ` + unreferencedJar

// Keep the provider's stale-on-error window. An ambiguous, non-canonical or
// shared path is never a deletion authority.
const expiredRemoteFiles = `SELECT 'remote',c.cache_key,c.payload_path,c.payload_sha256,c.size_bytes,c.fetched_at
 FROM remote_cache c WHERE c.fetched_at>=0 AND c.fetched_at+c.ttl_seconds*1000+86400000<=?
 AND c.provider IN ('modrinth','curseforge') AND length(c.payload_sha256)=64 AND c.payload_sha256 NOT GLOB '*[^a-f0-9]*'
 AND c.payload_path='provider-cache/'||c.provider||'/'||c.payload_sha256
 AND NOT EXISTS(SELECT 1 FROM remote_cache other WHERE other.payload_path=c.payload_path AND other.cache_key<>c.cache_key)
 AND NOT EXISTS(SELECT 1 FROM file_locations l WHERE l.location=c.payload_path)
 AND NOT EXISTS(SELECT 1 FROM jar_index j WHERE j.file_path=c.payload_path)
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.payload_path=c.payload_path)
 AND NOT EXISTS(SELECT 1 FROM import_previews i WHERE i.staged_path=c.payload_path)`

// CollectibleCacheFiles reads a bounded page for each independent cache.
func (r *Repository) CollectibleCacheFiles(ctx context.Context, now int64) ([]CacheFileReceipt, error) {
	var out []CacheFileReceipt
	for _, query := range []string{expiredJarFiles, expiredRemoteFiles, expiredIconFiles} {
		rows, err := r.db.QueryContext(ctx, query+" ORDER BY 6,2 LIMIT 16", now)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var f CacheFileReceipt
			if err := rows.Scan(&f.Kind, &f.Key, &f.Path, &f.SHA256, &f.Size, &f.Stamp); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, f)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CacheFileStillCollectible repeats every reachability check under the writer lock.
func (r *Repository) CacheFileStillCollectible(ctx context.Context, f CacheFileReceipt, now int64) (bool, error) {
	query := expiredJarFiles + " AND j.sha1=?"
	if f.Kind == "icon" {
		query = expiredIconFiles + " WHERE path=?2"
	}
	if f.Kind == "remote" {
		query = expiredRemoteFiles + " AND c.cache_key=?"
	}
	var got CacheFileReceipt
	err := r.db.QueryRowContext(ctx, query, now, f.Key).Scan(&got.Kind, &got.Key, &got.Path, &got.SHA256, &got.Size, &got.Stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return f == got, err
}

// FinishCacheFileGC retires only the claim revalidated in the same transaction.
func (r *Repository) FinishCacheFileGC(ctx context.Context, f CacheFileReceipt, reason string) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return ErrInvalidArgument
	}
	var res sql.Result
	var err error
	switch {
	case f.Kind == "icon":
		return r.finishIconFileGC(ctx, f, reason)
	case f.Kind == "remote":
		res, err = r.db.ExecContext(ctx, "DELETE FROM remote_cache WHERE cache_key=? AND payload_path=? AND payload_sha256=? AND fetched_at=?", f.Key, f.Path, f.SHA256, f.Stamp)
	case f.Kind != "jar":
		return ErrInvalidArgument
	case reason != "":
		res, err = r.db.ExecContext(ctx, "UPDATE blob_grace SET last_error=?,attempts=attempts+1 WHERE sha1=? AND delete_after=?", reason, f.Key, f.Stamp)
	default:
		res, err = r.db.ExecContext(ctx, "DELETE FROM jar_index WHERE sha1=? AND file_path=? AND sha256=?", f.Key, f.Path, f.SHA256)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}
