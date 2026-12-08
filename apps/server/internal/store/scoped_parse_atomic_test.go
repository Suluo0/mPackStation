package store

import (
	"context"
	"encoding/json"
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
