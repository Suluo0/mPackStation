package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

var ErrCatalogDefinitionIntegrity = errors.New("catalog definition integrity failure")

// A published recipe record is a real immutable body binding, not a fabricated
// source-file identity. Never substitute it for an unreadable selected winner.
func (r *Repository) readPublishedRecipeBody(ctx context.Context, pack, generation, key string, result *resourcefs.Definition) error {
	var hash string
	var size int64
	err := r.db.QueryRowContext(ctx, `SELECT b.id,b.sha256,body.size_bytes,q.resource_id,q.kind,q.registry,q.path FROM catalog_recipe_body_bindings b JOIN catalog_recipe_bodies body ON body.sha256=b.sha256 JOIN catalog_entries e ON e.pack_id=b.pack_id AND e.generation_id=b.generation_id AND e.key_id=b.key_id JOIN catalog_query_entries q ON q.pack_id=e.pack_id AND q.generation_id=e.generation_id AND q.key_id=e.key_id WHERE b.pack_id=? AND b.generation_id=? AND b.key_id=? AND e.winner_definition_id IS NULL AND q.kind='recipe' AND q.registry='recipe'`, pack, generation, key).Scan(&result.Resource.DefinitionID, &hash, &size, &result.Resource.ID, &result.Resource.Kind, &result.Resource.Registry, &result.Resource.DefinitionPath)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCatalogDefinitionNotFound
	}
	if err != nil {
		return err
	}
	if size > 16*1024*1024 {
		return ErrCatalogQueryTooLarge
	}
	if err = r.db.QueryRowContext(ctx, `SELECT raw_text FROM catalog_recipe_bodies WHERE sha256=?`, hash).Scan(&result.Body); err != nil {
		return err
	}
	sum := sha256.Sum256(result.Body)
	if int64(len(result.Body)) != size || hex.EncodeToString(sum[:]) != hash {
		return ErrCatalogDefinitionIntegrity
	}
	result.Resource.KeyID = key
	result.Resource.File.Revision = hash
	result.Resource.File.Size = size
	result.Origin = "published_recipe"
	return nil
}
