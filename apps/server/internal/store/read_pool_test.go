package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadPoolSeesCommittedCatalogDuringWriteAndTxReadsOwnWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "WAL 测试 #.db")
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	repo := NewRepositoryWithReader(writer, reader)
	ctx := context.Background()
	if _, err := writer.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('p','Old',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	old := Catalog{Revision: 1, BuiltAt: 1, Items: []CatalogItem{{ID: "demo:old", Evidence: "model", Source: "demo", IconStatus: "missing"}}}
	if err := repo.ReplaceCatalog(ctx, "p", old, "seed"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PublishCatalogGeneration(ctx, "p", 1, old, "test", "seed"); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- repo.WithTx(ctx, func(tx *Repository) error {
			if _, err := tx.db.ExecContext(ctx, `UPDATE packs SET name='New' WHERE id='p'`); err != nil {
				return err
			}
			pack, err := tx.GetPack(ctx, "p")
			if err != nil {
				return err
			}
			if pack.Name != "New" {
				t.Error("transaction read escaped to committed reader")
			}
			if _, err := tx.db.ExecContext(ctx, `DELETE FROM pack_catalog_items WHERE pack_id='p'`); err != nil {
				return err
			}
			if _, err := tx.db.ExecContext(ctx, `INSERT INTO pack_catalog_items(pack_id,item_id,evidence,source,model_path,icon_status,icon_reason) VALUES('p','demo:new','model','demo','','missing','')`); err != nil {
				return err
			}
			close(entered)
			<-release
			return nil
		})
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("writer failed: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("writer never entered")
	}
	// Always release the writer if a read assertion fails; no sleeps or timing
	// assumptions are used to make the snapshot overlap the held transaction.
	func() {
		defer close(release)
		readCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		pack, err := repo.GetPack(readCtx, "p")
		if err != nil || pack.Name != "Old" {
			t.Fatalf("standalone read blocked or leaked writes: %#v %v", pack, err)
		}
		catalog, err := repo.ReadCatalog(readCtx, "p")
		if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ID != "demo:old" {
			t.Fatalf("catalog read blocked or partial: %#v %v", catalog.Items, err)
		}
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	pack, err := repo.GetPack(ctx, "p")
	if err != nil || pack.Name != "New" {
		t.Fatalf("reader missed committed write: %#v %v", pack, err)
	}
	catalog, err := repo.ReadCatalog(ctx, "p")
	if err != nil || len(catalog.Items) != 1 || catalog.Items[0].ID != "demo:new" {
		t.Fatalf("reader kept old snapshot: %#v %v", catalog.Items, err)
	}
	if _, err := reader.Exec(`UPDATE packs SET name='Rejected'`); err == nil {
		t.Fatal("read connection accepted a write")
	}
	if err := repo.WithReadTx(ctx, func(tx *Repository) error { _, err := tx.db.ExecContext(ctx, `DELETE FROM packs`); return err }); err == nil {
		t.Fatal("read snapshot accepted a write")
	}
}

func TestReadOnlyPoolDoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	reader, err := OpenReadOnly(path)
	if err == nil {
		reader.Close()
		t.Fatal("read pool created a database")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("missing database was created: %v", err)
	}
}
