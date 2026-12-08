package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestModCatalogRefreshPollUsesDedicatedOutboxIndex(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "refresh.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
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
	var before []migration
	for _, m := range migrations {
		if m.version <= 56 {
			before = append(before, m)
		}
	}
	if err := applyMigrationBatch(db, before); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
WITH RECURSIVE numbers(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM numbers WHERE n<2000)
INSERT INTO outbox_events(id,aggregate_type,aggregate_id,event_type,payload,created_at,next_attempt_at)
SELECT 'audit-'||n,'pack','other','pack.updated','{}',n,n FROM numbers`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := CheckIntegrity(db); err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version=57").Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("selection refresh migration not applied: %d, %v", applied, err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM outbox_events").Scan(&count); err != nil || count != 2000 {
		t.Fatalf("migration did not preserve audit history: %d, %v", count, err)
	}
	targets, err := NewRepository(db).ListModCatalogRefreshes(ctx, 40)
	if err != nil || len(targets) != 0 {
		t.Fatalf("unrelated audit events appear pending: %v, %v", targets, err)
	}
	rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+listModCatalogRefreshesSQL, 40)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var details []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(details, "\n")
	t.Log(plan)
	if !strings.Contains(plan, "SCAN outbox_events USING INDEX idx_mod_catalog_refresh_pending") ||
		strings.Contains(plan, "SCAN p\n") {
		t.Fatalf("selection refresh looks through unrelated history: %s", plan)
	}
}
