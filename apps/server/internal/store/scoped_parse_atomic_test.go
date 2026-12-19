package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedParseFailureRollsBackBatchAndCanRetry(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "parse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewRepository(db)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('pack','pack',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO pack_content_sources(pack_id,id,kind,created_at) VALUES('pack','source','document',1)`); err != nil {
		t.Fatal(err)
	}
	definition := ScopedDefinition{ID: "definition", KeyID: "key", Kind: "item_model", Registry: "item", ResourceKey: "demo:item", ArchivePath: "assets/demo/models/item/item.json", Payload: json.RawMessage(`{}`), ParseStatus: "parsed", RuntimeStatus: "static"}
	input := ScopedParse{PackID: "pack", RunID: "run", SourceID: "source", ParserVersion: "test", ConfigRevision: 1, CreatedAt: 1,
		File: PackScopedFile{ID: "file", SHA256: strings.Repeat("a", 64), SizeBytes: 1, MediaType: "application/zip", Verified: true}, InputSHA256: strings.Repeat("a", 64),
		Definitions: []ScopedDefinition{definition, definition}}
	if err := r.PersistScopedParse(ctx, input); err == nil {
		t.Fatal("duplicate definition accepted")
	}
	for _, table := range []string{"file_objects", "source_inputs", "parse_runs", "parse_run_inputs", "content_keys", "content_definitions", "parse_coverage"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("failed batch leaked %s rows: %d", table, count)
		}
	}
	input.Definitions = input.Definitions[:1]
	if err := r.PersistScopedParse(ctx, input); err != nil {
		t.Fatal("retry after rollback:", err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM content_definitions WHERE pack_id='pack' AND run_id='run'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	var status string
	if err := db.QueryRow(`SELECT execution_status FROM parse_runs WHERE pack_id='pack' AND id='run'`).Scan(&status); err != nil || status != "succeeded" {
		t.Fatal(status, err)
	}
}

func TestScopedAssetBatchesPreserveFieldsAndRollbackAcrossBoundary(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "parse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	r := NewRepository(db)
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('pack','pack',1,1,1);
	INSERT INTO pack_content_sources(pack_id,id,kind,created_at) VALUES('pack','source','document',1)`); err != nil {
		t.Fatal(err)
	}
	input := ScopedParse{PackID: "pack", RunID: "run", SourceID: "source", ParserVersion: "test", ConfigRevision: 1, CreatedAt: 1, File: PackScopedFile{ID: "file", SHA256: strings.Repeat("a", 64), SizeBytes: 1, MediaType: "application/zip", Verified: true}, InputSHA256: strings.Repeat("a", 64)}
	for i := 0; i < 2*parseWriteBatchSize+3; i++ {
		id := fmt.Sprintf("%03d", i)
		kind := []string{"item_model", "texture", "block_model"}[i%3]
		d := ScopedDefinition{ID: "def-" + id, KeyID: "key-" + id, Kind: kind, Registry: "item", ResourceKey: "demo:item_" + id, ArchivePath: "assets/demo/" + id + ".json", Payload: json.RawMessage(`{"name":"` + id + `"}`)}
		if i%2 == 1 {
			d.ParseStatus = "partial"
			d.RuntimeStatus = "dynamic"
			d.Diagnostics = json.RawMessage(`{"reason":"test"}`)
		}
		input.Definitions = append(input.Definitions, d)
	}
	broken := input
	broken.Definitions = append(broken.Definitions, broken.Definitions[0])
	if err = r.PersistScopedParse(ctx, broken); err == nil {
		t.Fatal("late duplicate accepted")
	}
	for _, table := range []string{"content_keys", "content_definitions", "asset_definitions", "parse_runs"} {
		if n := tagMemberRows(t, db, "SELECT count(*) FROM "+table); n != 0 {
			t.Fatal("earlier batch not rolled back", table, n)
		}
	}
	if err = r.PersistScopedParse(ctx, input); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT d.id,d.key_id,d.raw_text,d.diagnostics,d.parse_status,d.runtime_status,a.form,a.support_status
	FROM content_definitions d JOIN asset_definitions a ON a.pack_id=d.pack_id AND a.definition_id=d.id ORDER BY d.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for i, d := range input.Definitions {
		if !rows.Next() {
			t.Fatal("missing row", i, rows.Err())
		}
		var actual [8]string
		if err = rows.Scan(&actual[0], &actual[1], &actual[2], &actual[3], &actual[4], &actual[5], &actual[6], &actual[7]); err != nil {
			t.Fatal(err)
		}
		want := [8]string{d.ID, d.KeyID, string(d.Payload), string(d.Diagnostics), d.ParseStatus, d.RuntimeStatus, d.Kind, d.ParseStatus}
		if i%2 == 0 {
			want[3], want[4], want[5], want[7] = "{}", "parsed", "static", "parsed"
		}
		if actual != want {
			t.Fatal(i, actual, want)
		}
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatal("unexpected result", rows.Err())
	}
}
