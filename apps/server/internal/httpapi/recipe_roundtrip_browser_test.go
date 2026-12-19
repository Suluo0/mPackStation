package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// TestWorkbenchRecipeRoundTrip drives the built UI through the actual router.
// All writes, including Git and both builds, stay inside a disposable project.
func TestWorkbenchRecipeRoundTrip(t *testing.T) {
	if os.Getenv("MPACK_BROWSER_RECIPE") != "1" {
		t.Skip("opt in after building apps/web3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root := t.TempDir()
	instance := filepath.Join(root, "instance")
	cache := filepath.Join(root, "cache", "minecraft-assets")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, data []byte) {
		t.Helper()
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, data, 0600))
	}
	jar := func(files map[string]string) []byte {
		var buf bytes.Buffer
		archive := zip.NewWriter(&buf)
		for name, body := range files {
			entry, err := archive.Create(name)
			check(err)
			_, err = io.WriteString(entry, body)
			check(err)
		}
		check(archive.Close())
		return buf.Bytes()
	}
	const id = "minecraft:iron_block"
	const original = `{"type":"minecraft:crafting_shaped","key":{"#":{"item":"minecraft:iron_ingot"}},"pattern":["###","###","###"],"result":{"id":"minecraft:iron_block","count":1}}`
	write(filepath.Join(cache, "1.21.1.jar"), jar(map[string]string{
		"data/minecraft/recipe/iron_block.json":        original,
		"assets/minecraft/models/item/iron_block.json": `{"parent":"minecraft:item/generated"}`,
		"assets/minecraft/lang/en_us.json":             `{"item.minecraft.iron_block":"Iron Block"}`,
	}))
	write(filepath.Join(cache, "1.21.1", "lang", "zh_cn.json"), []byte(`{"item.minecraft.iron_block":"铁块"}`))
	db, err := store.Open(filepath.Join(root, "test.db"))
	check(err)
	defer db.Close()
	app := service.New(db)
	defer app.CloseArchiveIndexes()
	repo := store.NewRepository(db)
	p, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Workbench QA", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.247"}, "create")
	check(err)
	file := "kubejs-neoforge-2101.7.2-build.377.jar"
	body := jar(map[string]string{"META-INF/neoforge.mods.toml": `[[mods]]
modId="kubejs"
version="2101.7.2-build.377"`})
	write(filepath.Join(instance, "mods", file), body)
	check(repo.SetPackInstanceDir(ctx, p.ID, instance))
	sha := fmt.Sprintf("%x", sha256.Sum256(body))
	mod := store.PackModRecord{ID: "mod-kubejs", PackID: p.ID, ModID: "kubejs", Source: "local", DisplayName: "KubeJS", FileName: file, SHA1: fmt.Sprintf("%x", sha1.Sum(body)), Status: "installed"}
	check(repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: mod.SHA1, SHA256: sha, SizeBytes: int64(len(body))}))
	check(repo.AddPackMod(ctx, &mod))
	check(repo.EnsurePackSelection(ctx, store.PackScopedSelection{PackID: p.ID, PackModID: mod.ID, ModID: mod.ModID,
		SelectionID: "sel-kubejs", VersionID: "ver-kubejs", SourceID: "src-kubejs", DeclaredVersion: "2101.7.2-build.377", ManifestSHA256: sha,
		Acquisition: "local", Platform: "local", LogicalPath: file, FileRole: "primary", CreatedAt: time.Now().UnixMilli(), VersionStatus: "ready",
		File: &store.PackScopedFile{ID: "jar-kubejs", SHA256: sha, SHA1: mod.SHA1, SHA512: fmt.Sprintf("%x", sha512.Sum512(body)), SizeBytes: int64(len(body)), MediaType: "application/java-archive", Location: "mods/" + file, Verified: true}}))
	_, err = app.VCSInit(ctx, p.ID)
	check(err)
	check(app.RegisterExportDirectory(ctx, "out", filepath.Join(root, "export")))
	_, err = app.RebuildItemCatalog(ctx, p.ID, "zh_cn", "original")
	check(err)
	q, err := task.NewQueue(store.NewTaskStore(db))
	check(err)
	check(app.RegisterProjectIndexHandler(q))
	check(q.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(app.HandleCatalogInitTask)))
	router := newRouter(app, service.NewTaskAPI(q), service.NewP7Service(db), nil, "test")
	cmd := exec.CommandContext(ctx, "node", "../../../web3/tests/recipe-roundtrip.mjs", p.ID)
	cmd.Stderr = os.Stderr
	from, err := cmd.StdoutPipe()
	check(err)
	to, err := cmd.StdinPipe()
	check(err)
	check(cmd.Start())
	defer func() {
		_ = to.Close()
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	requests, responses := json.NewDecoder(from), json.NewEncoder(to)
	mutations := 0
	for {
		var req struct {
			Method, Path, Body string
			Headers            map[string]string
		}
		err = requests.Decode(&req)
		if err == io.EOF {
			break
		}
		check(err)
		r := httptest.NewRequest(req.Method, req.Path, strings.NewReader(req.Body))
		r.Host = "localhost"
		for k, v := range req.Headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		at := time.Now()
		router.ServeHTTP(w, r)
		if w.Code >= 400 {
			t.Log(req.Method, req.Path, w.Code, w.Body.String())
		}
		if w.Code < 300 && (req.Method == "PUT" || req.Method == "DELETE") {
			mutations++
			run := func(count int, err error) {
				t.Helper()
				check(err)
				if count != 1 {
					t.Fatalf("expected one job, got %d", count)
				}
				job, err := q.RunOnce(ctx, "roundtrip")
				check(err)
				state, err := q.Get(ctx, job.ID)
				check(err)
				if state.Status != task.StatusSucceeded {
					t.Fatalf("job failed: %+v", state)
				}
			}
			if req.Method == "PUT" {
				run(app.DispatchProjectIndexOutbox(ctx))
			}
			run(app.DispatchProjectCatalogPublications(ctx))
			elapsed := time.Since(at)
			verifyRecipeBuild(t, ctx, app, p.ID, instance, id, original, mutations)
			t.Logf("%s to published catalog: %v", req.Method, elapsed)
		}
		check(responses.Encode(map[string]any{"status": w.Code, "body": w.Body.Bytes(), "type": w.Header().Get("Content-Type")}))
	}
	check(cmd.Wait())
	if mutations != 2 {
		t.Fatalf("expected one save and one undo, got %d", mutations)
	}
	check(store.CheckIntegrity(db))
}

func verifyRecipeBuild(t *testing.T, ctx context.Context, app *service.API, pack, instance, id, original string, step int) {
	t.Helper()
	saved := step == 1
	state, err := app.GetRecipeOverride(ctx, pack, id)
	if err != nil || (state.Entry != nil) != saved {
		t.Fatalf("override: %+v %v", state, err)
	}
	want := original
	disk, readErr := os.ReadFile(filepath.Join(instance, filepath.FromSlash(state.Path)))
	if saved {
		want = state.Definition
		if readErr != nil || string(disk) != want || !strings.Contains(want, "minecraft:diamond") {
			t.Fatal("unexpected override bytes", readErr)
		}
		diff, err := app.PreviewVCSFileDiff(ctx, pack, state.Path)
		if err != nil || !strings.Contains(diff.Patch, "minecraft:diamond") {
			t.Fatal("missing Git diff", err)
		}
	} else if !os.IsNotExist(readErr) {
		t.Fatal("file survived undo", readErr)
	}
	git, err := app.VCSStatus(ctx, pack)
	if err != nil || saved && (len(git.Changes) != 1 || git.Changes[0].Path != state.Path) || !saved && len(git.Changes) != 0 {
		t.Fatal("Git status", git, err)
	}
	rows, err := app.QueryCatalogResources(ctx, pack, resourcefs.Query{Kind: "recipe", Registry: "recipe", RelatedTo: id, RelatedRegistry: "item", Role: "output"})
	if err != nil || len(rows.Resources) != 1 {
		t.Fatal("output", rows, err)
	}
	def, err := app.GetCatalogDefinition(ctx, pack, rows.Generation, rows.Resources[0].KeyID)
	if err != nil || def.RawText != want {
		t.Fatal("published bytes", def.RawText, err)
	}
	for item, present := range map[string]bool{"minecraft:diamond": saved, "minecraft:iron_ingot": !saved} {
		inputs, err := app.QueryCatalogResources(ctx, pack, resourcefs.Query{Kind: "recipe", Registry: "recipe", RelatedTo: item, RelatedRegistry: "item", Role: "input"})
		if err != nil || len(inputs.Resources) > 1 || (len(inputs.Resources) == 1) != present {
			t.Fatal(item, inputs, err)
		}
	}
	version, err := app.CreatePackVersion(ctx, pack, fmt.Sprintf("1.0.%d", step), "release", "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	checks, err := app.RunDeliveryChecks(ctx, pack, version.ID, nil)
	if err != nil || len(checks) == 0 {
		t.Fatal("delivery", err)
	}
	build, err := app.BuildPack(ctx, service.BuildInput{PackID: pack, PackVersionID: version.ID, ExportDirName: "out"})
	if err != nil || build.SourceFingerprint != checks[0].InputFingerprint {
		t.Fatal("build", err)
	}
	zipFile, err := zip.OpenReader(build.Artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer zipFile.Close()
	found := 0
	for _, entry := range zipFile.File {
		if entry.Name != "overrides/"+state.Path {
			continue
		}
		found++
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(b) != want {
			t.Fatal("different .mrpack bytes", err)
		}
	}
	if found != 2-step {
		t.Fatal("unexpected number of override files", found)
	}
	t.Logf("step=%d file=%s definitionSHA256=%x generation=%s fingerprint=%s mrpackSHA256=%s", step, state.Path, sha256.Sum256([]byte(want)), rows.Generation, build.SourceFingerprint, build.Artifact.SHA256)
}
