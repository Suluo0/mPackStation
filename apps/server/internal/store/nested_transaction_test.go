package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestNestedTransactionSavepointAndOuterRollback(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "nested.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewRepository(db)
	ctx := context.Background()
	failure := errors.New("abort nested operation")
	err = r.WithTx(ctx, func(outer *Repository) error {
		err := outer.WithTx(ctx, func(inner *Repository) error {
			if _, err := inner.db.ExecContext(ctx, `INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('discard','discard',1,1,1)`); err != nil {
				return err
			}
			return failure
		})
		if !errors.Is(err, failure) {
			return errors.New("nested failure lost")
		}
		_, err = outer.db.ExecContext(ctx, `INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('keep','keep',1,1,1)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.GetPack(ctx, "discard"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("caught nested failure leaked row: %v", err)
	}
	if _, err := r.GetPack(ctx, "keep"); err != nil {
		t.Fatal(err)
	}
	err = r.WithTx(ctx, func(outer *Repository) error {
		if err := outer.WithTx(ctx, func(inner *Repository) error {
			_, err := inner.db.ExecContext(ctx, `INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('outer-discard','outer-discard',1,1,1)`)
			return err
		}); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := r.GetPack(ctx, "outer-discard"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nested success escaped outer rollback: %v", err)
	}
}
