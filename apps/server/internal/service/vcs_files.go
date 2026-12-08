package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

var vcsDirectoryLocks sync.Map

func vcsLockDirectory(dir string) func() {
	mutex, _ := vcsDirectoryLocks.LoadOrStore(filepath.Clean(dir), &sync.Mutex{})
	lock := mutex.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

// VCSContentFile stores actual editable payloads, not just database headers.
type VCSContentFile struct {
	Format         int              `json:"format"`
	Document       ContentDocument  `json:"document"`
	Revision       ContentRevision  `json:"revision"`
	ActiveRevision *ContentRevision `json:"activeRevision,omitempty"`
}

type VCSQuestFile struct {
	Format         int            `json:"format"`
	Book           QuestBook      `json:"book"`
	ActiveRevision *QuestRevision `json:"activeRevision,omitempty"`
}

func (a *API) collectVCSFiles(ctx context.Context, pack store.PackRecord) (map[string][]byte, error) {
	mods, err := a.repo.ListPackMods(ctx, pack.ID)
	if err != nil {
		return nil, err
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].FileName < mods[j].FileName })
	assets, err := a.repo.ListPackAssets(ctx, pack.ID)
	if err != nil {
		return nil, err
	}
	log := PackLog{Format: 3, PackID: pack.ID, Name: pack.Name, MCVersion: pack.MCVersion, Loader: pack.Loader, LoaderVersion: pack.LoaderVersion, Mods: make([]PackLogMod, 0, len(mods)), Assets: make([]PackLogAsset, 0, len(assets))}
	folders, err := a.ListWorkbenchFolders(ctx, pack.ID, "")
	if err != nil {
		return nil, err
	}
	log.Folders = &folders
	for _, asset := range assets {
		if isTrackedRecipeAsset(asset) {
			continue
		}
		log.Assets = append(log.Assets, packLogAsset(asset))
	}
	for _, m := range mods {
		log.Mods = append(log.Mods, packLogMod(m))
	}
	// Read all snapshots before writing; database errors must not look like empty exports.
	files := map[string]any{packLogFile: log}
	docs, err := a.repo.ListContentDocuments(ctx, pack.ID, "")
	if err != nil {
		return nil, err
	}
	for _, row := range docs {
		if !vcsSimpleID(row.ID) {
			return nil, ErrInvalidArgument
		}
		doc, rev, err := a.GetContent(ctx, pack.ID, row.ID)
		if err != nil {
			return nil, err
		}
		snapshot := VCSContentFile{Format: 1, Document: doc, Revision: rev}
		if doc.ActiveRevisionID != nil {
			history, err := a.ContentHistory(ctx, pack.ID, row.ID)
			if err != nil {
				return nil, err
			}
			for _, active := range history {
				if active.ID == *doc.ActiveRevisionID {
					snapshot.ActiveRevision = &active
					break
				}
			}
			if snapshot.ActiveRevision == nil {
				return nil, fmt.Errorf("active content revision missing")
			}
		}
		files["content/"+row.ID+".json"] = snapshot
	}
	book, err := a.GetQuest(ctx, pack.ID)
	if err != nil {
		var de *DomainError
		if !errors.As(err, &de) || de.Code != "quest_book_not_found" {
			return nil, err
		}
	} else {
		snapshot := VCSQuestFile{Format: 1, Book: book}
		if book.ActiveRevisionID != nil {
			b, v, c, n, e, err := a.repo.GetQuestRevisionByID(ctx, pack.ID, *book.ActiveRevisionID)
			if err != nil {
				return nil, err
			}
			active := questDTO(b, v, c, n, e).Revision
			snapshot.ActiveRevision = &active
		}
		files["quests/book.json"] = snapshot
	}
	bodies := make(map[string][]byte, len(files)+1)
	for path, snapshot := range files {
		body, err := json.MarshalIndent(snapshot, "", "  ")
		if err != nil {
			return nil, err
		}
		bodies[path] = append(body, '\n')
	}
	return bodies, nil
}

func vcsSnapshotKey(packID, dir string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(packID+"\x00"+filepath.Clean(dir))))
}

func (a *API) materializeVCSFiles(ctx context.Context, pack store.PackRecord, dir string) error {
	if err := a.cacheVCSAssetInputs(ctx, pack); err != nil {
		return err
	}
	bodies, err := a.collectVCSFiles(ctx, pack)
	if err != nil {
		return err
	}
	// A user's ignore rules are theirs. Supply defaults only for new projects.
	if _, err := os.Lstat(filepath.Join(dir, ".gitignore")); errors.Is(err, os.ErrNotExist) {
		bodies[".gitignore"] = []byte(VCSGitignore)
	} else if err != nil {
		return err
	}
	if a.dataDir == "" {
		return ErrUnavailable
	}
	// Keep synchronization metadata outside the user's Git tree. Binding another
	// instance uses another baseline; state cannot authorize overwriting that tree.
	key := vcsSnapshotKey(pack.ID, dir)
	if err := a.recoverVCSResolutions(ctx, pack.ID, dir, bodies); err != nil {
		return err
	}
	if err := blobstore.SyncManagedSnapshots(ctx, dir, filepath.Join(a.dataDir, "vcs-export"), filepath.Join(a.dataDir, "vcs-backups"), key, bodies); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		var conflict *blobstore.SnapshotConflictError
		if errors.As(err, &conflict) {
			return &DomainError{Status: 409, Code: "vcs_external_changes", Message: "检测到外部修改，未覆盖文件：" + strings.Join(conflict.Paths, "、"), Wrapped: err}
		}
		if errors.Is(err, blobstore.ErrSnapshotState) {
			return &DomainError{Status: 409, Code: "vcs_sync_state_invalid", Message: "版本管理同步记录不可用，已保留现有文件", Wrapped: err}
		}
		return &DomainError{Status: 409, Code: "vcs_export_failed", Message: "同步开发内容失败，已保留同步记录供恢复", Wrapped: err}
	}
	return nil
}

func vcsSimpleID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\:\x00")
}

func (a *API) vcsInitialPaths(ctx context.Context, packID, dir string) ([]string, error) {
	paths := []string{packLogFile, ".gitignore"}
	docs, err := a.repo.ListContentDocuments(ctx, packID, "")
	if err != nil {
		return nil, err
	}
	for _, doc := range docs {
		if !vcsSimpleID(doc.ID) {
			return nil, ErrInvalidArgument
		}
		paths = append(paths, "content/"+doc.ID+".json")
	}
	if _, err := os.Stat(filepath.Join(dir, "quests", "book.json")); err == nil {
		paths = append(paths, "quests/book.json")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return paths, nil
}

func vcsRequireRoot(dir string) error {
	top, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return &DomainError{Status: 409, Code: "vcs_repository_required", Message: "请先初始化当前实例的 Git 仓库", Wrapped: err}
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	actual, err := filepath.EvalSymlinks(strings.TrimSpace(top))
	if err != nil {
		return err
	}
	if filepath.Clean(actual) != filepath.Clean(want) {
		return &DomainError{Status: 409, Code: "vcs_repository_root_mismatch", Message: "Git 仓库根目录与当前实例不一致"}
	}
	return nil
}

func parseVCSStatus(raw string) ([]VCSChange, error) {
	out := []VCSChange{}
	records := strings.Split(raw, "\x00")
	for i := 0; i < len(records); i++ {
		line := records[i]
		if line == "" {
			continue
		}
		if len(line) < 4 || line[2] != ' ' {
			return nil, fmt.Errorf("invalid Git status record")
		}
		change := VCSChange{Status: line[:2], Path: line[3:]}
		if strings.ContainsAny(change.Status, "RC") {
			i++
			if i >= len(records) || records[i] == "" {
				return nil, fmt.Errorf("missing rename source")
			}
			change.OldPath = records[i]
		}
		out = append(out, change)
	}
	return out, nil
}

func vcsSelectedPaths(dir string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, &DomainError{Status: 400, Code: "vcs_paths_required", Message: "请勾选要提交的文件"}
	}
	raw, err := runGit(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	changes, err := parseVCSStatus(raw)
	if err != nil {
		return nil, err
	}
	available := map[string]VCSChange{}
	for _, change := range changes {
		available[change.Path] = change
	}
	out := []string{}
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" || strings.ContainsAny(p, "\\:\x00") || filepath.IsAbs(p) || p == "." || p == ".." || strings.HasPrefix(p, "../") || filepath.ToSlash(filepath.Clean(p)) != p {
			return nil, &DomainError{Status: 400, Code: "vcs_invalid_path", Message: "所选文件路径无效"}
		}
		change, ok := available[p]
		if !ok {
			return nil, &DomainError{Status: 409, Code: "vcs_selection_stale", Message: "所选文件已变化，请刷新改动列表"}
		}
		for _, path := range []string{p, change.OldPath} {
			if path != "" && !seen[path] {
				seen[path] = true
				out = append(out, path)
			}
		}
	}
	return out, nil
}

// A staged rename/deletion has already removed its source from the index.
// Keep that path for commit --only, but do not ask git add to find it again.
func vcsStagingPaths(dir string, paths []string) ([]string, error) {
	raw, err := runGit(dir, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	indexed := map[string]bool{}
	for _, path := range strings.Split(raw, "\x00") {
		indexed[path] = true
	}
	out := []string{}
	for _, path := range paths {
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(path)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if indexed[path] || err == nil {
			out = append(out, path)
		}
	}
	return out, nil
}
