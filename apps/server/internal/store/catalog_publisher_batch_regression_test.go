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
		`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order,term_digest,term_owner) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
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

func TestPublisherBatchesMixedProjections(t *testing.T) {
	f, old := newTagMemberFixture(t)
	ctx := context.Background()
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog := Catalog{Revision: state.SourceRevision, BuiltAt: 2}
	tag := CatalogTag{ID: tagMemberEvidenceTag, Registry: "item", Status: "partial", MemberCertainty: "possible"}
	const resources = 1800
	for i := 0; i < resources; i++ {
		id := fmt.Sprintf("mixed:item_%04d", i)
		names := []CatalogName{
			{Locale: "en_us", Name: fmt.Sprintf("Copper crate %04d", i)},
			{Locale: "zh_cn", Name: fmt.Sprintf("有色金属工具 %04d", i)},
			{Locale: "zh_tw", Name: fmt.Sprintf("有色金屬工具 %04d", i)},
			{Locale: "de_de", Name: fmt.Sprintf("Kupferkiste %04d", i)},
		}
		catalog.Items = append(catalog.Items, CatalogItem{ID: id, Names: names})
		catalog.Blocks = append(catalog.Blocks, CatalogBlock{ID: id, Names: names})
		catalog.Recipes = append(catalog.Recipes, CatalogRecipe{ID: id, Status: "resolved", Payload: []byte(`{"type":"minecraft:smelting","ingredient":{"item":"minecraft:iron_ore"},"result":"minecraft:iron_ingot"}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: id, Count: 1}}})
		catalog.Icons = append(catalog.Icons, CatalogIcon{ItemID: id, Data: []byte(id), Location: fmt.Sprintf("assets/%d.png", i), Mime: "image/png", Width: 16, Height: 16})
		tag.Members = append(tag.Members, id)
	}
	catalog.Tags = append(catalog.Tags, tag)
	metrics := map[string]CatalogPublicationProgress{}
	ctx = ObserveCatalogPublication(ctx, func(p CatalogPublicationProgress) { metrics[p.Phase] = p })
	if err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, catalog, "test", "mixed-batching"); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"project_recipes", "items", "blocks", "recipes", "tags", "icons", "name_orders"} {
		p := metrics[phase]
		t.Logf("%s: %s, operations=%d statements=%d transactions=%d write=%s transaction_overhead=%s", phase, p.Elapsed, p.Operations, p.Statements, p.Transactions, p.WriteTime, p.CommitTime)
	}
	for phase, maximum := range map[string]int64{"items": 600, "blocks": 450, "tags": 100, "icons": 110} {
		if got := metrics[phase].Statements; got == 0 || got > maximum {
			t.Errorf("%s used %d statements, want 1–%d", phase, got, maximum)
		}
	}
	var generation string
	if err = f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&generation); err != nil || generation == old {
		t.Fatal(generation, old, err)
	}
	for table, want := range map[string]int{
		"catalog_query_terms": 11*resources + 1, "catalog_query_pinyin": 4 * resources,
		"catalog_query_pinyin_syllables": 24 * resources, "catalog_tag_member_evidence": resources,
		"catalog_icons": resources, "catalog_tag_members": resources,
	} {
		query := `SELECT count(*) FROM ` + table + ` WHERE pack_id='journal-pack' AND generation_id=?`
		if table == "catalog_query_terms" {
			// The tag ID is unchanged, but its status and entire member set changed.
			// Terms and membership must now come from the same fresh owner.
			if inherited := tagMemberRows(t, f.db, "SELECT count(*) FROM catalog_query_entries WHERE pack_id='journal-pack' AND term_owner IS NOT NULL AND generation_id=?", generation); inherited != 0 {
				t.Errorf("inherited %d keys despite replacing every projection", inherited)
			}
		}
		if got := tagMemberRows(t, f.db, query, generation); got != want {
			t.Errorf("%s rows=%d, want %d", table, got, want)
		}
	}
	for _, member := range tagMemberCatalogMembers {
		ids, err := f.repo.ReadCatalogResourceTagIDs(ctx, "journal-pack", generation, detailKeyID("item_model", "item", member))
		if err != nil || len(ids) != 0 {
			t.Errorf("obsolete member %s returned tags %v, err=%v", member, ids, err)
		}
	}
}
