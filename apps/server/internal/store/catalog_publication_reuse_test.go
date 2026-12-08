package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestIdenticalCatalogPublicationKeepsVersionWithoutWritingProjection(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	catalog := Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}}
	first := publishQueryFixture(t, f, catalog, "reuse-first")
	// This makes repeated SQL publication fail. Success must come from retaining
	// the usable version, not creating another copy with identical content.
	if _, err := f.db.Exec(`CREATE TRIGGER reject_same_publication BEFORE INSERT ON catalog_generations BEGIN SELECT RAISE(ABORT,'unnecessary full publication'); END`); err != nil {
		t.Fatal(err)
	}
	catalog.BuiltAt = 2
	second := publishQueryFixture(t, f, catalog, "reuse-second")
	if second != first {
		t.Fatal("identical output changed the query version", first, second)
	}
}

func TestCatalogPublicationRebuildsChangedOutputAndPolicy(t *testing.T) {
	for _, change := range []string{"name", "icon bytes", "recipe body", "raw whitespace", "warning", "resolver", "query version", "input fingerprint", "config", "missing fingerprint"} {
		t.Run(change, func(t *testing.T) {
			f := newProjectJournalFixture(t, true)
			catalog := Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}}}, Icons: []CatalogIcon{{ItemID: "demo:door", Mime: "image/png", Width: 16, Height: 16, Data: []byte("first")}}, Recipes: []CatalogRecipe{{ID: "demo:recipe", Type: "demo:machine", Status: "unsupported", Payload: json.RawMessage(`{"type":"demo:machine","value":1}`)}}}
			first := publishQueryFixture(t, f, catalog, "changed-first")
			resolver := "test"
			catalog.BuiltAt = 2
			switch change {
			case "name":
				catalog.Items[0].Names[0].Name = "铁门"
			case "icon bytes":
				catalog.Icons[0].Data = []byte("second")
			case "recipe body":
				catalog.Recipes[0].Payload = json.RawMessage(`{"type":"demo:machine","value":2}`)
			case "raw whitespace":
				catalog.Recipes[0].Payload = json.RawMessage(`{ "type": "demo:machine", "value": 1 }`)
			case "warning":
				catalog.Warnings = []string{"missing optional source"}
			case "resolver":
				resolver = "test-next"
			case "query version":
				if _, err := f.db.Exec(`UPDATE catalog_generations SET query_version='old-query' WHERE id=?`, first); err != nil {
					t.Fatal(err)
				}
			case "config":
				if _, err := f.db.Exec(`UPDATE packs SET config_revision=config_revision+1 WHERE id='journal-pack'`); err != nil {
					t.Fatal(err)
				}
			case "input fingerprint":
				if _, err := f.db.Exec(`UPDATE catalog_generations SET input_sha256='older-input' WHERE id=?`, first); err != nil {
					t.Fatal(err)
				}
			case "missing fingerprint":
				if _, err := f.db.Exec(`UPDATE catalog_generations SET diagnostics=json_remove(diagnostics,'$.publication_sha256') WHERE id=?`, first); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			config, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
			if err != nil {
				t.Fatal(err)
			}
			state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
			if err != nil {
				t.Fatal(err)
			}
			catalog.Revision = state.SourceRevision
			if err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", config, catalog, resolver, "changed-second"); err != nil {
				t.Fatal(err)
			}
			var current string
			if err = f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&current); err != nil || current == first {
				t.Fatal("changed publication reused stale version", current, err)
			}
		})
	}
}

func TestCatalogReuseCannotNormalizeInvalidTextIntoAnAcceptedName(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	catalog := Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:door", Names: []CatalogName{{Locale: "zh_cn", Name: "�"}}}}}
	first := publishQueryFixture(t, f, catalog, "valid-text")
	catalog.BuiltAt = 2
	catalog.Items[0].Names[0].Name = string([]byte{0xff})
	ctx := context.Background()
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	config, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", config, catalog, "test", "invalid-text"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("reuse bypassed invalid UTF-8 rejection", err)
	}
	var current string
	if err = f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&current); err != nil || current != first {
		t.Fatal("invalid text replaced current generation", current, err)
	}
}
