package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/task"
)

func TestCatalogSearchPreparationCompletesVanillaOnlyPublication(t *testing.T) {
	f := newModCatalogFixture(t, false)
	ctx := t.Context()
	if _, err := f.app.RebuildItemCatalog(ctx, f.packID, "en_us", "vanilla-only"); err != nil {
		t.Fatal(err)
	}
	if current, err := f.app.repo.CatalogIsCurrent(ctx, f.packID); err != nil || !current {
		t.Fatalf("fixture requires a current vanilla-only generation: %t %v", current, err)
	}
	coverage, err := f.app.GetCatalogSearchCoverage(ctx, f.packID)
	if err != nil || !coverage.Current || !coverage.MissingModSources {
		t.Fatalf("published vanilla-only coverage: %+v %v", coverage, err)
	}
	f.assertIdle(t)
	type preparation struct {
		admission CatalogSearchAdmission
		err       error
	}
	results := make(chan preparation, 3)
	for range cap(results) {
		go func() {
			admission, err := f.app.PrepareCatalogSearch(ctx, f.packID)
			results <- preparation{admission, err}
		}()
	}
	for i := 0; i < 3; i++ {
		result := <-results
		if result.err != nil || !result.admission.Accepted || result.admission.State != "pending" {
			t.Fatalf("cross-source admission %d: %+v %v", i, result.admission, result.err)
		}
	}
	f.run(t, task.KindParseModContent)
	f.run(t, task.KindCatalogInit)
	page, err := f.app.QueryCatalogResources(ctx, f.packID, resourcefs.Query{Kind: "item_model", Registry: "item", Text: "anchor", Limit: 20})
	if err != nil || len(page.Resources) != 2 || page.Resources[0].ID != "alpha:anchor" || page.Resources[1].ID != "bravo:anchor" {
		t.Fatalf("published cross-source query: %+v %v", page, err)
	}
	coverage, err = f.app.GetCatalogSearchCoverage(ctx, f.packID)
	if err != nil || !coverage.Current || coverage.MissingModSources {
		t.Fatalf("published mod coverage: %+v %v", coverage, err)
	}
	admission, err := f.app.PrepareCatalogSearch(ctx, f.packID)
	if err != nil || !admission.Accepted || admission.State != "ready" {
		t.Fatalf("published source coverage: %+v %v", admission, err)
	}
	f.assertIdle(t)
}

func TestCatalogSearchPreparationDoesNotResubmitTerminalInput(t *testing.T) {
	f := newModCatalogFixture(t, false)
	ctx := t.Context()
	for _, filename := range []string{"alpha.jar", "bravo.jar"} {
		if err := os.Remove(filepath.Join(f.instance, "mods", filename)); err != nil {
			t.Fatal(err)
		}
	}
	admission, err := f.app.PrepareCatalogSearch(ctx, f.packID)
	if err != nil || admission.State != "pending" {
		t.Fatalf("initial admission: %+v %v", admission, err)
	}
	job, err := f.queue.RunOnce(ctx, "failed-search-fixture")
	if err != nil || job == nil || job.Kind != task.KindParseModContent {
		t.Fatalf("expected an admitted parse job: %+v %v", job, err)
	}
	settled, err := f.queue.Get(ctx, job.ID)
	if err != nil || settled.Status != task.StatusFailed {
		t.Fatalf("missing JARs should fail the admitted task: %+v %v", settled, err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open(t)
	f.setQueue(t)
	admission, err = f.app.PrepareCatalogSearch(ctx, f.packID)
	if err != nil || admission.State != "attempted" {
		t.Fatalf("failed tasks must remain deduplicated across restart: %+v %v", admission, err)
	}
	f.assertIdle(t)
	if _, err := f.app.SubmitParsePackContent(ctx, f.packID, PackParseRequest{}); err != nil {
		t.Fatalf("manual retry remains available: %v", err)
	}
	admission, err = f.app.PrepareCatalogSearch(ctx, f.packID)
	if err != nil || admission.State != "pending" {
		t.Fatalf("manual whole-pack parse already covers the request: %+v %v", admission, err)
	}
}
