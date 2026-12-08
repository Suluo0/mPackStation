package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestFailedParseDiagnosticsKeepPublishedCatalogUsable(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "failed-runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo, ctx := NewRepository(db), context.Background()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','p',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	if err := repo.UpsertJarIndex(ctx, JarIndexRecord{SHA1: sha, FilePath: "test:mod", SizeBytes: 1, ModIDs: []string{"demo"}, Loaders: []string{"fabric"}}); err != nil {
		t.Fatal(err)
	}
	mod := &PackModRecord{ID: "m", PackID: "p", ModID: "demo", Source: "local", FileName: "demo.jar", DisplayName: "Demo", SHA1: sha, Status: "installed", UpdatedAt: 1}
	if err := repo.AddPackMod(ctx, mod); err != nil {
		t.Fatal(err)
	}
	var revision int64
	if err := db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceCatalog(ctx, "p", Catalog{Revision: revision, BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old", Evidence: "model", Source: "demo", IconStatus: "missing"}}}, "baseline"); err != nil {
		t.Fatal(err)
	}
	assertReady := func() {
		t.Helper()
		var current, built int64
		var status string
		if err := db.QueryRow(`SELECT source_revision,built_revision,build_status FROM pack_catalog_state WHERE pack_id='p'`).Scan(&current, &built, &status); err != nil {
			t.Fatal(err)
		}
		if current != revision || built != revision || status != "succeeded" {
			t.Fatalf("diagnostics invalidated usable catalog: source=%d built=%d status=%s", current, built, status)
		}
		var item string
		if err := db.QueryRow(`SELECT item_id FROM pack_catalog_items WHERE pack_id='p'`).Scan(&item); err != nil || item != "demo:old" {
			t.Fatalf("published content changed: %s %v", item, err)
		}
	}
	run := ModContentRunRecord{ID: "failure", PackID: "p", ModID: "m", SHA1: sha, Status: "failed", ErrorMessage: "missing archive", StartedAt: 1, FinishedAt: 2}
	for _, status := range []string{"failed", "failed", "running", "failed"} {
		run.Status = status
		if err := repo.UpsertModContentRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		assertReady()
	}
	if _, err := db.Exec(`DELETE FROM mod_content_runs WHERE id='failure'`); err != nil {
		t.Fatal(err)
	}
	assertReady()
	// Both content changes and successful evidence retain invalidation.
	run.Status = "succeeded"
	if err := repo.UpsertModContentRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceCatalog(ctx, "p", Catalog{Revision: revision, BuiltAt: 2}, "success-baseline"); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`UPDATE mod_content_runs SET status='failed' WHERE id='failure'`, `UPDATE mod_content_runs SET status='succeeded' WHERE id='failure'`, `DELETE FROM mod_content_runs WHERE id='failure'`, `INSERT INTO mod_content(id,pack_id,mod_id,modid,version,kind,path,key,payload,parsed_at) VALUES('content','p','m','demo','1','recipe','data/demo/recipe/new.json','demo:new','{}',1)`} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
		var next int64
		var status string
		if err := db.QueryRow(`SELECT source_revision,build_status FROM pack_catalog_state WHERE pack_id='p'`).Scan(&next, &status); err != nil {
			t.Fatal(err)
		}
		if next <= revision || status != "pending" {
			t.Fatalf("real input change was ignored: revision=%d next=%d status=%s", revision, next, status)
		}
		revision = next
	}
}
