package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestVCSResolutionJournalScopeBacklogAndRollback(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "resolution.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewRepository(db)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('pack','pack',1,1,1),('other','other',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	record := func(i int, key string) VCSResolution {
		return VCSResolution{Format: 1, Token: fmt.Sprintf("token-%d", i), InstanceKey: key, Targets: map[string]string{fmt.Sprintf("content/%d.json", i): ""}, Backups: map[string]map[string]string{}}
	}
	if err := r.RecordVCSResolution(ctx, "pack", record(0, "key"), "outside", 1); err == nil {
		t.Fatal("approval outside transaction accepted")
	}
	err = r.WithTx(ctx, func(tx *Repository) error {
		for i := 0; i < 101; i++ {
			if err := tx.RecordVCSResolution(ctx, "pack", record(i, "key"), "approval", int64(i+1)); err != nil {
				return err
			}
		}
		if err := tx.RecordVCSResolution(ctx, "pack", record(102, "other-key"), "other-instance", 103); err != nil {
			return err
		}
		return tx.RecordVCSResolution(ctx, "other", record(103, "key"), "other-pack", 104)
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := r.PendingVCSResolutions(ctx, "pack", "key")
	if err != nil || len(pending) != 101 {
		t.Fatal("backlog inaccessible or scope leaked", len(pending), err)
	}
	if err := r.FinishVCSResolution(ctx, "pack", pending[0].Token, true, "finish", 200); err != nil {
		t.Fatal(err)
	}
	if err := r.FinishVCSResolution(ctx, "pack", pending[1].Token, false, "supersede", 201); err != nil {
		t.Fatal(err)
	}
	pending, err = r.PendingVCSResolutions(ctx, "pack", "key")
	if err != nil || len(pending) != 99 {
		t.Fatal("terminal records still pending", len(pending), err)
	}
	abort := errors.New("abort")
	err = r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.RecordVCSResolution(ctx, "pack", record(105, "key"), "rollback", 205); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	pending, err = r.PendingVCSResolutions(ctx, "pack", "key")
	if err != nil || len(pending) != 99 {
		t.Fatal("rollback leaked approval", len(pending), err)
	}
}
