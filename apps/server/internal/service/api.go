// Package service contains the application use-cases exposed by HTTP. It is
// deliberately independent of transport details; all SQL is delegated to
// store.Repository.
package service

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"database/sql"
	"mpackstation/internal/platform"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
	"mpackstation/internal/workgate"
)

var ErrUnavailable = errors.New("service unavailable")

// ErrInvalidArgument is returned when a request cannot satisfy a domain
// invariant. The HTTP layer maps it to the stable invalid_argument code.
var ErrInvalidArgument = errors.New("invalid argument")

// IsNotFound and IsConflict keep transport mapping independent from the store
// package while preserving stable domain error semantics.
func IsNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }
func IsConflict(err error) bool { return errors.Is(err, store.ErrConflict) }

// IsPackHasActiveTasks reports the specific conflict the HTTP boundary must not
// flatten into a bare "resource conflict": the pack still has queued or running
// tasks, so deletion is refused until they finish.
func IsPackHasActiveTasks(err error) bool { return errors.Is(err, store.ErrPackHasActiveTasks) }

// IsBuiltinMemberProtected reports the refusal to drop a live pack's implicit
// minecraft member; the HTTP boundary gives it its own stable code.
func IsBuiltinMemberProtected(err error) bool { return errors.Is(err, store.ErrBuiltinMemberProtected) }

// API is the stable application boundary consumed by httpapi.
type API struct {
	mounts           *mountManager
	repo             *store.Repository
	now              func() time.Time
	dataDir          string
	queue            *task.Queue
	sessions         *RunSessionHub
	openDirectory    func(context.Context, string) error
	modDescriptions  *modDescriptionCache
	archiveIndexes   *archiveIndexManager
	indexActivity    *workgate.Gate
	directDownloader *provider.DirectDownloadExecutor
	launcherFactory  func(string) (launcherTaskRunner, bool)
	// commitFn is immutable after construction. Only an invocation-local copy
	// carries a task authority; the shared HTTP service always leaves it nil.
	commitFn func(ctx context.Context, fn func(ctx context.Context, repo *store.Repository) error) error
}

// commitRepo runs fn against a repository view that a business commit owns. Sync
// callers get the ordinary repository transaction; a task handler binds the
// fenced commit transaction through an invocation-local service view.
func (a *API) commitRepo(ctx context.Context, fn func(ctx context.Context, repo *store.Repository) error) error {
	return runCommit(ctx, a.repo, a.commitFn, fn)
}

// withFencedCommit keeps execution authority off the process-shared service.
// Infrastructure such as the session hub is shared; commit authority is not.
func (a *API) withFencedCommit(ex *task.Execution, auth *task.CommitAuthority, inputVersion string) *API {
	view := *a
	view.commitFn = fencedCommit(a.repo, ex, auth, inputVersion)
	return &view
}

// runCommit routes short business commits. An invocation-local authority uses
// the task fence; ordinary synchronous calls use the repository transaction.
func runCommit(ctx context.Context, repo *store.Repository, fenced func(context.Context, func(context.Context, *store.Repository) error) error, fn func(context.Context, *store.Repository) error) error {
	if fenced != nil {
		return fenced(ctx, fn)
	}
	return repo.WithTx(ctx, func(tx *store.Repository) error { return fn(ctx, tx) })
}

// admissionTimeout bounds the reads that decide whether a business commit may
// proceed when the caller's context carries no deadline of its own.
const admissionTimeout = 5 * time.Second

// admissionContext bounds the reads that decide whether a commit is allowed. It
// must still answer after the invocation context died: a cancel is exactly the
// situation the decision exists to detect, and letting `context canceled` win
// would hide "you no longer own this operation" behind a transport error (B-14).
// External calls (provider, game process) keep using the caller's context so a
// cancel can still interrupt them.
func admissionContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx != nil && ctx.Err() == nil {
		if _, ok := ctx.Deadline(); ok {
			return ctx, func() {}
		}
	}
	return context.WithTimeout(context.Background(), admissionTimeout)
}

func fencedCommit(repo *store.Repository, ex *task.Execution, auth *task.CommitAuthority, inputVersion string) func(context.Context, func(context.Context, *store.Repository) error) error {
	return func(ctx context.Context, fn func(ctx context.Context, repo *store.Repository) error) error {
		return ex.CommitEffect(ctx, auth, inputVersion, func(ctx context.Context, tx *store.Repository) error {
			return fn(ctx, repo.OnTaskTransaction(tx))
		})
	}
}

// SetDirectDownloader injects the provider-owned policy executor used for
// manifest URLs. Composition supplies the production fail-closed policy.
func (a *API) SetDirectDownloader(d *provider.DirectDownloadExecutor) {
	if a != nil {
		a.directDownloader = d
	}
}

// SetTaskQueue injects the process queue used for tool-install submissions.
func (a *API) SetTaskQueue(q *task.Queue) {
	if a != nil {
		a.queue = q
	}
}

// New creates the local single-instance service.
func New(db *sql.DB, readers ...*sql.DB) *API {
	api := &API{now: time.Now, openDirectory: platform.OpenDirectory, modDescriptions: &modDescriptionCache{}, archiveIndexes: &archiveIndexManager{}, indexActivity: workgate.New(indexIdleGrace), directDownloader: provider.NewDirectDownloadExecutor(provider.URLPolicy{}, nil)}
	if db == nil {
		return api
	}
	api.repo = repositoryWithReaders(db, readers)
	if dir, err := api.repo.DatabaseDir(context.Background()); err == nil {
		api.dataDir = dir
	}
	api.sessions = NewRunSessionHub(api.dataDir)
	api.mounts = &mountManager{wake: make(chan struct{}, 1)}
	api.repo.SetMountedReader(api.mountedReader)
	return api
}

// RunSessions exposes the live session hub (B3) so httpapi can stream and
// replay game output without knowing where the NDJSON files live.
func (a *API) RunSessions() *RunSessionHub {
	if a == nil || a.sessions == nil {
		return NewRunSessionHub(a.dataDir)
	}
	return a.sessions
}

func (a *API) ready() error {
	if a == nil || a.repo == nil {
		return ErrUnavailable
	}
	return nil
}

type Dashboard struct {
	Packs              []DashboardPack `json:"packs"`
	LastEditedPackID   *string         `json:"lastEditedPackId"`
	TodayResolvedCount int             `json:"todayResolvedCount"`
}
type DashboardPack struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	IconURL     *string `json:"iconUrl"`
	MCVersion   string  `json:"mcVersion"`
	Loader      string  `json:"loader"`
	PackVersion string  `json:"packVersion"`
	ModCount    struct {
		Total     int `json:"total"`
		Installed int `json:"installed"`
		Selected  int `json:"selected"`
	} `json:"modCount"`
	Conflicts struct {
		Resolved int `json:"resolved"`
		Pending  int `json:"pending"`
	} `json:"conflicts"`
	Edits struct {
		Recipes    int `json:"recipes"`
		Structures int `json:"structures"`
		Ores       int `json:"ores"`
		Quests     int `json:"quests"`
	} `json:"edits"`
	Alerts struct {
		Crashes   int `json:"crashes"`
		Updatable int `json:"updatable"`
	} `json:"alerts"`
	LastEditedAt string `json:"lastEditedAt"`
	CreatedAt    string `json:"createdAt"`
}

type Pack struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	IconURL       *string `json:"iconUrl"`
	MCVersion     string  `json:"mcVersion"`
	Loader        string  `json:"loader"`
	LoaderVersion *string `json:"loaderVersion"`
	Description   *string `json:"description"`
	Status        string  `json:"status"`
	PackVersion   string  `json:"packVersion"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
}

type CreatePackInput struct {
	Name          string `json:"name"`
	MCVersion     string `json:"mcVersion"`
	Loader        string `json:"loader"`
	LoaderVersion string `json:"loaderVersion"`
	Description   string `json:"description"`
}
type UpdatePackInput struct {
	Name          *string `json:"name"`
	MCVersion     *string `json:"mcVersion"`
	Loader        *string `json:"loader"`
	LoaderVersion *string `json:"loaderVersion"`
	Description   *string `json:"description"`
}

type Activity struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`
	Text   string  `json:"text"`
	PackID *string `json:"packId"`
	At     string  `json:"at"`
}
type SystemHealth struct {
	CurseForgeKeyConfigured bool   `json:"curseforgeKeyConfigured"`
	ModrinthReachable       bool   `json:"modrinthReachable"`
	CurseForgeReachable     bool   `json:"curseforgeReachable"`
	ModrinthStatus          string `json:"modrinthStatus"`
	CurseForgeStatus        string `json:"curseforgeStatus"`
	StorageWritable         bool   `json:"storageWritable"`
	StorageFreeBytes        int64  `json:"storageFreeBytes"`
}
type SystemStatus struct {
	ModrinthReachable   bool   `json:"modrinthReachable"`
	CurseForgeReachable bool   `json:"curseforgeReachable"`
	ModrinthStatus      string `json:"modrinthStatus"`
	CurseForgeStatus    string `json:"curseforgeStatus"`
	CacheSizeBytes      int64  `json:"cacheSizeBytes"`
	StorageFreeBytes    int64  `json:"storageFreeBytes"`
}
type Onboarding struct {
	Steps struct {
		CurseForgeKey bool `json:"curseforgeKey"`
		FirstPack     bool `json:"firstPack"`
		FirstMod      bool `json:"firstMod"`
		PrismAccount  bool `json:"prismAccount"`
		LauncherReady bool `json:"launcherReady"`
	} `json:"steps"`
}

func (a *API) Dashboard(ctx context.Context) (Dashboard, error) {
	if err := a.ready(); err != nil {
		return Dashboard{}, err
	}
	rows, err := a.repo.DashboardPacks(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	out := Dashboard{Packs: make([]DashboardPack, 0, len(rows))}
	var max int64
	for _, p := range rows {
		d := DashboardPack{ID: p.ID, Name: p.Name, MCVersion: p.MCVersion, Loader: normalizeLoader(p.Loader), PackVersion: p.Version, LastEditedAt: iso(p.LastEditedAt), CreatedAt: iso(p.CreatedAt)}
		if p.IconPath != "" {
			v := p.IconPath
			d.IconURL = &v
		}
		d.ModCount.Total = p.ModTotal
		d.ModCount.Installed = p.ModInstalled
		d.ModCount.Selected = p.ModSelected
		d.Conflicts.Resolved = p.ConflictsResolved
		d.Conflicts.Pending = p.ConflictsPending
		d.Edits.Recipes = p.Recipes
		d.Edits.Structures = p.Structures
		d.Edits.Ores = p.Ores
		d.Edits.Quests = p.Quests
		d.Alerts.Crashes = p.Crashes
		d.Alerts.Updatable = p.Updatable
		out.Packs = append(out.Packs, d)
		if p.LastEditedAt > max {
			max = p.LastEditedAt
			id := p.ID
			out.LastEditedPackID = &id
		}
	}
	start := a.now().In(time.Local)
	y, m, day := start.Date()
	midnight := time.Date(y, m, day, 0, 0, 0, 0, time.Local)
	out.TodayResolvedCount, err = a.repo.TodayResolvedCount(ctx, midnight.UnixMilli())
	if err != nil {
		return Dashboard{}, err
	}
	return out, nil
}

func (a *API) ListPacks(ctx context.Context) ([]Pack, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	rows, err := a.repo.ListPacks(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]Pack, 0, len(rows))
	for _, p := range rows {
		out = append(out, a.pack(p, "0.1.0"))
	}
	return out, nil
}
func (a *API) GetPack(ctx context.Context, id string) (Pack, error) {
	if err := a.ready(); err != nil {
		return Pack{}, err
	}
	p, err := a.repo.GetPack(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	return a.pack(p, "0.1.0"), nil
}

func (a *API) CreatePack(ctx context.Context, input CreatePackInput, requestID string) (Pack, error) {
	if err := a.ready(); err != nil {
		return Pack{}, err
	}
	if err := validateCreate(input); err != nil {
		return Pack{}, err
	}
	now := a.now().UnixMilli()
	ids := packIDs{pack: newID("pack"), version: newID("packver")}
	var p store.PackRecord
	var v store.PackVersionRecord
	err := a.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
		var cerr error
		p, v, cerr = a.createPackRows(ctx, repo, ids, now, input, requestID)
		return cerr
	})
	if err != nil {
		if IsConflict(err) {
			return Pack{}, &DomainError{Status: 422, Code: "pack_name_duplicate", Message: "a pack with this name already exists", Wrapped: err}
		}
		return Pack{}, err
	}
	if a.queue != nil {
		if _, initErr := a.SubmitCatalogInit(ctx, p.ID, "zh_cn"); initErr != nil {
			_ = a.repo.SetCatalogBuildState(ctx, p.ID, "failed", initErr.Error())
		}
	}
	return a.pack(p, v.Version), nil
}

// packIDs are the identifiers a pack creation writes. They are generated by the
// caller rather than inside createPackRows so an asynchronous caller can name
// the project directory before the fenced commit opens (B-14).
type packIDs struct{ pack, version string }

// createPackRows performs the pack creation writes on the repository view it is
// given. The caller decides whether that view is an ordinary repository
// transaction (synchronous API) or the fence-validated transaction of a task's
// business commit.
func (a *API) createPackRows(ctx context.Context, repo *store.Repository, ids packIDs, now int64, input CreatePackInput, requestID string) (store.PackRecord, store.PackVersionRecord, error) {
	p := store.PackRecord{ID: ids.pack, Name: strings.TrimSpace(input.Name), MCVersion: strings.TrimSpace(input.MCVersion), Loader: input.Loader, LoaderVersion: strings.TrimSpace(input.LoaderVersion), Description: input.Description, Status: "active", CreatedAt: now, UpdatedAt: now, LastEditedAt: now}
	v := store.PackVersionRecord{ID: ids.version, PackID: ids.pack, Version: "0.1.0", Channel: "draft", Source: "manual", CreatedAt: now, UpdatedAt: now}
	if err := repo.CreatePack(ctx, p, v); err != nil {
		return store.PackRecord{}, store.PackVersionRecord{}, err
	}
	if err := repo.EnsureMinecraftPackMod(ctx, ids.pack, now); err != nil {
		return store.PackRecord{}, store.PackVersionRecord{}, err
	}
	if err := repo.AddActivity(ctx, store.ActivityRecord{ID: newID("activity"), PackID: ids.pack, Kind: "pack", Action: "create", Text: fmt.Sprintf("创建了整合包「%s」", p.Name), At: now}, map[string]any{"name": p.Name}, requestID); err != nil {
		return store.PackRecord{}, store.PackVersionRecord{}, err
	}
	if err := repo.AddOutbox(ctx, newID("event"), ids.pack, "pack", ids.pack, "pack.created", map[string]any{"packId": ids.pack}, now); err != nil {
		return store.PackRecord{}, store.PackVersionRecord{}, err
	}
	if err := repo.AddAudit(ctx, newID("audit"), ids.pack, "pack.create", requestID, map[string]any{"name": p.Name}, now); err != nil {
		return store.PackRecord{}, store.PackVersionRecord{}, err
	}
	return p, v, nil
}

func (a *API) UpdatePack(ctx context.Context, id string, input UpdatePackInput, requestID string) (Pack, error) {
	if err := a.ready(); err != nil {
		return Pack{}, err
	}
	p, err := a.repo.GetPack(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	previousMCVersion, previousLoader, previousLoaderVersion := p.MCVersion, p.Loader, p.LoaderVersion
	if input.Name != nil {
		p.Name = strings.TrimSpace(*input.Name)
	}
	if input.MCVersion != nil {
		p.MCVersion = strings.TrimSpace(*input.MCVersion)
	}
	if input.Loader != nil {
		p.Loader = *input.Loader
	}
	if input.LoaderVersion != nil {
		p.LoaderVersion = strings.TrimSpace(*input.LoaderVersion)
	}
	if input.Description != nil {
		p.Description = *input.Description
	}
	if err := validatePack(p); err != nil {
		return Pack{}, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	p.UpdatedAt = a.now().UnixMilli()
	p.LastEditedAt = p.UpdatedAt
	err = a.repo.WithTx(ctx, func(tx *store.Repository) error {
		if err := tx.UpdatePack(ctx, p); err != nil {
			return err
		}
		if previousMCVersion != p.MCVersion || previousLoader != p.Loader || previousLoaderVersion != p.LoaderVersion {
			if err := tx.InvalidatePackGeneration(ctx, id); err != nil {
				return fmt.Errorf("invalidate pack generation: %w", err)
			}
			if err := tx.EnsureMinecraftPackMod(ctx, id, p.UpdatedAt); err != nil {
				return err
			}
		}
		if err := tx.AddActivity(ctx, store.ActivityRecord{ID: newID("activity"), PackID: id, Kind: "pack", Action: "edit", Text: fmt.Sprintf("编辑了整合包「%s」", p.Name), At: p.UpdatedAt}, nil, requestID); err != nil {
			return err
		}
		if err := tx.AddOutbox(ctx, newID("event"), id, "pack", id, "pack.updated", map[string]any{"packId": id}, p.UpdatedAt); err != nil {
			return err
		}
		return tx.AddAudit(ctx, newID("audit"), id, "pack.update", requestID, nil, p.UpdatedAt)
	})
	if err != nil {
		if IsConflict(err) {
			return Pack{}, &DomainError{Status: 422, Code: "pack_name_duplicate", Message: "a pack with this name already exists", Wrapped: err}
		}
		return Pack{}, err
	}
	if a.queue != nil && (previousMCVersion != p.MCVersion || previousLoader != p.Loader || previousLoaderVersion != p.LoaderVersion) {
		if _, initErr := a.SubmitCatalogInit(ctx, id, "zh_cn"); initErr != nil {
			_ = a.repo.SetCatalogBuildState(ctx, id, "failed", initErr.Error())
		}
	}
	return a.pack(p, "0.1.0"), nil
}

func (a *API) ArchivePack(ctx context.Context, id, requestID string) (Pack, error) {
	if err := a.ready(); err != nil {
		return Pack{}, err
	}
	p, err := a.repo.GetPack(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	at := a.now().UnixMilli()
	err = a.repo.WithTx(ctx, func(tx *store.Repository) error {
		if err := tx.SetPackStatus(ctx, id, "archived", at); err != nil {
			return err
		}
		if err := tx.AddActivity(ctx, store.ActivityRecord{ID: newID("activity"), PackID: id, Kind: "pack", Action: "archive", Text: fmt.Sprintf("归档了整合包「%s」", p.Name), At: at}, nil, requestID); err != nil {
			return err
		}
		if err := tx.AddOutbox(ctx, newID("event"), id, "pack", id, "pack.archived", map[string]any{"packId": id}, at); err != nil {
			return err
		}
		return tx.AddAudit(ctx, newID("audit"), id, "pack.archive", requestID, nil, at)
	})
	if err != nil {
		return Pack{}, err
	}
	p.Status = "archived"
	p.UpdatedAt = at
	p.LastEditedAt = at
	return a.pack(p, "0.1.0"), nil
}

// UnarchivePack restores an archived pack to the active dashboard scope.
func (a *API) UnarchivePack(ctx context.Context, id, requestID string) (Pack, error) {
	if err := a.ready(); err != nil {
		return Pack{}, err
	}
	p, err := a.repo.GetPack(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	at := a.now().UnixMilli()
	err = a.repo.WithTx(ctx, func(tx *store.Repository) error {
		if err := tx.SetPackStatus(ctx, id, "active", at); err != nil {
			return err
		}
		if err := tx.AddActivity(ctx, store.ActivityRecord{ID: newID("activity"), PackID: id, Kind: "pack", Action: "edit", Text: fmt.Sprintf("恢复了整合包「%s」", p.Name), At: at}, nil, requestID); err != nil {
			return err
		}
		if err := tx.AddOutbox(ctx, newID("event"), id, "pack", id, "pack.unarchived", map[string]any{"packId": id}, at); err != nil {
			return err
		}
		return tx.AddAudit(ctx, newID("audit"), id, "pack.unarchive", requestID, nil, at)
	})
	if err != nil {
		return Pack{}, err
	}
	p.Status = "active"
	p.UpdatedAt = at
	p.LastEditedAt = at
	return a.pack(p, "0.1.0"), nil
}
func (a *API) DeletePack(ctx context.Context, id, requestID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	p, err := a.repo.GetPack(ctx, id)
	if err != nil {
		return err
	}
	at := a.now().UnixMilli()
	return a.repo.WithTx(ctx, func(tx *store.Repository) error {
		if err := tx.DeletePack(ctx, id); err != nil {
			return err
		}
		if err := tx.AddActivity(ctx, store.ActivityRecord{ID: newID("activity"), Kind: "pack", Action: "delete", Text: fmt.Sprintf("删除了整合包「%s」", p.Name), At: at}, nil, requestID); err != nil {
			return err
		}
		if err := tx.AddOutbox(ctx, newID("event"), "", "pack", id, "pack.deleted", map[string]any{"packId": id}, at); err != nil {
			return err
		}
		return tx.AddAudit(ctx, newID("audit"), "", "pack.delete", requestID, nil, at)
	})
}

func (a *API) ListTasks(ctx context.Context, limit int) ([]TaskView, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := a.repo.ListTasks(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]TaskView, 0, len(rows))
	for _, t := range rows {
		var packID, packName *string
		if t.PackID != "" {
			v := t.PackID
			packID = &v
		}
		if t.PackName != "" {
			v := t.PackName
			packName = &v
		}
		var msg *string
		if t.ErrorMessage != "" {
			v := t.ErrorMessage
			msg = &v
		}
		var started, finished *time.Time
		if t.StartedAt.Valid {
			v := time.UnixMilli(t.StartedAt.Int64).UTC()
			started = &v
		}
		if t.FinishedAt.Valid {
			v := time.UnixMilli(t.FinishedAt.Int64).UTC()
			finished = &v
		}
		out = append(out, TaskView{ID: t.ID, Type: publicKind(task.Kind(t.Kind)), Title: t.Title, PackID: packID, PackName: packName, Status: publicStatus(task.Status(t.Status)), Progress: progressPercent(t.Progress), Error: msg, StartedAt: started, FinishedAt: finished})
	}
	return out, nil
}

func (a *API) ListActivities(ctx context.Context, limit int) ([]Activity, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := a.repo.ListActivities(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Activity, 0, len(rows))
	for _, r := range rows {
		kind := activityKind(r.Kind, r.Action)
		var pid *string
		if r.PackID != "" {
			v := r.PackID
			pid = &v
		}
		out = append(out, Activity{ID: r.ID, Kind: kind, Text: r.Text, PackID: pid, At: iso(r.At)})
	}
	return out, nil
}

func activityKind(kind, action string) string {
	switch {
	case kind == "mod" && action == "add":
		return "add-mod"
	case kind == "conflict" || action == "resolve":
		return "resolve"
	case kind == "build" || action == "build":
		return "build"
	case kind == "content" || kind == "quest" || kind == "pack":
		return "edit"
	case kind == "task" && action == "import", kind == "import":
		return "import"
	default:
		return "alert"
	}
}

func (a *API) SystemHealth(ctx context.Context) (SystemHealth, error) {
	if err := a.ready(); err != nil {
		return SystemHealth{}, err
	}
	s, err := a.repo.System(ctx)
	if err != nil {
		return SystemHealth{}, err
	}
	w, f := storageInfo(a.dataDir)
	configured := s.CurseForgeKeyConfigured || fileHasSecret("curseforge_api_key")
	return SystemHealth{CurseForgeKeyConfigured: configured, ModrinthReachable: s.ModrinthReachable, CurseForgeReachable: s.CurseForgeReachable, ModrinthStatus: s.ModrinthStatus, CurseForgeStatus: s.CurseForgeStatus, StorageWritable: w, StorageFreeBytes: f}, nil
}
func (a *API) SystemStatus(ctx context.Context) (SystemStatus, error) {
	if err := a.ready(); err != nil {
		return SystemStatus{}, err
	}
	s, err := a.repo.System(ctx)
	if err != nil {
		return SystemStatus{}, err
	}
	_, f := storageInfo(a.dataDir)
	return SystemStatus{ModrinthReachable: s.ModrinthReachable, CurseForgeReachable: s.CurseForgeReachable, ModrinthStatus: s.ModrinthStatus, CurseForgeStatus: s.CurseForgeStatus, CacheSizeBytes: s.CacheSizeBytes, StorageFreeBytes: f}, nil
}
func (a *API) Onboarding(ctx context.Context) (Onboarding, error) {
	if err := a.ready(); err != nil {
		return Onboarding{}, err
	}
	o, err := a.repo.Onboarding(ctx)
	if err != nil {
		return Onboarding{}, err
	}
	var out Onboarding
	out.Steps.CurseForgeKey = o.CurseForgeKey || fileHasSecret("curseforge_api_key")
	out.Steps.FirstPack = o.FirstPack
	out.Steps.FirstMod = o.FirstMod
	// 离线启动优先：自研 mPackLauncher 不要求正版/Microsoft 登录。
	// prismAccount 仅兼容旧契约，恒为 true；真实待办是 launcherReady（启动台配置）。
	out.Steps.PrismAccount = true
	out.Steps.LauncherReady = o.LauncherReady
	return out, nil
}

// InstanceIdentity describes which data directory this process actually serves.
// Scripts that start a server on a port (chain-test, terminal verify) must be
// able to tell "the instance I just started" from "a different server that
// already owns this port" — otherwise a port collision silently routes their
// write cases into someone else's database. See issue-chain-test-port-collision.
type InstanceIdentity struct {
	DataDir string `json:"dataDir"`
	PID     int    `json:"pid"`
}

// InstanceIdentity reports this process's data directory. It is read-only and
// needs no token: the path is already implied by the port the caller reached,
// and the endpoint exists so automation can assert identity, not to leak state.
func (a *API) InstanceIdentity() InstanceIdentity {
	return InstanceIdentity{DataDir: a.dataDir, PID: os.Getpid()}
}

// workbenchRoot anchors every tool path: data dir lives at <root>/data, so
// the root is its parent. All tool paths stay relative to this root, which
// keeps the whole workbench portable after distribution.
func (a *API) workbenchRoot() string {
	if a.dataDir == "" {
		return ""
	}
	return filepath.Dir(a.dataDir)
}

func (a *API) prismExe() string {
	root := a.workbenchRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, ".tools", "prism", "prismlauncher.exe")
}

// prismDataDir is the portable Prism root passed via -d on every launch, so
// instances and the logged-in account travel with the workbench directory.
func (a *API) prismDataDir() string {
	root := a.workbenchRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, ".tools", "prism-data")
}

// prismAccountReady is a live file check: Prism stores the Microsoft account
// in accounts.json under its -d root after the user logs in once.
func (a *API) prismAccountReady() bool {
	dir := a.prismDataDir()
	if dir == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "accounts.json"))
	if err != nil {
		return false
	}
	var acc struct {
		Accounts []json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal(b, &acc); err != nil {
		return false
	}
	return len(acc.Accounts) > 0
}

// SubmitPrismInstall enqueues the installer as a first-class task; the task
// log is the source of truth for success. A currently-active install is
// rejected with 409 task_invalid_transition per contract; a finished one does
// not block reinstall after deletion.
func (a *API) SubmitPrismInstall(ctx context.Context) (*task.Task, bool, error) {
	if err := a.ready(); err != nil {
		return nil, false, err
	}
	if a.queue == nil {
		return nil, false, ErrUnavailable
	}
	if a.prismExeExists() {
		return nil, false, nil
	}
	tasks, err := a.queue.List(ctx, 50)
	if err != nil {
		return nil, false, err
	}
	for _, t := range tasks {
		if t.Kind != task.KindToolInstall {
			continue
		}
		switch t.Status {
		case task.StatusQueued, task.StatusLeased, task.StatusRunning, task.StatusPaused:
			return nil, false, &DomainError{Status: 409, Code: "task_invalid_transition", Message: "a prism install task is already active", Details: map[string]any{"taskId": t.ID}}
		}
	}
	t, _, err := a.queue.Submit(ctx, task.SubmitRequest{
		Kind: task.KindToolInstall, Title: "Install Prism Launcher (portable)",
		Payload: json.RawMessage(`{"tool":"prism"}`), MaxAttempts: 1,
	})
	return t, false, err
}

func (a *API) prismExeExists() bool {
	exe := a.prismExe()
	if exe == "" {
		return false
	}
	st, err := os.Stat(exe)
	return err == nil && !st.IsDir()
}

// HandleToolInstallTask runs scripts/prism-install.bat, streaming installer
// output into the task event log, and succeeds only if the exe exists after.
// The task lease is 30s while downloads are silent, so a heartbeat keeps
// Progress flowing and an early-exit makes a recovered rerun harmless.
func (a *API) HandleToolInstallTask(ctx context.Context, ex *task.Execution) error {
	if a.prismExeExists() {
		return ex.Succeed(ctx, "prismlauncher.exe already present under .tools/prism")
	}
	root := a.workbenchRoot()
	if root == "" {
		return &task.TaskError{Code: "no_root", Message: "workbench root unknown"}
	}
	script := filepath.Join(root, "scripts", "prism-install.bat")
	if _, err := os.Stat(script); err != nil {
		return &task.TaskError{Code: "installer_missing", Message: "scripts/prism-install.bat not found"}
	}
	_ = ex.Progress(ctx, 5, "starting prism-install.bat")
	cmd := exec.CommandContext(ctx, "cmd.exe", "/c", script)
	cmd.Dir = root
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return &task.TaskError{Code: "pipe", Message: err.Error()}
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return &task.TaskError{Code: "start_failed", Message: err.Error()}
	}
	// Heartbeat: downloads are silent for tens of seconds; the lease (30s)
	// dies without a Progress call and the task would be recovered mid-run.
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = ex.Progress(ctx, 50, "installer running…")
			}
		}
	}()
	scanner := bufio.NewScanner(stdout)
	last := time.Now()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// Throttle: one output event per second keeps the log readable.
		if time.Since(last) >= time.Second {
			_ = ex.Progress(ctx, 50, line)
			last = time.Now()
		}
	}
	close(done)
	if err := cmd.Wait(); err != nil {
		return &task.TaskError{Code: "install_failed", Message: fmt.Sprintf("installer exited: %v", err)}
	}
	if !a.prismExeExists() {
		return &task.TaskError{Code: "exe_missing", Message: "installer finished but prismlauncher.exe not found"}
	}
	return ex.Succeed(ctx, "prismlauncher.exe installed under .tools/prism")
}

// LaunchPrismLogin opens the Prism GUI against the portable data dir so the
// user can add their Microsoft account; completion is auto-detected from
// accounts.json by the onboarding step.
func (a *API) LaunchPrismLogin(ctx context.Context) error {
	if err := a.ready(); err != nil {
		return err
	}
	exe := a.prismExe()
	if !a.prismExeExists() {
		// 这是"工具没装"的服务不可用,不是"包不存在"。以前借道 store.ErrNotFound,
		// 到 HTTP 层被兜底翻译成 404 pack_not_found,界面只会说找不到整合包。
		return &DomainError{Status: 503, Code: "prism_not_installed",
			Message: "Prism Launcher 未安装,先在设置里安装外部工具"}
	}
	dir := a.prismDataDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create prism data dir: %w", err)
	}
	cmd := exec.Command(exe, "-d", dir)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch prism: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (a *API) AcknowledgeOnboarding(ctx context.Context, steps map[string]bool, requestID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	for step := range steps {
		switch step {
		case "curseforgeKey", "firstPack", "firstMod", "launcherReady":
			// client-acknowledgeable steps
		case "prismAccount":
			// Deprecated: offline-first launcher does not require Prism/Microsoft login.
			// Field remains in the GET contract as always-true; writes are rejected.
			return &DomainError{Status: 422, Code: "onboarding_step_readonly", Message: "prismAccount is deprecated (offline launch); acknowledge launcherReady instead"}
		default:
			return &DomainError{Status: 422, Code: "onboarding_unknown_step", Message: "unknown onboarding step: " + step}
		}
	}
	for _, step := range []string{"curseforgeKey", "firstPack", "firstMod", "launcherReady"} {
		if !steps[step] {
			continue
		}
		at := a.now().UnixMilli()
		if err := a.repo.WithTx(ctx, func(tx *store.Repository) error {
			if err := tx.AcknowledgeOnboarding(ctx, step, at); err != nil {
				return err
			}
			return tx.AddAudit(ctx, newID("audit"), "", "onboarding.ack", requestID, map[string]any{"step": step}, at)
		}); err != nil {
			return err
		}
	}
	return nil
}
func (a *API) MCVersions(ctx context.Context) ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return []string{"1.21.8", "1.21.1", "1.20.6", "1.20.1", "1.19.2", "1.18.2"}, nil
}

func (a *API) pack(p store.PackRecord, version string) Pack {
	var icon, loaderVersion, description *string
	if p.IconPath != "" {
		icon = &p.IconPath
	}
	if p.LoaderVersion != "" {
		v := p.LoaderVersion
		loaderVersion = &v
	}
	if p.Description != "" {
		v := p.Description
		description = &v
	}
	return Pack{ID: p.ID, Name: p.Name, IconURL: icon, MCVersion: p.MCVersion, Loader: normalizeLoader(p.Loader), LoaderVersion: loaderVersion, Description: description, Status: p.Status, PackVersion: version, CreatedAt: iso(p.CreatedAt), UpdatedAt: iso(p.UpdatedAt)}
}
func validateCreate(i CreatePackInput) error {
	p := store.PackRecord{Name: strings.TrimSpace(i.Name), MCVersion: strings.TrimSpace(i.MCVersion), Loader: i.Loader, LoaderVersion: i.LoaderVersion}
	if err := validatePack(p); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	return nil
}
func validatePack(p store.PackRecord) error {
	if p.Name == "" {
		return errors.New("name is required")
	}
	if len([]rune(p.Name)) > 128 {
		return errors.New("name is too long")
	}
	if p.MCVersion == "" {
		return errors.New("mcVersion is required")
	}
	switch p.Loader {
	case "forge", "neoforge", "fabric", "quilt":
	default:
		return errors.New("loader must be forge, neoforge, fabric, or quilt")
	}
	return nil
}
func normalizeLoader(v string) string {
	switch v {
	case "forge", "neoforge", "fabric", "quilt":
		return v
	default:
		return "forge"
	}
}
func iso(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano) }
func newID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

func repositoryWithReaders(db *sql.DB, readers []*sql.DB) *store.Repository {
	if len(readers) > 0 {
		return store.NewRepositoryWithReader(db, readers[0])
	}
	return store.NewRepository(db)
}
