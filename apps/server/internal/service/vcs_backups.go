package service

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

// VCSBackup is a pack-owned receipt, not a raw content address or absolute path.
type VCSBackup struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Label     string `json:"label"`
	Side      string `json:"side"`
	Origin    string `json:"origin"`
	CreatedAt string `json:"createdAt"`
}

// VCSBackupPage retains pagination even when multiple receipts share exact bytes.
type VCSBackupPage struct {
	Items      []VCSBackup `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

type backupCursor struct {
	At int64  `json:"at"`
	ID string `json:"id"`
}

func backupDTO(v store.VCSBackupRecord) VCSBackup {
	label := v.Label
	if label == "" {
		label = v.Path
	}
	return VCSBackup{ID: base64.RawURLEncoding.EncodeToString([]byte(v.ID)), Path: v.Path, Label: label, Side: v.Side, Origin: v.Origin, CreatedAt: iso(v.CreatedAt)}
}

// ListVCSBackups reads only committed receipts in this pack, including old formats.
func (a *API) ListVCSBackups(ctx context.Context, packID, query, cursor string, limit int) (VCSBackupPage, error) {
	out := VCSBackupPage{Items: []VCSBackup{}}
	if err := a.ready(); err != nil {
		return out, err
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		return out, err
	}
	if limit == 0 {
		limit = 30
	}
	if limit < 1 || limit > 100 || len(query) > 256 || len(cursor) > 4096 {
		return out, ErrInvalidArgument
	}
	var before backupCursor
	if cursor != "" {
		body, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(body, &before) != nil || before.At < 0 || before.ID == "" {
			return out, ErrInvalidArgument
		}
	}
	rows, err := a.repo.ListVCSBackups(ctx, packID, strings.TrimSpace(query), before.At, before.ID, limit+1)
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		body, _ := json.Marshal(backupCursor{At: last.CreatedAt, ID: last.ID})
		next := base64.RawURLEncoding.EncodeToString(body)
		out.NextCursor = &next
	}
	for _, v := range rows {
		out.Items = append(out.Items, backupDTO(v))
	}
	return out, nil
}

func (a *API) readVCSBackup(ctx context.Context, packID, id string) (store.VCSBackupRecord, []byte, error) {
	if len(id) > 4096 {
		return store.VCSBackupRecord{}, nil, ErrInvalidArgument
	}
	raw, err := base64.RawURLEncoding.DecodeString(id)
	var tuple []string
	if err != nil || json.Unmarshal(raw, &tuple) != nil || len(tuple) != 3 {
		return store.VCSBackupRecord{}, nil, ErrInvalidArgument
	}
	v, err := a.repo.GetVCSBackup(ctx, packID, string(raw))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			err = NotFoundError("vcs_backup_not_found", "这个整合包没有该备份")
		}
		return v, nil, err
	}
	digest, err := hex.DecodeString(v.Hash)
	if err != nil || len(digest) != 32 || a.dataDir == "" {
		return v, nil, vcsRestoreError("vcs_backup_unavailable", "备份记录不可用，未恢复内容", err)
	}
	body, exists, err := blobstore.ReadSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), v.Hash+".bin")
	if err != nil || !exists || vcsBodyHash(body) != v.Hash {
		return v, nil, vcsRestoreError("vcs_backup_unavailable", "备份文件不可读取或已损坏，未恢复内容", err)
	}
	return v, body, nil
}

// GetVCSBackupBody downloads validated exact bytes without accepting caller hashes.
func (a *API) GetVCSBackupBody(ctx context.Context, packID, id string) ([]byte, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	_, body, err := a.readVCSBackup(ctx, packID, id)
	return body, err
}

// VCSBackupPreview compares a chosen latest/applied snapshot with current drafts.
type VCSBackupPreview struct {
	Backup          VCSBackup      `json:"backup"`
	File            VCSRestoreFile `json:"file"`
	Revision        string         `json:"revision"`
	ActiveAvailable bool           `json:"activeAvailable"`
	CurrentHash     string         `json:"currentHash"`
	Raw             string         `json:"raw"`
}

// VCSBackupRestoreInput pins the preview, including binding and physical revision IDs.
type VCSBackupRestoreInput struct {
	Revision    string `json:"revision"`
	CurrentHash string `json:"currentHash"`
}

// VCSBackupRestoreResult acknowledges a new draft; ordinary status exports later.
type VCSBackupRestoreResult struct {
	RestoredPath  string `json:"restoredPath"`
	ExportPending bool   `json:"exportPending"`
}

func backupCurrentHash(pack store.PackRecord, path string, body []byte) string {
	witness, _ := json.Marshal(struct {
		Binding, Path string
		Body          []byte
	}{pack.InstanceDir, path, body})
	return vcsBodyHash(witness)
}

func (a *API) prepareBackupPreview(ctx context.Context, packID string, v store.VCSBackupRecord, body []byte, revision string) (VCSBackupPreview, vcsRestoreObject, store.PackRecord, []byte, error) {
	out := VCSBackupPreview{Backup: backupDTO(v), Revision: revision}
	empty := vcsRestoreObject{}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return out, empty, pack, nil, err
	}
	if revision != "latest" && revision != "applied" {
		return out, empty, pack, nil, ErrInvalidArgument
	}
	if len(body) > 8<<20 {
		return out, empty, pack, nil, vcsRestoreError("vcs_backup_preview_limit", "备份超过预览大小限制，可下载原始文件", nil)
	}
	out.Raw = string(body)
	selected := body
	if strings.HasPrefix(v.Path, "content/") {
		var s VCSContentFile
		if json.Unmarshal(body, &s) == nil && s.ActiveRevision != nil {
			out.ActiveAvailable = true
			if revision == "applied" {
				s.Revision = *s.ActiveRevision
				selected, _ = json.Marshal(s)
			}
		}
	} else if v.Path == "quests/book.json" {
		var s VCSQuestFile
		if json.Unmarshal(body, &s) == nil && s.ActiveRevision != nil {
			out.ActiveAvailable = true
			if revision == "applied" {
				s.Book.Revision = *s.ActiveRevision
				selected, _ = json.Marshal(s)
			}
		}
	}
	out.File, empty, err = a.previewVCSSnapshot(ctx, packID, v.Path, selected)
	if err != nil {
		return out, empty, pack, nil, err
	}
	if revision == "applied" && !out.ActiveAvailable {
		out.File.Supported = false
		out.File.Reason = "这份备份没有已应用修订"
	}
	if s := empty.quest; s != nil && out.File.Supported {
		issues, err := a.validateQuest(ctx, packID, s.Book.Revision.Draft)
		if err != nil {
			return out, empty, pack, nil, err
		}
		for _, issue := range issues {
			if issue.Severity == "error" {
				out.File.Supported = false
				out.File.Reason = "备份中的任务书未通过校验，可下载后修正"
				break
			}
		}
	}
	files, err := a.collectVCSFiles(ctx, pack)
	if err != nil {
		return out, empty, pack, nil, err
	}
	current := files[v.Path]
	out.CurrentHash = backupCurrentHash(pack, v.Path, current)
	return out, empty, pack, current, nil
}

// PreviewVCSBackup does not write files/audit/Git; DB reads share one snapshot.
func (a *API) PreviewVCSBackup(ctx context.Context, packID, id, revision string) (VCSBackupPreview, error) {
	var out VCSBackupPreview
	if err := a.ready(); err != nil {
		return out, err
	}
	v, body, err := a.readVCSBackup(ctx, packID, id)
	if err != nil {
		return out, err
	}
	err = a.repo.WithTx(ctx, func(repo *store.Repository) error {
		tx := *a
		tx.repo = repo
		var err error
		out, _, _, _, err = tx.prepareBackupPreview(ctx, packID, v, body, revision)
		return err
	})
	return out, err
}

// RestoreVCSBackup adds a new draft without needing a Git repository or resetting
// refs/index. Existing workspace bytes are also backed up for explicit undo.
func (a *API) RestoreVCSBackup(ctx context.Context, packID, id string, in VCSBackupRestoreInput, requestID string) (VCSBackupRestoreResult, error) {
	out := VCSBackupRestoreResult{ExportPending: true}
	if err := a.ready(); err != nil {
		return out, err
	}
	if len(in.CurrentHash) != 64 {
		return out, ErrInvalidArgument
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return out, err
	}
	lockKey := "backup:" + packID
	if strings.TrimSpace(pack.InstanceDir) != "" {
		lockKey, err = a.vcsInstanceDir(ctx, packID)
		if err != nil {
			return out, err
		}
		if lockKey != filepath.Clean(strings.TrimSpace(pack.InstanceDir)) {
			return out, vcsRestoreError("vcs_backup_stale", "绑定目录已变化，请重新预览", nil)
		}
	}
	unlock := vcsLockDirectory(lockKey)
	defer unlock()
	v, body, err := a.readVCSBackup(ctx, packID, id)
	if err != nil {
		return out, err
	}
	var preview VCSBackupPreview
	var current []byte
	err = a.repo.WithTx(ctx, func(repo *store.Repository) error {
		tx := *a
		tx.repo = repo
		var err error
		preview, _, _, current, err = tx.prepareBackupPreview(ctx, packID, v, body, in.Revision)
		return err
	})
	if err != nil {
		return out, err
	}
	if !preview.File.Supported {
		return out, &DomainError{Status: 400, Code: "vcs_backup_unsupported", Message: preview.File.Reason}
	}
	if preview.CurrentHash != in.CurrentHash {
		return out, vcsRestoreError("vcs_backup_stale", "预览后内容已变化，请重新预览", nil)
	}
	var manifest *vcsManifestPlan
	if v.Path == packLogFile {
		_, object, err := a.previewVCSManifest(ctx, packID, body)
		if err != nil {
			return out, err
		}
		manifest = object.manifest
		if manifest == nil {
			return out, ErrInvalidArgument
		}
		if err := a.prepareVCSManifest(ctx, manifest); err != nil {
			return out, err
		}
	}
	previousBackup := ""
	if current != nil {
		previousBackup, err = blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), current)
		if err != nil {
			return out, vcsRestoreError("vcs_backup_failed", "保存恢复前内容失败，未恢复草稿", err)
		}
	}
	err = a.repo.WithTx(ctx, func(repo *store.Repository) error {
		tx := *a
		tx.repo = repo
		fresh, object, bound, _, err := tx.prepareBackupPreview(ctx, packID, v, body, in.Revision)
		if err != nil {
			return err
		}
		if bound.InstanceDir != pack.InstanceDir || fresh.CurrentHash != in.CurrentHash || !fresh.File.Supported {
			return store.ErrConflict
		}
		if s := object.content; s != nil {
			d := s.Document
			now := a.now().UnixMilli()
			rev := store.ContentRevisionRecord{ID: newID("content-revision"), Payload: string(s.Revision.Payload), CreatedAt: now}
			if fresh.File.Recreate {
				err = repo.RecreateVCSContent(ctx, store.ContentDocumentRecord{ID: d.ID, PackID: packID, Kind: d.Kind, Slug: d.Slug, Title: d.Title, CreatedAt: now, UpdatedAt: now}, rev, requestID)
			} else {
				err = repo.RestoreBackupContentDraft(ctx, packID, d.ID, d.Kind, d.Slug, d.Title, fresh.File.CurrentRevision, rev, requestID)
			}
			if err != nil {
				return err
			}
		} else if s := object.quest; s != nil {
			if fresh.File.Recreate {
				if err := repo.RecreateVCSQuestHeader(ctx, packID, s.Book.ID, a.now().UnixMilli()); err != nil {
					return err
				}
			}
			if _, _, err := tx.SaveQuestDraft(ctx, packID, s.Book.Revision.Draft, fresh.File.CurrentRevision, requestID); err != nil {
				return err
			}
		} else if manifest != nil {
			if err := tx.applyVCSManifest(ctx, manifest, bound, requestID); err != nil {
				return err
			}
		} else {
			return ErrInvalidArgument
		}
		return repo.RecordVCSBackupRestore(ctx, packID, v.ID, v.Path, fresh.File.Label, previousBackup, requestID, a.now().UnixMilli())
	})
	if errors.Is(err, store.ErrConflict) || errors.Is(err, ErrRevisionConflict) {
		return out, vcsRestoreError("vcs_backup_stale", "预览后内容已变化，请重新预览", err)
	}
	if err != nil {
		return out, err
	}
	out.RestoredPath = v.Path
	return out, nil
}
