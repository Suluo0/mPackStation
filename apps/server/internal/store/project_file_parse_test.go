package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/catalogresolver"
)

func newProjectParseFixture(t *testing.T) (*projectJournalFixture, *ProjectParseStore, resourcefs.File, []resourcefs.ParsedResource) {
	t.Helper()
	f := newProjectJournalFixture(t, true)
	_, p := f.files(t)
	ctx := context.Background()
	body := []byte(`{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:bamboo"}],"result":{"item":"minecraft:stick"}}`)
	file, err := p.Save(ctx, "initial", "a.json", "", body)
	if err != nil {
		t.Fatal(err)
	}
	// Only the test fixture writes task rows. Production passes a queue execution.
	if _, err = f.db.Exec(`INSERT INTO tasks(id,pack_id,kind,title,status,lease_owner,lease_epoch,lease_sequence,lease_expires_at,created_at,updated_at) VALUES('parse-task','journal-pack','index','Parse','running','owner',1,1,9999,1,1)`); err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	sink, err := NewProjectParseStore(f.journal, ProjectParseLease{TaskID: "parse-task", Owner: "owner", Epoch: 1, ConfigRevision: revision})
	if err != nil {
		t.Fatal(err)
	}
	return f, sink, file, []resourcefs.ParsedResource{{Resource: resourcefs.Resource{ID: "demo:a", Kind: "recipe", Registry: "recipe", File: file}, Definition: body}}
}

func TestProjectParseRecreatedIdenticalFileKeepsHistoryAndReindexesOnce(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	_, project := f.files(t)
	ctx := context.Background()
	if err := sink.PublishFile(ctx, "instance", file, "v1", resources); err != nil {
		t.Fatal(err)
	}
	var previous string
	if err := f.db.QueryRow("SELECT run_id FROM project_file_parses").Scan(&previous); err != nil {
		t.Fatal(err)
	}
	if _, err := project.Delete(ctx, "remove", file.Path, file.Revision); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_parses", 0)
	tableCount(t, f.db, "parse_runs", 1)
	restored, err := project.Save(ctx, "again", file.Path, "", resources[0].Definition)
	if err != nil || restored.Revision != file.Revision {
		t.Fatal(restored, err)
	}
	if err = sink.PublishFile(ctx, "instance", restored, "v1", resources); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("old revision accepted: %v", err)
	}
	sink.lease.ConfigRevision, err = f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = sink.PublishFile(ctx, "instance", restored, "v1", resources); err != nil {
			t.Fatal(err)
		}
	}
	tableCount(t, f.db, "project_file_parses", 1)
	tableCount(t, f.db, "parse_runs", 2)
	var current string
	if err = f.db.QueryRow("SELECT run_id FROM project_file_parses").Scan(&current); err != nil || current == previous {
		t.Fatal(previous, current, err)
	}
	var matched int
	if err = f.db.QueryRow("SELECT COUNT(*) FROM project_file_changes WHERE status='pending' AND parse_run_id=?", current).Scan(&matched); err != nil || matched != 1 {
		t.Fatal(matched, err)
	}
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectParseCacheReuseVersionScopeAndDeletion(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := sink.PublishFile(ctx, "instance", file, "test-v1", resources); err != nil {
			t.Fatal(err)
		}
	}
	tableCount(t, f.db, "project_file_parses", 1)
	tableCount(t, f.db, "parse_runs", 1)
	if err := sink.PublishFile(ctx, "instance", file, "test-v2", resources); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_parses", 2)
	tableCount(t, f.db, "parse_runs", 2)
	if err := sink.PublishFile(ctx, "other-root", file, "test-v1", resources); err == nil {
		t.Fatal("scope mismatch accepted")
	}
	if _, err := f.db.Exec(`UPDATE project_file_parses SET parser_version='forged'`); err == nil {
		t.Fatal("mutable parse identity")
	}
	if _, err := f.db.Exec(`UPDATE project_file_changes SET parse_run_id='other-pack-run'`); err == nil {
		t.Fatal("invalid run linked")
	}
	// Definitions retain a RESTRICT reference to the run input. A legitimate
	// cleanup removes those children before deleting their historical run.
	if _, err := f.db.Exec(`DELETE FROM content_definitions`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`DELETE FROM parse_runs`); err != nil {
		t.Fatal(err)
	}
	tableCount(t, f.db, "project_file_parses", 0)
	events, err := f.repo.ListUnparsedProjectChanges(ctx, 0, 60)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
	if err = f.repo.DeletePack(ctx, "journal-pack"); !errors.Is(err, ErrPackHasActiveTasks) {
		t.Fatal("active task was not protected", err)
	}
	// Terminalize only this synthetic test lease so pack cascading is exercised.
	if _, err = f.db.Exec(`UPDATE tasks SET status='succeeded',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL WHERE id='parse-task'`); err != nil {
		t.Fatal(err)
	}
	if err = f.repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "journal-pack") }); err != nil {
		t.Fatal(err)
	}
	if err = CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectParseNativeCandidateRequiresResolvedInclusionAndCurrentBytes(t *testing.T) {
	f, sink, file, resources := newProjectParseFixture(t)
	ctx := context.Background()
	parserVersion, environmentJSON, environmentSHA256 := catalogresolver.ProjectJSONEnvironment("", "", "")
	environment := resourcefs.ParseEnvironment{JSON: environmentJSON, SHA256: environmentSHA256, Declared: true}
	if err := sink.PublishFileWithEnvironment(ctx, "instance", file, parserVersion, environment, resources); err != nil {
		t.Fatal(err)
	}
	makeInputSet := func() CatalogInputSet {
		t.Helper()
		manifest, fingerprint, err := f.repo.CatalogSourceManifest(ctx, "journal-pack")
		if err != nil || len(manifest) != 1 {
			t.Fatal(manifest, err)
		}
		pack, err := f.repo.GetPack(ctx, "journal-pack")
		if err != nil {
			t.Fatal(err)
		}
		revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
		if err != nil {
			t.Fatal(err)
		}
		version, _, environmentSHA := catalogresolver.ProjectJSONEnvironment(pack.MCVersion, pack.Loader, pack.LoaderVersion)
		evidence := []byte(`{"enabled_result":"` + manifest[0].EnabledResult + `","condition_result":"` + manifest[0].ConditionResult + `","order":{"known":false}}`)
		return CatalogInputSet{PackID: "journal-pack", ConfigRevision: revision, ManifestFingerprint: fingerprint, Sources: []CatalogSourceExpectation{{SourceID: manifest[0].SourceID, InputFingerprint: manifest[0].InputFingerprint, ParserVersion: version, EnvironmentSHA256: environmentSHA, SourceRulesVersion: "source-adapter-v1", ConditionRulesVersion: "mc-condition-evidence-v1", EnabledResult: manifest[0].EnabledResult, ConditionResult: manifest[0].ConditionResult, OrderEvidence: evidence}}}
	}
	inputSet := makeInputSet()
	sources, signature, coverage, err := f.repo.catalogGenerationInputs(ctx, "journal-pack", inputSet)
	if err != nil || len(sources) != 1 || sources[0].enabled != "unknown" || sources[0].condition != "unknown" || sources[0].runID == "" || coverage != "partial" {
		t.Fatal(sources, coverage, err)
	}
	source := sources[0].sourceID
	if _, err = f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',1) WHERE pack_id='journal-pack' AND id=?`, source); err != nil {
		t.Fatal(err)
	}
	inputSet = makeInputSet()
	sources, enabled, coverage, err := f.repo.catalogGenerationInputs(ctx, "journal-pack", inputSet)
	if err != nil || sources[0].enabled != "true" || sources[0].condition != "unknown" || coverage != "partial" || enabled == signature {
		t.Fatal(sources, coverage, err)
	}
	if _, err = f.db.Exec(`UPDATE packs SET mc_version='1.21.1' WHERE id='journal-pack'`); err != nil {
		t.Fatal(err)
	}
	inputSet = makeInputSet()
	sources, _, coverage, err = f.repo.catalogGenerationInputs(ctx, "journal-pack", inputSet)
	if err != nil || sources[0].runID != "" || coverage != "partial" {
		t.Fatal("old parser run was reused", sources, coverage, err)
	}
	if _, err = f.db.Exec(`UPDATE packs SET mc_version='' WHERE id='journal-pack'`); err != nil {
		t.Fatal(err)
	}
	// A directory caller must never select a successful parse of historical bytes.
	_, p := f.files(t)
	if _, err = p.Save(ctx, "newer", "a.json", file.Revision, []byte(`{"type":`)); err != nil {
		t.Fatal(err)
	}
	inputSet = makeInputSet()
	sources, changed, coverage, err := f.repo.catalogGenerationInputs(ctx, "journal-pack", inputSet)
	if err != nil || sources[0].runID != "" || coverage != "partial" || enabled == changed {
		t.Fatal(sources, coverage, err)
	}
	if _, err = f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',0) WHERE pack_id='journal-pack' AND id=?`, source); err != nil {
		t.Fatal(err)
	}
	sources, _, coverage, err = f.repo.catalogGenerationInputs(ctx, "journal-pack")
	if err != nil || sources[0].enabled != "false" || coverage != "complete" {
		t.Fatal(sources, coverage, err)
	}
	// Explicitly excluded, unresolved candidates stay excluded during publication.
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	var legacy int64
	if err = f.db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='journal-pack'`).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	inputSet = makeInputSet()
	if err = f.repo.PublishCatalogGenerationWithInputSet(ctx, Catalog{Revision: legacy, BuiltAt: 3}, "test", "excluded", inputSet, DirectCatalogPublication("journal-pack", revision)); err != nil {
		t.Fatal(err)
	}
	var condition, enabledState, status, parser, environmentSHA string
	if err = f.db.QueryRow(`SELECT condition_result,json_extract(order_evidence,'$.enabled_result'),inclusion_status,expected_parser_version,expected_environment_sha256 FROM catalog_generation_sources WHERE source_id=?`, source).Scan(&condition, &enabledState, &status, &parser, &environmentSHA); err != nil || condition != "unknown" || enabledState != "false" || status != "excluded" || parser == "" || environmentSHA == "" {
		t.Fatal(condition, enabledState, status, parser, environmentSHA, err)
	}
}

func TestCatalogCurrentRunRejectsPathHashMissingAndExtraInputs(t *testing.T) {
	for _, scenario := range []string{"path", "hash", "missing", "extra", "unbound", "duplicate"} {
		t.Run(scenario, func(t *testing.T) {
			f := newProjectJournalFixture(t, true)
			ctx := context.Background()
			if _, err := f.db.Exec(`INSERT INTO pack_mods(id,pack_id,source,display_name,status,added_at,updated_at) VALUES('mod','journal-pack','local','Demo','installed',1,1)`); err != nil {
				t.Fatal(err)
			}
			primary := PackScopedFile{ID: "primary", SHA256: strings.Repeat("a", 64), SizeBytes: 1, Verified: true}
			if err := f.repo.EnsurePackSelection(ctx, PackScopedSelection{PackID: "journal-pack", PackModID: "mod", ModID: "demo", SelectionID: "selected", VersionID: "version", SourceID: "selected-source", ManifestSHA256: primary.SHA256, Acquisition: "local", VersionStatus: "ready", File: &primary, LogicalPath: "mods/demo.jar", CreatedAt: 1}); err != nil {
				t.Fatal(err)
			}
			input := ScopedParse{PackID: "journal-pack", RunID: "good", SourceID: "selected-source", File: primary, LogicalPath: "mods/demo.jar", InputSHA256: primary.SHA256, ParserVersion: "test", ConfigRevision: 1, CreatedAt: 1}
			if err := f.repo.PersistScopedParse(ctx, input); err != nil {
				t.Fatal(err)
			}
			input.RunID = "bad"
			input.CreatedAt = 2
			if scenario == "path" {
				input.LogicalPath = "mods/other.jar"
			}
			if err := f.repo.PersistScopedParse(ctx, input); err != nil {
				t.Fatal(err)
			}
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := f.db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "hash":
				exec(`UPDATE parse_run_inputs SET actual_sha256=? WHERE run_id='bad'`, strings.Repeat("b", 64))
			case "missing":
				exec(`DELETE FROM parse_run_inputs WHERE run_id='bad'`)
			case "extra":
				exec(`INSERT INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path) VALUES('journal-pack','selected-source',1,'primary','extra','extra')`)
				exec(`INSERT INTO parse_run_inputs(pack_id,run_id,input_no,source_input_no,logical_path,actual_sha256,file_id) VALUES('journal-pack','bad',1,1,'extra',?,'primary')`, primary.SHA256)
				exec(`DELETE FROM source_inputs WHERE source_id='selected-source' AND input_no=1`)
			case "unbound":
				exec(`UPDATE parse_run_inputs SET source_input_no=NULL WHERE run_id='bad'`)
			case "duplicate":
				exec(`INSERT INTO parse_run_inputs(pack_id,run_id,input_no,source_input_no,logical_path,actual_sha256,file_id) VALUES('journal-pack','bad',1,0,'mods/demo.jar',?,'primary')`, primary.SHA256)
			}
			sources, signature, _, err := f.repo.catalogGenerationInputs(ctx, "journal-pack")
			if err != nil || len(sources) != 1 || sources[0].runID != "good" {
				t.Fatal(sources, err)
			}
			// Changing unresolved declared bytes must still change the input signature.
			replacement := PackScopedFile{ID: "replacement", SHA256: strings.Repeat("c", 64), SizeBytes: 1, Verified: true}
			if err = f.repo.registerScopedFile(ctx, replacement, 3); err != nil {
				t.Fatal(err)
			}
			exec(`UPDATE source_inputs SET file_id='replacement' WHERE source_id='selected-source'`)
			sources, next, coverage, err := f.repo.catalogGenerationInputs(ctx, "journal-pack")
			if err != nil || sources[0].runID != "" || next == signature || coverage != "partial" {
				t.Fatal(sources, coverage, err)
			}
		})
	}
}

func TestProjectParseUpgradeFrom35PreservesPendingEvents(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := sql.Open("sqlite", dbPath)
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
		if m.version > 35 {
			break
		}
		if err = applyMigration(db, m); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	ctx := context.Background()
	directory := t.TempDir()
	if err = repo.CreatePack(ctx, PackRecord{ID: "old", Name: "Old", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: "v", PackID: "old", Version: "1.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	// An older binary set the binding with a pending check over the write journal
	// alone, so the test writes that statement instead of asking this binary to read
	// the rename table the upgrade has not applied yet. The same holds for the saved
	// file: this binary's write guard counts unfinished work in every intent table, so
	// its journal cannot write onto a schema the upgrade has not applied yet.
	if _, err = db.ExecContext(ctx, `UPDATE packs SET instance_dir=? WHERE id=?`, directory, "old"); err != nil {
		t.Fatal(err)
	}
	if err = repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "old", ID: "root", Directory: directory, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	journal, err := NewProjectFileJournal(repo, "old", "root", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	root, err := resourcefs.OpenRoot(directory, resourcefs.Options{Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	p, err := resourcefs.NewFileProject("root", root, journal)
	if err != nil {
		t.Fatal(err)
	}
	file := seedLegacyProjectFile(t, db, directory, "old", "root", "old.json", `{}`)
	_ = p.Close()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := NewRepository(db).ListUnparsedProjectChanges(ctx, 0, 60)
	if err != nil || len(changes) != 1 || changes[0].Revision != file.Revision {
		t.Fatal(changes, err)
	}
	if err = CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = nil
	db, err = Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	tableCount(t, db, "schema_migrations", CurrentSchemaVersion)
	tableCount(t, db, "project_file_changes", 1)
}
