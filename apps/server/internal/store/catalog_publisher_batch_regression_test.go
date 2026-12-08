package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestProductionItemWritesRemainBatchable(t *testing.T) {
	// These are the actual parent/key and selected-decision templates emitted
	// by ensureEntry. An unrecognized template splits every resource into its
	// own ordering run and silently defeats the publisher's batching.
	queries := []string{
		`INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,?)`,
		`INSERT INTO catalog_entries(pack_id,generation_id,key_id,winner_definition_id,availability,completeness) VALUES(?,?,?,?,?,?)`,
		`INSERT INTO catalog_definition_decisions(pack_id,generation_id,definition_id,key_id,decision,precedence,condition_result,reason) VALUES(?,?,?,?,'selected',NULL,'true',?)`,
		`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
	}
	var ops []catalogWriteOperation
	for i := 0; i < 100; i++ {
		for _, q := range queries {
			args := make([]any, strings.Count(q, "?"))
			for j := range args {
				args[j] = fmt.Sprintf("%d/%d", i, j)
			}
			ops = append(ops, catalogWriteOperation{query: q, args: args})
		}
	}
	ordered := catalogWriteOrderGroups(ops)
	statements := 0
	for len(ordered) > 0 {
		_, n := catalogWriteGroup(ordered)
		statements++
		ordered = ordered[n:]
	}
	if statements > 20 {
		t.Fatalf("100 production item writes need %d SQL statements; per-item barriers broke bounded batching", statements)
	}
	t.Logf("100 production item operation sets: statements=%d", statements)
}

func TestPublisherBatchesActualItemProjection(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog := Catalog{Revision: state.SourceRevision, BuiltAt: 1}
	for i := 0; i < 100; i++ {
		catalog.Items = append(catalog.Items, CatalogItem{ID: fmt.Sprintf("demo:item_%03d", i), Evidence: "model", Source: "fixture", IconStatus: "missing"})
	}
	var metrics CatalogPublicationProgress
	ctx = ObserveCatalogPublication(ctx, func(p CatalogPublicationProgress) {
		if p.Phase == "items" {
			metrics = p
		}
	})
	if err := f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, catalog, "test", "production-batching"); err != nil {
		t.Fatal(err)
	}
	if metrics.Statements > 30 {
		t.Fatalf("100 items used %d SQL statements, batching is not reaching the production publisher", metrics.Statements)
	}
	t.Logf("100 published items: statements=%d transactions=%d", metrics.Statements, metrics.Transactions)
	var entries int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM catalog_query_entries WHERE pack_id='journal-pack'`).Scan(&entries); err != nil || entries != 100 {
		t.Fatalf("published entries=%d, %v", entries, err)
	}
}
