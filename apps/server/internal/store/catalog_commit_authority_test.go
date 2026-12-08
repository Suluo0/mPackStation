package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestCatalogTaskAuthorityFencesBuildStateAgainstStaleLease(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "catalog-authority.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	leaseExpiry := time.Now().Add(time.Minute).UnixMilli()
	if _, err := db.Exec(`INSERT INTO tasks(id,pack_id,kind,title,status,lease_owner,lease_epoch,lease_expires_at,lease_sequence,created_at,updated_at) VALUES('task','p','catalog_init','Catalog','running','worker',7,?,7,?,?)`, leaseExpiry, time.Now().UnixMilli(), time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	authority := TaskCatalogPublication("p", 1, "task", "worker", 7)
	if err = repo.SetCatalogBuildStateForExecution(ctx, "p", 1, "running", "", authority); err != nil {
		t.Fatal(err)
	}
	if err = repo.SetCatalogBuildStateForExecution(ctx, "p", 1, "failed", "failed", TaskCatalogPublication("p", 1, "task", "old-worker", 7)); !errors.Is(err, ErrCatalogPublicationLeaseLost) {
		t.Fatalf("wrong owner accepted: %v", err)
	}
	if _, err = db.Exec(`UPDATE tasks SET status='failed',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL WHERE id='task'`); err != nil {
		t.Fatal(err)
	}
	if err = repo.SetCatalogBuildStateForExecution(ctx, "p", 1, "failed", "stale", authority); !errors.Is(err, ErrCatalogPublicationLeaseLost) {
		t.Fatalf("stale epoch accepted: %v", err)
	}
	var status, message string
	if err = db.QueryRow(`SELECT build_status,last_error FROM pack_catalog_state WHERE pack_id='p'`).Scan(&status, &message); err != nil {
		t.Fatal(err)
	}
	if status != "running" || message != "" {
		t.Fatalf("stale failure overwrote build state: %s %q", status, message)
	}
}

func TestCatalogPublicationRejectsLeaseLostBeforePointerSwitch(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "catalog-publication-fence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Pack',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	var revision int64
	if err = db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if err = repo.PublishCatalogGeneration(ctx, "p", 1, Catalog{Revision: revision, BuiltAt: 1}, "resolver", "initial"); err != nil {
		t.Fatal(err)
	}
	var previous string
	if err = db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='p'`).Scan(&previous); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	if _, err = db.Exec(`INSERT INTO tasks(id,pack_id,kind,title,status,lease_owner,lease_epoch,lease_expires_at,lease_sequence,created_at,updated_at) VALUES('task','p','catalog_init','Catalog','running','worker',1,?,1,?,?)`, now+60_000, now, now); err != nil {
		t.Fatal(err)
	}
	trigger := `CREATE TRIGGER lose_catalog_lease AFTER INSERT ON catalog_entries
 WHEN NEW.generation_id<>` + quoteCatalogTest(previous) + `
 BEGIN UPDATE tasks SET status='failed',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL WHERE id='task'; END`
	if _, err = db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	authority := TaskCatalogPublication("p", 1, "task", "worker", 1)
	err = repo.PublishCatalogGenerationWithAuthority(ctx, "p", 1, Catalog{Revision: revision, BuiltAt: 2, Items: []CatalogItem{{ID: "demo:item"}}}, "resolver", "stale", authority)
	if !errors.Is(err, ErrCatalogPublicationLeaseLost) {
		t.Fatalf("stale task publication accepted: %v", err)
	}
	var current string
	if err = db.QueryRow(`SELECT current_generation_id FROM packs WHERE id='p'`).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != previous {
		t.Fatalf("stale task switched the generation pointer: got %s want %s", current, previous)
	}
}
