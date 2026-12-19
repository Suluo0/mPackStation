package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// CatalogIconFile is one published key's inventory icon as its own generation
// recorded it, including where the bytes were addressed when the icon was built.
// It is the only read that reports byte-level facts, and it never reads a file:
// the caller opens Location itself, so this stays the single place running host SQL.
type CatalogIconFile struct {
	Generation      string
	Completeness    string
	Stale           bool
	KeyID           string
	Status          string // ready / missing, or '' when this generation has no icon row
	Mime            string
	Width           int
	Height          int
	RendererVersion string
	InputSHA256     string
	Reason          string
	FileID          string
	SHA256          string
	SHA1            string
	SizeBytes       int64
	Location        string
	Availability    string
}

// ReadCatalogIconFile reads one key's icon facts inside exactly one generation.
// A key the generation does not publish is ErrCatalogKeyNotFound rather than an
// empty icon, because the caller must not turn an unpublished key into 'none'.
//
// The three states a caller can get back are deliberately different facts:
// a ready row with a location (bytes were addressed when this generation was
// built), a ready row without one (this generation recorded the icon but never
// addressed its bytes), and no row at all (the renderer was never attempted).
func (r *Repository) ReadCatalogIconFile(ctx context.Context, packID, requested, keyID string) (result CatalogIconFile, err error) {

	if m, e := r.mount(ctx, packID, requested, ""); e != nil {
		return result, e
	} else if m != nil {
		icon, _, err := m.Icon(keyID)
		return icon, err
	}
	if keyID == "" || len(keyID) > 256 || strings.ContainsRune(keyID, 0) || !utf8.ValidString(keyID) {
		return result, ErrInvalidArgument
	}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, requested)
		if err != nil {
			return err
		}
		result.Generation, result.Completeness, result.Stale, result.KeyID = g.id, g.completeness, g.stale, keyID
		var published int
		if err = tx.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM catalog_query_entries WHERE pack_id=? AND generation_id=? AND key_id=?`, packID, g.id, keyID).Scan(&published); err != nil {
			return err
		}
		if published == 0 {
			return ErrCatalogKeyNotFound
		}
		row := tx.db.QueryRowContext(ctx, `SELECT ic.status,COALESCE(ic.mime,''),COALESCE(ic.width,0),COALESCE(ic.height,0),ic.renderer_version,COALESCE(ic.input_sha256,''),ic.reason,`+
			`COALESCE(ic.file_id,''),COALESCE(fo.sha256,''),COALESCE(fo.sha1,''),COALESCE(fo.size_bytes,0),COALESCE(fl.location,''),COALESCE(fl.availability,'')`+
			` FROM catalog_icons ic LEFT JOIN file_objects fo ON fo.id=ic.file_id LEFT JOIN file_locations fl ON fl.file_id=ic.file_id`+
			` WHERE ic.pack_id=? AND ic.generation_id=? AND ic.key_id=? AND ic.view_kind='inventory'`+
			` ORDER BY CASE fl.availability WHEN 'available' THEN 0 WHEN 'missing' THEN 1 ELSE 2 END,CASE WHEN fl.location GLOB 'blobs/*' THEN 0 ELSE 1 END,fl.verified_at DESC,fl.location LIMIT 1`, packID, g.id, keyID)
		if err = row.Scan(&result.Status, &result.Mime, &result.Width, &result.Height, &result.RendererVersion, &result.InputSHA256, &result.Reason,
			&result.FileID, &result.SHA256, &result.SHA1, &result.SizeBytes, &result.Location, &result.Availability); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return CatalogIconFile{}, err
	}
	return result, nil
}
