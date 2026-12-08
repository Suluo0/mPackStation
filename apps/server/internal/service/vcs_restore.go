package service

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/platform"
	"mpackstation/internal/store"
)

// VCSRestoreFile describes one committed snapshot and its current draft.
type VCSRestoreFile struct {
	Path            string          `json:"path"`
	Label           string          `json:"label"`
	Kind            string          `json:"kind"`
	Supported       bool            `json:"supported"`
	Recreate        bool            `json:"recreate"`
	Changed         bool            `json:"changed"`
	CurrentRevision int             `json:"currentRevision"`
	CurrentHash     string          `json:"currentHash,omitempty"`
	Reason          string          `json:"reason"`
	Before          json.RawMessage `json:"before"`
	After           json.RawMessage `json:"after"`
}

type VCSRestorePreview struct {
	Commit string           `json:"commit"`
	Files  []VCSRestoreFile `json:"files"`
}

type VCSRestoreInput struct {
	Commit            string            `json:"commit"`
	Paths             []string          `json:"paths"`
	ExpectedRevisions map[string]int    `json:"expectedRevisions"`
	CurrentHashes     map[string]string `json:"currentHashes,omitempty"`
}

type VCSRestoreResult struct {
	Commit        string   `json:"commit"`
	RestoredPaths []string `json:"restoredPaths"`
	ExportPending bool     `json:"exportPending"`
}

type vcsRestoreObject struct {
	content  *VCSContentFile
	quest    *VCSQuestFile
	manifest *vcsManifestPlan
}

func vcsCommitHash(hash string) bool {
	if len(hash) != 40 && len(hash) != 64 {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

func vcsRestoreError(code, message string, err error) error {
	if errors.Is(err, platform.ErrGitPathUnavailable) {
		code = "vcs_git_path_unavailable"
		message = "当前 Git 无法处理此路径。将实例移到更短的路径并重新绑定后重试。"
	}
	return &DomainError{Status: 409, Code: code, Message: message, Wrapped: err}
}

// PreviewVCSRestore reads Git objects and DB drafts without changing files,
// refs, the index, or database records. Complete manifests and authored content
// are validated against pack identity before they can enter the workbench.
func (a *API) PreviewVCSRestore(ctx context.Context, packID, commit string) (VCSRestorePreview, error) {
	if err := a.ready(); err != nil {
		return VCSRestorePreview{}, err
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return VCSRestorePreview{}, err
	}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	if err := vcsRequireRoot(dir); err != nil {
		return VCSRestorePreview{}, err
	}
	preview, _, err := a.loadVCSRestore(ctx, packID, dir, commit)
	return preview, err
}

func (a *API) loadVCSRestore(ctx context.Context, packID, dir, commit string) (VCSRestorePreview, map[string]vcsRestoreObject, error) {
	out := VCSRestorePreview{Commit: commit, Files: []VCSRestoreFile{}}
	objects := map[string]vcsRestoreObject{}
	if !vcsCommitHash(commit) {
		return out, nil, &DomainError{Status: 400, Code: "vcs_invalid_commit", Message: "请选择一个完整的提交哈希"}
	}
	// A tree or blob hash is not a commit, even when its object ID is well formed.
	if _, err := platform.ReadGit(ctx, dir, 1024, "rev-parse", "--verify", commit+"^{commit}"); err != nil {
		return out, nil, vcsRestoreError("vcs_commit_unavailable", "提交不存在或不可读取", err)
	}
	listing, err := platform.ReadGit(ctx, dir, 1<<20, "--literal-pathspecs", "ls-tree", "-r", "-z", "--full-tree", commit, "--", packLogFile, "content", "quests")
	if err != nil {
		return out, nil, vcsRestoreError("vcs_snapshot_unavailable", "读取提交文件失败", err)
	}
	records := strings.Split(string(listing), "\x00")
	var manifestObject string
	for _, record := range records {
		meta, path, ok := strings.Cut(record, "\t")
		if ok && path == packLogFile {
			manifestObject = vcsRegularBlobID(meta)
			break
		}
	}
	if manifestObject == "" {
		return out, nil, vcsRestoreError("vcs_snapshot_unsupported", "这个提交没有可识别的整合包快照", nil)
	}
	manifest, err := platform.ReadGit(ctx, dir, 1<<20, "cat-file", "blob", manifestObject)
	if err != nil {
		return out, nil, vcsRestoreError("vcs_snapshot_unsupported", "这个提交没有可识别的整合包快照", err)
	}
	var packLog PackLog
	if json.Unmarshal(manifest, &packLog) != nil || (packLog.Format != 1 && packLog.Format != 2 && packLog.Format != 3) || packLog.PackID != packID {
		return out, nil, vcsRestoreError("vcs_snapshot_unsupported", "提交属于其他整合包或使用旧版快照，需要先完成格式转换", nil)
	}
	budget := 32 << 20
	for _, record := range records {
		if record == "" {
			continue
		}
		if len(out.Files) >= 1000 {
			return out, nil, vcsRestoreError("vcs_snapshot_unavailable", "提交的开发文件超过预览数量限制", nil)
		}
		meta, path, ok := strings.Cut(record, "\t")
		if !ok {
			return out, nil, vcsRestoreError("vcs_snapshot_unavailable", "提交文件列表不完整", nil)
		}
		objectID := vcsRegularBlobID(meta)
		f := VCSRestoreFile{Path: path, Label: path, Kind: "file", Reason: "此文件暂不支持恢复到工作台", Before: json.RawMessage("null"), After: json.RawMessage("null")}
		if objectID == "" {
			f.Reason = "链接或特殊对象不能恢复"
			out.Files = append(out.Files, f)
			continue
		}
		if path == packLogFile {
			f, object, err := a.previewVCSManifest(ctx, packID, manifest)
			if err != nil {
				return out, nil, err
			}
			if f.Supported {
				objects[path] = object
			}
			out.Files = append(out.Files, f)
			continue
		}
		isQuest := path == "quests/book.json"
		id := strings.TrimSuffix(strings.TrimPrefix(path, "content/"), ".json")
		isContent := strings.HasPrefix(path, "content/") && strings.HasSuffix(path, ".json") && vcsSimpleID(id)
		if !isQuest && !isContent {
			out.Files = append(out.Files, f)
			continue
		}
		limit := 1 << 20
		if isQuest {
			limit = 8 << 20
		}
		// An explicit object ID avoids Git's revision-vs-working-path check,
		// which can fail on Windows even when the actual file fits.
		body, err := platform.ReadGit(ctx, dir, limit, "cat-file", "blob", objectID)
		if err != nil {
			return out, nil, vcsRestoreError("vcs_snapshot_unavailable", "提交中的开发内容不可读取或超过大小限制", err)
		}
		budget -= len(body)
		if budget < 0 {
			return out, nil, vcsRestoreError("vcs_snapshot_unavailable", "提交的开发内容超过预览大小限制", nil)
		}
		f, object, err := a.previewVCSSnapshot(ctx, packID, path, body)
		if err != nil {
			return out, nil, err
		}
		if f.Supported {
			objects[path] = object
		}
		out.Files = append(out.Files, f)
	}
	return out, objects, nil
}

func vcsRegularBlobID(meta string) string {
	fields := strings.Fields(meta)
	if len(fields) != 3 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") || !vcsCommitHash(fields[2]) {
		return ""
	}
	return fields[2]
}

// previewVCSSnapshot shares identity/payload checks between Git and private backups.
func (a *API) previewVCSSnapshot(ctx context.Context, packID, path string, body []byte) (VCSRestoreFile, vcsRestoreObject, error) {
	if path == packLogFile {
		return a.previewVCSManifest(ctx, packID, body)
	}
	f := VCSRestoreFile{Path: path, Label: path, Kind: "file", Reason: "此文件暂不支持恢复到工作台", Before: json.RawMessage("null"), After: json.RawMessage("null")}
	object := vcsRestoreObject{}
	id := strings.TrimSuffix(strings.TrimPrefix(path, "content/"), ".json")
	isContent := strings.HasPrefix(path, "content/") && strings.HasSuffix(path, ".json") && vcsSimpleID(id)
	if (!isContent && path != "quests/book.json") || (isContent && len(body) > 1<<20) || len(body) > 8<<20 {
		return f, object, nil
	}
	if isContent {
		var snapshot VCSContentFile
		if json.Unmarshal(body, &snapshot) != nil || snapshot.Format != 1 || snapshot.Document.PackID != packID || snapshot.Document.ID != id || snapshot.Revision.DocumentID != id || !validContentKind(snapshot.Document.Kind) || strings.TrimSpace(snapshot.Document.Title) == "" || len(snapshot.Document.Title) > 256 || strings.TrimSpace(snapshot.Document.Slug) == "" || strings.TrimSpace(snapshot.Document.Slug) != snapshot.Document.Slug || len(snapshot.Document.Slug) > 128 {
			f.Reason = "文档快照格式或归属不匹配"
			return f, object, nil
		}
		payload, err := canonicalContentPayload(snapshot.Document.Kind, snapshot.Revision.Payload)
		if err != nil {
			f.Reason = "文档正文格式无效"
			return f, object, nil
		}
		snapshot.Revision.Payload = payload
		currentDoc, current, err := a.GetContent(ctx, packID, id)
		if err != nil {
			if IsNotFound(err) {
				free, err := a.repo.CanRecreateVCSContent(ctx, packID, id, snapshot.Document.Kind, snapshot.Document.Slug)
				if err != nil {
					return f, object, err
				}
				if free {
					f.Label, f.Kind, f.Supported, f.Recreate, f.Changed, f.Reason = snapshot.Document.Title, snapshot.Document.Kind, true, true, true, ""
					f.After = payload
					object = vcsRestoreObject{content: &snapshot}
				} else {
					f.Reason = "文档 ID 或标识已被其他文档占用，不能重新创建"
				}
				return f, object, nil
			}
			return f, object, err
		}
		if currentDoc.Kind != snapshot.Document.Kind || currentDoc.Slug != snapshot.Document.Slug {
			f.Reason = "当前文档身份已改变"
			return f, object, nil
		}
		f.Label, f.Kind, f.Supported, f.Reason = snapshot.Document.Title, snapshot.Document.Kind, true, ""
		f.Before, f.After, f.CurrentRevision = current.Payload, payload, current.Revision
		f.Changed = !bytes.Equal(current.Payload, payload) || currentDoc.Title != snapshot.Document.Title
		object = vcsRestoreObject{content: &snapshot}
	} else {
		var snapshot VCSQuestFile
		if json.Unmarshal(body, &snapshot) != nil || snapshot.Format != 1 || snapshot.Book.PackID != packID || !vcsSimpleID(snapshot.Book.ID) || snapshot.Book.Revision.QuestBookID != snapshot.Book.ID {
			f.Reason = "任务书快照格式或归属不匹配"
			return f, object, nil
		}
		current, err := a.GetQuest(ctx, packID)
		if err != nil {
			var missing *DomainError
			if errors.As(err, &missing) && missing.Code == "quest_book_not_found" {
				free, err := a.repo.CanRecreateVCSQuest(ctx, packID, snapshot.Book.ID)
				if err != nil {
					return f, object, err
				}
				if free {
					f.Label, f.Kind, f.Supported, f.Recreate, f.Changed, f.Reason = "任务书", "quest", true, true, true, ""
					f.After, _ = json.Marshal(snapshot.Book.Revision.Draft)
					object = vcsRestoreObject{quest: &snapshot}
				} else {
					f.Reason = "任务书 ID 或整合包任务书位置已被占用"
				}
				return f, object, nil
			}
			return f, object, err
		}
		if current.ID != snapshot.Book.ID {
			f.Reason = "当前任务书身份已改变"
			return f, object, nil
		}
		f.Label, f.Kind, f.Supported, f.Reason = "任务书", "quest", true, ""
		f.CurrentRevision = current.Revision.Revision
		f.Before, _ = json.Marshal(current.Revision.Draft)
		f.After, _ = json.Marshal(snapshot.Book.Revision.Draft)
		f.Changed = !bytes.Equal(f.Before, f.After)
		object = vcsRestoreObject{quest: &snapshot}
	}
	return f, object, nil
}

// RestoreVCS imports selected historical content as new drafts in one database
// transaction. Git HEAD/index and active applied revisions are retained. Export
// is completed by the ordinary status synchronization, including after restart.
func (a *API) RestoreVCS(ctx context.Context, packID string, in VCSRestoreInput, requestID string) (VCSRestoreResult, error) {
	result := VCSRestoreResult{Commit: in.Commit, RestoredPaths: []string{}, ExportPending: true}
	if err := a.ready(); err != nil {
		return result, err
	}
	if len(in.Paths) == 0 || len(in.Paths) > 1000 {
		return result, &DomainError{Status: 400, Code: "vcs_paths_required", Message: "请勾选要恢复的文件"}
	}
	dir, err := a.vcsInstanceDir(ctx, packID)
	if err != nil {
		return result, err
	}
	unlock := vcsLockDirectory(dir)
	defer unlock()
	if err := vcsRequireRoot(dir); err != nil {
		return result, err
	}
	preview, objects, err := a.loadVCSRestore(ctx, packID, dir, in.Commit)
	if err != nil {
		return result, err
	}
	available := map[string]VCSRestoreFile{}
	for _, file := range preview.Files {
		available[file.Path] = file
	}
	selected := map[string]bool{}
	for _, path := range in.Paths {
		file, ok := available[path]
		if !ok || !file.Supported {
			return result, &DomainError{Status: 400, Code: "vcs_restore_path_unsupported", Message: "所选文件不能恢复到工作台"}
		}
		if _, ok := in.ExpectedRevisions[path]; !ok {
			return result, &DomainError{Status: 400, Code: "vcs_restore_revision_required", Message: "请先预览要恢复的内容"}
		}
		if selected[path] {
			return result, ErrInvalidArgument
		}
		selected[path] = true
		if path == packLogFile && (len(in.CurrentHashes[path]) != 64 || in.CurrentHashes[path] != file.CurrentHash) {
			return result, vcsRestoreError("vcs_restore_stale", "依赖状态已变化，请重新预览", nil)
		}
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return result, err
	}
	if err := a.materializeVCSFiles(ctx, pack, dir); err != nil {
		return result, err
	}
	raw, err := platform.ReadGit(ctx, dir, 1<<20, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return result, vcsRestoreError("vcs_snapshot_unavailable", "读取当前改动失败", err)
	}
	changes, err := parseVCSStatus(string(raw))
	if err != nil {
		return result, err
	}
	for _, change := range changes {
		if selected[change.Path] || selected[change.OldPath] {
			return result, vcsRestoreError("vcs_restore_dirty", "所选文件还有未提交的改动，请先提交再恢复", nil)
		}
	}
	paths := append([]string(nil), in.Paths...)
	sort.Strings(paths)
	if selected[packLogFile] {
		if err := a.prepareVCSManifest(ctx, objects[packLogFile].manifest); err != nil {
			return result, err
		}
	}
	// Recreating a missing DB object explicitly authorizes exporting its selected
	// path again. Preserve current disk bytes and journal the exact witness so a
	// previous committed deletion is not mistaken for an unapproved resurrection.
	resolution := store.VCSResolution{Format: 1, Token: newID("vcs-recreate"), InstanceKey: vcsSnapshotKey(packID, dir), Targets: map[string]string{}, Backups: map[string]map[string]string{}}
	for _, path := range paths {
		if !available[path].Recreate {
			continue
		}
		body, exists, err := blobstore.ReadSnapshot(ctx, dir, path)
		if err != nil {
			return result, err
		}
		hash := ""
		if exists {
			hash, err = blobstore.BackupSnapshot(ctx, filepath.Join(a.dataDir, "vcs-backups"), body)
			if err != nil {
				return result, vcsRestoreError("vcs_backup_failed", "保存恢复前文件失败，未恢复草稿", err)
			}
		}
		resolution.Targets[path] = hash
		resolution.Backups[path] = map[string]string{"external": hash, "workspace": "", "choice": "historical_recreate", "label": available[path].Label}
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
		if selected[packLogFile] {
			current, err := tx.collectVCSFiles(ctx, currentPack)
			if err != nil {
				return err
			}
			if backupCurrentHash(currentPack, packLogFile, current[packLogFile]) != in.CurrentHashes[packLogFile] {
				return store.ErrConflict
			}
			if err := tx.applyVCSManifest(ctx, objects[packLogFile].manifest, currentPack, requestID); err != nil {
				return err
			}
		}
		for _, path := range paths {
			object := objects[path]
			if snapshot := object.content; snapshot != nil {
				d := snapshot.Document
				now := a.now().UnixMilli()
				rev := store.ContentRevisionRecord{ID: newID("content-revision"), Payload: string(snapshot.Revision.Payload), CreatedAt: now}
				var err error
				if available[path].Recreate {
					if in.ExpectedRevisions[path] != 0 {
						return store.ErrConflict
					}
					err = repo.RecreateVCSContent(ctx, store.ContentDocumentRecord{ID: d.ID, PackID: packID, Kind: d.Kind, Slug: d.Slug, Title: d.Title, CreatedAt: now, UpdatedAt: now}, rev, requestID)
				} else {
					err = repo.RestoreContentDraft(ctx, packID, d.ID, d.Kind, d.Slug, d.Title, in.ExpectedRevisions[path], rev, requestID)
				}
				if err != nil {
					return err
				}
			} else if snapshot := object.quest; snapshot != nil {
				if available[path].Recreate {
					if in.ExpectedRevisions[path] != 0 {
						return store.ErrConflict
					}
					if err := repo.RecreateVCSQuestHeader(ctx, packID, snapshot.Book.ID, a.now().UnixMilli()); err != nil {
						return err
					}
				}
				if _, _, err := tx.SaveQuestDraft(ctx, packID, snapshot.Book.Revision.Draft, in.ExpectedRevisions[path], requestID); err != nil {
					return err
				}
			}
		}
		if len(resolution.Targets) > 0 {
			if err := repo.RecordVCSResolution(ctx, packID, resolution, requestID, a.now().UnixMilli()); err != nil {
				return err
			}
		}
		return repo.RecordVCSRestore(ctx, packID, in.Commit, paths, requestID, a.now().UnixMilli())
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) || errors.Is(err, ErrRevisionConflict) {
			return result, vcsRestoreError("vcs_restore_stale", "预览后内容已经变化，请重新预览", err)
		}
		return result, err
	}
	result.RestoredPaths = paths
	return result, nil
}
