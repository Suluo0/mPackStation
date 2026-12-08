package store

import (
	"context"
	"encoding/json"
	"fmt"

	"mpackstation/internal/catalogrecipe"
)

// projectRecipeProjection replaces compatibility facts with the exact selected
// native body. It admits only winners already fenced by generation inputs;
// mere file registration or successful parsing does not enable a source.
func (r *Repository) projectRecipeProjection(ctx context.Context, pack string, winners map[string]string, recipes []CatalogRecipe) ([]CatalogRecipe, error) {
	type selected struct {
		key, definition, id, path, source string
		bytes                             int64
	}
	rows, err := r.db.QueryContext(ctx, `SELECT d.key_id,d.id,k.resource_key,d.archive_path,s.display_name,length(CAST(d.raw_text AS BLOB))
 FROM content_definitions d JOIN content_keys k ON k.pack_id=d.pack_id AND k.id=d.key_id
 JOIN parse_runs p ON p.pack_id=d.pack_id AND p.id=d.run_id
 JOIN pack_content_sources s ON s.pack_id=p.pack_id AND s.id=p.source_id
 JOIN project_file_entries e ON e.pack_id=s.pack_id AND e.source_id=s.id AND e.path=d.archive_path
 WHERE d.pack_id=? AND k.kind='recipe' AND k.registry='recipe'
 ORDER BY k.resource_key,d.id`, pack)
	if err != nil {
		return nil, err
	}
	var pending []selected
	var bytes int64
	for rows.Next() {
		var d selected
		if err = rows.Scan(&d.key, &d.definition, &d.id, &d.path, &d.source, &d.bytes); err != nil {
			rows.Close()
			return nil, err
		}
		if winners[d.key] != d.definition {
			continue
		}
		bytes += d.bytes
		if d.bytes > 16<<20 || bytes > 64<<20 || len(pending) >= 10000 {
			rows.Close()
			return nil, fmt.Errorf("native recipe publication exceeds bounded batch: %w", ErrInvalidArgument)
		}
		pending = append(pending, d)
	}
	err = rows.Err()
	closeErr := rows.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(pending) == 0 {
		return recipes, nil
	}
	result := append([]CatalogRecipe(nil), recipes...)
	positions := make(map[string]int, len(result))
	for i, recipe := range result {
		positions[recipe.ID] = i
	}
	for _, d := range pending {
		var body string
		if err = r.db.QueryRowContext(ctx, `SELECT raw_text FROM content_definitions WHERE pack_id=? AND id=?`, pack, d.definition).Scan(&body); err != nil {
			return nil, err
		}
		parsed, err := catalogrecipe.Parse(json.RawMessage(body))
		if err != nil {
			return nil, err
		}
		recipe := CatalogRecipe{ID: d.id, Source: d.source, Path: d.path, Type: parsed.Type, Payload: json.RawMessage(body), Status: parsed.Status, Diagnostics: parsed.Diagnostics, Refs: []CatalogRecipeRef{}}
		for _, ref := range parsed.References {
			recipe.Refs = append(recipe.Refs, CatalogRecipeRef{Role: ref.Role, Kind: ref.Kind, ID: ref.ID, Slot: ref.Slot, Alternative: ref.Alternative, Count: ref.Count})
		}
		if i, ok := positions[recipe.ID]; ok {
			result[i] = recipe
		} else {
			positions[recipe.ID] = len(result)
			result = append(result, recipe)
		}
	}
	return result, nil
}
