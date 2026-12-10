package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestArchiveRecipeRelationsHTTP(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "relations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	defer app.CloseArchiveIndexes()
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Relations HTTP", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.0"}, "pack")
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	instance := filepath.Join(root, "instance")
	mods := filepath.Join(instance, "mods")
	if err = os.MkdirAll(mods, 0700); err != nil {
		t.Fatal(err)
	}
	if err = repo.SetPackInstanceDir(ctx, pack.ID, instance); err != nil {
		t.Fatal(err)
	}
	const product = "ae2:cable_anchor"
	const recipePath = "data/ae2/recipe/network/parts/cable_anchor.json"
	const quartzRecipe = `{"type":"ae2:quartz_cutting","ingredients":[{"tag":"ae2:knife"},{"tag":"ae2:metal_ingots"}],"result":{"id":"ae2:cable_anchor","count":4}}`
	for _, fixture := range []struct{ source, path, body string }{
		{"ae2", recipePath, quartzRecipe},
		{"other", "data/other/recipes/machine.json", `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"ae2:cable_anchor"}],"result":{"id":"other:machine"}}`},
	} {
		var data bytes.Buffer
		jar := zip.NewWriter(&data)
		entry, err := jar.Create(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte(fixture.body)); err != nil {
			t.Fatal(err)
		}
		if fixture.source == "ae2" {
			for _, entry := range [][2]string{
				{"data/ae2/recipes/dense_plate.json", `{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"ae2:dense_plate"}`},
				{"data/ae2/recipe/mismatched.json", `{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"ae2:other_product"}`},
				{"data/ae2/recipe/odd_filename.json", `{"type":"minecraft:stonecutting","ingredient":"demo:base","result":"ae2:mismatched"}`},
			} {
				writer, err := jar.Create(entry[0])
				if err != nil {
					t.Fatal(err)
				}
				if _, err = writer.Write([]byte(entry[1])); err != nil {
					t.Fatal(err)
				}
			}
		}
		for i := 0; i < 19; i++ {
			pageEntry, err := jar.Create(fmt.Sprintf("data/%s/recipe/pages/part_%02d.json", fixture.source, i))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = pageEntry.Write([]byte(`{"type":"minecraft:stonecutting","ingredient":"demo:page_input","result":"demo:page_output"}`)); err != nil {
				t.Fatal(err)
			}
		}
		if err = jar.Close(); err != nil {
			t.Fatal(err)
		}
		name := fixture.source + ".jar"
		path := filepath.Join(mods, name)
		if err = os.WriteFile(path, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		digest := fmt.Sprintf("%x", sha1.Sum(data.Bytes()))
		if err = repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: digest, FilePath: path, ModIDs: []string{fixture.source}}); err != nil {
			t.Fatal(err)
		}
		mod := store.PackModRecord{ID: fixture.source, PackID: pack.ID, Source: "local", FileName: name, SHA1: digest, Status: "installed", DisplayName: fixture.source, Origin: "manual"}
		if err = repo.AddPackMod(ctx, &mod); err != nil {
			t.Fatal(err)
		}
	}
	handler := newRouter(app, nil, nil, nil, "test")
	request := func(target string, status int, result any) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/packs/"+pack.ID+target, nil).WithContext(ctx)
		r.Host = "localhost"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body.String())
		}
		if result != nil {
			if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	query := func(id, role string) string {
		return "/archive/recipe-relations?item=" + url.QueryEscape(id) + "&role=" + role
	}
	for _, bad := range []string{query("ae2", "input"), query("#ae2:metal_ingots", "output"), query(product, "mention"), query(product, "input") + "&limit=101"} {
		request(bad, http.StatusBadRequest, nil)
	}
	var immediate, pending, mismatch service.ArchiveSearch
	const immediatePath = "data/ae2/recipes/dense_plate.json"
	request(query("ae2:dense_plate", "output"), http.StatusOK, &immediate)
	if immediate.Complete || len(immediate.Ready) != 0 || len(immediate.Pending) < 2 || immediate.Total != 1 || immediate.Items[0].Path != immediatePath || len(immediate.Items[0].Revision) != 64 {
		t.Fatalf("cold R should return the verified canonical path without claiming coverage: %+v", immediate)
	}
	request(query("ae2:dense_plate", "output")+"&poll=1", http.StatusOK, &pending)
	if pending.Complete || pending.Total != 1 || pending.Items[0] != immediate.Items[0] {
		t.Fatalf("pending poll lost the verified locator: %+v", pending)
	}
	provisionalPoll := pending
	request(query("ae2:mismatched", "output"), http.StatusOK, &mismatch)
	if mismatch.Complete || mismatch.Total != 0 {
		t.Fatalf("cold R accepted a matching filename with a different output: %+v", mismatch)
	}
	var out service.ArchiveSearch
	request(query(product, "output"), http.StatusOK, &out)
	if out.Complete || len(out.Ready) != 0 || len(out.Pending) < 2 || out.Total != 0 {
		t.Fatalf("cold search overstated available coverage: %+v", out)
	}
	for len(out.Pending) > 0 {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(150 * time.Millisecond):
		}
		request(query(product, "output")+"&poll=1", http.StatusOK, &out)
	}
	request(query("ae2:dense_plate", "output")+"&poll=1", http.StatusOK, &pending)
	if pending.Total != 1 || pending.Items[0] != immediate.Items[0] {
		t.Fatalf("idle results duplicated or lost the immediate hit: %+v", pending)
	}
	request(query("ae2:mismatched", "output")+"&poll=1", http.StatusOK, &mismatch)
	if mismatch.Total != 1 || mismatch.Items[0].Path != "data/ae2/recipe/odd_filename.json" {
		t.Fatalf("idle indexing did not find the differently named recipe: %+v", mismatch)
	}
	if out.Total != 1 || out.Items[0].Source != "ae2" || out.Items[0].Path != recipePath || len(out.Items[0].Revision) != 64 {
		t.Fatalf("wrong producer locator: %+v", out)
	}
	var preview struct{ Text, Revision string }
	request("/mods/ae2/archive/preview?path="+url.QueryEscape(recipePath)+"&revision="+out.Items[0].Revision, http.StatusOK, &preview)
	if preview.Text != quartzRecipe || preview.Revision != out.Items[0].Revision {
		t.Fatalf("pinned preview differs: %+v", preview)
	}
	request(query(product, "input")+"&poll=1", http.StatusOK, &out)
	if out.Total != 1 || out.Items[0].Source != "other" {
		t.Fatalf("wrong consumer or role inferred from output: %+v", out)
	}
	var tagResult service.ArchiveSearch
	request(query("#ae2:metal_ingots", "input")+"&poll=1", http.StatusOK, &tagResult)
	if tagResult.Total != 1 || tagResult.Items[0].Source != "ae2" {
		t.Fatalf("explicit ingredient tag not searchable: %+v", tagResult)
	}
	var firstPage, secondPage service.ArchiveSearch
	pageQuery := query("demo:page_input", "input") + "&poll=1"
	request(pageQuery, http.StatusOK, &firstPage)
	if firstPage.Total != 38 || len(firstPage.Items) != 30 || firstPage.NextCursor == "" || firstPage.Items[0].Source != "ae2" || firstPage.Items[29].Path != "data/other/recipe/pages/part_10.json" {
		t.Fatalf("first settled page must offer stable continuation: %+v", firstPage)
	}
	continued := "&cursor=" + url.QueryEscape(firstPage.NextCursor)
	request(pageQuery+continued, http.StatusOK, &secondPage)
	if secondPage.Total != 38 || len(secondPage.Items) != 8 || secondPage.NextCursor != "" || secondPage.Items[0].Path != "data/other/recipe/pages/part_11.json" {
		t.Fatalf("second settled page has a gap, overlap or changed total: %+v", secondPage)
	}
	request(query("demo:page_output", "output")+continued, http.StatusConflict, nil)
	request(pageQuery+"&cursor=%25", http.StatusBadRequest, nil)
	if target := os.Getenv("MPACK_ARCHIVE_RECIPE_RELATIONS_HTTP_FIXTURE"); target != "" {
		fixtures := map[string]service.ArchiveSearch{
			"provisional": immediate, "provisionalPoll": provisionalPoll,
			"firstPage": firstPage, "secondPage": secondPage, "explicitTag": tagResult,
		}
		body, err := json.MarshalIndent(fixtures, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, append(body, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var runs, generations int
	if err = db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM mod_content_runs),(SELECT COUNT(*) FROM catalog_generations)`).Scan(&runs, &generations); err != nil || runs != 0 || generations != 0 {
		t.Fatalf("archive relation route used semantic index: %d/%d (%v)", runs, generations, err)
	}
	app.CloseArchiveIndexes()
	app = service.New(db)
	defer app.CloseArchiveIndexes()
	handler = newRouter(app, nil, nil, nil, "test")
	request(query(product, "output"), http.StatusOK, &out)
	if out.Total != 1 || len(out.Ready) != 1 || out.Items[0].Revision != preview.Revision {
		t.Fatalf("warm first response did not find verified namespace segment: %+v", out)
	}
}
