package store

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// On a single expanded member edit only that tag gets a new membership set.
// Check both directions after another publication and keep old pages intact.
func TestSharedTagEdgesOnlyRewriteChangedTag(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := t.Context()
	const pack = "journal-pack"
	const tags, members = 48, 64
	var c Catalog
	for i := range tags {
		tag := CatalogTag{Registry: "item", Status: "resolved", ID: fmt.Sprintf("demo:tag%d", i)}
		for j := range members {
			tag.Members = append(tag.Members, fmt.Sprintf("demo:key%d", j))
		}
		c.Tags = append(c.Tags, tag)
	}
	original := publishQueryFixture(t, f, c, "all-members")
	c.Tags[0].Members[0] = "demo:replacement"
	update := publishQueryFixture(t, f, c, "one-member")
	c.Tags[0].Members[0] = "demo:key0"
	c.Items = []CatalogItem{{ID: "demo:other"}}
	restore := publishQueryFixture(t, f, c, "restored")
	for _, step := range []struct {
		generation    string
		rows, reverse int
	}{
		{original, tags * members, tags}, {update, members, tags - 1}, {restore, 0, tags},
	} {
		n := tagMemberRows(t, f.db, "SELECT count(*) FROM catalog_tag_members WHERE generation_id=?", step.generation)
		item := detailKeyID("item_model", "item", "demo:key0")
		ids, err := f.repo.ReadCatalogResourceTagIDs(ctx, pack, step.generation, item)
		if err != nil || n != step.rows || len(ids) != step.reverse {
			t.Fatal("reverse", n, len(ids), step, err)
		}
		key := detailKeyID("tag", "item", "demo:tag0")
		page, err := f.repo.ReadCatalogTagMembers(ctx, pack, step.generation, key, "en_us", "", 100, true)
		if err != nil || page.Total != members || len(page.Members) != members {
			t.Fatal("members", step, err, page.Total)
		}
		keys := tagMemberKeys(page.Members)
		if slices.Contains(keys, item) != (step.generation != update) || slices.Contains(keys, detailKeyID("item_model", "item", "demo:replacement")) != (step.generation == update) {
			t.Fatal("obsolete tag contents", step)
		}
		t.Logf("stored=%d reverse=%d confirmed=%d", n, len(ids), page.Total)
	}
}

func TestSharedTagEdgesKeepEvidenceAndCurrentMemberPresentation(t *testing.T) {
	f, old := newTagMemberFixture(t)
	ctx := t.Context()
	const pack = "journal-pack"
	key := detailKeyID("tag", "item", tagMemberEvidenceTag)
	member := detailKeyID("item_model", "item", "demo:m1")
	before, err := f.repo.ReadCatalogTagMembers(ctx, pack, old, key, "zh_cn", "", 1, true)
	if err != nil || before.NextCursor == "" || len(before.Members) != 1 || len(before.Members[0].Evidence) == 0 {
		t.Fatal(before, err)
	}
	c := Catalog{BuiltAt: 2, Items: []CatalogItem{{ID: "demo:m1", Names: []CatalogName{{Locale: "zh_cn", Name: "改名"}}}},
		Tags: []CatalogTag{
			{ID: tagMemberEvidenceTag, Registry: "item", Status: "resolved", Members: tagMemberCatalogMembers},
			{ID: "demo:new", Registry: "item", Status: "resolved", Members: []string{"demo:m1"}},
		}, Recipes: []CatalogRecipe{{ID: "demo:make", Status: "parsed", Refs: []CatalogRecipeRef{{Role: "input", Kind: "item_tag", ID: tagMemberEvidenceTag, Count: 1}}}}}
	current := publishQueryFixture(t, f, c, "shared-edges")
	for _, table := range []string{"catalog_tag_members", "catalog_tag_member_evidence"} {
		if n := tagMemberRows(t, f.db, "SELECT count(*) FROM "+table+" WHERE generation_id=? AND tag_key_id=?", current, key); n != 0 {
			t.Fatal("rewrote", table, n)
		}
	}
	page, err := f.repo.ReadCatalogTagMembers(ctx, pack, current, key, "zh_cn", "", 1, true)
	if err != nil || page.Total != int64(len(tagMemberCatalogMembers)) || len(page.Members) != 1 || page.Members[0].Resource.Name != "改名" || !reflect.DeepEqual(page.Members[0].Evidence, before.Members[0].Evidence) {
		t.Fatal("shared members", page, err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, pack, current, key, "zh_cn", before.NextCursor, 1, true); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatalf("accepted old cursor: %v", err)
	}
	if next, err := f.repo.ReadCatalogTagMembers(ctx, pack, old, key, "zh_cn", before.NextCursor, 1, true); err != nil || len(next.Members) != 1 {
		t.Fatal("old page", next, err)
	}
	want := []string{"demo:new", tagMemberEvidenceTag}
	tags, err := f.repo.ReadCatalogResourceTagIDs(ctx, pack, current, member)
	if err != nil || !slices.Equal(tags, want) {
		t.Fatal("reverse", tags, err)
	}
	var cursor string
	for i, id := range want {
		a, err := f.repo.ReadCatalogAnnotations(ctx, pack, current, member, "tags", cursor, 1)
		if err != nil || a.Total != 2 || a.Tags == nil || len(*a.Tags) != 1 || (*a.Tags)[0].ID != id || (a.NextCursor == "") != (i == 1) {
			t.Fatal("annotations", i, a, err)
		}
		cursor = a.NextCursor
	}
	suggest, err := f.repo.ListCatalogTagSuggestions(ctx, pack, CatalogTagSuggestionQuery{Registry: "item", Generation: current, Needle: "tools"})
	if err != nil || len(suggest.Tags) != 1 || suggest.Tags[0].Members != page.Total {
		t.Fatal("suggestion", suggest, err)
	}
	for _, q := range []resourcefs.Query{
		{Kind: "item_model", Registry: "item", Text: "#tools", WithTotal: true},
		{Kind: "recipe", Registry: "recipe", RelatedRegistry: "item", RelatedTo: "demo:m1", Role: "input", WithTotal: true},
	} {
		got, err := f.repo.QueryCatalogResources(ctx, pack, q)
		n := int(page.Total)
		if q.Kind == "recipe" {
			n = 1
		}
		if err != nil || len(got.Resources) != n || got.Total == nil || int(*got.Total) != n {
			t.Fatal("filter", q, got, err)
		}
	}
	legacy, g, err := f.repo.ReadCatalogGeneration(ctx, pack, current, false, "zh_cn")
	if err != nil || g != current {
		t.Fatal(err)
	}
	var forward, reverse bool
	for _, tag := range legacy.Tags {
		if tag.ID == tagMemberEvidenceTag {
			forward = slices.Equal(tag.Members, tagMemberCatalogMembers)
		}
	}
	for _, item := range legacy.Items {
		if item.ID == "demo:m1" {
			reverse = slices.Equal(item.Tags, want)
		}
	}
	if !forward || !reverse {
		t.Fatal("legacy", forward, reverse)
	}
	c.Tags[0].MemberCertainty = "possible"
	changed := publishQueryFixture(t, f, c, "conditional")
	next, err := f.repo.ReadCatalogTagMembers(ctx, pack, changed, key, "zh_cn", "", 1, true)
	if err != nil || next.Total != page.Total || len(next.Members) != 1 || next.Members[0].Certainty != "possible" {
		t.Fatal("changed certainty", next, err)
	}
	tags, err = f.repo.ReadCatalogResourceTagIDs(ctx, pack, changed, member)
	if err != nil || !slices.Equal(tags, want[:1]) {
		t.Fatal("possible became confirmed", tags, err)
	}
}
