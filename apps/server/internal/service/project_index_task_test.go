package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type projectIndexFixture struct {
	db                *sql.DB
	app               *API
	queue             *task.Queue
	files             *resourcefs.Project
	packID, directory string
}

func newProjectIndexFixture(t *testing.T) *projectIndexFixture {
	t.Helper()
	db, a, packID, _ := newP7Fixture(t)
	t.Cleanup(func() { _ = db.Close() })
	directory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(directory, "data/demo/recipes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(context.Background(), packID, directory); err != nil {
		t.Fatal(err)
	}
	files, err := a.OpenProjectFiles(context.Background(), packID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = files.Close() })
	q, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.RegisterProjectIndexHandler(q); err != nil {
		t.Fatal(err)
	}
	return &projectIndexFixture{db: db, app: a, queue: q, files: files, packID: packID, directory: directory}
}
func (f *projectIndexFixture) save(t *testing.T, op, expected, body string) resourcefs.File {
	t.Helper()
	file, err := f.files.Save(context.Background(), op, "data/demo/recipes/test.json", expected, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return file
}
func (f *projectIndexFixture) dispatch(t *testing.T) {
	t.Helper()
	_, count, err := f.app.DispatchProjectChanges(context.Background(), 0)
	if err != nil || count == 0 {
		t.Fatal(count, err)
	}
}
func (f *projectIndexFixture) run(t *testing.T, want task.Status) *task.Task {
	t.Helper()
	leased, err := f.queue.RunOnce(context.Background(), "project-test")
	if err != nil {
		t.Fatal(err)
	}
	current, err := f.queue.Get(context.Background(), leased.ID)
	if err != nil || current.Status != want {
		t.Fatalf("task=%+v err=%v want=%s", current, err, want)
	}
	return current
}
func projectIndexCount(t *testing.T, db *sql.DB, query string, want int, args ...any) {
	t.Helper()
	var got int
	if err := db.QueryRow(query, args...).Scan(&got); err != nil || got != want {
		t.Fatalf("count=%d want=%d err=%v query=%s", got, want, err, query)
	}
}

const projectTestRecipe = `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:bamboo"}],"result":{"item":"minecraft:stick","count":2}}`

func TestProjectIndexSaveQueueParseKeepsDirectoryPublicationSeparate(t *testing.T) {
	f := newProjectIndexFixture(t)
	file := f.save(t, "recipe", "", projectTestRecipe)
	f.dispatch(t)
	f.dispatch(t)
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='index'`, 1)
	f.run(t, task.StatusSucceeded)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM recipe_terms WHERE ref_kind='item'`, 2)
	projectIndexCount(t, f.db, `SELECT count(*) FROM parse_run_inputs WHERE actual_sha256=? AND logical_path='data/demo/recipes/test.json'`, 1, file.Revision)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes WHERE status='pending' AND parse_run_id IS NOT NULL`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM catalog_generations WHERE status='ready'`, 0)
	projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project_file_parsed'`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM pack_content_sources WHERE json_extract(descriptor,'$.resource_indexed')=1 AND json_extract(descriptor,'$.resource_enabled') IS NULL`, 1)
	_, count, err := f.app.DispatchProjectChanges(context.Background(), 0)
	if err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err = store.CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectIndexInvalidChangedInputPreservesHistoricalParse(t *testing.T) {
	f := newProjectIndexFixture(t)
	first := f.save(t, "first", "", projectTestRecipe)
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	f.save(t, "broken", first.Revision, `{"type":`)
	f.dispatch(t)
	failed := f.run(t, task.StatusFailed)
	if failed.ErrorCode != "project_resource_invalid" {
		t.Fatal(failed.ErrorCode)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes WHERE status='pending' AND parse_run_id IS NULL`, 1)
	// Last successful bytes are retained but cannot become a parse of new bytes.
	projectIndexCount(t, f.db, `SELECT count(*) FROM parse_runs WHERE execution_status='succeeded'`, 1)
}

func TestProjectIndexSupersedesOldEventAndMetadataDoesNotCreateResources(t *testing.T) {
	f := newProjectIndexFixture(t)
	first := f.save(t, "first", "", projectTestRecipe)
	f.save(t, "second", first.Revision, projectTestRecipe+" ")
	if _, err := f.files.Save(context.Background(), "plain", "notes.txt", "", []byte("notes")); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	f.run(t, task.StatusSucceeded)
	f.run(t, task.StatusSucceeded)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes WHERE status='superseded'`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM content_definitions`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 2)
}

func TestProjectIndexLeaseConfigInputAndTransactionFence(t *testing.T) {
	for _, scenario := range []string{"canceled", "epoch", "owner", "expired", "config", "input", "write failed"} {
		t.Run(scenario, func(t *testing.T) {
			f := newProjectIndexFixture(t)
			file := f.save(t, "first", "", projectTestRecipe)
			f.dispatch(t)
			ctx := context.Background()
			leased, err := f.queue.Lease(ctx, "test-worker")
			if err != nil {
				t.Fatal(err)
			}
			if err = f.queue.Begin(ctx, leased.ID, "test-worker", leased.LeaseEpoch); err != nil {
				t.Fatal(err)
			}
			journal, err := store.NewProjectFileJournal(f.app.repo, f.packID, store.NewScopedID("project-root", f.packID, "instance"), f.app.now)
			if err != nil {
				t.Fatal(err)
			}
			revision, err := f.app.repo.GetPackConfigRevision(ctx, f.packID)
			if err != nil {
				t.Fatal(err)
			}
			lease := store.ProjectParseLease{TaskID: leased.ID, Owner: "test-worker", Epoch: leased.LeaseEpoch, ConfigRevision: revision}
			switch scenario {
			case "canceled":
				if err = f.queue.Cancel(ctx, leased.ID); err != nil {
					t.Fatal(err)
				}
			case "epoch":
				lease.Epoch++
			case "owner":
				lease.Owner = "stale-worker"
			case "expired":
				journal, err = store.NewProjectFileJournal(f.app.repo, f.packID, store.NewScopedID("project-root", f.packID, "instance"), func() time.Time { return f.app.now().Add(time.Hour) })
				if err != nil {
					t.Fatal(err)
				}
			case "config":
				if _, err = f.db.Exec(`UPDATE packs SET config_revision=config_revision+1 WHERE id=?`, f.packID); err != nil {
					t.Fatal(err)
				}
			case "input":
				f.save(t, "newer", file.Revision, projectTestRecipe+" ")
			case "write failed":
				if _, err = f.db.Exec(`CREATE TRIGGER reject_project_parse BEFORE INSERT ON project_file_parses BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
					t.Fatal(err)
				}
			}
			sink, err := store.NewProjectParseStore(journal, lease)
			if err != nil {
				t.Fatal(err)
			}
			pack, err := f.app.repo.GetPack(ctx, f.packID)
			if err != nil {
				t.Fatal(err)
			}
			resources, err := newProjectResourceParser(pack).Parse(ctx, file, []byte(projectTestRecipe))
			if err != nil {
				t.Fatal(err)
			}
			err = sink.PublishFile(ctx, store.NewScopedID("project-root", f.packID, "instance"), file, "test-v1", resources)
			if err == nil {
				t.Fatal("stale or incomplete parse accepted")
			}
			if scenario == "canceled" || scenario == "epoch" || scenario == "owner" || scenario == "expired" {
				if !errors.Is(err, store.ErrParseLeaseLost) {
					t.Fatal(err)
				}
			}
			if scenario == "config" || scenario == "input" {
				if !errors.Is(err, resourcefs.ErrConflict) {
					t.Fatal(err)
				}
			}
			projectIndexCount(t, f.db, `SELECT count(*) FROM parse_runs`, 0)
			projectIndexCount(t, f.db, `SELECT count(*) FROM recipe_terms`, 0)
			projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 0)
			projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes WHERE parse_run_id IS NOT NULL`, 0)
			projectIndexCount(t, f.db, `SELECT count(*) FROM outbox_events WHERE event_type='project_file_parsed'`, 0)
		})
	}
}

func TestProjectIndexPendingFileIsDispatchedAfterDatabaseReopen(t *testing.T) {
	f := newProjectIndexFixture(t)
	f.save(t, "pending", "", projectTestRecipe)
	path := filepath.Join(f.app.dataDir, "p7.db")
	if err := f.files.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db)
	q, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.RegisterProjectIndexHandler(q); err != nil {
		t.Fatal(err)
	}
	_, count, err := a.DispatchProjectChanges(context.Background(), 0)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	job, err := q.RunOnce(context.Background(), "reopened-worker")
	if err != nil {
		t.Fatal(err)
	}
	job, err = q.Get(context.Background(), job.ID)
	if err != nil || job.Status != task.StatusSucceeded {
		t.Fatal(job, err)
	}
	projectIndexCount(t, db, `SELECT count(*) FROM project_file_parses`, 1)
}

func TestProjectResourceParserIdentitiesBudgetsAndDynamicEvidence(t *testing.T) {
	p := newProjectResourceParser(store.PackRecord{MCVersion: "1.20.1"})
	for _, c := range []struct{ path, kind, registry, id string }{
		{"data/demo/recipes/a.json", "recipe", "recipe", "demo:a"},
		{"kubejs/data/demo/recipe/sub/a.json", "recipe", "recipe", "demo:sub/a"},
		{"datapacks/custom/data/demo/advancements/recipes/a.json", "advancement", "advancement", "demo:recipes/a"},
		{"assets/demo/models/block/a.json", "item_model", "block", "demo:a"},
		{"data/demo/tags/items/a.json", "tag", "item", "demo:a"},
		{"data/demo/worldgen/biome/a.json", "worldgen", "worldgen/biome", "demo:a"},
	} {
		kind, registry, id, ok := projectResourceIdentity(c.path)
		if !ok || kind != c.kind || registry != c.registry || id != c.id {
			t.Fatal(c, kind, registry, id, ok)
		}
	}
	for _, path := range []string{"config/recipe.json", "kubejs/server_scripts/recipe.js", "assets/demo/textures/item/a.png", "data/Demo/recipes/a.json", "../data/demo/recipes/a.json"} {
		if p.Supports(path) {
			t.Fatal(path)
		}
	}
	file := resourcefs.File{Path: "data/demo/recipes/a.json"}
	got, err := p.Parse(context.Background(), file, []byte(`{"type":"forge:conditional","recipes":[]}`))
	if err != nil || got[0].RuntimeState != "dynamic" || got[0].ParseState != "partial" {
		t.Fatal(got, err)
	}
	for _, body := range []string{`null`, `[]`, `{"type":2}`, `{"type":"broken"}`} {
		if _, err = p.Parse(context.Background(), file, []byte(body)); err == nil {
			t.Fatal(body)
		}
	}
	changed := newProjectResourceParser(store.PackRecord{MCVersion: "1.21"})
	if changed.Version() == p.Version() {
		t.Fatal("environment omitted from parser fingerprint")
	}
	if _, err = json.Marshal(projectIndexPayload{Path: file.Path}); err != nil {
		t.Fatal(err)
	}
}

func TestWorldgenParsersExposeRegistryIdentitySplitForSamePath(t *testing.T) {
	path := "data/demo/worldgen/biome/a.json"
	kind, projectRegistry, projectID, ok := projectResourceIdentity(path)
	if !ok {
		t.Fatal("project parser rejected fixture path")
	}
	legacy := scopedDefinitions("pack-fixture", "run-fixture", []store.ModContentRecord{{ID: "record-fixture", Kind: kind, Key: deriveKey(path), Path: path, Payload: `{"type":"demo:biome"}`}})
	if len(legacy) != 1 {
		t.Fatalf("legacy parser definitions=%d", len(legacy))
	}
	t.Logf("path=%s project=(kind:%s registry:%s id:%s) deriveKey=%s legacy=(kind:%s registry:%s resourceKey:%s)", path, kind, projectRegistry, projectID, deriveKey(path), legacy[0].Kind, legacy[0].Registry, legacy[0].ResourceKey)
	if kind != "worldgen" || projectID != "demo:a" || deriveKey(path) != projectID {
		t.Fatalf("same raw path derived different resource IDs: kind=%s projectID=%s legacyKey=%s", kind, projectID, deriveKey(path))
	}
	if projectRegistry != "worldgen/biome" || legacy[0].Registry != "worldgen" || legacy[0].ResourceKey != projectID {
		t.Fatalf("expected registry identity split for same path; project=(%s,%s), mod=(%s,%s)", projectRegistry, projectID, legacy[0].Registry, legacy[0].ResourceKey)
	}
}

func TestProjectResourcePublicationRecoversAndTracksNativeRenameAndDelete(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	mustExec(t, f.db, "UPDATE packs SET mc_version='1.21.1' WHERE id=?", f.packID)
	writeCatalogFixture(t, f.app.dataDir)
	if err := f.queue.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(f.app.HandleCatalogInitTask)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.RebuildItemCatalog(ctx, f.packID, "en_us", "baseline"); err != nil {
		t.Fatal(err)
	}
	reopen := New(f.db)
	reopen.SetTaskQueue(f.queue)
	assertDispatch := func(want int) {
		t.Helper()
		if got, err := reopen.DispatchProjectCatalogPublications(ctx); err != nil || got != want {
			t.Fatalf("publication dispatch: %d want %d, %v", got, want, err)
		}
	}
	current := func(name string, want bool) string {
		t.Helper()
		page, err := reopen.QueryCatalogResources(ctx, f.packID, resourcefs.Query{Kind: "recipe", Namespace: "demo", Limit: 20})
		if err != nil || page.Stale {
			t.Fatalf("catalog: %+v %v", page, err)
		}
		found := false
		for _, row := range page.Resources {
			if row.ID == name {
				found = true
			}
		}
		if found != want {
			t.Fatalf("catalog presence of %s = %t want %t, rows %+v", name, found, want, page.Resources)
		}
		return page.Generation
	}
	orig := current("demo:test", false)
	first := f.save(t, "native-original", "", projectTestRecipe)
	updated := f.save(t, "native-update", first.Revision, projectTestRecipe+" ")
	assertDispatch(0)
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	f.run(t, task.StatusSucceeded)
	assertDispatch(1)
	assertDispatch(0)
	f.run(t, task.StatusSucceeded)
	active := current("demo:test", true)
	if active == orig {
		t.Fatal("successful native parse did not publish a new generation")
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM catalog_generation_sources g JOIN parse_run_inputs i
 ON i.pack_id=g.pack_id AND i.run_id=g.run_id WHERE g.generation_id=? AND i.actual_sha256=?`, 1, active, updated.Revision)
	moved, err := f.files.Rename(ctx, "native-rename", "data/demo/recipes/test.json", "data/demo/recipes/moved.json", updated.Revision)
	if err != nil {
		t.Fatal(err)
	}
	assertDispatch(0)
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	assertDispatch(1)
	f.run(t, task.StatusSucceeded)
	current("demo:test", false)
	current("demo:moved", true)
	if _, err := f.files.Delete(ctx, "native-delete", "data/demo/recipes/moved.json", moved.Revision); err != nil {
		t.Fatal(err)
	}
	assertDispatch(1)
	f.run(t, task.StatusSucceeded)
	assertDispatch(0)
	current("demo:moved", false)
}
