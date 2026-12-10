package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestModContentDefinitionReferencePreservesDirectoryBodies(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "content.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(configure(db))
	check(ensureMigrationTable(db))
	migrations, err := loadMigrations()
	check(err)
	for _, migration := range migrations {
		if migration.version > 53 {
			break
		}
		check(applyMigration(db, migration))
	}
	_, err = db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`)
	check(err)
	repo := NewRepository(db)
	mod := PackModRecord{ID: "m", PackID: "p", ModID: "demo", Source: "local", DisplayName: "Demo", Status: "installed"}
	check(repo.AddPackMod(ctx, &mod))
	record := ModContentRecord{ID: "c", PackID: "p", ModID: "m", Modid: "demo", Kind: "item_model", Path: "assets/demo/models/item/test.json", Key: "demo:test", Payload: "{\n \"parent\": \"item/generated\"\n}", ParsedAt: 1}
	check(repo.ReplaceModContent(ctx, "p", "m", []ModContentRecord{record}))
	check(db.Close())
	db, err = Open(path)
	check(err)
	repo = NewRepository(db)
	assertOriginalBytes := func() {
		t.Helper()
		item, err := repo.GetModContent(ctx, "p", "m", "c")
		if err != nil || item.Payload != record.Payload {
			t.Fatalf("directory detail: %+v, %v", item, err)
		}
		items, _, total, err := repo.ListModContent(ctx, "p", "m", record.Kind, 20, "")
		if err != nil || total != 1 || len(items) != 1 || items[0].Payload != record.Payload {
			t.Fatalf("directory list: %+v, %d, %v", items, total, err)
		}
		snapshot, err := repo.CatalogSourceSnapshot(ctx, "p")
		if err != nil || len(snapshot.Content) != 1 || snapshot.Content[0].Payload != record.Payload {
			t.Fatalf("catalog fallback: %+v, %v", snapshot.Content, err)
		}
	}
	assertOriginalBytes()
	file := PackScopedFile{ID: "file", SHA256: strings.Repeat("a", 64), SizeBytes: 1, MediaType: "application/zip", Verified: true}
	check(repo.EnsurePackSelection(ctx, PackScopedSelection{PackID: "p", PackModID: "m", ModID: "demo", SelectionID: "selection", VersionID: "version", SourceID: "source", ManifestSHA256: file.SHA256, Acquisition: "local", VersionStatus: "ready", CreatedAt: 1}))
	definition := ScopedDefinition{ID: "definition", KeyID: "key", Kind: record.Kind, Registry: "item", ResourceKey: record.Key, ArchivePath: record.Path, Payload: json.RawMessage(record.Payload), ParseStatus: "parsed", RuntimeStatus: "static"}
	parse := ScopedParse{PackID: "p", RunID: "run", SourceID: "source", ParserVersion: "test", File: file, InputSHA256: file.SHA256, ConfigRevision: 1, CreatedAt: 2, Definitions: []ScopedDefinition{definition}}
	run := ModContentRunRecord{ID: "run", PackID: "p", ModID: "m", SHA1: strings.Repeat("b", 40), Status: "succeeded", StartedAt: 1, FinishedAt: 2}
	badRecord := record
	badRecord.Key = "demo:other"
	if err := repo.PublishModContentParse(ctx, parse, []ModContentRecord{badRecord}, run, "parse-request", nil); err == nil {
		t.Fatal("published a linked body with mismatched key")
	}
	assertOriginalBytes()
	current, err := repo.HasCurrentScopedParse(ctx, "p", "m", "test", "")
	check(err)
	if current {
		t.Fatal("failed projection retained reusable scoped evidence")
	}
	if _, err := repo.GetModContentRunBySHA(ctx, "m", run.SHA1); err != ErrNotFound {
		t.Fatalf("failed projection persisted a completed run: %v", err)
	}
	check(repo.PublishModContentParse(ctx, parse, []ModContentRecord{record}, run, "parse-request", nil))
	current, err = repo.HasCurrentScopedParse(ctx, "p", "m", "test", "")
	check(err)
	if !current {
		t.Fatal("successful retry was not reusable")
	}
	for _, query := range []string{
		`SELECT count(*) FROM activities WHERE pack_id='p' AND kind='content' AND action='mod_content.parsed'`,
		`SELECT count(*) FROM outbox_events WHERE pack_id='p' AND event_type='mod_content.parsed'`,
		`SELECT count(*) FROM audit_events WHERE pack_id='p' AND action='mod_content.parsed'`,
	} {
		var count int
		check(db.QueryRow(query).Scan(&count))
		if count != 1 {
			t.Fatalf("successful parse evidence count %d for %s", count, query)
		}
	}
	var inline string
	check(db.QueryRow(`SELECT payload FROM mod_content WHERE id='c'`).Scan(&inline))
	if inline != "{}" {
		t.Fatalf("body was written twice: %q", inline)
	}
	assertOriginalBytes()
	check(db.Close())
	db, err = Open(path)
	check(err)
	repo = NewRepository(db)
	assertOriginalBytes()
	check(repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "p") }))
	var refs int
	check(db.QueryRow(`SELECT COUNT(*) FROM mod_content_definition_refs`).Scan(&refs))
	if refs != 0 {
		t.Fatalf("orphaned references: %d", refs)
	}
}
