package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPackDeleteMigrationIndexesOnlyAffectedRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "schema52.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if err := configure(db); err != nil {
		t.Fatal(err)
	}
	if err := ensureMigrationTable(db); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	end := slices.IndexFunc(migrations, func(m migration) bool { return m.version == 53 })
	if end < 0 {
		t.Fatal("migration 53 missing")
	}
	if err := applyMigrationBatch(db, migrations[:end]); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at)
		   VALUES('empty','Empty',1,1,1),('other','Other',1,1,1)`,
		`INSERT INTO pack_mods(id, pack_id, source, display_name, added_at, updated_at)
		   VALUES('other-mod','other','local','Mod',1,1)`,
		`WITH RECURSIVE n(i) AS(VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<30000)
		   INSERT INTO mod_content_runs(id,pack_id,mod_id,sha1,status,started_at)
		   SELECT 'run-'||i,'other','other-mod',printf('%040x',i),'failed',1 FROM n`,
		`WITH RECURSIVE n(i) AS(VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<30000)
		   INSERT INTO pack_versions(id,pack_id,version,channel,source,created_at,updated_at)
		   SELECT 'ver-'||i,'other','v'||i,'draft','manual',1,1 FROM n`,
		`INSERT INTO delivery_checks(id,pack_id,pack_version_id,kind,status,checked_at)
		   SELECT 'check-'||id,'other',id,'dependency','passed',1 FROM pack_versions WHERE pack_id='other'`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	oldPlan := packDeletePlan(t, db, "packs")
	for _, name := range []string{"mod_content_runs", "delivery_checks"} {
		if !strings.Contains(oldPlan, "SCAN "+name) {
			t.Fatalf("old plan did not reproduce scan %s:\n%s", name, oldPlan)
		}
	}
	old := medianPackDelete(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	newPlan := packDeletePlan(t, db, "packs") + packDeletePlan(t, db, "pack_versions")
	for _, index := range []string{"idx_mod_content_runs_pack", "idx_delivery_checks_pack_fk", "idx_delivery_checks_version_fk"} {
		if !strings.Contains(newPlan, "USING COVERING INDEX "+index) {
			t.Fatalf("missing %s:\n%s", index, newPlan)
		}
	}
	newTime := medianPackDelete(t, db)
	t.Logf("median empty pack delete, 15 rolled-back samples: schema52=%s schema53=%s", old, newTime)
	repo := NewRepository(db)
	if _, err := db.Exec(`INSERT INTO tasks(id,pack_id,kind,title,status,payload,created_at,updated_at)
	   VALUES('blocking','empty','build','Build','queued','{}',1,1)`); err != nil {
		t.Fatal(err)
	}
	remove := func() error {
		return repo.WithTx(ctx, func(tx *Repository) error { return tx.DeletePack(ctx, "empty") })
	}
	if err := remove(); !errors.Is(err, ErrPackHasActiveTasks) {
		t.Fatalf("active task deletion guard: %v", err)
	}
	if _, err := db.Exec(`UPDATE tasks SET status='canceled' WHERE id='blocking'`); err != nil {
		t.Fatal(err)
	}
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"mod_content_runs", "delivery_checks"} {
		var count int
		if err := db.QueryRow(`SELECT count(*) FROM ` + table + ` WHERE pack_id='other'`).Scan(&count); err != nil || count != 30000 {
			t.Fatalf("other pack %s count=%d: %v", table, count, err)
		}
	}
	if err := CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
}

func packDeletePlan(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	rows, err := db.Query(`EXPLAIN QUERY PLAN DELETE FROM ` + table + ` WHERE id='empty'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var a, b, c int
		var detail string
		if err := rows.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

func medianPackDelete(t *testing.T, db *sql.DB) time.Duration {
	t.Helper()
	ctx := context.Background()
	repo := NewRepository(db)
	rollback := errors.New("timing rollback")
	var samples []time.Duration
	for i := 0; i < 15; i++ {
		err := repo.WithTx(ctx, func(tx *Repository) error {
			start := time.Now()
			if err := tx.DeletePack(ctx, "empty"); err != nil {
				return err
			}
			samples = append(samples, time.Since(start))
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
	}
	slices.Sort(samples)
	return samples[len(samples)/2]
}
