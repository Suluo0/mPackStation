package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCatalogWarningCacheUpgradePreservesEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "status-v58.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	old.SetMaxOpenConns(1)
	if err = configure(old); err != nil {
		t.Fatal(err)
	}
	if err = ensureMigrationTable(old); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if err = applyMigrationBatch(old, migrations[:58]); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(old)
	const prefix = "部分普通资源存在无法证明的来源覆盖顺序，已保留为未决资源："
	full := prefix + strings.Repeat("tag\x00item\x00data/x/tags/item/iron.json\x00\x00, ", 1024)
	warnings := []string{"第一项", full, "保留其它提示 <x> \x00 及换行\n"}
	payload, err := json.Marshal(warnings)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]CatalogState{}
	diagnostics := map[string]string{}
	for _, pack := range []string{"ready", "changed", "missing", "custom"} {
		if _, err = old.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES(?,?,1,1,1)`, pack, pack); err != nil {
			t.Fatal(err)
		}
		state, e := repo.ReadCatalogState(ctx, pack)
		if e != nil {
			t.Fatal(e)
		}
		if pack != "missing" {
			list := append([]string(nil), warnings...)
			if pack == "custom" {
				list[1] = "其它警告" + full
			}
			c := Catalog{Revision: state.SourceRevision, BuiltAt: 20, Warnings: list}
			// Populate the historical v58 shape directly. The current publisher
			// requires the term ownership metadata introduced in v60.
			historical, err := json.Marshal(map[string]any{"warnings": list})
			if err != nil {
				t.Fatal(err)
			}
			if _, e = old.Exec(`INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at,finished_at,diagnostics)
              VALUES(?,'original',1,?,'catalog-v6','ready','complete',20,21,?)`, pack, strings.Repeat("a", 64), string(historical)); e != nil {
				t.Fatal(e)
			}
			if _, e = old.Exec("UPDATE packs SET current_generation_id='original' WHERE id=?", pack); e != nil {
				t.Fatal(e)
			}
			if e = repo.WithTx(ctx, func(tx *Repository) error { return tx.finishCatalogPublicationState(ctx, pack, "publish-"+pack, c) }); e != nil {
				t.Fatal(e)
			}
			var d string
			if e = old.QueryRow(`SELECT diagnostics FROM catalog_generations WHERE pack_id=?`, pack).Scan(&d); e != nil {
				t.Fatal(e)
			}
			diagnostics[pack] = d
		}
		if pack == "missing" || pack == "changed" {
			// Neither another pack's identical evidence nor mismatched history is sufficient.
			cache := string(payload)
			if pack == "changed" {
				cache = strings.Replace(cache, "第一项", "更改过", 1)
			}
			if _, err = old.Exec(`UPDATE pack_catalog_state SET built_at=20,warnings=? WHERE pack_id=?`, cache, pack); err != nil {
				t.Fatal(err)
			}
		}
		if pack == "ready" {
			// Source changes may already have invalidated the prior successful output.
			if _, err = old.Exec(`UPDATE pack_catalog_state SET source_revision=source_revision+1,build_status='pending' WHERE pack_id=?`, pack); err != nil {
				t.Fatal(err)
			}
		}
		states[pack], err = repo.ReadCatalogState(ctx, pack)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo = NewRepository(db)
	for pack, want := range states {
		if pack == "ready" {
			want.Warnings[1] = "部分资源暂时无法确认，相关物品、标签或配方可能不完整。"
		}
		got, e := repo.ReadCatalogState(ctx, pack)
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("changed unrelated state or retained duplicate in %s (warnings %d bytes, want %d)", pack, len(strings.Join(got.Warnings, "")), len(strings.Join(want.Warnings, "")))
		}
	}
	for pack, want := range diagnostics {
		var d string
		if e := db.QueryRow(`SELECT diagnostics FROM catalog_generations WHERE pack_id=?`, pack).Scan(&d); e != nil || d != want {
			t.Errorf("historical diagnostics changed for %s: %v", pack, e)
		}
	}
}

func TestCatalogUnresolvedIdentitySurvivesWarningSummary(t *testing.T) {
	ctx := t.Context()
	db, err := Open(filepath.Join(t.TempDir(), "pending.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	state, err := repo.ReadCatalogState(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := Catalog{Revision: state.SourceRevision, BuiltAt: 1, Warnings: []string{"相同的未确认资源提示"}}
	publish := func(name string) string {
		t.Helper()
		catalog.Unresolved = []CatalogUnresolvedResource{{Kind: "tag", Registry: "item", ResourceKey: name, Reason: "pending"}}
		if err := repo.PublishCatalogGeneration(ctx, "p", 1, catalog, "catalog-v7", "publish-"+name); err != nil {
			t.Fatal(err)
		}
		var gen string
		if err := db.QueryRow(`SELECT g.id FROM packs p
			JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id
			JOIN catalog_entries e ON e.pack_id=g.pack_id AND e.generation_id=g.id
			JOIN content_keys k ON k.pack_id=e.pack_id AND k.id=e.key_id
			WHERE p.id='p' AND g.status='ready' AND g.completeness='partial'
			AND e.availability='pending' AND e.completeness='partial' AND e.winner_definition_id IS NULL
			AND k.kind='tag' AND k.registry='item' AND k.resource_key=?`, name).Scan(&gen); err != nil {
			t.Fatal(err)
		}
		return gen
	}
	first := publish("demo:first")
	if next := publish("demo:second"); first == next || publish("demo:second") != next {
		t.Fatal("generation reuse ignored the pending resource identity")
	}
}
