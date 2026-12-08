package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestVCSBackupReceiptPaginationScopeAndRollback(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "backups.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r, ctx := NewRepository(db), context.Background()
	if _, err := db.Exec(`INSERT INTO packs(id,name,created_at,updated_at,last_edited_at) VALUES('pack','pack',1,1,1),('other','other',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	err = r.WithTx(ctx, func(tx *Repository) error {
		for i := 0; i < 61; i++ {
			p := fmt.Sprintf("content/%d.json", i)
			if err := tx.RecordVCSResolution(ctx, "pack", VCSResolution{Format: 1, Token: fmt.Sprintf("t%d", i), InstanceKey: "key", Targets: map[string]string{p: "hash"}, Backups: map[string]map[string]string{p: {"workspace": "same-hash", "external": "same-hash", "label": "中文配方"}}}, "receipt", 10); err != nil {
				return err
			}
		}
		return tx.RecordVCSResolution(ctx, "other", VCSResolution{Format: 1, Token: "other", InstanceKey: "key", Targets: map[string]string{"pack-log.json": "hash"}, Backups: map[string]map[string]string{"pack-log.json": {"workspace": "same-hash"}}}, "other", 11)
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var at int64
	id := ""
	for {
		rows, err := r.ListVCSBackups(ctx, "pack", "中文配方", at, id, 13)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			break
		}
		for _, v := range rows {
			if seen[v.ID] {
				t.Fatal("pagination repeated", v)
			}
			seen[v.ID] = true
		}
		last := rows[len(rows)-1]
		at, id = last.CreatedAt, last.ID
	}
	if len(seen) != 122 {
		t.Fatal("same-byte sides lost or pagination truncated", len(seen))
	}
	if _, err := r.GetVCSBackup(ctx, "other", id); err != ErrNotFound {
		t.Fatal("cross-pack receipt", err)
	}
	if err := r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.RecordVCSBackupRestore(ctx, "pack", "source", "content/rollback.json", "rollback", "hash", "rollback", 20); err != nil {
			return err
		}
		return ErrConflict
	}); err != ErrConflict {
		t.Fatal(err)
	}
	if rows, err := r.ListVCSBackups(ctx, "pack", "rollback", 0, "", 30); err != nil || len(rows) != 0 {
		t.Fatal("rolled-back receipt exposed", rows, err)
	}
}
