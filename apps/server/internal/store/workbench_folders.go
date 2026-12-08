package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type WorkbenchFolderRecord struct {
	ID, PackID, Area, ParentID, Name, CategoryKey string
	CreatedAt, UpdatedAt                          int64
}

func (r *Repository) WorkbenchFolderOwner(ctx context.Context, id string) (string, error) {
	var packID string
	err := r.db.QueryRowContext(ctx, `SELECT pack_id FROM workbench_folders WHERE id=?`, id).Scan(&packID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return packID, err
}

// Restore uses parent-before-child records validated by service. The caller's
// transaction includes mod membership and the rest of the Git restore.
func (r *Repository) ReplaceWorkbenchFolders(ctx context.Context, packID string, folders []WorkbenchFolderRecord) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return ErrInvalidArgument
	}
	for _, f := range folders {
		if f.PackID != packID {
			return ErrInvalidArgument
		}
		owner, err := r.WorkbenchFolderOwner(ctx, f.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil && owner != packID {
			return ErrConflict
		}
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM workbench_folders WHERE pack_id=?`, packID); err != nil {
		return err
	}
	for _, f := range folders {
		// Replay case-distinct legacy folders exactly; API creates/renames use
		// the stricter NOCASE sibling check. FK/unique constraints still apply.
		if _, err := r.db.ExecContext(ctx, `INSERT INTO workbench_folders(id,pack_id,area,parent_id,name,category_key,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, f.ID, f.PackID, f.Area, nullString(f.ParentID), f.Name, f.CategoryKey, f.CreatedAt, f.UpdatedAt); err != nil {
			return err
		}
	}
	return nil
}

func scanWorkbenchFolder(row interface{ Scan(...any) error }) (WorkbenchFolderRecord, error) {
	var f WorkbenchFolderRecord
	err := row.Scan(&f.ID, &f.PackID, &f.Area, &f.ParentID, &f.Name, &f.CategoryKey, &f.CreatedAt, &f.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

const folderColumns = `id,pack_id,area,COALESCE(parent_id,''),name,category_key,created_at,updated_at`

func (r *Repository) GetWorkbenchFolder(ctx context.Context, packID, id string) (WorkbenchFolderRecord, error) {
	return scanWorkbenchFolder(r.db.QueryRowContext(ctx, `SELECT `+folderColumns+` FROM workbench_folders WHERE pack_id=? AND id=?`, packID, id))
}

func (r *Repository) ListWorkbenchFolders(ctx context.Context, packID, area string) ([]WorkbenchFolderRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+folderColumns+` FROM workbench_folders WHERE pack_id=? AND (?='' OR area=?) ORDER BY area,name COLLATE NOCASE,id`, packID, area, area)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkbenchFolderRecord{}
	for rows.Next() {
		f, err := scanWorkbenchFolder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// InsertWorkbenchFolder runs only in the caller's transaction, so parent and
// capacity checks cannot race another directory mutation.
func (r *Repository) InsertWorkbenchFolder(ctx context.Context, f WorkbenchFolderRecord) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return ErrInvalidArgument
	}
	if _, err := r.GetPack(ctx, f.PackID); err != nil {
		return err
	}
	if f.ParentID != "" {
		parent, err := r.GetWorkbenchFolder(ctx, f.PackID, f.ParentID)
		if err != nil {
			return err
		}
		if parent.Area != f.Area {
			return ErrNotFound
		}
		depth := 1
		for parent.ParentID != "" {
			depth++
			if depth >= 16 {
				return ErrInvalidArgument
			}
			parent, err = r.GetWorkbenchFolder(ctx, f.PackID, parent.ParentID)
			if err != nil {
				return err
			}
		}
	}
	var count int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM workbench_folders WHERE pack_id=?`, f.PackID).Scan(&count); err != nil {
		return err
	}
	if count >= 2000 {
		return ErrConflict
	}
	var duplicate int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM workbench_folders WHERE pack_id=? AND area=? AND COALESCE(parent_id,'')=? AND name=? COLLATE NOCASE`, f.PackID, f.Area, f.ParentID, f.Name).Scan(&duplicate); err != nil {
		return err
	}
	if duplicate > 0 {
		return ErrConflict
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO workbench_folders(id,pack_id,area,parent_id,name,category_key,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, f.ID, f.PackID, f.Area, nullString(f.ParentID), f.Name, f.CategoryKey, f.CreatedAt, f.UpdatedAt)
	return err
}

func (r *Repository) CreateWorkbenchFolder(ctx context.Context, f WorkbenchFolderRecord, requestID string) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.InsertWorkbenchFolder(ctx, f); err != nil {
			return err
		}
		return addP6Evidence(ctx, tx, f.PackID, requestID, f.UpdatedAt, "pack", "folder.create", "workbench_folder", f.ID, "folder.created", map[string]any{"label": f.Name, "area": f.Area, "parent_id": f.ParentID})
	})
}

func (r *Repository) RenameWorkbenchFolder(ctx context.Context, packID, id, name, requestID string, at int64) (WorkbenchFolderRecord, error) {
	var folder WorkbenchFolderRecord
	err := r.WithTx(ctx, func(tx *Repository) error {
		f, err := tx.GetWorkbenchFolder(ctx, packID, id)
		if err != nil {
			return err
		}
		var duplicate int
		if err := tx.db.QueryRowContext(ctx, `SELECT count(*) FROM workbench_folders WHERE pack_id=? AND area=? AND COALESCE(parent_id,'')=? AND name=? COLLATE NOCASE AND id<>?`, packID, f.Area, f.ParentID, name, id).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate > 0 {
			return ErrConflict
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE workbench_folders SET name=?,updated_at=? WHERE pack_id=? AND id=?`, name, at, packID, id); err != nil {
			return err
		}
		// The membership key is stable when a directory is renamed.
		f.Name, f.UpdatedAt = name, at
		folder = f
		return addP6Evidence(ctx, tx, packID, requestID, at, "pack", "folder.rename", "workbench_folder", id, "folder.renamed", map[string]any{"label": name})
	})
	return folder, err
}

// Empty means no child directory and no installed/disabled/pending mod member.
// This never deletes any mod, asset, content document, or physical file.
func (r *Repository) DeleteEmptyWorkbenchFolder(ctx context.Context, packID, id, requestID string, at int64) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		f, err := tx.GetWorkbenchFolder(ctx, packID, id)
		if err != nil {
			return err
		}
		var children, members int
		if err := tx.db.QueryRowContext(ctx, `SELECT count(*) FROM workbench_folders WHERE pack_id=? AND parent_id=?`, packID, id).Scan(&children); err != nil {
			return err
		}
		if f.Area == "mods" {
			if err := tx.db.QueryRowContext(ctx, `SELECT count(*) FROM pack_mods WHERE pack_id=? AND status<>'removed' AND origin<>'builtin' AND trim(category)=?`, packID, f.CategoryKey).Scan(&members); err != nil {
				return err
			}
		}
		if children > 0 || members > 0 {
			return ErrConflict
		}
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM workbench_folders WHERE pack_id=? AND id=?`, packID, id); err != nil {
			return err
		}
		return addP6Evidence(ctx, tx, packID, requestID, at, "pack", "folder.delete", "workbench_folder", id, "folder.deleted", map[string]any{"label": f.Name})
	})
}

// EnsureModFolder preserves compatibility with older category writers. It is
// called inside the same transaction as the mod update, never while listing.
func (r *Repository) EnsureModFolder(ctx context.Context, packID, key string, at int64) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	if _, ok := r.db.(*sql.Tx); !ok {
		return ErrInvalidArgument
	}
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM workbench_folders WHERE pack_id=? AND area='mods' AND category_key=?`, packID, key).Scan(&id)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if strings.HasPrefix(key, "wdir-") {
		return ErrNotFound
	}
	if len([]rune(key)) > 256 {
		return ErrInvalidArgument
	}
	return r.InsertWorkbenchFolder(ctx, WorkbenchFolderRecord{ID: NewScopedID("wdir", packID, key), PackID: packID, Area: "mods", Name: key, CategoryKey: key, CreatedAt: at, UpdatedAt: at})
}
