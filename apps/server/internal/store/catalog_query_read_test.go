package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func publishQueryFixture(t *testing.T, f *projectJournalFixture, c Catalog, request string) string {
	t.Helper()
	ctx := context.Background()
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	c.Revision = state.SourceRevision
	for i := range c.Items {
		if c.Items[i].Evidence == "" {
			c.Items[i].Evidence = "reference"
		}
		if c.Items[i].IconStatus == "" {
			c.Items[i].IconStatus = "missing"
		}
	}
	for i := range c.Recipes {
		if len(c.Recipes[i].Payload) == 0 {
			c.Recipes[i].Payload = json.RawMessage(`{}`)
		}
	}
	if err = f.repo.ReplaceCatalog(ctx, "journal-pack", c, request); err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, c, "test", request); err != nil {
		t.Fatal(err)
	}
	var generation string
	if err = f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	return generation
}

func TestCatalogQueryPlansUseBrowseSeekAndFTSPostings(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}}, "first")
	for _, mode := range []string{"browse", "seek", "search"} {
		q := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Limit: 60}
		cursor := queryCursor{}
		if mode == "seek" {
			q.Cursor = "seek"
			cursor = queryCursor{Score: 0, Sort: "demo:a", Key: "key"}
		}
		if mode == "search" {
			q.Text = "竹"
		}
		statement, args := catalogQueryStatement("journal-pack", generation, q, cursor)
		if strings.Contains(statement, "raw_text") {
			t.Fatal("summary SQL reads bodies")
		}
		rows, err := f.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+statement, args...)
		if err != nil {
			t.Fatal(err)
		}
		var details []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			details = append(details, detail)
		}
		err = errors.Join(rows.Err(), rows.Close())
		if err != nil {
			t.Fatal(err)
		}
		plan := strings.Join(details, "\n")
		if mode == "search" {
			if !strings.Contains(plan, "catalog_query_fts VIRTUAL TABLE INDEX") {
				t.Fatal(plan)
			}
		} else {
			if !strings.Contains(plan, "catalog_query_browse") || strings.Contains(plan, "USE TEMP B-TREE FOR ORDER BY") {
				t.Fatal(mode, plan)
			}
			if mode == "seek" && !strings.Contains(plan, "(sort_key,key_id)>(?,?)") {
				t.Fatal("seek is not indexed", plan)
			}
		}
		t.Log(mode, plan)
	}
}

func TestCatalogQueryUpgradeFrom36RequiresExplicitProjectionBuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if err = configure(db); err != nil {
		t.Fatal(err)
	}
	if err = ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 36 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('old','Old',1,1,1)`)
	exec(`INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at) VALUES('old','legacy',1,'','test','building','complete',1)`)
	exec(`INSERT INTO content_keys(pack_id,id,kind,registry,resource_key) VALUES('old','key','item_model','item','demo:door')`)
	exec(`INSERT INTO catalog_entries(pack_id,generation_id,key_id,availability,completeness) VALUES('old','legacy','key','available','complete')`)
	exec(`UPDATE catalog_generations SET status='ready' WHERE id='legacy'`)
	exec(`UPDATE packs SET current_generation_id='legacy' WHERE id='old'`)
	ctx := context.Background()
	repo := NewRepository(db)
	state, err := repo.ReadCatalogState(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	c := Catalog{Revision: state.SourceRevision, BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Evidence: "reference", IconStatus: "missing"}}}
	if err = repo.ReplaceCatalog(ctx, "old", c, "test"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo = NewRepository(db)
	if _, err = repo.QueryCatalogResources(ctx, "old", resourcefs.Query{}); !errors.Is(err, ErrCatalogQueryNotBuilt) {
		t.Fatal(err)
	}
	legacy, err := repo.ReadWorkbenchCatalog(ctx, "old", "zh_cn")
	if err != nil || len(legacy.Items) != 1 {
		t.Fatal(legacy, err)
	}
	if err = repo.PublishCatalogGeneration(ctx, "old", 1, c, "test", "new-query"); err != nil {
		t.Fatal(err)
	}
	page, err := repo.QueryCatalogResources(ctx, "old", resourcefs.Query{})
	if err != nil || len(page.Resources) != 1 {
		t.Fatal(page, err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, db, "schema_migrations", CurrentSchemaVersion)
}

func TestCatalogQueryBrowseFullSearchNamesAndScopedCursor(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1}
	for i := 0; i < 235; i++ {
		c.Items = append(c.Items, CatalogItem{ID: fmt.Sprintf("demo:item_%03d", i)})
	}
	c.Items[234].Names = []CatalogName{{Locale: "zh_cn", Name: "通用机械竹门"}, {Locale: "en_us", Name: "Bamboo Door"}, {Locale: "fr_fr", Name: "Porte bambou"}}
	generation := publishQueryFixture(t, f, c, "first")
	query := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Limit: 60}
	var ids []string
	var firstCursor string
	for {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Generation != generation || page.Stale || len(page.Resources) > 60 {
			t.Fatal(page)
		}
		for _, item := range page.Resources {
			ids = append(ids, item.ID)
			if item.ID == "demo:item_234" && (item.Name != "通用机械竹门" || item.NameLocale != "zh_cn") {
				t.Fatal(item)
			}
		}
		if firstCursor == "" {
			firstCursor = page.NextCursor
		}
		if page.NextCursor == "" {
			break
		}
		query.Cursor = page.NextCursor
	}
	if len(ids) != 235 || ids[234] != "demo:item_234" {
		t.Fatal("incomplete paging", len(ids))
	}
	for _, text := range []string{"通用", "竹", "竹门", "BAMBOO", "Porte", "demo:item_234"} {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Text: text, Locale: "zh_cn", Limit: 1})
		if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != "demo:item_234" {
			t.Fatal(text, page, err)
		}
	}
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Text: "item_234", Locale: "de_de"})
	if err != nil || page.Resources[0].Name != "Bamboo Door" || page.Resources[0].NameLocale != "en_us" {
		t.Fatal(page, err)
	}
	for _, text := range []string{`" OR 1=1 --`, `*`, `NEAR(铁)`, `不存在`} {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: text})
		if err != nil || len(page.Resources) != 0 {
			t.Fatal(text, page, err)
		}
	}
	for _, change := range []string{"locale", "text", "kind", "registry", "limit", "pack"} {
		altered := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Limit: 60, Cursor: firstCursor}
		pack := "journal-pack"
		switch change {
		case "locale":
			altered.Locale = "en_us"
		case "text":
			altered.Text = "竹"
		case "kind":
			altered.Kind = "recipe"
		case "registry":
			altered.Registry = "block"
		case "limit":
			altered.Limit = 59
		case "pack":
			pack = "other"
		}
		if _, err = f.repo.QueryCatalogResources(ctx, pack, altered); !errors.Is(err, ErrCatalogCursorConflict) {
			t.Fatal(change, err)
		}
	}
}

func TestCatalogQuerySearchSeekRankingAndNormalization(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := Catalog{BuiltAt: 1, Items: []CatalogItem{
		{ID: "demo:iron", Names: []CatalogName{{Locale: "en_us", Name: "Other"}}},
		{ID: "demo:exact_name", Names: []CatalogName{{Locale: "zh_cn", Name: "铁"}}},
		{ID: "demo:prefix", Names: []CatalogName{{Locale: "zh_cn", Name: "铁锭"}}},
		{ID: "demo:contains", Names: []CatalogName{{Locale: "zh_cn", Name: "精炼铁锭"}}},
	}}
	publishQueryFixture(t, f, c, "first")
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Text: " 铁 ", Limit: 1}
	var ids []string
	for {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Resources {
			ids = append(ids, item.ID)
		}
		if page.NextCursor == "" {
			break
		}
		q.Cursor = page.NextCursor
	}
	if !reflect.DeepEqual(ids, []string{"demo:exact_name", "demo:prefix", "demo:contains"}) {
		t.Fatal(ids)
	}
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Text: "DEMO:IRON"})
	if err != nil || page.Resources[0].ID != "demo:iron" {
		t.Fatal(page, err)
	}
}

func TestCatalogQueryGenerationPinsOldCompleteDataAndRejectsUnready(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	if _, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{}); !errors.Is(err, ErrCatalogNotBuilt) {
		t.Fatal(err)
	}
	if _, err := f.repo.QueryCatalogResources(ctx, "absent", resourcefs.Query{}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	first := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:a"}, {ID: "demo:b"}}}, "first")
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Limit: 1})
	if err != nil || page.NextCursor == "" {
		t.Fatal(page, err)
	}
	second := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:new"}}}, "second")
	old, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Limit: 1, Cursor: page.NextCursor})
	if err != nil || !old.Stale || old.Generation != first || len(old.Resources) != 1 || old.Resources[0].ID != "demo:b" {
		t.Fatal(old, err)
	}
	latest, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{})
	if err != nil || latest.Stale || latest.Generation != second || latest.Resources[0].ID != "demo:new" {
		t.Fatal(latest, err)
	}
	if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Limit: 1, Cursor: page.NextCursor, Generation: second}); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE catalog_generations SET query_version='' WHERE id=?`, second); err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{}); !errors.Is(err, ErrCatalogQueryNotBuilt) {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE catalog_generations SET status='failed' WHERE id=?`, first); err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Generation: first}); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal(err)
	}
}

func TestCatalogQueryRecipesDirectTagsDedupMentionAndDetails(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	// The native definition is authoritative for both body and edges. Give this
	// query fixture the tag ingredient it expects instead of contradictory refs
	// in the compatibility projection alone.
	_, project := f.files(t)
	body := []byte(`{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:bamboo"},{"tag":"demo:plants","count":2}],"result":{"item":"minecraft:stick"}}`)
	var err error
	file, err = project.Save(ctx, "query-tag-fixture", file.Path, file.Revision, body)
	if err != nil {
		t.Fatal(err)
	}
	resources[0].File, resources[0].Definition = file, body
	sink.lease.ConfigRevision, err = f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if err := sink.PublishFile(ctx, "instance", file, "parser", resources); err != nil {
		t.Fatal(err)
	}
	// The fixture explicitly declares its test document source enabled. This does
	// not implement or claim production MC datapack/source enablement rules.
	if _, err := f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',1) WHERE selection_id IS NULL`); err != nil {
		t.Fatal(err)
	}
	c := Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "minecraft:bamboo"}, {ID: "minecraft:stick"}},
		Tags: []CatalogTag{{ID: "demo:plants", Registry: "item", Status: "resolved", Members: []string{"minecraft:bamboo"}}},
		Recipes: []CatalogRecipe{
			{ID: "demo:a", Type: "minecraft:crafting_shapeless", Path: "a.json", Status: "parsed", Refs: []CatalogRecipeRef{{Role: "input", Kind: "item", ID: "minecraft:bamboo", Count: 1}, {Role: "input", Kind: "item_tag", ID: "demo:plants", Slot: 1, Count: 2}, {Role: "output", Kind: "item", ID: "minecraft:stick", Count: 1}}},
			{ID: "demo:mention", Type: "unknown:machine", Status: "unsupported"},
			{ID: "demo:output", Status: "parsed", Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "minecraft:bamboo", Count: 1}}},
		}}
	generation := publishQueryFixture(t, f, c, "first")
	q := resourcefs.Query{Kind: "recipe", Registry: "recipe", RelatedRegistry: "item", RelatedTo: "minecraft:bamboo", Role: "input", Limit: 30}
	if _, err := f.db.Exec(`INSERT INTO catalog_query_recipe_refs(pack_id,generation_id,recipe_key_id,ref_no,role,slot,alternative,ref_kind,target_id,count,certainty) VALUES('journal-pack',?,?,0,'mention',0,0,'item','minecraft:bamboo',0,'mentioned')`, generation, NewScopedID("key", "journal-pack", "recipe\x00recipe\x00demo:mention")); err != nil {
		t.Fatal(err)
	}
	page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || len(page.Resources) != 1 || page.Resources[0].ID != "demo:a" || len(page.Resources[0].Relations) != 3 {
		t.Fatal(page, err)
	}
	if page.Resources[0].Relations[1].Kind != "item_tag" || page.Resources[0].Relations[1].Slot != 1 || page.Resources[0].Relations[1].Count != 2 {
		t.Fatal(page.Resources[0])
	}
	// A mixed resource page preserves exactly the same recipe edges. The reader
	// must not require a recipe-only filter to provide those summaries.
	mixed, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{})
	if err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, res := range mixed.Resources {
		if res.ID == "demo:a" && res.Kind == "recipe" {
			matched = true
			if !reflect.DeepEqual(res.Relations, page.Resources[0].Relations) {
				t.Fatal("mixed page lost recipe evidence", res)
			}
		}
	}
	if !matched {
		t.Fatal("recipe missing from mixed page", mixed)
	}
	q.Role = "output"
	out, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q)
	if err != nil || len(out.Resources) != 1 || out.Resources[0].ID != "demo:output" {
		t.Fatal(out, err)
	}
	locate := q
	locate.Generation, locate.Role, locate.Limit = generation, "all", 1
	locate.AtKey = out.Resources[0].KeyID
	located, err := f.repo.QueryCatalogResources(ctx, "journal-pack", locate)
	if err != nil || located.Start == nil || *located.Start != 2 || located.SelectionIndex == nil ||
		*located.SelectionIndex != 2 || located.PreviousCursor == "" || located.NextCursor != "" ||
		len(located.Resources) != 1 || located.Resources[0].KeyID != locate.AtKey {
		t.Fatalf("exact recipe location = %+v, %v", located, err)
	}
	locate.AtKey = ""
	locate.Cursor = located.PreviousCursor
	previous, err := f.repo.QueryCatalogResources(ctx, "journal-pack", locate)
	if err != nil || len(previous.Resources) != 1 || previous.Resources[0].ID != "demo:mention" {
		t.Fatalf("page before exact location = %+v, %v", previous, err)
	}
	position := 1
	locate.Cursor, locate.Position = "", &position
	ordinal, err := f.repo.QueryCatalogResources(ctx, "journal-pack", locate)
	if err != nil || ordinal.Start == nil || *ordinal.Start != 1 || len(ordinal.Resources) != 1 || ordinal.Resources[0].KeyID != previous.Resources[0].KeyID {
		t.Fatalf("ordinal recipe location = %+v, %v", ordinal, err)
	}
	locate.Position, locate.AtKey = nil, "deleted"
	if _, err := f.repo.QueryCatalogResources(ctx, "journal-pack", locate); !errors.Is(err, ErrCatalogKeyNotFound) {
		t.Fatalf("missing recipe key = %v", err)
	}
	view, err := resourcefs.NewView("journal-pack", NewCatalogIndexReader(f.repo))
	if err != nil {
		t.Fatal(err)
	}
	definition, err := view.ReadDefinition(ctx, generation, page.Resources[0].KeyID)
	if err != nil || !json.Valid(definition.Body) || definition.Resource.File.Revision != file.Revision || definition.Resource.DefinitionID != page.Resources[0].DefinitionID {
		t.Fatal(definition, err)
	}
	published, readErr := view.ReadDefinition(ctx, generation, out.Resources[0].KeyID)
	if readErr != nil || published.Origin != "published_recipe" || published.Resource.SourceID != "" || published.Resource.DefinitionID == "" || string(published.Body) != "{}" {
		t.Fatal(published, readErr)
	}
	if _, err = f.db.Exec(`DELETE FROM catalog_recipe_body_bindings WHERE pack_id=? AND generation_id=? AND key_id=?`, "journal-pack", generation, out.Resources[0].KeyID); err != nil {
		t.Fatal(err)
	}
	if _, err = view.ReadDefinition(ctx, generation, out.Resources[0].KeyID); !errors.Is(err, ErrCatalogDefinitionNotFound) {
		t.Fatal(err)
	}
	if _, err = f.repo.ReadCatalogDefinition(ctx, "other", generation, page.Resources[0].KeyID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestCatalogQueryBudgetsCursorAndCancel(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:a"}}}, "first")
	for _, q := range []resourcefs.Query{{Limit: 201}, {Limit: -1}, {Text: strings.Repeat("竹", 161)}, {Text: string([]byte{0xff})}, {Cursor: "bad"}, {Cursor: strings.Repeat("a", 8193)}, {Role: "input"}, {Kind: "recipe", Registry: "recipe", RelatedTo: "demo:a", RelatedRegistry: "item", Role: "input", Limit: 101}} {
		if _, err := f.repo.QueryCatalogResources(ctx, "journal-pack", q); !errors.Is(err, ErrInvalidArgument) {
			t.Fatal(q, err)
		}
	}
	body, _ := json.Marshal(queryCursor{Version: 2, Generation: "g", Filter: "f", Key: "k", Sort: "s"})
	if _, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Cursor: base64.RawURLEncoding.EncodeToString(body)}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.repo.QueryCatalogResources(canceled, "journal-pack", resourcefs.Query{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCatalogQueryFTS5EncodingIntegrityAndDeleteCascade(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}}, "first")
	if _, err := f.db.Exec(`INSERT INTO catalog_query_fts(catalog_query_fts,rank) VALUES('integrity-check',1)`); err != nil {
		t.Fatal("FTS5 external content/index inconsistent", err)
	}
	if err := f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "catalog_query_entries", 0)
	tableCount(t, f.db, "catalog_query_terms", 0)
	tableCount(t, f.db, "catalog_query_recipe_refs", 0)
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM catalog_query_fts WHERE catalog_query_fts MATCH ?`, catalogQueryScopeToken("journal-pack", generation)).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err := CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}
