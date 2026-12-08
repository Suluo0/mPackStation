package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

// VCSConflict displays both exact snapshots and witnesses for an explicit decision.
type VCSConflict struct {
	Path          string `json:"path"`
	Label         string `json:"label"`
	Kind          string `json:"kind"`
	DiskHash      string `json:"diskHash"`
	WorkspaceHash string `json:"workspaceHash"`
	DiskExists    bool   `json:"diskExists"`
	CanImport     bool   `json:"canImport"`
	Reason        string `json:"reason"`
	Workspace     string `json:"workspace"`
	External      string `json:"external"`
}

// VCSConflictPreview is read-only; status synchronization performs recovery.
type VCSConflictPreview struct {
	Files []VCSConflict `json:"files"`
}

// VCSConflictDecision approves only the snapshots seen in a conflict preview.
type VCSConflictDecision struct {
	Path          string `json:"path"`
	Choice        string `json:"choice"`
	DiskHash      string `json:"diskHash"`
	WorkspaceHash string `json:"workspaceHash"`
}

// VCSConflictInput contains only the files explicitly decided by the user.
type VCSConflictInput struct {
	Decisions []VCSConflictDecision `json:"decisions"`
}

// VCSConflictResult confirms database approval; file export follows separately.
type VCSConflictResult struct {
	ResolvedPaths []string `json:"resolvedPaths"`
	ImportedPaths []string `json:"importedPaths"`
	ExportPending bool     `json:"exportPending"`
	Warning       string   `json:"warning"`
}

func vcsBodyHash(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

// PreviewVCSConflicts does not materialize files, recover approvals or change Git.
func (a *API) PreviewVCSConflicts(ctx context.Context, packID string) (VCSConflictPreview, error) {
	out := VCSConflictPreview{Files: []VCSConflict{}}
	if err := a.ready(); err != nil {
		return out, err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return out, err
	}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	_, out, _, err = a.loadVCSConflicts(ctx, packID, dir)
	return out, err
}

func (a *API) loadVCSConflicts(ctx context.Context, packID, dir string) ([]blobstore.SnapshotConflict, VCSConflictPreview, map[string]vcsRestoreObject, error) {
	out := VCSConflictPreview{Files: []VCSConflict{}}
	objects := map[string]vcsRestoreObject{}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return nil, out, nil, err
	}
	files, err := a.collectVCSFiles(ctx, pack)
	if err != nil {
		return nil, out, nil, err
	}
	if a.dataDir == "" {
		return nil, out, nil, ErrUnavailable
	}
	conflicts, err := blobstore.InspectManagedSnapshotConflicts(ctx, dir, filepath.Join(a.dataDir, "vcs-export"), vcsSnapshotKey(packID, dir), files)
	if err != nil {
		return nil, out, nil, vcsRestoreError("vcs_conflicts_unavailable", "读取文件冲突失败，已保留现有文件", err)
	}
	budget := 32 << 20
	for _, c := range conflicts {
		budget -= len(c.Disk) + len(c.Workspace)
		if len(out.Files) >= 1000 || budget < 0 {
			return nil, out, nil, vcsRestoreError("vcs_conflicts_unavailable", "冲突内容超过预览限制，请分批处理", nil)
		}
		f := VCSConflict{Path: c.Path, Label: c.Path, Kind: "file", DiskHash: c.DiskHash, WorkspaceHash: c.WorkspaceHash, DiskExists: c.DiskExists, Workspace: string(c.Workspace), External: string(c.Disk), Reason: "此文件暂不支持导入工作台"}
		object, label, kind, reason, err := a.vcsExternalObject(ctx, packID, c.Path, c.Disk, c.DiskExists)
		if err != nil {
			return nil, out, nil, err
		}
		f.Label, f.Kind, f.Reason = label, kind, reason
		f.CanImport = reason == ""
		if f.CanImport {
			objects[c.Path] = object
		}
		out.Files = append(out.Files, f)
	}
	return conflicts, out, objects, nil
}

func (a *API) vcsExternalObject(ctx context.Context, packID, path string, body []byte, exists bool) (vcsRestoreObject, string, string, string, error) {
	empty := vcsRestoreObject{}
	if !exists {
		return empty, path, "file", "外部文件已删除，可选择用工作台内容重新生成", nil
	}
	if path == packLogFile {
		return empty, "整合包与模组依赖清单", "manifest", "暂不能导入模组依赖清单", nil
	}
	if path == "quests/book.json" {
		var snapshot VCSQuestFile
		if len(body) > 8<<20 || json.Unmarshal(body, &snapshot) != nil || snapshot.Format != 1 || snapshot.Book.PackID != packID || snapshot.Book.Revision.QuestBookID != snapshot.Book.ID {
			return empty, "任务书", "quest", "任务书快照格式或归属不匹配", nil
		}
		current, err := a.GetQuest(ctx, packID)
		if err != nil {
			var de *DomainError
			if errors.As(err, &de) && de.Code == "quest_book_not_found" {
				return empty, "任务书", "quest", "工作台已删除任务书，可确认删除文件，或从提交历史恢复", nil
			}
			return empty, path, "quest", "", err
		}
		if current.ID != snapshot.Book.ID {
			return empty, "任务书", "quest", "任务书身份已改变", nil
		}
		issues, err := a.validateQuest(ctx, packID, snapshot.Book.Revision.Draft)
		if err != nil {
			return empty, path, "quest", "", err
		}
		for _, issue := range issues {
			if issue.Severity == "error" {
				return empty, "任务书", "quest", "任务书内容无效，请先修正外部文件", nil
			}
		}
		return vcsRestoreObject{quest: &snapshot}, "任务书", "quest", "", nil
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, "content/"), ".json")
	if !strings.HasPrefix(path, "content/") || !strings.HasSuffix(path, ".json") || !vcsSimpleID(id) {
		return empty, path, "file", "此文件暂不支持导入工作台", nil
	}
	var snapshot VCSContentFile
	if len(body) > 1<<20 || json.Unmarshal(body, &snapshot) != nil || snapshot.Format != 1 || snapshot.Document.PackID != packID || snapshot.Document.ID != id || snapshot.Revision.DocumentID != id || !validContentKind(snapshot.Document.Kind) || strings.TrimSpace(snapshot.Document.Title) == "" || len(snapshot.Document.Title) > 256 {
		return empty, path, "content", "文档快照不完整或归属不匹配，旧元数据文件不能恢复正文", nil
	}
	payload, err := canonicalContentPayload(snapshot.Document.Kind, snapshot.Revision.Payload)
	if err != nil {
		return empty, snapshot.Document.Title, snapshot.Document.Kind, "文档正文格式无效", nil
	}
	current, _, err := a.GetContent(ctx, packID, id)
	if err != nil {
		if IsNotFound(err) {
			return empty, snapshot.Document.Title, snapshot.Document.Kind, "工作台已删除文档，可确认删除文件，或从提交历史恢复", nil
		}
		return empty, path, "content", "", err
	}
	if current.Kind != snapshot.Document.Kind || current.Slug != snapshot.Document.Slug {
		return empty, path, "content", "文档身份已改变", nil
	}
	snapshot.Revision.Payload = payload
	return vcsRestoreObject{content: &snapshot}, snapshot.Document.Title, snapshot.Document.Kind, "", nil
}

// ResolveVCSConflicts preserves both sides before atomically approving choices
// and importing external drafts. A persisted approval survives process exit.
func (a *API) ResolveVCSConflicts(ctx context.Context, packID string, in VCSConflictInput, requestID string) (VCSConflictResult, error) {
	out := VCSConflictResult{ResolvedPaths: []string{}, ImportedPaths: []string{}, ExportPending: true}
	if err := a.ready(); err != nil {
		return out, err
	}
	if len(in.Decisions) == 0 || len(in.Decisions) > 1000 {
		return out, &DomainError{Status: 400, Code: "vcs_decisions_required", Message: "请选择每个文件的处理方式"}
	}
	boundPack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return out, err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return out, err
	}
	if bound := strings.TrimSpace(boundPack.InstanceDir); bound != "" && filepath.Clean(bound) != dir {
		return out, vcsRestoreError("vcs_resolution_stale", "整合包绑定目录已经变化，请重新检查冲突", nil)
	}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	conflicts, preview, objects, err := a.loadVCSConflicts(ctx, packID, dir)
	if err != nil {
		return out, err
	}
	pending, err := a.repo.PendingVCSResolutions(ctx, packID, vcsSnapshotKey(packID, dir))
	if err != nil {
		return out, err
	}
	for _, record := range pending {
		for _, decision := range in.Decisions {
			if _, exists := record.Targets[decision.Path]; exists {
				return out, vcsRestoreError("vcs_resolution_pending", "此文件的处理方式已保存，请先刷新完成同步", nil)
			}
		}
	}
	available := map[string]VCSConflict{}
	raw := map[string]blobstore.SnapshotConflict{}
	for _, f := range preview.Files {
		available[f.Path] = f
	}
	for _, f := range conflicts {
		raw[f.Path] = f
	}
	record := store.VCSResolution{Format: 1, Token: newID("vcs-resolution"), InstanceKey: vcsSnapshotKey(packID, dir), Targets: map[string]string{}, Backups: map[string]map[string]string{}}
	for _, d := range in.Decisions {
		f, ok := available[d.Path]
		if _, dup := record.Targets[d.Path]; dup || (d.Choice != "workspace" && d.Choice != "external") {
			return out, ErrInvalidArgument
		}
		if !ok || d.DiskHash != f.DiskHash || d.WorkspaceHash != f.WorkspaceHash {
			return out, vcsRestoreError("vcs_resolution_stale", "预览后文件或工作台内容已经变化，请重新检查冲突", nil)
		}
		if d.Choice == "external" && !f.CanImport {
			return out, &DomainError{Status: 400, Code: "vcs_import_unsupported", Message: f.Reason}
		}
		record.Targets[d.Path] = d.DiskHash
	}
	for _, d := range in.Decisions {
		c := raw[d.Path]
		backups := map[string]string{"choice": d.Choice, "external": "", "label": available[d.Path].Label}
		backups["workspace"] = ""
		if c.WorkspaceHash != "" {
			backups["workspace"], err = blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), c.Workspace)
			if err != nil {
				return out, vcsRestoreError("vcs_backup_failed", "保存冲突前快照失败，未处理文件", err)
			}
		}
		if c.DiskExists {
			backups["external"], err = blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), c.Disk)
			if err != nil {
				return out, vcsRestoreError("vcs_backup_failed", "保存外部文件快照失败，未处理文件", err)
			}
		}
		record.Backups[d.Path] = backups
		body, exists, err := blobstore.ReadSnapshot(ctx, dir, d.Path)
		if err != nil {
			return out, err
		}
		hash := ""
		if exists {
			hash = vcsBodyHash(body)
		}
		if hash != d.DiskHash {
			return out, vcsRestoreError("vcs_resolution_stale", "保存快照时文件已经变化，请重新检查冲突", nil)
		}
	}
	err = a.repo.WithTx(ctx, func(repo *store.Repository) error {
		tx := *a
		tx.repo = repo
		pack, err := repo.GetPack(ctx, packID)
		if err != nil {
			return err
		}
		// Ensure the binding and every selected draft still match within one SQL snapshot.
		if pack.InstanceDir != boundPack.InstanceDir {
			return store.ErrConflict
		}
		files, err := tx.collectVCSFiles(ctx, pack)
		if err != nil {
			return err
		}
		for _, d := range in.Decisions {
			body, ok := files[d.Path]
			if (ok && vcsBodyHash(body) != d.WorkspaceHash) || (!ok && d.WorkspaceHash != "") {
				return store.ErrConflict
			}
		}
		for _, d := range in.Decisions {
			if d.Choice != "external" {
				continue
			}
			o := objects[d.Path]
			if s := o.content; s != nil {
				_, current, err := tx.GetContent(ctx, packID, s.Document.ID)
				if err != nil {
					return err
				}
				if err := repo.RestoreContentDraft(ctx, packID, s.Document.ID, s.Document.Kind, s.Document.Slug, s.Document.Title, current.Revision, store.ContentRevisionRecord{ID: newID("content-revision"), Payload: string(s.Revision.Payload), CreatedAt: a.now().UnixMilli()}, requestID); err != nil {
					return err
				}
			} else if s := o.quest; s != nil {
				current, err := tx.GetQuest(ctx, packID)
				if err != nil {
					return err
				}
				if _, _, err := tx.SaveQuestDraft(ctx, packID, s.Book.Revision.Draft, current.Revision.Revision, requestID); err != nil {
					return err
				}
			}
		}
		return repo.RecordVCSResolution(ctx, packID, record, requestID, a.now().UnixMilli())
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) || errors.Is(err, ErrRevisionConflict) {
			return out, vcsRestoreError("vcs_resolution_stale", "预览后工作台内容已经变化，请重新检查冲突", err)
		}
		return out, err
	}
	for _, d := range in.Decisions {
		out.ResolvedPaths = append(out.ResolvedPaths, d.Path)
		if d.Choice == "external" {
			out.ImportedPaths = append(out.ImportedPaths, d.Path)
		}
	}
	// Files are exported by status. Keep a successful durable approval distinct
	// from any recovery failure occurring after its database transaction committed.
	return out, nil
}

func (a *API) recoverVCSResolutions(ctx context.Context, packID, dir string, files map[string][]byte) error {
	key := vcsSnapshotKey(packID, dir)
	records, err := a.repo.PendingVCSResolutions(ctx, packID, key)
	if err != nil {
		return err
	}
	for _, record := range records {
		err := blobstore.AuthorizeManagedSnapshotResolution(ctx, dir, filepath.Join(a.dataDir, "vcs-export"), key, record.Targets, files)
		var conflict *blobstore.SnapshotConflictError
		if errors.As(err, &conflict) {
			if finishErr := a.repo.FinishVCSResolution(ctx, packID, record.Token, false, "vcs-recovery", a.now().UnixMilli()); finishErr != nil {
				return finishErr
			}
			return vcsRestoreError("vcs_external_changes", "确认后文件又发生变化，已保留工作台草稿，请重新检查冲突", err)
		}
		if err != nil {
			return vcsRestoreError("vcs_export_failed", "已保存处理方式，文件同步尚未完成，请重试", err)
		}
		if err := a.repo.FinishVCSResolution(ctx, packID, record.Token, true, "vcs-recovery", a.now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}
