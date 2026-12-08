package service

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestRecipeOverrideCatalogGitAndMrpackUseSameBytes(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := New(db)
	pack, err := app.CreatePack(ctx, CreatePackInput{Name: "Recipe roundtrip", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.247"}, "pack")
	if err != nil {
		t.Fatal(err)
	}
	instance := filepath.Join(root, "instance")
	fileName := "kubejs-neoforge-2101.7.2-build.377.jar"
	if err := os.MkdirAll(filepath.Join(instance, "mods"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := app.repo.SetPackInstanceDir(ctx, pack.ID, instance); err != nil {
		t.Fatal(err)
	}
	mod := store.PackModRecord{ID: "pm-kubejs", PackID: pack.ID, ModID: "kubejs", Source: "local", DisplayName: "KubeJS", FileName: fileName, Status: "installed"}
	if err := app.repo.AddPackMod(ctx, &mod); err != nil {
		t.Fatal(err)
	}
	if err := app.repo.EnsurePackSelection(ctx, store.PackScopedSelection{PackID: pack.ID, PackModID: mod.ID, ModID: mod.ModID,
		SelectionID: "kubejs-selection", VersionID: "kubejs-version", SourceID: "kubejs-source", ManifestSHA256: strings.Repeat("a", 64),
		Acquisition: "local", VersionStatus: "ready"}); err != nil {
		t.Fatal(err)
	}
	jar := libraryTestJar(t, map[string][]byte{"META-INF/neoforge.mods.toml": []byte("modId = \"kubejs\"")})
	if err := os.WriteFile(filepath.Join(instance, "mods", fileName), jar, 0600); err != nil {
		t.Fatal(err)
	}
	writeCatalogFixture(t, root)
	if _, err := app.VCSInit(ctx, pack.ID); err != nil {
		t.Fatal(err)
	}
	const id = "minecraft:iron_block"
	lookup := func(a *API) CatalogDefinitionView {
		t.Helper()
		rows, err := a.QueryCatalogResources(ctx, pack.ID, resourcefs.Query{
			Kind: "recipe", Registry: "recipe", RelatedTo: id, RelatedRegistry: "item", Role: "output",
		})
		if err != nil || len(rows.Resources) != 1 {
			t.Fatalf("locate item recipe: %+v %v", rows, err)
		}
		body, err := a.GetCatalogDefinition(ctx, pack.ID, rows.Generation, rows.Resources[0].KeyID)
		if err != nil || body.ID != id {
			t.Fatalf("read item recipe: %+v %v", body, err)
		}
		return body
	}
	if _, err := app.RebuildItemCatalog(ctx, pack.ID, "en_us", "original"); err != nil {
		t.Fatal(err)
	}
	original := lookup(app)
	q, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RegisterProjectIndexHandler(q); err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(original.RawText, "minecraft:iron_ingot", "minecraft:diamond")
	input := SaveRecipeOverrideInput{Generation: original.Generation, KeyID: original.KeyID, DefinitionID: original.DefinitionID, Definition: changed}
	override, err := app.SaveRecipeOverride(ctx, pack.ID, id, "create", input)
	if err != nil || override.Entry == nil {
		t.Fatalf("save: %+v %v", override, err)
	}
	if _, err := app.SaveRecipeOverride(ctx, pack.ID, id, "create", input); err != nil {
		t.Fatal("lost acknowledgement replay", err)
	}
	_, err = app.SaveRecipeOverride(ctx, pack.ID, id, "new-intent", input)
	wantDomainError(t, err, 409, "project_file_conflict")

	reopened := New(db)
	opened, err := reopened.GetRecipeOverride(ctx, pack.ID, id)
	if err != nil || opened.Definition != changed || opened.Path != override.Path {
		t.Fatalf("reopen: %+v %v", opened, err)
	}
	var directoryID string
	for _, component := range []string{"kubejs", "data", "minecraft", "recipe", "iron_block.json"} {
		page, err := reopened.ListProjectFiles(ctx, pack.ID, directoryID, "", 20)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range page.Items {
			if entry.Name != component {
				continue
			}
			found = true
			if entry.Kind == "directory" {
				directoryID = deref(t, entry.DirectoryID)
			} else if entry.Path != opened.Path || deref(t, entry.Revision) != sha256Hex([]byte(changed)) {
				t.Fatalf("directory returned unexpected file: %+v", entry)
			}
		}
		if !found {
			t.Fatal("missing project entry", component)
		}
	}
	f := projectIndexFixture{app: app, queue: q}
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	if _, err := reopened.RebuildItemCatalog(ctx, pack.ID, "en_us", "changed"); err != nil {
		t.Fatal(err)
	}
	published := lookup(reopened)
	if published.RawText != changed || published.DefinitionPath != opened.Path {
		t.Fatalf("published wrong bytes: %+v", published)
	}

	status, err := reopened.VCSStatus(ctx, pack.ID)
	if err != nil || len(status.Changes) != 1 || status.Changes[0].Path != opened.Path {
		t.Fatalf("workbench Git status did not track the native file: %+v %v", status, err)
	}
	if _, err := runGit(instance, "add", "--intent-to-add", "--", opened.Path); err != nil {
		t.Fatal(err)
	}
	diff, err := runGit(instance, "diff", "--", opened.Path)
	if err != nil || !strings.Contains(diff, "+"+changed) {
		t.Fatalf("Git diff did not describe exact override: %q %v", diff, err)
	}
	if err := app.RegisterExportDirectory(ctx, "fixture", filepath.Join(root, "export")); err != nil {
		t.Fatal(err)
	}
	// Remove the test-only intent-to-add marker before checking the user's
	// unstaged save and undo workflow.
	if _, err := runGit(instance, "update-index", "--force-remove", "--", opened.Path); err != nil {
		t.Fatal(err)
	}
	mrpackContains(t, app, pack.ID, "1.0.1", opened.Path, changed)
	if _, err := app.DeleteProjectFile(ctx, pack.ID, deref(t, opened.Entry.EntryID), "undo", deref(t, opened.Entry.Revision)); err != nil {
		t.Fatal(err)
	}
	opened, err = reopened.GetRecipeOverride(ctx, pack.ID, id)
	if err != nil || opened.Entry != nil {
		t.Fatalf("override remained after undo: %+v %v", opened, err)
	}
	if _, err := reopened.RebuildItemCatalog(ctx, pack.ID, "en_us", "reverted"); err != nil {
		t.Fatal(err)
	}
	if got := lookup(reopened); got.RawText != original.RawText || got.DefinitionPath != original.DefinitionPath {
		t.Fatalf("undo did not restore original catalog bytes: %+v", got)
	}
	mrpackContains(t, app, pack.ID, "1.0.2", opened.Path, "")
	diff, err = runGit(instance, "diff", "--", opened.Path)
	if err != nil || diff != "" {
		t.Fatalf("undo left Git changes: %q %v", diff, err)
	}
}

func mrpackContains(t *testing.T, app *API, pack, number, target, want string) {
	t.Helper()
	ctx := context.Background()
	version, err := app.CreatePackVersion(ctx, pack, number, "release", "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.BuildPack(ctx, BuildInput{PackID: pack, PackVersionID: version.ID, ExportDirName: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	mrpack, err := zip.OpenReader(result.Artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer mrpack.Close()
	found := false
	for _, entry := range mrpack.File {
		if entry.Name != "overrides/"+target {
			continue
		}
		found = true
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		bytes, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || string(bytes) != want {
			t.Fatalf("archive has different override bytes: %q %v", bytes, err)
		}
	}
	if found != (want != "") {
		t.Fatalf("archive override presence=%v expected=%v", found, want != "")
	}
}
