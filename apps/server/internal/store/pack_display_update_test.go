package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestUpdatePackDisplayPreservesCatalogRevision(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "display.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, id := range []string{"p", "other"} {
		if _, err := db.Exec(`INSERT INTO packs(id,name,mc_version,loader,loader_version,status,created_at,updated_at,last_edited_at) VALUES(?,?, '1.21.1','neoforge','21.1.247','active',1,1,1)`, id, id); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	ctx := context.Background()
	p, err := repo.GetPack(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	revision := func() int64 {
		t.Helper()
		var rev int64
		if err := db.QueryRow(`SELECT source_revision FROM pack_catalog_state WHERE pack_id='p'`).Scan(&rev); err != nil {
			t.Fatal(err)
		}
		return rev
	}
	before := revision()
	p.Name, p.Description, p.IconPath, p.UpdatedAt, p.LastEditedAt = "Renamed", "new description", "new.png", 2, 2
	if err := repo.UpdatePack(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := revision(); got != before {
		t.Fatalf("display edit invalidated catalog: %d -> %d", before, got)
	}
	if err := repo.UpdatePack(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := revision(); got != before {
		t.Fatalf("unchanged save invalidated catalog: %d -> %d", before, got)
	}
	p.LoaderVersion = "21.1.248"
	if err := repo.UpdatePack(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := revision(); got != before+1 {
		t.Fatalf("version edit revision = %d, want %d", got, before+1)
	}
	p.Name, p.LoaderVersion = "other", "21.1.249"
	if err := repo.UpdatePack(ctx, p); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate name = %v", err)
	}
	actual, err := repo.GetPack(ctx, "p")
	if err != nil || actual.Name != "Renamed" || actual.LoaderVersion != "21.1.248" || revision() != before+1 {
		t.Fatalf("failed update not atomic: %+v, %v", actual, err)
	}
	p.ID = "missing"
	if err := repo.UpdatePack(ctx, p); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing pack = %v", err)
	}
}
