package store

import (
	"context"
	"errors"
)

// Require a released receipt for every extent, including extents belonging to
// other packs. A direct reference or unknown address protects the entire shard.
// The location index allows the commit check to examine just one physical file.
const expiredIconFiles = `WITH candidates(path) AS (
 SELECT DISTINCT substr(location,1,76) FROM released_icon_locations
 WHERE last_error='' AND released_at<=?1-604800000
), eligible AS (
 SELECT c.path, max(r.released_at) AS stamp,
 CASE WHEN length(c.path)=76 THEN substr(c.path,13) ELSE min(f.sha256) END AS digest,
 CASE WHEN length(c.path)=76 THEN -1 ELSE min(f.size_bytes) END AS size
 FROM candidates c CROSS JOIN file_locations l ON substr(l.location,1,76)=c.path
 JOIN file_objects f ON f.id=l.file_id
 LEFT JOIN released_icon_locations r ON r.file_id=l.file_id AND r.location=l.location
 WHERE NOT EXISTS(SELECT 1 FROM jar_index j WHERE j.file_path=c.path)
 AND NOT EXISTS(SELECT 1 FROM remote_cache m WHERE m.payload_path=c.path)
 AND NOT EXISTS(SELECT 1 FROM import_previews i WHERE i.staged_path=c.path)
 AND NOT EXISTS(SELECT 1 FROM tasks t WHERE t.payload_path=c.path)
 AND NOT EXISTS(SELECT 1 FROM catalog_generations WHERE status='building')
 GROUP BY c.path
 HAVING count(*)<=4096 AND min(CASE WHEN r.released_at<=?1-604800000 AND r.last_error=''
   AND l.verified_at<=?1-604800000 AND l.availability='available'
   AND NOT EXISTS(SELECT 1 FROM file_object_references ref WHERE ref.file_id=l.file_id)
   AND NOT EXISTS(SELECT 1 FROM jar_index j WHERE j.sha1=f.sha1 OR j.sha256=f.sha256)
   AND ((length(c.path)=76 AND substr(c.path,1,12)='blobs/icons/'
       AND substr(c.path,13) NOT GLOB '*[^0-9a-f]*' AND substr(l.location,77,1)='/'
       AND length(l.location)>77 AND substr(l.location,78) NOT GLOB '*[^0-9]*')
    OR (l.location='blobs/'||substr(f.sha1,1,2)||'/'||f.sha1 AND f.sha1 NOT GLOB '*[^0-9a-f]*'
       AND f.sha256 NOT GLOB '*[^0-9a-f]*')) THEN 1 ELSE 0 END)=1
 AND (length(c.path)=76 OR count(*)=1)
) SELECT 'icon',path,path,digest,size,stamp FROM eligible`

// Keep the immutable file object as historical metadata. The receipt cascades
// with the location. A content mismatch is retained for diagnosis.
func (r *Repository) finishIconFileGC(ctx context.Context, f CacheFileReceipt, reason string) error {
	query := "DELETE FROM file_locations WHERE substr(location,1,76)=?"
	args := []any{f.Path}
	if reason != "" {
		query = "UPDATE released_icon_locations SET last_error=? WHERE substr(location,1,76)=?"
		args = []any{reason, f.Path}
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n < 1 {
		return errors.Join(ErrConflict, err)
	}
	return nil
}
