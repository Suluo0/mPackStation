package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type modCatalogFixture struct {
	app                                        *API
	db                                         *sql.DB
	queue                                      *task.Queue
	packID, dbPath, instance, alphaID, bravoID string
}

func newModCatalogFixture(t *testing.T, publish bool) *modCatalogFixture {
	t.Helper()
	dir := t.TempDir()
	f := &modCatalogFixture{dbPath: filepath.Join(dir, "test.db"), instance: t.TempDir()}
	writeCatalogFixture(t, dir)
	f.open(t)
	ctx := t.Context()
	pack, err := f.app.CreatePack(ctx, CreatePackInput{Name: "Local", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1"}, "pack")
	if err != nil {
		t.Fatal(err)
	}
	f.packID = pack.ID
	if err = f.app.repo.SetPackInstanceDir(ctx, f.packID, f.instance); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(f.instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.alphaID = f.add(t, "alpha")
	f.bravoID = f.add(t, "bravo")
	if publish {
		for _, id := range []string{f.alphaID, f.bravoID} {
			if _, err := f.app.ParseModContentSync(ctx, f.packID, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := f.app.RebuildItemCatalog(ctx, f.packID, "en_us", "initial"); err != nil {
			t.Fatal(err)
		}
	}
	f.setQueue(t)
	t.Cleanup(func() { _ = f.db.Close() })
	return f
}

func (f *modCatalogFixture) open(t *testing.T) {
	t.Helper()
	db, err := store.Open(f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	f.db, f.app = db, New(db)
}

func (f *modCatalogFixture) setQueue(t *testing.T) {
	t.Helper()
	q, err := task.NewQueue(store.NewTaskStore(f.db))
	if err != nil {
		t.Fatal(err)
	}
	f.queue = q
	f.app.SetTaskQueue(q)
	for kind, handler := range map[task.Kind]task.HandlerFunc{
		task.KindParseModContent: f.app.HandleParseModContentTask, task.KindCatalogInit: f.app.HandleCatalogInitTask,
	} {
		if err = f.queue.RegisterHandler(kind, handler); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *modCatalogFixture) add(t *testing.T, name string) string {
	t.Helper()
	jar := libraryTestJar(t, map[string][]byte{
		"fabric.mod.json": []byte(`{"id":"` + name + `","name":"` + name + `","version":"1"}`),
		"assets/" + name + "/models/item/anchor.json": []byte(`{"parent":"minecraft:item/generated"}`),
		"assets/" + name + "/lang/en_us.json":         []byte(`{"item.` + name + `.anchor":"Known Item"}`),
	})
	return f.addJar(t, name, jar)
}

func (f *modCatalogFixture) addJar(t *testing.T, name string, jar []byte) string {
	t.Helper()
	path := "mods/" + name + ".jar"
	if err := os.WriteFile(filepath.Join(f.instance, filepath.FromSlash(path)), jar, 0o600); err != nil {
		t.Fatal(err)
	}
	sha1, sha256, _ := measuredArchive(jar)
	mod, err := f.app.AddImportedPackMod(t.Context(), f.packID, ImportedModInput{
		DisplayName: name, FileName: name + ".jar", SHA1: sha1, SHA256: sha256, Size: int64(len(jar)), LocalPath: path,
	}, "add-"+name)
	if err != nil {
		t.Fatal(err)
	}
	return mod.ID
}

func TestConditionalRecipeRemainsPendingWithoutASelectedDefinition(t *testing.T) {
	f := newModCatalogFixture(t, false)
	ctx := t.Context()
	const id = "demo:conditional_wire"
	mod := f.addJar(t, "demo", libraryTestJar(t, map[string][]byte{
		"fabric.mod.json": []byte(`{"id":"demo","version":"1"}`),
		"data/demo/recipe/conditional_wire.json": []byte(`{
			"neoforge:conditions":[{"type":"demo:compat_loaded"}],
			"type":"minecraft:crafting_shaped","key":{"C":{"item":"demo:metal"}},
			"pattern":["CC"],"result":{"id":"demo:wire","count":16}
		}`),
	}))
	for _, source := range []string{f.alphaID, f.bravoID, mod} {
		if _, err := f.app.ParseModContentSync(ctx, f.packID, source); err != nil {
			t.Fatal(err)
		}
	}
	c, err := f.app.RebuildItemCatalog(ctx, f.packID, "zh_cn", "conditional")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range c.Recipes {
		if r.ID == id {
			t.Fatal("unverified recipe became effective", r)
		}
	}
	ref, err := f.app.repo.ResolveCatalogResourceRef(ctx, f.packID, "", "recipe", "recipe", id)
	if err != nil {
		t.Fatal("missing pending key", err)
	}
	detail, err := f.app.repo.ReadCatalogResourceDetail(ctx, f.packID, ref.Generation, ref.KeyID, "zh_cn")
	if err != nil || detail.Resource.Availability != "pending" || detail.Resource.DefinitionID != "" ||
		detail.DefinitionState != nil || detail.Recipe != nil || len(detail.Resource.Relations) != 0 {
		t.Fatalf("expected pending key without a winner or relations: %+v, %v", detail, err)
	}
}

func (f *modCatalogFixture) run(t *testing.T, kind task.Kind) {
	t.Helper()
	job, err := f.queue.RunOnce(t.Context(), "selection-fixture")
	if err != nil || job == nil || job.Kind != kind {
		t.Fatalf("expected %s, ran %+v: %v", kind, job, err)
	}
	settled, err := f.queue.Get(t.Context(), job.ID)
	if err != nil || settled.Status != task.StatusSucceeded {
		t.Fatalf("task %s did not succeed: %+v, %v", kind, settled, err)
	}
}

func (f *modCatalogFixture) assertIdle(t *testing.T) {
	t.Helper()
	if job, err := f.queue.RunOnce(t.Context(), "selection-fixture"); !errors.Is(err, task.ErrNoTaskAvailable) {
		t.Fatalf("unexpected work: %+v, %v", job, err)
	}
}

func (f *modCatalogFixture) assertItem(t *testing.T, id string, present bool) {
	t.Helper()
	item, err := f.app.GetCatalogItem(t.Context(), f.packID, id+":anchor", "en_us")
	if present {
		if err != nil || item.DisplayName != "Known Item" {
			t.Fatalf("previously selected content is missing for %s: %+v, %v", id, item, err)
		}
		return
	}
	if !IsNotFound(err) {
		t.Fatalf("disabled or removed content still visible for %s: %+v, %v", id, item, err)
	}
}

func TestCachedPackParseRestoresInvalidatedCatalog(t *testing.T) {
	f := newModCatalogFixture(t, true)
	ctx := t.Context()
	// Simulate a persisted pre-fix selection change with no refresh intent.
	if err := f.app.repo.InvalidatePackGeneration(ctx, f.packID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.SubmitParsePackContent(ctx, f.packID, PackParseRequest{}); err != nil {
		t.Fatal(err)
	}
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.assertItem(t, "alpha", true)
	f.assertItem(t, "bravo", true)

	if _, err := f.app.SubmitParsePackContent(ctx, f.packID, PackParseRequest{}); err != nil {
		t.Fatal(err)
	}
	f.run(t, task.KindParseModContent)
	f.assertIdle(t)
}

func (f *modCatalogFixture) update(t *testing.T, id string, input UpdateModInput) {
	t.Helper()
	if _, err := f.app.UpdatePackMod(t.Context(), f.packID, id, input, "update"); err != nil {
		t.Fatal(err)
	}
}

func (f *modCatalogFixture) dispatch(t *testing.T, want int) {
	t.Helper()
	if count, err := f.app.DispatchModCatalogRefreshes(t.Context()); err != nil || count != want {
		t.Fatalf("expected %d automatic refreshes, got %d: %v", want, count, err)
	}
}

func TestModCatalogSelectionRecoversAfterReopen(t *testing.T) {
	f := newModCatalogFixture(t, true)
	ctx := t.Context()
	f.assertItem(t, "alpha", true)
	f.assertItem(t, "bravo", true)
	disabled, installed := "disabled", "installed"
	category := "New Group"
	f.update(t, f.bravoID, UpdateModInput{Category: &category, Status: &installed})
	f.dispatch(t, 0)
	f.assertIdle(t)

	f.update(t, f.alphaID, UpdateModInput{Status: &disabled})
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open(t)
	f.setQueue(t)
	f.dispatch(t, 1)
	f.dispatch(t, 0)
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.assertIdle(t)
	f.assertItem(t, "alpha", false)
	f.assertItem(t, "bravo", true)

	f.update(t, f.alphaID, UpdateModInput{Status: &installed})
	f.dispatch(t, 1)
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.assertIdle(t)
	f.assertItem(t, "alpha", true)
	f.assertItem(t, "bravo", true)

	if err := f.app.RemovePackMod(ctx, f.packID, f.alphaID, "remove"); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t, 1)
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.assertIdle(t)
	f.assertItem(t, "alpha", false)
	f.assertItem(t, "bravo", true)
}

func TestModCatalogSelectionCoalescesPendingChanges(t *testing.T) {
	f := newModCatalogFixture(t, true)
	disabled, installed := "disabled", "installed"
	f.update(t, f.alphaID, UpdateModInput{Status: &disabled})
	f.dispatch(t, 1)
	f.run(t, task.KindParseModContent) // the first catalog task is still queued
	f.update(t, f.bravoID, UpdateModInput{Status: &disabled})
	f.update(t, f.alphaID, UpdateModInput{Status: &installed})
	f.dispatch(t, 0)
	f.run(t, task.KindCatalogInit)

	var generations int
	if err := f.db.QueryRow("SELECT count(*) FROM catalog_generations WHERE pack_id=?", f.packID).Scan(&generations); err != nil || generations != 1 {
		t.Fatalf("superseded inputs performed a publication: count=%d, %v", generations, err)
	}
	f.dispatch(t, 1)
	f.dispatch(t, 0)
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.dispatch(t, 0)
	f.assertIdle(t)
	f.assertItem(t, "alpha", true)
	f.assertItem(t, "bravo", false)
	if err := f.db.QueryRow("SELECT count(*) FROM catalog_generations WHERE pack_id=?", f.packID).Scan(&generations); err != nil || generations != 2 {
		t.Fatalf("latest intent did not publish exactly once: count=%d, %v", generations, err)
	}
}

func TestRawArchivePackDoesNotRequestSemanticRefresh(t *testing.T) {
	f := newModCatalogFixture(t, false)
	t.Cleanup(f.app.CloseArchiveIndexes)
	ctx := t.Context()
	if _, err := f.app.ListArchiveDirectory(ctx, f.packID, f.alphaID, "", "", "", 20); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.IndexArchiveContent(ctx, f.packID, f.alphaID, "fabric.mod.json"); err != nil {
		t.Fatal(err)
	}
	disabled := "disabled"
	f.update(t, f.alphaID, UpdateModInput{Status: &disabled})
	if err := f.app.RemovePackMod(ctx, f.packID, f.bravoID, "remove"); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t, 0)
	f.assertIdle(t)
}

func TestModParseCannotReenableSelectionDisabledDuringExtraction(t *testing.T) {
	f := newModCatalogFixture(t, true)
	ctx := t.Context()
	disabled := "disabled"
	_, err := f.app.parseAndPersistModContentOpts(ctx, f.packID, f.alphaID, "old-parse", func(percent float64, _ string) {
		if percent == 30 {
			f.update(t, f.alphaID, UpdateModInput{Status: &disabled})
		}
	}, true)
	if err == nil {
		t.Fatal("the superseded parse committed a result after the member was disabled")
	}
	current, err := f.app.repo.GetPackModInPack(ctx, f.packID, f.alphaID)
	if err != nil || current.Status != disabled {
		t.Fatalf("the stale parser restored a disabled selection: %+v, %v", current, err)
	}
	f.dispatch(t, 1)
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.assertItem(t, "alpha", false)
	f.assertItem(t, "bravo", true)
}

type modCatalogReleaseProvider struct {
	provider.Adapter
	archives map[string][]byte
}

func (p modCatalogReleaseProvider) Name() provider.Name { return "modrinth" }

func (p modCatalogReleaseProvider) Metadata(_ context.Context, project, version string) (provider.Metadata, error) {
	return provider.Metadata{
		Project: provider.Project{ID: project, Name: "Versioned", Slug: "versioned"},
		Version: provider.Version{ID: version, VersionNumber: version},
	}, nil
}

func (p modCatalogReleaseProvider) Download(_ context.Context, request provider.DownloadRequest) (provider.DownloadResult, error) {
	return provider.DownloadResult{Content: p.archives[request.VersionID], FileName: "versioned-" + request.VersionID + ".jar"}, nil
}

func TestModCatalogSelectionRefreshUsesCurrentlySelectedRelease(t *testing.T) {
	f := newModCatalogFixture(t, true)
	ctx := t.Context()
	previous := f.app.mounts.active.Load()
	archives := map[string][]byte{}
	for version, name := range map[string]string{"1": "First Release", "2": "Second Release"} {
		archives[version] = libraryTestJar(t, map[string][]byte{
			"fabric.mod.json":                          []byte(`{"id":"versioned","name":"Fixture","version":"` + version + `"}`),
			"assets/versioned/models/item/anchor.json": []byte(`{"parent":"minecraft:item/generated"}`),
			"assets/versioned/lang/en_us.json":         []byte(`{"item.versioned.anchor":"` + name + `"}`),
		})
	}
	f.app.SetProviderRegistry(provider.NewRegistry(modCatalogReleaseProvider{archives: archives}))
	mod, err := f.app.AddPackMod(ctx, f.packID, AddModInput{Provider: "modrinth", ProjectID: "vpack", VersionID: "1"}, "versioned")
	if err != nil {
		t.Fatal(err)
	}
	second := "2"
	f.update(t, mod.ID, UpdateModInput{VersionID: &second})
	f.dispatch(t, 1)
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	f.assertIdle(t)

	item, err := f.app.GetCatalogItem(ctx, f.packID, "versioned:anchor", "en_us")
	if err != nil || item.DisplayName != "Second Release" {
		t.Fatalf("current release not visible: %+v, %v", item, err)
	}
	f.assertItem(t, "bravo", true)
	// Unchanged selections must reuse their decoded segments, and the
	// new selection must publish an independent segment.
	next := f.app.mounts.active.Load()
	for source, prior := range previous.sources {
		if now := next.sources[source]; now == nil || prior.seg != now.seg {
			t.Fatalf("segment replaced for %s", source)
		}
	}
	if len(next.sources) != len(previous.sources)+1 {
		t.Fatal("missing new release segment")
	}
	var runs int
	if err := f.db.QueryRow("SELECT count(*) FROM mod_content_runs WHERE pack_id=? AND mod_id=? AND status='succeeded'", f.packID, mod.ID).Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("intermediate release was parsed: count=%d, %v", runs, err)
	}
}

func TestProjectCatalogPublicationKeysArePackScoped(t *testing.T) {
	ctx := t.Context()
	f := newProjectIndexFixture(t)
	f.app.SetTaskQueue(nil)
	mustExec(t, f.db, "UPDATE packs SET mc_version='1.21.1' WHERE id=?", f.packID)
	writeCatalogFixture(t, f.app.dataDir)
	second, err := f.app.CreatePack(ctx, CreatePackInput{Name: "Second", MCVersion: "1.21.1", Loader: "fabric", LoaderVersion: "0.15"}, "second")
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err := os.MkdirAll(filepath.Join(instance, "data/demo/recipes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.app.repo.SetPackInstanceDir(ctx, second.ID, instance); err != nil {
		t.Fatal(err)
	}
	files, err := f.app.OpenProjectFiles(ctx, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, packID := range []string{f.packID, second.ID} {
		if _, err := f.app.RebuildItemCatalog(ctx, packID, "en_us", "baseline"); err != nil {
			t.Fatal(err)
		}
	}
	f.app.SetTaskQueue(f.queue)
	if err := f.queue.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(f.app.HandleCatalogInitTask)); err != nil {
		t.Fatal(err)
	}
	f.save(t, "alpha-project", "", projectTestRecipe)
	if _, err := files.Save(ctx, "bravo-project", "data/demo/recipes/test.json", "", []byte(projectTestRecipe)); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	f.run(t, task.StatusSucceeded)
	firstRevision, err := f.app.repo.GetPackConfigRevision(ctx, f.packID)
	if err != nil {
		t.Fatal(err)
	}
	secondRevision, err := f.app.repo.GetPackConfigRevision(ctx, second.ID)
	if err != nil || firstRevision != secondRevision {
		t.Fatalf("fixtures must collide on the legacy unscoped revision: %d %d, %v", firstRevision, secondRevision, err)
	}
	legacy, _, err := f.queue.Submit(ctx, task.SubmitRequest{
		PackID: &f.packID, Kind: task.KindCatalogInit, Title: "Legacy Project Catalog",
		Payload: []byte(fmt.Sprintf(`{"packId":%q,"locale":"zh_cn"}`, f.packID)), IdempotencyKey: fmt.Sprintf("%s%d", projectCatalogKeyPrefix, firstRevision),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.queue.Cancel(ctx, legacy.ID); err != nil {
		t.Fatal(err)
	}
	if count, err := f.app.DispatchProjectCatalogPublications(ctx); err != nil || count != 2 {
		t.Fatalf("two stale packs at the same revision must both dispatch: %d, %v", count, err)
	}
	f.run(t, task.StatusSucceeded)
	f.run(t, task.StatusSucceeded)
	for _, packID := range []string{f.packID, second.ID} {
		page, err := f.app.QueryCatalogResources(ctx, packID, resourcefs.Query{Kind: "recipe", Namespace: "demo", Limit: 5})
		if err != nil || page.Stale || len(page.Resources) != 1 || page.Resources[0].ID != "demo:test" {
			t.Fatalf("pack %s did not publish its project recipe: %+v, %v", packID, page, err)
		}
	}
}

func TestVanillaCatalogDoesNotOptPackIntoNewModParsing(t *testing.T) {
	dir := t.TempDir()
	f := &modCatalogFixture{dbPath: filepath.Join(dir, "test.db"), instance: t.TempDir()}
	f.open(t)
	t.Cleanup(func() { _ = f.db.Close() })
	t.Cleanup(f.app.CloseArchiveIndexes)
	writeCatalogFixture(t, dir)
	f.setQueue(t)
	ctx := t.Context()
	pack, err := f.app.CreatePack(ctx, CreatePackInput{Name: "Vanilla", MCVersion: "1.21.1", Loader: "fabric", LoaderVersion: "0.15"}, "vanilla")
	if err != nil {
		t.Fatal(err)
	}
	f.packID = pack.ID
	if err := f.app.repo.SetPackInstanceDir(ctx, f.packID, f.instance); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.run(t, task.KindCatalogInit)
	if item, err := f.app.GetCatalogItem(ctx, f.packID, "minecraft:redstone", "en_us"); err != nil || item.DisplayName != "Redstone Dust" {
		t.Fatalf("vanilla catalog not visible: %+v, %v", item, err)
	}
	modID := f.add(t, "alpha")
	if _, err := f.app.ListArchiveDirectory(ctx, f.packID, modID, "", "", "", 20); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t, 0)
	f.assertIdle(t)
	if _, err := f.app.repo.LatestModContentRun(ctx, modID); !IsNotFound(err) {
		t.Fatalf("archive-only mod unexpectedly has a semantic parse: %v", err)
	}
}
