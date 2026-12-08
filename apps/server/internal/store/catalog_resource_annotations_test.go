package store

import (
	"context"
	"errors"
	"testing"
)

func TestResourceAnnotationsPagedPinnedAndScopeBound(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	c := detailCatalog()
	c.Items[0].Source = "Model source"
	c.Items[0].Names = []CatalogName{{Locale: "zh_cn", Name: "竹门", Source: "中文翻译"}, {Locale: "en_us", Name: "Bamboo door", Source: "English translation"}}
	c.Tags = append(c.Tags, CatalogTag{ID: "demo:second", Registry: "item", Status: "resolved", Members: []string{"demo:door"}}, CatalogTag{ID: "demo:block_only", Registry: "block", Status: "resolved", Members: []string{"demo:door"}})
	g := publishQueryFixture(t, f, c, "annotations-first")
	key := detailKeyID("item_model", "item", "demo:door")
	names, err := f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, key, "names", "", 1)
	if err != nil || names.Total != 2 || names.Names == nil || names.Tags != nil || len(*names.Names) != 1 || (*names.Names)[0].Source != "English translation" || names.NextCursor == "" {
		t.Fatal(names, err)
	}
	second, err := f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, key, "names", names.NextCursor, 1)
	if err != nil || (*second.Names)[0].Source != "中文翻译" || second.NextCursor != "" {
		t.Fatal(second, err)
	}
	for _, view := range []string{"tags", "names"} {
		limit := 1
		if view == "names" {
			limit = 2
		}
		if _, err = f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, key, view, names.NextCursor, limit); !errors.Is(err, ErrCatalogCursorConflict) {
			t.Fatal("cursor crossed view/limit", view, err)
		}
	}
	tags, err := f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, key, "tags", "", 1)
	if err != nil || tags.Total != 2 || tags.Tags == nil || tags.Names != nil || len(*tags.Tags) != 1 || (*tags.Tags)[0].ID != "demo:second" || tags.NextCursor == "" {
		t.Fatal("block tags leaked or count incorrect", tags, err)
	}
	c.BuiltAt = 2
	c.Items[0].Names = []CatalogName{{Locale: "zh_cn", Name: "新名", Source: "新来源"}}
	publishQueryFixture(t, f, c, "annotations-next")
	old, err := f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, key, "names", names.NextCursor, 1)
	if err != nil || !old.Stale || (*old.Names)[0].Name != "竹门" || (*old.Names)[0].Source != "中文翻译" {
		t.Fatal("annotations followed mutable/new generation", old, err)
	}
	if _, err = f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, "missing", "names", "", 20); !errors.Is(err, ErrCatalogKeyNotFound) {
		t.Fatal("missing key looked like empty names", err)
	}
	if _, err = f.repo.ReadCatalogAnnotations(ctx, "journal-pack", g, key, "names", "", 201); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal(err)
	}
}
