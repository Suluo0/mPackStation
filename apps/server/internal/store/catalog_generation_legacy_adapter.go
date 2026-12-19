package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// ReadCatalogGeneration is the compatibility DTO adapter over one immutable
// generation. It is intentionally for legacy full/workbench responses; normal
// UI browsing should use the bounded query APIs. Every table read is pinned to
// the same generation inside one read transaction.
func (r *Repository) ReadCatalogGeneration(ctx context.Context, packID, requested string, workbench bool, locale string) (c Catalog, generation string, err error) {

	if m, e := r.mount(ctx, packID, requested, locale); e != nil {
		return c, "", e
	} else if m != nil {
		return m.legacy(ctx, workbench)
	}
	c.Items, c.Blocks, c.Tags, c.Recipes, c.Warnings, c.AvailableLocales = []CatalogItem{}, []CatalogBlock{}, []CatalogTag{}, []CatalogRecipe{}, []string{}, []string{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, e := tx.queryGeneration(ctx, packID, requested)
		if e != nil {
			return e
		}
		if g.stale {
			return ErrConflict
		}
		generation = g.id
		var diagnostics string
		if e = tx.db.QueryRowContext(ctx, `SELECT COALESCE(s.built_revision,0),COALESCE(g.finished_at,0),g.diagnostics FROM catalog_generations g LEFT JOIN pack_catalog_state s ON s.pack_id=g.pack_id WHERE g.pack_id=? AND g.id=?`, packID, g.id).Scan(&c.Revision, &c.BuiltAt, &diagnostics); e != nil {
			return e
		}
		var diagnosticPayload struct {
			Warnings []string `json:"warnings"`
		}
		if json.Unmarshal([]byte(diagnostics), &diagnosticPayload) == nil {
			c.Warnings = diagnosticPayload.Warnings
		}
		readNames := func(key string) ([]CatalogName, error) {
			query := `SELECT t.locale,t.value,q.source_name FROM catalog_query_terms t JOIN catalog_query_entries q ON q.pack_id=t.pack_id AND COALESCE(q.term_owner,q.generation_id)=t.generation_id AND q.key_id=t.key_id WHERE q.pack_id=? AND q.generation_id=? AND q.key_id=? AND t.role='name'`
			args := []any{packID, g.id, key}
			if workbench {
				query += ` AND t.locale IN (?, 'en_us')`
				args = append(args, locale)
			}
			query += ` ORDER BY locale`
			rows, x := tx.db.QueryContext(ctx, query, args...)
			if x != nil {
				return nil, x
			}
			defer rows.Close()
			values := []CatalogName{}
			for rows.Next() {
				var n CatalogName
				if x = rows.Scan(&n.Locale, &n.Name, &n.Source); x != nil {
					return nil, x
				}
				n.Key = key
				values = append(values, n)
			}
			return values, rows.Err()
		}
		rows, e := tx.db.QueryContext(ctx, `SELECT q.key_id,q.kind,q.registry,q.resource_id,q.resource_type,q.source_name,q.path,ce.availability,ce.completeness,COALESCE(ic.status,''),COALESCE(ic.reason,'') FROM catalog_query_entries q JOIN catalog_entries ce ON ce.pack_id=q.pack_id AND ce.generation_id=q.generation_id AND ce.key_id=q.key_id LEFT JOIN catalog_icons ic ON ic.pack_id=q.pack_id AND ic.generation_id=q.generation_id AND ic.key_id=q.key_id AND ic.view_kind='inventory' WHERE q.pack_id=? AND q.generation_id=? ORDER BY q.kind,q.registry,q.sort_key,q.key_id`, packID, g.id)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var key, kind, registry, id, typ, source, path, availability, completeness, iconStatus, iconReason string
			if e = rows.Scan(&key, &kind, &registry, &id, &typ, &source, &path, &availability, &completeness, &iconStatus, &iconReason); e != nil {
				return e
			}
			names, x := readNames(key)
			if x != nil {
				return x
			}
			switch {
			case kind == "item_model" && registry == "item":
				item := CatalogItem{ID: id, KeyID: key, Evidence: completeness, Source: source, ModelPath: path, IconStatus: iconStatus, IconReason: iconReason, Names: names, Tags: []string{}}
				tagRows, x := tx.db.QueryContext(ctx, `SELECT t.resource_id`+catalogMemberTagsFrom+` AND m.certainty='confirmed' ORDER BY t.resource_id`, packID, g.id, key)
				if x != nil {
					return x
				}
				for tagRows.Next() {
					var tagID string
					if x = tagRows.Scan(&tagID); x != nil {
						tagRows.Close()
						return x
					}
					item.Tags = append(item.Tags, tagID)
				}
				if x = tagRows.Err(); x != nil {
					tagRows.Close()
					return x
				}
				tagRows.Close()
				c.Items = append(c.Items, item)
			case kind == "item_model" && registry == "block":
				if workbench {
					continue
				}
				block := CatalogBlock{ID: id, Evidence: completeness, Source: source, BlockstatePath: path, Names: names, Tags: []string{}, ItemIDs: []string{}}
				linkRows, x := tx.db.QueryContext(ctx, `SELECT i.resource_id FROM catalog_item_block_links l JOIN catalog_query_entries i ON i.pack_id=l.pack_id AND i.generation_id=l.generation_id AND i.key_id=l.item_key_id WHERE l.pack_id=? AND l.generation_id=? AND l.block_key_id=? ORDER BY i.resource_id`, packID, g.id, key)
				if x != nil {
					return x
				}
				for linkRows.Next() {
					var linked string
					if x = linkRows.Scan(&linked); x != nil {
						linkRows.Close()
						return x
					}
					block.ItemIDs = append(block.ItemIDs, linked)
				}
				if x = linkRows.Err(); x != nil {
					linkRows.Close()
					return x
				}
				linkRows.Close()
				c.Blocks = append(c.Blocks, block)
			case kind == "tag":
				if workbench && registry != "item" {
					continue
				}
				tag := CatalogTag{Registry: registry, ID: id, Status: availability, Names: names, Diagnostics: []string{}, Members: []string{}}
				memberRows, x := tx.db.QueryContext(ctx, `SELECT e.resource_id FROM catalog_tag_members m JOIN catalog_query_entries e ON e.pack_id=m.pack_id AND e.generation_id=?2 AND e.key_id=m.member_key_id WHERE m.pack_id=?1 AND m.generation_id=(SELECT COALESCE(t.term_owner,t.generation_id) FROM catalog_query_entries t WHERE t.pack_id=?1 AND t.generation_id=?2 AND t.key_id=?3) AND m.tag_key_id=?3 AND m.certainty='confirmed' ORDER BY e.resource_id`, packID, g.id, key)
				if x != nil {
					return x
				}
				for memberRows.Next() {
					var member string
					if x = memberRows.Scan(&member); x != nil {
						memberRows.Close()
						return x
					}
					tag.Members = append(tag.Members, member)
				}
				if x = memberRows.Err(); x != nil {
					memberRows.Close()
					return x
				}
				memberRows.Close()
				issueRows, x := tx.db.QueryContext(ctx, `SELECT detail FROM catalog_tag_issues WHERE pack_id=? AND generation_id=? AND tag_key_id=? ORDER BY id`, packID, g.id, key)
				if x != nil {
					return x
				}
				for issueRows.Next() {
					var raw string
					var issue struct {
						Message string `json:"message"`
					}
					if x = issueRows.Scan(&raw); x != nil {
						issueRows.Close()
						return x
					}
					if json.Unmarshal([]byte(raw), &issue) == nil && issue.Message != "" {
						tag.Diagnostics = append(tag.Diagnostics, issue.Message)
					}
				}
				if x = issueRows.Err(); x != nil {
					issueRows.Close()
					return x
				}
				issueRows.Close()
				c.Tags = append(c.Tags, tag)
			case kind == "recipe":
				recipe := CatalogRecipe{ID: id, Type: typ, Source: source, Path: path, Status: availability, Payload: json.RawMessage{}, Diagnostics: []string{}, Refs: []CatalogRecipeRef{}}
				var raw sql.NullString
				x = tx.db.QueryRowContext(ctx, `SELECT COALESCE(d.raw_text,b.raw_text) FROM catalog_entries ce LEFT JOIN content_definitions d ON d.pack_id=ce.pack_id AND d.id=ce.winner_definition_id LEFT JOIN catalog_recipe_body_bindings bb ON bb.pack_id=ce.pack_id AND bb.generation_id=ce.generation_id AND bb.key_id=ce.key_id LEFT JOIN catalog_recipe_bodies b ON b.sha256=bb.sha256 WHERE ce.pack_id=? AND ce.generation_id=? AND ce.key_id=?`, packID, g.id, key).Scan(&raw)
				if x == nil && raw.Valid {
					recipe.Payload = json.RawMessage(raw.String)
				} else if x != nil && !errors.Is(x, sql.ErrNoRows) {
					return x
				}
				var presentation string
				x = tx.db.QueryRowContext(ctx, `SELECT p.presentation FROM catalog_query_entries q JOIN catalog_recipe_presentations p
 ON p.pack_id=q.pack_id AND p.generation_id=COALESCE(q.term_owner,q.generation_id) AND p.key_id=q.key_id
 WHERE q.pack_id=? AND q.generation_id=? AND q.key_id=?`, packID, g.id, key).Scan(&presentation)
				if x == nil {
					var p CatalogRecipePresentation
					if json.Unmarshal([]byte(presentation), &p) == nil {
						recipe.Diagnostics = p.Diagnostics
					}
				} else if !errors.Is(x, sql.ErrNoRows) {
					return x
				}
				refRows, x := tx.db.QueryContext(ctx, `SELECT r.role,r.ref_kind,r.target_id,r.slot,r.alternative,r.count FROM catalog_query_entries q CROSS JOIN catalog_query_recipe_refs r
 ON r.pack_id=q.pack_id AND r.generation_id=COALESCE(q.term_owner,q.generation_id) AND r.recipe_key_id=q.key_id
 WHERE q.pack_id=? AND q.generation_id=? AND q.key_id=? ORDER BY r.ref_no`, packID, g.id, key)
				if x != nil {
					return x
				}
				for refRows.Next() {
					var ref CatalogRecipeRef
					if x = refRows.Scan(&ref.Role, &ref.Kind, &ref.ID, &ref.Slot, &ref.Alternative, &ref.Count); x != nil {
						refRows.Close()
						return x
					}
					recipe.Refs = append(recipe.Refs, ref)
				}
				if x = refRows.Err(); x != nil {
					refRows.Close()
					return x
				}
				refRows.Close()
				c.Recipes = append(c.Recipes, recipe)
			}
		}
		if e = rows.Err(); e != nil {
			return e
		}
		localeRows, e := tx.db.QueryContext(ctx, `SELECT DISTINCT t.locale FROM catalog_query_entries q JOIN catalog_query_terms t ON t.pack_id=q.pack_id AND t.generation_id=COALESCE(q.term_owner,q.generation_id) AND t.key_id=q.key_id WHERE q.pack_id=? AND q.generation_id=? AND t.role='name' ORDER BY t.locale`, packID, g.id)
		if e != nil {
			return e
		}
		for localeRows.Next() {
			var value string
			if e = localeRows.Scan(&value); e != nil {
				localeRows.Close()
				return e
			}
			c.AvailableLocales = append(c.AvailableLocales, value)
		}
		if e = localeRows.Err(); e != nil {
			localeRows.Close()
			return e
		}
		localeRows.Close()
		// Keep deterministic output for legacy callers despite SQL locale/group order.
		sort.Slice(c.Items, func(i, j int) bool { return c.Items[i].ID < c.Items[j].ID })
		sort.Slice(c.Blocks, func(i, j int) bool { return c.Blocks[i].ID < c.Blocks[j].ID })
		sort.Slice(c.Tags, func(i, j int) bool {
			if c.Tags[i].Registry != c.Tags[j].Registry {
				return c.Tags[i].Registry < c.Tags[j].Registry
			}
			return c.Tags[i].ID < c.Tags[j].ID
		})
		sort.Slice(c.Recipes, func(i, j int) bool { return c.Recipes[i].ID < c.Recipes[j].ID })
		return nil
	})
	if err != nil {
		return Catalog{}, "", fmt.Errorf("read catalog generation: %w", err)
	}
	return c, generation, nil
}
