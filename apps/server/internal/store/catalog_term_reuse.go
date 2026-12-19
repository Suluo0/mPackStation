package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// Pin before leaving the admission transaction: maintenance must never reclaim
// a parent between fingerprint comparison and the final generation switch.
// Do not build chains. Reads merge at most two indexed streams per locale.
func (r *Repository) pinTermBase(ctx context.Context, pack, generation string) (string, error) {
	var base string
	err := r.db.QueryRowContext(ctx, `SELECT g.id FROM catalog_generations g
 WHERE g.pack_id=? AND g.status IN ('ready','superseded') AND g.query_version=? AND g.recipe_presentation_version='recipe-display-v1' AND g.retired_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM catalog_term_bases b WHERE b.pack_id=g.pack_id AND b.generation_id=g.id)
 AND EXISTS(SELECT 1 FROM catalog_query_entries q WHERE q.pack_id=g.pack_id AND q.generation_id=g.id AND q.term_digest IS NOT NULL)
 ORDER BY g.finished_at DESC,g.id DESC LIMIT 1`, pack, catalogQueryVersion).Scan(&base)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, err = r.db.ExecContext(ctx, "INSERT INTO catalog_term_bases(pack_id,generation_id,base_id) VALUES(?,?,?)", pack, generation, base)
	return base, err
}

type catalogTermPlan struct {
	base     string
	previous map[string][32]byte
	recipes  map[string][32]byte
	tags     map[string]CatalogTag
	winners  map[string]string
	names    map[string][]CatalogName
	byKey    map[string][]CatalogName
	borrowed map[string]bool
}

func (w *catalogBatchWriter) prepareTerms(ctx context.Context, pack string, c Catalog, winners map[string]string) error {
	p := &w.terms
	p.names = make(map[string][]CatalogName)
	p.byKey = make(map[string][]CatalogName)
	// A recipe's ID term, presentation and relation rows travel together.
	// Hash original payload bytes even for unknown or malformed codecs. Keep
	// the binding to the current body/definition in the current generation.
	p.recipes = make(map[string][32]byte, len(c.Recipes))
	for _, recipe := range c.Recipes {
		body := sha256.Sum256(recipe.Payload)
		recipe.Payload = nil
		meta, err := json.Marshal(recipe)
		if err != nil {
			return err
		}
		key := catalogEntryIdentity("recipe", "recipe", recipe.ID, "")
		if _, duplicate := p.recipes[key]; duplicate {
			return ErrInvalidArgument
		}
		p.recipes[key] = sha256.Sum256(append(meta, body[:]...))
	}
	for _, item := range c.Items {
		p.names[catalogEntryIdentity("item_model", "item", item.ID, "")] = item.Names
	}
	for _, block := range c.Blocks {
		p.names[catalogEntryIdentity("item_model", "block", block.ID, "")] = block.Names
	}
	p.tags = make(map[string]CatalogTag, len(c.Tags))
	p.winners = winners
	for _, tag := range c.Tags {
		key := catalogEntryIdentity("tag", tag.Registry, tag.ID, "")
		if _, duplicate := p.tags[key]; duplicate {
			return ErrInvalidArgument
		}
		p.names[key], p.tags[key] = tag.Names, tag
	}
	// A child may combine locales from two physical generations. Validate
	// the union of actual labels, including those not rewritten this time.
	locales := map[string]bool{}
	for _, labels := range p.names {
		for _, label := range labels {
			if label.Locale != "" && label.Name != "" {
				locales[label.Locale] = true
				if len(locales) > 256 {
					return ErrCatalogQueryTooLarge
				}
			}
		}
	}
	if p.base == "" {
		return nil
	}
	p.borrowed = make(map[string]bool)
	p.previous = make(map[string][32]byte)
	return w.repo.WithReadTx(ctx, func(tx *Repository) error {
		rows, err := tx.db.QueryContext(ctx, "SELECT key_id,term_digest FROM catalog_query_entries WHERE pack_id=? AND generation_id=? AND term_digest IS NOT NULL", pack, p.base)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			var digest []byte
			if err = rows.Scan(&key, &digest); err != nil {
				return err
			}
			if len(digest) != sha256.Size {
				return ErrConflict
			}
			p.previous[key] = [32]byte(digest)
		}
		return rows.Err()
	})
}

// The key is immutable within a pack. Include every translated value, locale,
// provenance and position. A changed resolver winner alone need not invalidate
// its search index. Invalid labels must still go through normal validation.
func (p *catalogTermPlan) identity(key, mapKey string) ([]byte, any) {
	if p.names == nil {
		return nil, nil
	}
	labels := p.names[mapKey]
	if len(labels) != 0 {
		p.byKey[key] = labels
	}
	for _, label := range labels {
		if !utf8.ValidString(label.Name) || !utf8.ValidString(label.Locale) || !utf8.ValidString(label.Key) || !utf8.ValidString(label.Source) {
			return nil, nil
		}
	}
	digest, isRecipe := p.recipes[mapKey]
	if tag, ok := p.tags[mapKey]; ok {
		// A nested edit can change effective memberships even if this
		// definition is unchanged. Evidence also pins the winner's ID.
		encoded, _ := json.Marshal(struct {
			Names                     []CatalogName
			Members                   []string
			Status, Certainty, Winner string
		}{labels, tag.Members, tag.Status, tag.MemberCertainty, p.winners[key]})
		digest = sha256.Sum256(encoded)
	} else if !isRecipe {
		encoded, _ := json.Marshal(labels)
		digest = sha256.Sum256(encoded)
	}
	var owner any
	if prev, ok := p.previous[key]; ok && prev == digest {
		owner = p.base
		p.borrowed[key] = true
	}
	return digest[:], owner
}
