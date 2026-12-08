package store

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// Parent-before-child order is shared by staging, publication and cleanup.
var compatibilityCatalogTables = []string{
	"pack_catalog_items", "pack_catalog_item_names", "pack_catalog_item_icons",
	"pack_catalog_blocks", "pack_catalog_block_names", "pack_catalog_item_blocks",
	"pack_catalog_tags", "pack_catalog_tag_names", "pack_catalog_tag_definitions",
	"pack_catalog_tag_entries", "pack_catalog_tag_members",
	"pack_catalog_recipes", "pack_catalog_recipe_refs",
}

var compatibilityCatalogStageSequence atomic.Uint64

type compatibilityCatalogStage struct {
	repo   *Repository
	ctx    context.Context
	prefix string
	writer catalogBatchWriter
}

func newCompatibilityCatalogStage(repo *Repository, ctx context.Context) *compatibilityCatalogStage {
	return &compatibilityCatalogStage{repo: repo, ctx: ctx, prefix: fmt.Sprintf("catalog_stage_%x_", compatibilityCatalogStageSequence.Add(1)), writer: catalogBatchWriter{repo: repo, ctx: ctx}}
}

func (s *compatibilityCatalogStage) create() error {
	return s.repo.WithTx(s.ctx, func(tx *Repository) error {
		for _, table := range compatibilityCatalogTables {
			if _, err := tx.db.ExecContext(s.ctx, "CREATE TEMP TABLE "+s.prefix+table+" AS SELECT * FROM main."+table+" WHERE 0"); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *compatibilityCatalogStage) exec(query string, args ...any) error {
	// Both table names and the counter prefix are internal constants. Values
	// continue to be bound parameters, including caller-supplied pack/resource IDs.
	for _, table := range compatibilityCatalogTables {
		original := "INSERT INTO " + table
		if strings.HasPrefix(query, original+" ") || strings.HasPrefix(query, original+"(") {
			return s.writer.exec(strings.Replace(query, original, "INSERT INTO temp."+s.prefix+table, 1), args...)
		}
	}
	return fmt.Errorf("unsupported catalog staging statement: %w", ErrInvalidArgument)
}

func (s *compatibilityCatalogStage) cleanup() {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 2*time.Second)
	defer cancel()
	for i := len(compatibilityCatalogTables) - 1; i >= 0; i-- {
		_, _ = s.repo.db.ExecContext(ctx, "DROP TABLE IF EXISTS temp."+s.prefix+compatibilityCatalogTables[i])
	}
}
