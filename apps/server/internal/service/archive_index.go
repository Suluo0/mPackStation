package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/mountedindex"
	"mpackstation/internal/store"
)

// Each resident pack has one writer and bounded archive sessions. Requests pin
// it until their reads finish; eviction/rebinding waits for active readers.
type archiveIndexSlot struct {
	mu        sync.RWMutex
	key       string
	workspace *mountedindex.Workspace
	refs      int
	used      time.Time
}
type archiveIndexManager struct {
	mu          sync.Mutex
	slots       map[string]*archiveIndexSlot
	closed      bool
	recipeScans atomic.Int32
}

func activeArchiveSelection(mod store.PackModRecord) bool {
	return mod.Status == "installed" || (mod.ModID == "minecraft" && mod.Status == "pending")
}

// ArchiveEntry is a locator inside an original selected archive, not a parsed row.
type ArchiveEntry struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Directory bool   `json:"directory"`
	Ambiguous bool   `json:"ambiguous"`
}

// ArchiveDirectory pins paginated locators to the observed archive revision.
type ArchiveDirectory struct {
	Items      []ArchiveEntry `json:"items"`
	NextCursor *string        `json:"next_cursor"`
	Total      int            `json:"total"`
	Revision   string         `json:"revision"`
}

// ArchiveFile contains only one requested original file. Transport owns delivery.
type ArchiveFile struct {
	Body                      []byte
	Revision, Path, MediaType string
}

// ArchiveHit preserves the source and exact path needed to open a search result.
type ArchiveHit struct {
	Source   string `json:"source"`
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	NameEN   string `json:"nameEn"`
	NameZH   string `json:"nameZh"`
	Revision string `json:"revision"`
}

// ArchiveSearch distinguishes incomplete coverage from an actual empty result.
type ArchiveSearch struct {
	Revision   uint64            `json:"revision"`
	Complete   bool              `json:"complete"`
	Ready      []string          `json:"ready"`
	Pending    []string          `json:"pending"`
	Failed     map[string]string `json:"failed"`
	Items      []ArchiveHit      `json:"items"`
	Total      int               `json:"total"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

func archiveError(err error) error {
	if err == nil {
		return nil
	}
	var domain *DomainError
	if errors.As(err, &domain) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, mountedindex.ErrArchiveChanged) {
		return &DomainError{Status: 409, Code: "archive_changed", Message: "原文件已变化，请刷新后重新打开"}
	}
	if errors.Is(err, mountedindex.ErrAmbiguous) {
		return &DomainError{Status: 409, Code: "archive_ambiguous_path", Message: "归档内存在重名文件，无法唯一定位"}
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, store.ErrNotFound) {
		return &DomainError{Status: 404, Code: "archive_not_found", Message: "找不到原文件或归档条目"}
	}
	return &DomainError{Status: 422, Code: "archive_unavailable", Message: "无法读取原包文件，请检查文件完整性或刷新重试"}
}

func (a *API) archiveWorkspace(ctx context.Context, packID string) (*mountedindex.Workspace, func(), error) {
	if err := a.ready(); err != nil {
		return nil, nil, err
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return nil, nil, err
	}
	members, err := a.repo.ListPackMembers(ctx, packID)
	if err != nil {
		return nil, nil, err
	}
	manifest := mountedindex.Manifest{SourceNamespaces: map[string]string{}, SourceSelections: map[string]string{}}
	selected := map[string]store.PackModRecord{}
	modsDir := a.packModsDir(ctx, packID, pack.Name)
	for _, m := range members {
		if !activeArchiveSelection(m) {
			continue
		}
		file := filepath.Join(modsDir, m.FileName)
		if m.ModID == "minecraft" {
			if !assetVersionPattern.MatchString(pack.MCVersion) {
				return nil, nil, ErrInvalidArgument
			}
			file = filepath.Join(a.dataDir, "cache", "minecraft-assets", pack.MCVersion+".jar")
			manifest.MinecraftSource = m.ID
			language := filepath.Join(a.dataDir, "cache", "minecraft-assets", pack.MCVersion, "lang", "zh_cn.json")
			if info, e := os.Stat(language); e == nil && info.Size() <= 8<<20 {
				manifest.MinecraftLanguage = language
			}
		}
		manifest.Inputs = append(manifest.Inputs, mountedindex.Input{ModID: m.ID, File: file, SHA1: m.SHA1})
		selected[m.ID] = m
		manifest.SourceNamespaces[m.ID] = m.ModID
		manifest.SourceSelections[m.ID] = m.CurrentSelectionID
	}
	sort.Slice(manifest.Inputs, func(i, j int) bool { return manifest.Inputs[i].ModID < manifest.Inputs[j].ModID })
	body, _ := json.Marshal(struct {
		Manifest          mountedindex.Manifest
		Instance, Version string
	}{manifest, pack.InstanceDir, pack.MCVersion})
	digest := sha256.Sum256(body)
	key := hex.EncodeToString(digest[:])
	mgr := a.archiveIndexes
	if mgr == nil {
		return nil, nil, ErrUnavailable
	}
	mgr.mu.Lock()
	if mgr.closed {
		mgr.mu.Unlock()
		return nil, nil, ErrUnavailable
	}
	if mgr.slots == nil {
		mgr.slots = map[string]*archiveIndexSlot{}
	}
	slot := mgr.slots[packID]
	if slot == nil {
		if len(mgr.slots) >= 2 {
			var oldest string
			for id, s := range mgr.slots {
				if s.refs == 0 && (oldest == "" || s.used.Before(mgr.slots[oldest].used)) {
					oldest = id
				}
			}
			if oldest == "" {
				mgr.mu.Unlock()
				return nil, nil, &DomainError{Status: 503, Code: "archive_busy", Message: "文件正在使用，请稍后重试"}
			}
			old := mgr.slots[oldest]
			if old.workspace != nil {
				_ = old.workspace.Close()
			}
			delete(mgr.slots, oldest)
		}
		slot = &archiveIndexSlot{}
		mgr.slots[packID] = slot
	}
	slot.refs++
	mgr.mu.Unlock()
	unpin := func() { mgr.mu.Lock(); slot.refs--; slot.used = time.Now(); mgr.mu.Unlock() }
	slot.mu.RLock()
	if slot.workspace == nil || slot.key != key {
		slot.mu.RUnlock()
		slot.mu.Lock()
		if slot.workspace == nil || slot.key != key {
			if slot.workspace != nil {
				_ = slot.workspace.Close()
				slot.workspace = nil
			}
			packKey := sha256.Sum256([]byte(packID))
			indexFile := filepath.Join(a.dataDir, "mounted-index", hex.EncodeToString(packKey[:]), "main.midx")
			w, openErr := mountedindex.OpenLazy(manifest, indexFile, func(openCtx context.Context, in mountedindex.Input) (*os.File, error) {
				expected, ok := selected[in.ModID]
				if !ok {
					return nil, os.ErrNotExist
				}
				actual, e := a.repo.GetPackModInPack(openCtx, packID, in.ModID)
				if e != nil || actual.SHA1 != expected.SHA1 || actual.FileName != expected.FileName || actual.CurrentSelectionID != expected.CurrentSelectionID || !activeArchiveSelection(actual) {
					return nil, mountedindex.ErrArchiveChanged
				}
				if actual.ModID == "minecraft" {
					current, e := a.repo.GetPack(openCtx, packID)
					if e != nil || current.MCVersion != pack.MCVersion {
						return nil, mountedindex.ErrArchiveChanged
					}
					return os.Open(in.File) // service-owned vanilla cache; never a caller path
				}
				return a.openInstanceModArchive(openCtx, actual)
			})
			if openErr != nil {
				slot.mu.Unlock()
				unpin()
				return nil, nil, archiveError(openErr)
			}
			if a.indexActivity != nil {
				w.SetBackgroundContext(a.indexActivity.Bind)
			}
			slot.workspace, slot.key = w, key
		}
		slot.mu.Unlock()
		slot.mu.RLock()
		if slot.key != key {
			slot.mu.RUnlock()
			unpin()
			return nil, nil, archiveError(mountedindex.ErrArchiveChanged)
		}
	}
	return slot.workspace, func() { slot.mu.RUnlock(); unpin() }, nil
}

// CloseArchiveIndexes cancels workers and closes file handles at process shutdown.
func (a *API) CloseArchiveIndexes() {
	if a == nil || a.archiveIndexes == nil {
		return
	}
	mgr := a.archiveIndexes
	mgr.mu.Lock()
	mgr.closed = true
	slots := make([]*archiveIndexSlot, 0, len(mgr.slots))
	for _, slot := range mgr.slots {
		slots = append(slots, slot)
	}
	mgr.mu.Unlock()
	for _, slot := range slots {
		slot.mu.Lock()
		if slot.workspace != nil {
			_ = slot.workspace.Close()
			slot.workspace = nil
		}
		slot.mu.Unlock()
	}
}

// ListArchiveDirectory needs no parse run, catalog generation or body extraction.
func (a *API) ListArchiveDirectory(ctx context.Context, packID, modID, prefix, cursor, revision string, limit int) (ArchiveDirectory, error) {
	defer a.beginIndexForeground()()
	out := ArchiveDirectory{Items: []ArchiveEntry{}}
	if (cursor != "" && revision == "") || limit < 1 || limit > 100 || (prefix != "" && resourcefs.ValidatePath(prefix) != nil) || (cursor != "" && resourcefs.ValidatePath(cursor) != nil) {
		return out, ErrInvalidArgument
	}
	w, release, err := a.archiveWorkspace(ctx, packID)
	if err != nil {
		return out, err
	}
	defer release()
	items, sha, err := w.ListOriginal(ctx, modID, prefix)
	if err != nil {
		return out, archiveError(err)
	}
	if revision != "" && revision != sha {
		return out, archiveError(mountedindex.ErrArchiveChanged)
	}
	out.Revision, out.Total = sha, len(items)
	for _, item := range items {
		if item.Path <= cursor {
			continue
		}
		if len(out.Items) == limit {
			last := out.Items[len(out.Items)-1].Path
			out.NextCursor = &last
			break
		}
		out.Items = append(out.Items, ArchiveEntry{item.Path, item.Name, item.Directory, item.Ambiguous})
	}
	return out, nil
}

// ReadArchiveFile opens exact bytes via a revision-bound archive locator.
func (a *API) ReadArchiveFile(ctx context.Context, packID, modID, name, revision string) (ArchiveFile, error) {
	defer a.beginIndexForeground()()
	out := ArchiveFile{Path: name}
	if resourcefs.ValidatePath(name) != nil {
		return out, ErrInvalidArgument
	}
	w, release, err := a.archiveWorkspace(ctx, packID)
	if err != nil {
		return out, err
	}
	defer release()
	out.Body, out.Revision, err = w.ReadOriginal(ctx, modID, name, revision)
	if err != nil {
		return ArchiveFile{}, archiveError(err)
	}
	out.MediaType = mime.TypeByExtension(path.Ext(name))
	if out.MediaType == "" {
		out.MediaType = "application/octet-stream"
	}
	return out, nil
}

// IndexArchiveContent queues lightweight locators, without the SQL parse/publish chain.
func (a *API) IndexArchiveContent(ctx context.Context, packID, modID, name string) (ArchiveSearch, error) {
	w, release, err := a.archiveWorkspace(ctx, packID)
	if err != nil {
		return ArchiveSearch{}, err
	}
	defer release()
	switch {
	case modID == "" && name == "":
		err = w.StartBackground()
	case modID == "":
		err = ErrInvalidArgument
	case name != "":
		err = w.RequestFile(modID, name, 100)
	default:
		err = w.RequestSourceInIdle(modID, true)
	}
	if err != nil {
		return ArchiveSearch{}, archiveError(err)
	}
	return archiveSearchDTO(w, w.Search("", "", modID, 1), modID), nil
}

// SearchArchiveContent searches locators and reports still-pending sources.
func (a *API) SearchArchiveContent(ctx context.Context, packID, modID, text, kind string, limit int) (ArchiveSearch, error) {
	return a.searchArchiveContent(ctx, packID, modID, text, kind, limit, strings.TrimSpace(text) != "")
}

// PollArchiveContent returns the progressive snapshot for an existing search.
func (a *API) PollArchiveContent(ctx context.Context, packID, modID, text, kind string, limit int) (ArchiveSearch, error) {
	return a.searchArchiveContent(ctx, packID, modID, text, kind, limit, false)
}

func (a *API) searchArchiveContent(ctx context.Context, packID, modID, text, kind string, limit int, foreground bool) (ArchiveSearch, error) {
	if foreground {
		defer a.beginIndexForeground()()
	}
	if len(text) > 512 || limit < 1 || limit > 100 {
		return ArchiveSearch{}, ErrInvalidArgument
	}
	w, release, err := a.archiveWorkspace(ctx, packID)
	if err != nil {
		return ArchiveSearch{}, err
	}
	defer release()
	if modID != "" {
		result, err := w.SearchSource(ctx, modID, text, kind, limit)
		if err != nil {
			return ArchiveSearch{}, archiveError(err)
		}
		return archiveSearchDTO(w, result, modID), nil
	}
	if err := w.StartProgressive(); err != nil {
		return ArchiveSearch{}, archiveError(err)
	}

	if err := w.ValidateSources(ctx); err != nil {
		return ArchiveSearch{}, archiveError(err)
	}
	return archiveSearchDTO(w, w.Search(strings.TrimSpace(text), kind, modID, limit), modID), nil
}

func archiveSearchDTO(w *mountedindex.Workspace, result mountedindex.SearchResult, source string) ArchiveSearch {
	out := ArchiveSearch{Revision: result.Revision, Complete: result.Complete, Ready: append([]string{}, result.ReadySources...), Pending: append([]string{}, result.PendingSources...), Failed: map[string]string{}, Items: []ArchiveHit{}, Total: result.Total, NextCursor: result.NextCursor}
	for id := range result.FailedSources {
		out.Failed[id] = "无法索引原文件，请检查文件后重试"
	}
	for _, h := range result.Hits {
		out.Items = append(out.Items, ArchiveHit{h.Source, h.ID, h.Kind, h.Path, h.NameEN, h.NameZH, result.SourceRevisions[h.Source]})
	}
	if source != "" {
		out.Ready = []string{}
		out.Pending = []string{}
		out.Complete = false
		for _, id := range result.ReadySources {
			if id == source {
				out.Ready = append(out.Ready, id)
				out.Complete = true
			}
		}
		if !out.Complete {
			out.Pending = append(out.Pending, source)
		}
		for id := range out.Failed {
			if id != source {
				delete(out.Failed, id)
			}
		}
	}
	return out
}

// SearchArchiveRecipeRelations reads known-layout static references directly
// from the mounted archive relation index, independently of catalog generation.
func (a *API) SearchArchiveRecipeRelations(ctx context.Context, packID, item, role string, limit int, poll bool, cursor string) (ArchiveSearch, error) {
	if !mountedindex.ValidRecipeRelationQuery(item, role) || limit < 1 || limit > 100 {
		return ArchiveSearch{}, ErrInvalidArgument
	}
	if !poll {
		defer a.beginIndexForeground()()
	}
	workspace, release, err := a.archiveWorkspace(ctx, packID)
	if err != nil {
		return ArchiveSearch{}, err
	}
	defer release()
	if !poll && cursor == "" {
		if err := workspace.MountCachedRecipeRelationSource(ctx, item); err != nil {
			return ArchiveSearch{}, archiveError(err)
		}
		if role == "output" {
			if err := workspace.ProbeRecipeOutput(ctx, item); err != nil {
				return ArchiveSearch{}, archiveError(err)
			}
		}
	}
	result, err := workspace.SearchRecipeRelationsPage(ctx, item, role, limit, cursor)
	if errors.Is(err, mountedindex.ErrInvalidRecipeRelationQuery) {
		return ArchiveSearch{}, ErrInvalidArgument
	}
	if err != nil {
		return ArchiveSearch{}, archiveError(err)
	}
	return archiveSearchDTO(workspace, result, ""), nil
}
