package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

const detailIconData = "icon-bytes"

func detailCatalog() Catalog {
	return Catalog{
		BuiltAt: 1,
		Items: []CatalogItem{
			{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}, {Locale: "en_us", Name: "Bamboo Door"}}},
			{ID: "demo:planks", Names: []CatalogName{{Locale: "zh_cn", Name: "木板"}}},
			{ID: "minecraft:iron_ingot", Names: []CatalogName{{Locale: "en_us", Name: "Iron Ingot"}}},
		},
		Icons: []CatalogIcon{{ItemID: "demo:door", Mime: "image/png", Source: "demo", Data: []byte(detailIconData), Width: 32, Height: 32}},
		Tags:  []CatalogTag{{ID: "demo:tools", Registry: "item", Status: "resolved", Members: []string{"demo:door", "demo:planks", "reference:only"}}},
		Recipes: []CatalogRecipe{
			{ID: "demo:door_recipe", Type: "minecraft:crafting_shaped", Source: "demo", Path: "data/demo/recipe/door.json", Status: "parsed", Payload: []byte(`{}`), Refs: []CatalogRecipeRef{{Role: "output", Kind: "item", ID: "demo:door", Count: 1}, {Role: "input", Kind: "item", ID: "demo:planks", Slot: 0, Count: 4}, {Role: "input", Kind: "item_tag", ID: "demo:tools", Slot: 1, Alternative: 1, Count: 2}}},
		},
	}
}

func detailKeyID(kind, registry, id string) string {
	return NewScopedID("key", "journal-pack", kind+"\x00"+registry+"\x00"+id)
}

// TestCatalogResourceDetailEqualsItsPageRow locks the contract's core invariant:
// a detail read is the same projection row the list already showed, in every
// locale, including the name fallback and the recipe evidence.
func TestCatalogResourceDetailEqualsItsPageRow(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, detailCatalog(), "detail-first")
	recipes := 0
	for _, locale := range []string{"zh_cn", "en_us", "ja_jp"} {
		page, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Limit: 200, Locale: locale})
		if err != nil || len(page.Resources) == 0 {
			t.Fatal(locale, page, err)
		}
		for _, res := range page.Resources {
			detail, err := f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", generation, res.KeyID, locale)
			if err != nil {
				t.Fatal(locale, res.KeyID, err)
			}
			if detail.Generation != generation || detail.Stale != page.Stale || detail.Completeness != page.Completeness {
				t.Fatalf("detail envelope drifted from page %s: %#v %#v", locale, detail, page)
			}
			if !reflect.DeepEqual(detail.Resource, res) {
				t.Fatalf("detail row differs from page row %s/%s\n got %#v\nwant %#v", locale, res.KeyID, detail.Resource, res)
			}
			if res.Kind == "recipe" && locale == "zh_cn" {
				recipes++
				if len(res.Relations) != 3 {
					t.Fatalf("recipe detail lost relation evidence %#v", res)
				}
				for _, rel := range res.Relations {
					if rel.Role == "" || rel.Kind == "" || rel.Certainty == "" {
						t.Fatalf("relation lost role/kind/certainty %#v", rel)
					}
				}
				if res.Relations[1].Slot != 0 || res.Relations[1].Count != 4 || res.Relations[2].Slot != 1 || res.Relations[2].Alternative != 1 {
					t.Fatalf("relation slots/alternatives drifted %#v", res.Relations)
				}
			}
		}
	}
	if recipes != 1 {
		t.Fatalf("fixture must publish exactly one recipe row, saw %d", recipes)
	}
}

// TestCatalogResourceDetailPinsGenerationAndNeverFallsBack proves an old
// generation keeps its own name and that a key it never published is a 404-level
// miss rather than a read of the current catalog.
func TestCatalogResourceDetailPinsGenerationAndNeverFallsBack(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	first := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:a", Names: []CatalogName{{Locale: "zh_cn", Name: "旧甲"}}}}}, "detail-first")
	second := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:a", Names: []CatalogName{{Locale: "zh_cn", Name: "新甲"}}}, {ID: "demo:late", Names: []CatalogName{{Locale: "zh_cn", Name: "后物"}}}}}, "detail-second")
	key := detailKeyID("item_model", "item", "demo:a")
	old, err := f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", first, key, "zh_cn")
	if err != nil || old.Generation != first || !old.Stale || old.Resource.Name != "旧甲" {
		t.Fatal("old generation must keep its own name", old, err)
	}
	now, err := f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "", key, "zh_cn")
	if err != nil || now.Generation != second || now.Stale || now.Resource.Name != "新甲" {
		t.Fatal("default read must follow the current generation", now, err)
	}
	if _, err = f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", first, detailKeyID("item_model", "item", "demo:late"), "zh_cn"); !errors.Is(err, ErrCatalogKeyNotFound) || !errors.Is(err, ErrNotFound) {
		t.Fatal("key absent from a pinned generation must not fall back", err)
	}
	if _, err = f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "absent-generation", key, "zh_cn"); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("unknown generation must be a conflict, not a miss", err)
	}
	if _, err = f.repo.ReadCatalogResourceDetail(ctx, "other-pack", second, key, "zh_cn"); !errors.Is(err, ErrNotFound) {
		t.Fatal("detail must stay inside the requested pack", err)
	}
	fresh := newProjectJournalFixture(t, true)
	if _, err = fresh.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "", key, "zh_cn"); !errors.Is(err, ErrCatalogNotBuilt) {
		t.Fatal("an unbuilt pack must report the build conflict", err)
	}
	if _, err = fresh.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "", "", "zh_cn"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("empty key id rejected", err)
	}
	if _, err = fresh.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "", strings.Repeat("k", 257), "zh_cn"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("oversized key id rejected", err)
	}
	if _, err = fresh.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "", "a\x00b", "zh_cn"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("NUL key id rejected", err)
	}
	if _, err = fresh.repo.ReadCatalogResourceDetail(ctx, "journal-pack", "", key, "zh\x00cn"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("NUL locale rejected", err)
	}
}

func TestCatalogNameBatchResolvesOrderScopeMissingAndIconStatus(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, detailCatalog(), "batch-first")
	batch, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:planks", "demo:door", "demo:door", "reference:only", "demo:never"}, "item_model", "item", "zh_cn", "")
	if err != nil {
		t.Fatal(err)
	}
	if batch.Generation != generation || batch.Stale || batch.Completeness == "" {
		t.Fatal("batch must bind one generation", batch)
	}
	got := make([]string, len(batch.Items))
	for i, item := range batch.Items {
		got[i] = item.ID
	}
	if !reflect.DeepEqual(got, []string{"demo:planks", "demo:door", "reference:only"}) {
		t.Fatalf("batch must deduplicate and keep request order, got %#v", batch.Items)
	}
	if !reflect.DeepEqual(batch.Missing, []string{"demo:never"}) {
		t.Fatalf("unpublished ids belong in missing, got %#v", batch.Missing)
	}
	sum := sha256.Sum256([]byte(detailIconData))
	door, planks := batch.Items[1], batch.Items[0]
	if door.Name != "竹门" || door.NameLocale != "zh_cn" || door.KeyID != detailKeyID("item_model", "item", "demo:door") {
		t.Fatalf("icon-bearing row drifted %#v", door)
	}
	if door.IconStatus != "ready" || door.IconMime != "image/png" || door.IconWidth != 32 || door.IconHeight != 32 || door.IconRenderer != "item-icon-v3" || door.IconSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("icon metadata must come from the pinned generation %#v", door)
	}
	if planks.IconStatus != "" || planks.IconMime != "" || planks.IconSHA256 != "" {
		t.Fatalf("an item without a catalog_icons row must carry no icon facts %#v", planks)
	}
	// The same requested ID stays apart across scopes: a tag ID resolves only for
	// the tag/item scope, and an item_model or block-registry lookup reports it as
	// missing instead of guessing from a neighbouring registry.
	tags, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:tools"}, "tag", "item", "zh_cn", "")
	if err != nil || len(tags.Items) != 1 || tags.Items[0].KeyID != detailKeyID("tag", "item", "demo:tools") || len(tags.Missing) != 0 {
		t.Fatal("tag scope drifted", tags, err)
	}
	if other, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:tools"}, "tag", "block", "zh_cn", ""); err != nil || len(other.Items) != 0 || !reflect.DeepEqual(other.Missing, []string{"demo:tools"}) {
		t.Fatal("registry scope must not leak rows", other, err)
	}
	if other, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:tools"}, "item_model", "item", "zh_cn", ""); err != nil || len(other.Items) != 0 || !reflect.DeepEqual(other.Missing, []string{"demo:tools"}) {
		t.Fatal("kind scope must not leak rows", other, err)
	}
	// The name fallback chain is the page's chain: an absent locale yields the ID.
	fallback, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:planks", "minecraft:iron_ingot"}, "item_model", "item", "ja_jp", "")
	if err != nil {
		t.Fatal(err)
	}
	if fallback.Items[0].Name != "demo:planks" || fallback.Items[0].NameLocale != "" {
		t.Fatalf("zh_cn-only name must fall back to the id %#v", fallback.Items[0])
	}
	if fallback.Items[1].Name != "Iron Ingot" || fallback.Items[1].NameLocale != "en_us" {
		t.Fatalf("en_us is the documented fallback locale %#v", fallback.Items[1])
	}
}

// TestCatalogGenerationRecordsIconFailureReasons locks the publisher half of the icon
// contract: an icon the build attempted and failed gets a non-ready row that carries the
// renderer's own reason, while a key the build never attempted keeps no row at all, so a
// read can still answer 'none' rather than inventing a failure for it. Both the batch
// name read and the member read must forward the same row for the same key.
func TestCatalogGenerationRecordsIconFailureReasons(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	catalog := Catalog{
		BuiltAt: 1,
		Items: []CatalogItem{
			{ID: "demo:door", IconStatus: "ready", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}},
			{ID: "demo:planks", IconStatus: "missing", IconReason: "missing_texture", Names: []CatalogName{{Locale: "zh_cn", Name: "木板"}}},
			{ID: "demo:unsupported", IconStatus: "missing", IconReason: "unsupported_model", Names: []CatalogName{{Locale: "zh_cn", Name: "不支持"}}},
			{ID: "demo:nomodel", IconStatus: "pending", Names: []CatalogName{{Locale: "zh_cn", Name: "无模型"}}},
		},
		Icons: []CatalogIcon{{ItemID: "demo:door", Mime: "image/png", Source: "generated", Data: []byte(detailIconData), Width: 32, Height: 32}},
		Tags:  []CatalogTag{{ID: "demo:all", Registry: "item", Status: "resolved", Members: []string{"demo:door", "demo:planks", "demo:unsupported", "demo:nomodel"}}},
	}
	generation := publishQueryFixture(t, f, catalog, "icon-failures")

	type publishedIcon struct {
		status, reason, mime, fileID, sha256, sourceKind, renderer string
		width, height                                              int
	}
	iconRow := func(id string) (publishedIcon, bool) {
		t.Helper()
		keyID := detailKeyID("item_model", "item", id)
		var present int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM catalog_icons WHERE pack_id='journal-pack' AND generation_id=? AND key_id=? AND view_kind='inventory'`, generation, keyID).Scan(&present); err != nil {
			t.Fatal(err)
		}
		if present == 0 {
			return publishedIcon{}, false
		}
		var row publishedIcon
		if err := f.db.QueryRow(`SELECT status,reason,COALESCE(mime,''),COALESCE(file_id,''),COALESCE(width,0),COALESCE(height,0),COALESCE(input_sha256,''),source_kind,renderer_version
			FROM catalog_icons WHERE pack_id='journal-pack' AND generation_id=? AND key_id=? AND view_kind='inventory'`, generation, keyID).
			Scan(&row.status, &row.reason, &row.mime, &row.fileID, &row.width, &row.height, &row.sha256, &row.sourceKind, &row.renderer); err != nil {
			t.Fatal(err)
		}
		return row, true
	}
	// A published icon keeps every fact the renderer produced and no reason.
	door, ok := iconRow("demo:door")
	sum := sha256.Sum256([]byte(detailIconData))
	if !ok || door.status != "ready" || door.reason != "" || door.mime != "image/png" || door.width != 32 || door.height != 32 || door.fileID == "" || door.sha256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("a published icon must keep its facts and no reason %#v", door)
	}
	// A failed icon is a published fact about this generation, so the row exists and
	// carries only what the attempt really knows: no file, no bytes, no size.
	for _, failed := range []struct{ id, reason string }{{"demo:planks", "missing_texture"}, {"demo:unsupported", "unsupported_model"}} {
		row, ok := iconRow(failed.id)
		if !ok {
			t.Fatalf("a failed icon must be recorded as a row for %s", failed.id)
		}
		if row.status != "missing" || row.reason != failed.reason || row.mime != "" || row.fileID != "" || row.sha256 != "" || row.width != 0 || row.height != 0 {
			t.Fatalf("a failure row may not claim icon facts %#v", row)
		}
		if row.sourceKind != "model" || row.renderer != "item-icon-v3" {
			t.Fatalf("a failure row must name the attempt that failed %#v", row)
		}
		var inputs int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM catalog_icon_inputs WHERE pack_id='journal-pack' AND generation_id=? AND key_id=?`, generation, detailKeyID("item_model", "item", failed.id)).Scan(&inputs); err != nil {
			t.Fatal(err)
		}
		if inputs != 0 {
			t.Fatalf("a failed icon claims no input definitions, got %d", inputs)
		}
	}
	if _, ok := iconRow("demo:nomodel"); ok {
		t.Fatal("a key the build never attempted must stay without an icon row")
	}
	rows, err := f.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("a failure row without file_id violates a foreign key")
	}
	rows.Close()

	// The reads forward the row as published, in both ports, with no byte facts.
	batch, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door", "demo:planks", "demo:unsupported", "demo:nomodel"}, "item_model", "item", "zh_cn", generation)
	if err != nil || len(batch.Items) != 4 {
		t.Fatal(batch, err)
	}
	byID := map[string]CatalogNameItem{}
	for _, item := range batch.Items {
		byID[item.ID] = item
	}
	if item := byID["demo:door"]; item.IconStatus != "ready" || item.IconReason != "" || item.IconSHA256 == "" {
		t.Fatalf("a ready icon must not inherit a reason %#v", item)
	}
	if item := byID["demo:nomodel"]; item.IconStatus != "" || item.IconReason != "" || item.IconRenderer != "" {
		t.Fatalf("no row means no icon facts at all %#v", item)
	}
	for _, failed := range []struct{ id, reason string }{{"demo:planks", "missing_texture"}, {"demo:unsupported", "unsupported_model"}} {
		item := byID[failed.id]
		if item.IconStatus != "missing" || item.IconReason != failed.reason || item.IconMime != "" || item.IconWidth != 0 || item.IconHeight != 0 || item.IconSHA256 != "" || item.IconRenderer != "item-icon-v3" {
			t.Fatalf("failure read must forward the row and nothing more %#v", item)
		}
	}
	page, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, detailKeyID("tag", "item", "demo:all"), "zh_cn", "", 50, false)
	if err != nil || len(page.Members) != 4 {
		t.Fatal(page, err)
	}
	for _, member := range page.Members {
		item := byID[member.Resource.ID]
		if member.IconStatus != item.IconStatus || member.IconReason != item.IconReason || member.IconMime != item.IconMime || member.IconWidth != item.IconWidth || member.IconHeight != item.IconHeight || member.IconRenderer != item.IconRenderer || member.IconSHA256 != item.IconSHA256 {
			t.Fatalf("member and batch name disagree about one icon row\n member %#v\n name %#v", member, item)
		}
	}
	// A rebuild that fixes the icon replaces the failure row's status for the new
	// generation while the pinned generation keeps reporting its own truth.
	catalog.Icons = append(catalog.Icons, CatalogIcon{ItemID: "demo:planks", Mime: "image/png", Source: "generated", Data: []byte(detailIconData), Width: 32, Height: 32})
	catalog.Items[1].IconStatus = "ready"
	catalog.Items[1].IconReason = ""
	next := publishQueryFixture(t, f, catalog, "icon-repaired")
	if next == generation {
		t.Fatal("the second publication must be a distinct generation")
	}
	repaired, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:planks"}, "item_model", "item", "zh_cn", next)
	if err != nil || len(repaired.Items) != 1 || repaired.Items[0].IconStatus != "ready" || repaired.Items[0].IconReason != "" {
		t.Fatalf("a repaired icon must report the new generation %#v", repaired.Items)
	}
	kept, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:planks"}, "item_model", "item", "zh_cn", generation)
	if err != nil || len(kept.Items) != 1 || kept.Items[0].IconStatus != "missing" || kept.Items[0].IconReason != "missing_texture" {
		t.Fatalf("a pinned generation must keep its own failure fact %#v", kept.Items)
	}
}

func TestCatalogNameBatchBudgetsGenerationAndInput(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	generation := publishQueryFixture(t, f, detailCatalog(), "batch-budget")
	var err error
	if _, err = f.repo.ResolveCatalogNames(ctx, "journal-pack", nil, "item_model", "item", "zh_cn", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("an empty id list must be rejected instead of scanning the catalog", err)
	}
	tooMany := make([]string, 201)
	for i := range tooMany {
		tooMany[i] = "demo:id" + strconv.Itoa(i)
	}
	if _, err = f.repo.ResolveCatalogNames(ctx, "journal-pack", tooMany, "item_model", "item", "zh_cn", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("batch length budget rejected", err)
	}
	if _, err = f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{strings.Repeat("a", 1025)}, "item_model", "item", "zh_cn", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("id length budget rejected", err)
	}
	if _, err = f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door\x00"}, "item_model", "item", "zh_cn", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("NUL id rejected", err)
	}
	if _, err = f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door"}, "item_model", "item", "zh\x00cn", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("NUL locale rejected", err)
	}
	// Budget checks run before generation resolution, so they fail the same way on
	// a pack that has no published catalog yet.
	fresh := newProjectJournalFixture(t, true)
	if _, err = fresh.repo.ResolveCatalogNames(ctx, "journal-pack", tooMany, "item_model", "item", "zh_cn", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("input budget must be checked before generation state", err)
	}
	if _, err = fresh.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door"}, "item_model", "item", "zh_cn", ""); !errors.Is(err, ErrCatalogNotBuilt) {
		t.Fatal("unbuilt pack reports the build conflict", err)
	}
	if _, err = f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door"}, "item_model", "item", "zh_cn", "absent-generation"); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("unknown generation must be a conflict", err)
	}
	// After a rebuild, a pinned batch still resolves the old generation's rows.
	second := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "新门"}}}}}, "batch-second")
	old, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door", "reference:only"}, "item_model", "item", "zh_cn", generation)
	if err != nil || !old.Stale || old.Generation != generation || old.Items[0].Name != "竹门" || len(old.Items) != 2 {
		t.Fatal("pinned batch drifted from its generation", old, err)
	}
	if latest, err := f.repo.ResolveCatalogNames(ctx, "journal-pack", []string{"demo:door", "reference:only"}, "item_model", "item", "zh_cn", ""); err != nil || latest.Generation != second || latest.Items[0].Name != "新门" || len(latest.Missing) != 1 || latest.Missing[0] != "reference:only" {
		t.Fatal("current batch must not mix generations", latest, err)
	}
}
