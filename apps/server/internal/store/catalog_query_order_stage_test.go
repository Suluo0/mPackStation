package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"modernc.org/sqlite"
	"mpackstation/internal/catalogtext"
	"mpackstation/internal/workgate"
)

var catalogStageCancelSequence atomic.Uint64

func TestNameOrderStageBoundarySeeksCompositeIndex(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	if _, err := f.db.Exec(catalogNameOrderStageSQL("name_order_plan")); err != nil {
		t.Fatal(err)
	}
	var id, parent, unused int
	var detail string
	if err := f.db.QueryRow(`EXPLAIN QUERY PLAN SELECT `+catalogNameOrderStageColumns+catalogNameOrderWindowSQL("name_order_plan")+" OFFSET ?", "", []byte{}, "", 1, catalogNameOrderCopyBatch-1).
		Scan(&id, &parent, &unused, &detail); err != nil || !strings.Contains(detail, "USING PRIMARY KEY") {
		t.Fatalf("name order copy does not seek a composite key: %s, %v", detail, err)
	}
}

func TestNameOrderStageCopyUsesEntryKey(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	const stage = "name_order_plan"
	if _, err := f.db.Exec(catalogNameOrderStageSQL(stage)); err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.Query("EXPLAIN QUERY PLAN "+catalogNameOrderCopySQL(catalogNameOrderWindowSQL(stage)), "", []byte{}, "", catalogNameOrderCopyBatch, "journal-pack", "example")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	plan := make([]string, 0, 4)
	var stageSeek, entrySeek bool
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
		stageSeek = stageSeek || strings.Contains(detail, stage+" USING PRIMARY KEY")
		entrySeek = entrySeek || strings.Contains(detail, "pack_id=? AND generation_id=? AND key_id=?")
		if strings.Contains(detail, "USE TEMP B-TREE") {
			t.Fatalf("copy sorts staged rows a second time: %s", detail)
		}
	}
	if err = rows.Err(); err != nil || !stageSeek || !entrySeek {
		t.Fatalf("copy does not seek both stage and entry keys: %v, %v", plan, err)
	}
}

func TestNameOrderStagePinsConnectionWhenWriterPoolDiscardsIdleConnections(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	generation := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{
		ID: "demo:item", Names: []CatalogName{{Locale: "en_us", Name: "Item"}, {Locale: "zh_cn", Name: "物品"}},
	}}}, "seed")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := f.db.ExecContext(ctx, "DELETE FROM catalog_query_name_orders WHERE pack_id='journal-pack' AND generation_id=?", generation); err != nil {
		t.Fatal(err)
	}
	f.db.SetMaxOpenConns(3)
	// A non-pinned CREATE TEMP followed by a pool Query can no longer pass
	// accidentally: the pool closes every connection returned to idle.
	f.db.SetMaxIdleConns(0)
	held, err := f.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	var authoringErr error
	var wrote bool
	w := catalogBatchWriter{repo: f.repo, ctx: ctx, sorter: catalogtext.NewSorter(), now: func() time.Time {
		if !wrote {
			wrote = true
			// TEMP staging has an active transaction at this point. A
			// separate writer must be able to update main meanwhile.
			_, authoringErr = f.db.ExecContext(ctx, "UPDATE packs SET last_edited_at=1234 WHERE id='journal-pack'")
		}
		return time.Now()
	}}
	if err := w.queryNameOrders("journal-pack", generation); err != nil {
		t.Fatal(err)
	}
	if !wrote || authoringErr != nil {
		t.Fatalf("publication blocked independent main writer: wrote=%v err=%v", wrote, authoringErr)
	}
	var orders, change int
	if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM catalog_query_name_orders WHERE generation_id=?), last_edited_at FROM packs WHERE id='journal-pack'`, generation).Scan(&orders, &change); err != nil || orders != 2 || change != 1234 {
		t.Fatalf("ordering rows=%d writer change=%d err=%v", orders, change, err)
	}
}

// More than one transfer window exercises sparse TEMP generation, indexed
// keyset copying, and the final partial window. Compare the durable rows to the
// legacy direct-insert projection: staging changes insertion order only.
func TestNameOrderStageMatchesDirectProjectionAcrossWindows(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	items := make([]CatalogItem, catalogNameOrderCopyBatch/2+76)
	for i := range items {
		items[i] = CatalogItem{ID: fmt.Sprintf("demo:item_%04d", i), Names: []CatalogName{
			{Locale: "en_us", Name: fmt.Sprintf("English %04d", i)},
			{Locale: "zh_cn", Name: fmt.Sprintf("中文名 %04d", len(items)-1-i)},
		}}
	}
	catalog := Catalog{BuiltAt: 1, Items: items}
	state, err := f.repo.ReadCatalogState(context.Background(), "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	for i := range catalog.Items {
		catalog.Items[i].Evidence = "reference"
		catalog.Items[i].IconStatus = "missing"
	}
	if err := f.repo.ReplaceCatalog(context.Background(), "journal-pack", catalog, "ordered-stage"); err != nil {
		t.Fatal(err)
	}
	revision, err := f.repo.GetPackConfigRevision(context.Background(), "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	var nameOrderMetrics CatalogPublicationProgress
	ctx := ObserveCatalogPublication(context.Background(), func(progress CatalogPublicationProgress) {
		if progress.Phase == "name_orders" {
			nameOrderMetrics = progress
		}
	})
	if err := f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, catalog, "test", "ordered-stage"); err != nil {
		t.Fatal(err)
	}
	var generation string
	if err := f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	// Every sparse row is staged and copied across two main-table transactions.
	if nameOrderMetrics.Operations != int64(len(items)*4) || nameOrderMetrics.Statements < 3 || nameOrderMetrics.Transactions < 3 || nameOrderMetrics.WriteTime <= 0 || nameOrderMetrics.CommitTime < 0 {
		t.Fatalf("name order metrics omit copy work: %#v", nameOrderMetrics)
	}
	rows, err := f.db.Query(`SELECT n.locale,n.kind,n.registry,n.name_order,n.base_order,n.key_id FROM catalog_query_name_orders n WHERE n.pack_id='journal-pack' AND n.generation_id=? ORDER BY n.locale,n.kind,n.registry,n.name_order,n.base_order,n.key_id`, generation)
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ locale, kind, registry, name, base, key string }
	actual := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.locale, &r.kind, &r.registry, &r.name, &r.base, &r.key); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		actual = append(actual, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	sorter := catalogtext.NewSorter()
	expected := make([]row, 0, len(items)*2)
	for i := range items {
		id := items[i].ID
		key := NewScopedID("key", "journal-pack", "item_model\x00item\x00"+id)
		base := catalogQueryNormalize(id)
		expected = append(expected,
			row{"", "item_model", "item", sorter.NameKey(fmt.Sprintf("English %04d", i)), base, key},
			row{"zh_cn", "item_model", "item", sorter.NameKey(fmt.Sprintf("中文名 %04d", len(items)-1-i)), base, key},
		)
	}
	// The index order is exactly the old projection's row ordering when
	// materialized for browsing; compare the same six ordering/key fields.
	if len(actual) != len(expected) {
		t.Fatalf("rows=%d, want %d", len(actual), len(expected))
	}
	counts := make(map[row]int, len(actual))
	for _, got := range actual {
		counts[got]++
	}
	for _, want := range expected {
		if counts[want] != 1 {
			t.Fatalf("legacy projection row count for %#v = %d", want, counts[want])
		}
		delete(counts, want)
	}
	var leaked int
	if err := f.db.QueryRow(`SELECT count(*) FROM sqlite_temp_master WHERE type='table' AND name LIKE 'catalog_name_orders_%'`).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Fatalf("staging tables leaked: %d", leaked)
	}

	page, err := f.repo.QueryCatalogResources(context.Background(), "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Sort: "name", Limit: 32})
	if err != nil || len(page.Resources) != 32 {
		t.Fatalf("name query after staged copy: %d resources, %v", len(page.Resources), err)
	}
}

func TestNameOrderStageLaterWindowFailureKeepsOldGenerationAndCleansTemp(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	old := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old", Names: []CatalogName{{Locale: "en_us", Name: "old"}}}}}, "old")
	catalog := stagedTestCatalog(catalogNameOrderCopyBatch/2 + 76)
	revision, err := f.repo.GetPackConfigRevision(context.Background(), "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.repo.ReadCatalogState(context.Background(), "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	for i := range catalog.Items {
		catalog.Items[i].Evidence = "reference"
		catalog.Items[i].IconStatus = "missing"
	}
	if err := f.repo.ReplaceCatalog(context.Background(), "journal-pack", catalog, "later-window-failure"); err != nil {
		t.Fatal(err)
	}
	trigger := fmt.Sprintf(`CREATE TRIGGER fail_later_name_order_copy BEFORE INSERT ON catalog_query_name_orders WHEN (SELECT count(*) FROM catalog_query_name_orders WHERE generation_id=NEW.generation_id)>=%d BEGIN SELECT RAISE(ABORT,'injected later-window failure'); END`, catalogNameOrderCopyBatch)
	if _, err := f.db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	err = f.repo.PublishCatalogGeneration(context.Background(), "journal-pack", revision, catalog, "test", "later-window-failure")
	if err == nil || !strings.Contains(err.Error(), "injected later-window failure") {
		t.Fatalf("publish failure = %v", err)
	}
	var current string
	if err := f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != old {
		t.Fatalf("current generation changed to %s, want %s", current, old)
	}
	var retained int
	if err := f.db.QueryRow(`SELECT count(*) FROM catalog_query_name_orders WHERE generation_id<>(?)`, old).Scan(&retained); err != nil {
		t.Fatal(err)
	}
	if retained != catalogNameOrderCopyBatch {
		t.Fatalf("rows retained from committed first window=%d, want %d", retained, catalogNameOrderCopyBatch)
	}
	assertNoNameOrderStageTables(t, f)
}

func TestNameOrderStageCancellationDuringMainInsertCleansTempAndDoesNotPublish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	function := fmt.Sprintf("mps_cancel_name_copy_%x", catalogStageCancelSequence.Add(1))
	sqlite.MustRegisterScalarFunction(function, 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		cancel()
		return int64(0), nil
	})
	f := newProjectJournalFixture(t, true)
	old := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old", Names: []CatalogName{{Locale: "en_us", Name: "old"}}}}}, "old")
	catalog := stagedTestCatalog(600)
	revision, err := f.repo.GetPackConfigRevision(context.Background(), "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.repo.ReadCatalogState(context.Background(), "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	for i := range catalog.Items {
		catalog.Items[i].Evidence = "reference"
		catalog.Items[i].IconStatus = "missing"
	}
	if err := f.repo.ReplaceCatalog(context.Background(), "journal-pack", catalog, "copy-cancel"); err != nil {
		t.Fatal(err)
	}
	trigger := `CREATE TRIGGER cancel_name_order_copy AFTER INSERT ON catalog_query_name_orders BEGIN SELECT ` + function + `(); END`
	if _, err := f.db.Exec(trigger); err != nil {
		cancel()
		t.Fatal(err)
	}
	err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, catalog, "test", "copy-cancel")
	cancel()
	_, _ = f.db.Exec(`DROP TRIGGER IF EXISTS cancel_name_order_copy`)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("publish cancellation = %v", err)
	}
	var current string
	if err := f.db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='journal-pack'`).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != old {
		t.Fatalf("current generation changed to %s, want %s", current, old)
	}
	var rows int
	if err := f.db.QueryRow(`SELECT count(*) FROM catalog_query_name_orders WHERE generation_id<>?`, old).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("canceled main transaction committed %d rows", rows)
	}
	assertNoNameOrderStageTables(t, f)
}

func stagedTestCatalog(n int) Catalog {
	items := make([]CatalogItem, n)
	for i := range items {
		items[i] = CatalogItem{ID: fmt.Sprintf("demo:bulk_%04d", i), Names: []CatalogName{{Locale: "en_us", Name: fmt.Sprintf("English %04d", i)}, {Locale: "zh_cn", Name: fmt.Sprintf("中文名 %04d", n-i)}}}
	}
	return Catalog{BuiltAt: 2, Items: items}
}

func assertNoNameOrderStageTables(t *testing.T, f *projectJournalFixture) {
	t.Helper()
	var leaked int
	if err := f.db.QueryRow(`SELECT count(*) FROM sqlite_temp_master WHERE type='table' AND name LIKE 'catalog_name_orders_%'`).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Fatalf("staging tables leaked: %d", leaked)
	}
}

func TestForegroundActivityYieldsDuringCatalogPublication(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	f.db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	old := publishQueryFixture(t, f, Catalog{BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old"}}}, "old")
	catalog := stagedTestCatalog(100)
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	gate := workgate.New(0)
	foreground := make(chan func(), 1)
	completed := make(chan error, 1)
	go func() {
		observed := ObserveCatalogPublication(gate.Bind(ctx), func(progress CatalogPublicationProgress) {
			if progress.Phase == "items" {
				foreground <- gate.Begin()
			}
		})
		completed <- f.repo.PublishCatalogGeneration(observed, "journal-pack", revision, catalog, "test", "pause")
	}()
	var release func()
	select {
	case release = <-foreground:
	case err := <-completed:
		t.Fatalf("publication exited before checkpoint: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	defer release()
	writeCtx, stopWrite := context.WithTimeout(ctx, 2*time.Second)
	defer stopWrite()
	if _, err := f.db.ExecContext(writeCtx, "UPDATE packs SET last_edited_at=1234 WHERE id='journal-pack'"); err != nil {
		t.Fatalf("foreground write blocked by parked publisher: %v", err)
	}
	var active string
	var staged int
	if err := f.db.QueryRowContext(writeCtx, `SELECT current_generation_id,
		(SELECT count(*) FROM catalog_entries e JOIN catalog_generations g ON e.generation_id=g.id AND e.pack_id=g.pack_id WHERE g.status='building')
		FROM packs WHERE id='journal-pack'`).Scan(&active, &staged); err != nil || active != old || staged != len(catalog.Items) {
		t.Fatalf("active=%q staged=%d err=%v", active, staged, err)
	}
	select {
	case err := <-completed:
		t.Fatalf("publication switched generations during foreground activity: %v", err)
	default:
	}
	release()
	select {
	case err := <-completed:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := f.db.QueryRowContext(ctx, "SELECT current_generation_id FROM packs WHERE id='journal-pack'").Scan(&active); err != nil || active == old {
		t.Fatalf("generation did not resume: %q, %v", active, err)
	}
}
