package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogWinnersPreserveCurrentRunsScopeStatusAndTieOrder(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "winners.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewRepository(db)
	ctx := context.Background()
	for _, pack := range []string{"pack", "other"} {
		if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES(?,?,1,1,1)`, pack, pack); err != nil {
			t.Fatal(err)
		}
	}
	add := func(pack, run, definition, key, status string, at int64) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO pack_content_sources(pack_id,id,kind,created_at) VALUES(?,?,'document',1)`, pack, run); err != nil {
			t.Fatal(err)
		}
		input := ScopedParse{PackID: pack, RunID: run, SourceID: run, ParserVersion: "test", ConfigRevision: 1, CreatedAt: at,
			File: PackScopedFile{ID: "file", SHA256: strings.Repeat("a", 64), SizeBytes: 1, MediaType: "application/zip", Verified: true}, InputSHA256: strings.Repeat("a", 64),
			Definitions: []ScopedDefinition{{ID: definition, KeyID: key, Kind: "item_model", Registry: "item", ResourceKey: "demo:" + key, ArchivePath: "assets/demo/models/item/item.json", Payload: json.RawMessage(`{}`), ParseStatus: status, RuntimeStatus: "static"}}}
		if err := r.PersistScopedParse(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	add("pack", "r-old", "old", "a", "parsed", 1)
	add("pack", "r-z", "z", "a", "parsed", 20)
	add("pack", "r-a", "a", "a", "partial", 20)
	add("pack", "r-inactive", "inactive", "a", "parsed", 40)
	add("pack", "r-invalid", "invalid", "a", "invalid", 50)
	add("pack", "r-partial", "partial", "b", "partial", 3)
	add("other", "r-other", "other", "a", "parsed", 60)
	sources := []catalogSourceRun{
		{sourceID: "r-old", runID: "r-old", enabled: "true", condition: "true"},
		{sourceID: "r-z", runID: "r-z", enabled: "true", condition: "true"},
		{sourceID: "r-a", runID: "r-a", enabled: "true", condition: "true"},
		{sourceID: "r-partial", runID: "r-partial", enabled: "true", condition: "true"},
	}
	winners, decisions, err := r.catalogDefinitionWinners(ctx, "pack", sources)
	if err != nil {
		t.Fatal(err)
	}
	if len(winners) != 1 || winners["b"] != "partial" || decisions["a"].State != "unknown" {
		t.Fatalf("unordered cross-source overlap must stay unknown; winners=%#v decisions=%#v", winners, decisions)
	}
	if decisions["b"].Reason != "only proven active definition" {
		t.Fatalf("single proven candidate should not need source rank: %#v", decisions["b"])
	}
	plan, err := db.Query(`EXPLAIN QUERY PLAN `+catalogSelectedDefinitionsSQL, `["r-old","r-z","r-a","r-partial"]`, "pack")
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	var indexed bool
	for plan.Next() {
		var id, parent, unused int
		var detail string
		if err := plan.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		indexed = indexed || strings.Contains(detail, "SEARCH d USING INDEX") && strings.Contains(detail, "(pack_id=? AND run_id=?)")
	}
	if err := plan.Err(); err != nil || !indexed {
		t.Fatalf("definition lookup did not use both pack and selected run: %v", err)
	}
}
