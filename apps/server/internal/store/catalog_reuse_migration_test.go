package store

import (
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// Start with an actual v59 schema, including a previously superseded
// projection with no retirement timestamp. Do not backdate its grace period.
func TestCatalogUpgradeFrom59KeepsLegacySearchAndStartsGrace(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "wk2.db")
	db, err := sql.Open("sqlite", path)
	check(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	check(configure(db))
	check(ensureMigrationTable(db))
	steps, err := loadMigrations()
	check(err)
	check(applyMigrationBatch(db, steps[:59]))
	write := func(stmt string, args ...any) {
		t.Helper()
		_, err := db.Exec(stmt, args...)
		check(err)
	}
	write(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('old','Old',1,1,1)`)
	write(`INSERT INTO content_keys(pack_id,id,kind,registry,resource_key) VALUES('old','k','item_model','item','demo:az')`)
	for _, id := range []string{"previous", "current"} {
		write(`INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at,query_version)
 VALUES('old',?,1,'','test','building','complete',1,?)`, id, legacyCatalogQueryVersion)
		write(`INSERT INTO catalog_entries(pack_id,generation_id,key_id,availability,completeness) VALUES('old',?,'k','available','complete')`, id)
		write(`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key)
 VALUES('old',?,'k','item_model','item','demo:az','demo:az')`, id)
		words := []string{legacyCatalogQueryScopeToken("old", id)}
		for _, pair := range catalogQueryRawGrams("demo:az", true) {
			words = append(words, "g"+hex.EncodeToString([]byte(pair)))
		}
		write(`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams)
 VALUES('old',?,'k',0,'id','','demo:az','demo:az',?)`, id, strings.Join(words, " "))
		write(`UPDATE catalog_generations SET status='ready' WHERE id=?`, id)
		if id == "previous" {
			write(`UPDATE catalog_generations SET status='superseded' WHERE id=?`, id)
		}
	}
	write(`UPDATE packs SET current_generation_id='current' WHERE id='old'`)
	check(db.Close())

	ctx := t.Context()
	var graceStart int64
	for attempt := range 2 {
		start := time.Now()
		current, err := Open(path)
		check(err)
		defer current.Close()
		opened := time.Since(start)
		check(CheckIntegrity(current))
		checked := time.Since(start)
		repo := NewRepository(current)
		for _, generation := range []string{"", "previous"} {
			page, err := repo.QueryCatalogResources(ctx, "old", resourcefs.Query{Generation: generation,
				Kind: "item_model", Registry: "item", Text: "az", WithTotal: true})
			check(err)
			want := generation
			if want == "" {
				want = "current"
			}
			if page.Generation != want || page.Total == nil || *page.Total != 1 || len(page.Resources) != 1 || page.Resources[0].ID != "demo:az" {
				t.Fatalf("legacy search for %q: %+v", generation, page)
			}
		}
		t.Logf("open=%d open_ms=%.3f with_integrity_ms=%.3f with_both_queries_ms=%.3f", attempt+1,
			opened.Seconds()*1000, checked.Seconds()*1000, time.Since(start).Seconds()*1000)
		var stamp int64
		check(current.QueryRow(`SELECT superseded_at FROM catalog_generations WHERE id='previous' AND retired_at IS NULL`).Scan(&stamp))
		if attempt == 0 {
			if stamp < start.Truncate(time.Second).UnixMilli() || stamp > time.Now().UnixMilli() {
				t.Fatal("grace did not start at migration", stamp)
			}
			graceStart = stamp
		}
		if stamp != graceStart {
			t.Fatal("reopen reset grace", stamp, graceStart)
		}
		n, err := repo.PruneSupersededCatalogProjection(ctx, stamp-1, time.Now().UnixMilli())
		check(err)
		if n != 0 {
			t.Fatal("pruned before grace elapsed", n)
		}
		tableCount(t, current, "catalog_generations", 2)
		tableCount(t, current, "catalog_query_terms", 2)
		tableCount(t, current, "catalog_term_bases", 0)
		tableCount(t, current, "schema_migrations", CurrentSchemaVersion)
		if attempt == 0 {
			// Make a same-second timestamp reset detectable without sleeping.
			graceStart -= time.Hour.Milliseconds()
			_, err = current.Exec(`UPDATE catalog_generations SET superseded_at=? WHERE id='previous'`, graceStart)
			check(err)
		}
		check(current.Close())
	}
}
