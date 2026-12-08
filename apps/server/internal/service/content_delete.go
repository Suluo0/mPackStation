package service

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

// ContentDeleteResult distinguishes a durable deletion from later Git export.
type ContentDeleteResult struct {
	DeletedID     string `json:"deletedId"`
	ExportPending bool   `json:"exportPending"`
}

// DeleteContent preserves the complete latest/active snapshot before deletion.
func (a *API) DeleteContent(ctx context.Context, packID, documentID string, expected int, revisionID, requestID string) (ContentDeleteResult, error) {
	return a.deleteContentObject(ctx, packID, documentID, expected, revisionID, false, requestID)
}

// DeleteQuest requires both the original book ID and expected latest revision,
// so deleting/recreating a book cannot make an old confirmation claim a new one.
func (a *API) DeleteQuest(ctx context.Context, packID, bookID string, expected int, revisionID, requestID string) (ContentDeleteResult, error) {
	return a.deleteContentObject(ctx, packID, bookID, expected, revisionID, true, requestID)
}

func (a *API) deleteContentObject(ctx context.Context, packID, id string, expected int, revisionID string, quest bool, requestID string) (ContentDeleteResult, error) {
	var out ContentDeleteResult
	if err := a.ready(); err != nil {
		return out, err
	}
	if expected < 1 || !vcsSimpleID(id) || !vcsSimpleID(revisionID) {
		return out, ErrInvalidArgument
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return out, err
	}
	boundDir := ""
	if strings.TrimSpace(pack.InstanceDir) != "" {
		dir, err := a.vcsInstanceDir(ctx, packID)
		if err != nil {
			return out, err
		}
		if dir != filepath.Clean(strings.TrimSpace(pack.InstanceDir)) {
			return out, deleteContentStale(nil)
		}
		unlock := vcsLockDirectory(dir)
		defer unlock()
		boundDir = dir
	}
	path := "content/" + id + ".json"
	if quest {
		book, err := a.GetQuest(ctx, packID)
		if err != nil {
			return out, err
		}
		if book.ID != id || book.Revision.Revision != expected || book.Revision.ID != revisionID {
			return out, deleteContentStale(nil)
		}
		path = "quests/book.json"
	} else {
		_, rev, err := a.GetContent(ctx, packID, id)
		if err != nil {
			return out, err
		}
		if rev.Revision != expected || rev.ID != revisionID {
			return out, deleteContentStale(nil)
		}
	}
	files, err := a.collectVCSFiles(ctx, pack)
	if err != nil {
		return out, err
	}
	body, exists := files[path]
	if !exists {
		return out, deleteContentStale(nil)
	}
	if a.dataDir == "" {
		return out, ErrUnavailable
	}
	backup, err := blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), body)
	if err != nil {
		return out, &DomainError{Status: 409, Code: "content_backup_failed", Message: "保存删除前快照失败，内容未删除", Wrapped: err}
	}
	externalBackup := ""
	if boundDir != "" {
		disk, exists, readErr := blobstore.ReadSnapshot(ctx, boundDir, path)
		if readErr != nil {
			return out, &DomainError{Status: 409, Code: "content_backup_failed", Message: "保存删除前文件失败，内容未删除", Wrapped: readErr}
		}
		if exists {
			externalBackup, err = blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), disk)
			if err != nil {
				return out, &DomainError{Status: 409, Code: "content_backup_failed", Message: "保存删除前文件失败，内容未删除", Wrapped: err}
			}
		}
	}
	err = a.repo.WithTx(ctx, func(repo *store.Repository) error {
		tx := *a
		tx.repo = repo
		currentPack, err := repo.GetPack(ctx, packID)
		if err != nil {
			return err
		}
		if currentPack.InstanceDir != pack.InstanceDir {
			return store.ErrConflict
		}
		current, err := tx.collectVCSFiles(ctx, currentPack)
		if err != nil {
			return err
		}
		if !bytes.Equal(body, current[path]) {
			return store.ErrConflict
		}
		if quest {
			return repo.DeleteQuestBook(ctx, packID, id, expected, backup, externalBackup, requestID, a.now().UnixMilli())
		}
		return repo.DeleteContentDocument(ctx, packID, id, expected, backup, externalBackup, requestID, a.now().UnixMilli())
	})
	if errors.Is(err, store.ErrConflict) {
		return out, deleteContentStale(err)
	}
	if err != nil {
		return out, err
	}
	return ContentDeleteResult{DeletedID: id, ExportPending: true}, nil
}

func deleteContentStale(err error) error {
	return &DomainError{Status: 409, Code: "content_delete_stale", Message: "内容已经变化，请重新查看后再删除", Wrapped: err}
}
