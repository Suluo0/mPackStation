package store

import (
	"context"
	"database/sql"
	"errors"
)

// ErrCatalogItemNotFound distinguishes a missing item from a missing pack.
var ErrCatalogItemNotFound = errors.New("catalog item not found")

// ReadCatalogItem reads all translations and reverse tags for one current item, without loading the catalog.
func (r *Repository) ReadCatalogItem(ctx context.Context, packID, itemID string) (item CatalogItem, err error) {
	item.Names, item.Tags = []CatalogName{}, []string{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		current, e := tx.CatalogIsCurrent(ctx, packID)
		if e != nil {
			return e
		}
		if !current {
			return tx.catalogGenerationProblem(ctx, packID)
		}
		e = tx.db.QueryRowContext(ctx, `SELECT item_id,evidence,source,model_path,icon_status,icon_reason
			FROM pack_catalog_items WHERE pack_id=? AND item_id=?`, packID, itemID).
			Scan(&item.ID, &item.Evidence, &item.Source, &item.ModelPath, &item.IconStatus, &item.IconReason)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrCatalogItemNotFound
		}
		if e != nil {
			return e
		}
		names, e := tx.db.QueryContext(ctx, `SELECT locale,name,translation_key,source
			FROM pack_catalog_item_names WHERE pack_id=? AND item_id=? ORDER BY locale`, packID, itemID)
		if e != nil {
			return e
		}
		defer names.Close()
		for names.Next() {
			var name CatalogName
			if e = names.Scan(&name.Locale, &name.Name, &name.Key, &name.Source); e != nil {
				return e
			}
			item.Names = append(item.Names, name)
		}
		if e = names.Err(); e != nil {
			return e
		}
		if e = names.Close(); e != nil {
			return e
		}
		tags, e := tx.db.QueryContext(ctx, `SELECT tag_id FROM pack_catalog_tag_members
			WHERE pack_id=? AND registry='item' AND member_id=? ORDER BY tag_id`, packID, itemID)
		if e != nil {
			return e
		}
		defer tags.Close()
		for tags.Next() {
			var tag string
			if e = tags.Scan(&tag); e != nil {
				return e
			}
			item.Tags = append(item.Tags, tag)
		}
		return tags.Err()
	})
	return
}
