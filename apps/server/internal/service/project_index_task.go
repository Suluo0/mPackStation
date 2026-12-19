package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type projectIndexPayload struct {
	RootID        string `json:"rootId"`
	Path          string `json:"path"`
	Revision      string `json:"revision"`
	ParserVersion string `json:"parserVersion"`
	Sequence      int64  `json:"sequence"`
}

// RegisterProjectIndexHandler uses the process queue; the core starts no worker.
func (a *API) RegisterProjectIndexHandler(q *task.Queue) error {
	if a == nil || a.repo == nil || q == nil {
		return ErrUnavailable
	}
	a.SetTaskQueue(q)
	return q.RegisterHandler(task.KindIndex, task.HandlerFunc(a.HandleProjectIndexTask))
}

// DispatchProjectChanges submits one bounded page of durable file events.
// Callers retain the returned sequence to avoid starvation behind failed jobs.
// Idempotency is tied to event and parser semantics, not a whole-pack refresh.
func (a *API) DispatchProjectChanges(ctx context.Context, after int64) (int64, int, error) {
	return a.dispatchProjectChanges(ctx, after, false)
}

func (a *API) dispatchProjectChanges(ctx context.Context, after int64, recoverOnly bool) (int64, int, error) {
	if a == nil || a.repo == nil || a.queue == nil {
		return after, 0, ErrUnavailable
	}
	list := a.repo.ListUnparsedProjectChanges
	if recoverOnly {
		list = a.repo.ListProjectIndexRecovery
	}
	events, err := list(ctx, after, 40)
	if err != nil {
		return after, 0, err
	}
	packs := map[string]store.PackRecord{}
	for _, c := range events {
		pack, ok := packs[c.PackID]
		if !ok {
			pack, err = a.repo.GetPack(ctx, c.PackID)
			if err != nil {
				return after, 0, err
			}
			packs[c.PackID] = pack
		}
		parser := newProjectResourceParser(pack)
		if err := a.submitProjectIndex(ctx, c, parser.Version(), ""); err != nil {
			return after, 0, err
		}
		after = c.Sequence
	}
	return after, len(events), nil
}

func (a *API) submitProjectIndex(ctx context.Context, change store.UnparsedProjectChange, parserVersion, outboxID string) error {
	payload, _ := json.Marshal(projectIndexPayload{RootID: change.RootID, Path: change.Path, Revision: change.Revision, Sequence: change.Sequence, ParserVersion: parserVersion})
	request := task.SubmitRequest{PackID: &change.PackID, Kind: task.KindIndex, Title: "解析文件：" + change.Path, Payload: payload,
		IdempotencyKey: store.NewScopedID("project-index", change.PackID, fmt.Sprintf("%d\x00%s", change.Sequence, parserVersion)), MaxAttempts: 2}
	if outboxID == "" {
		_, _, err := a.queue.Submit(ctx, request)
		return err
	}
	_, _, err := a.queue.SubmitWithEffect(ctx, request, func(txCtx context.Context, tx *store.Repository, _ *task.Task, _ bool) error {
		return tx.AcknowledgeProjectIndexOutbox(txCtx, outboxID, a.now().UnixMilli())
	})
	return err
}

// RunProjectFileDispatcher admits bounded observations of registered project
// files and delivers their durable events to the existing worker queue.
func (a *API) RunProjectFileDispatcher(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var recoveryAfter int64
	var observationCursor store.ProjectObservationCursor
	periodic := true
	for {
		if periodic {
			observationCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			observation, observeErr := a.observeExternalProjectFiles(observationCtx, observationCursor)
			cancel()
			observationCursor = observation.After
			if observeErr != nil && !errors.Is(observeErr, context.DeadlineExceeded) && ctx.Err() == nil {
				slog.Warn("registered project file observation failed", "component", "project_index", "error", observeErr)
			}
		}
		if _, err := a.DispatchProjectIndexOutbox(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("project index outbox dispatch failed", "component", "project_index", "error", err)
		}
		if periodic {
			next, count, err := a.dispatchProjectChanges(ctx, recoveryAfter, true)
			if err != nil && ctx.Err() == nil {
				slog.Warn("project index recovery dispatch failed", "component", "project_index", "error", err)
			}
			recoveryAfter = next
			if err == nil && count == 0 {
				recoveryAfter = 0
			}
		}
		if _, err := a.DispatchModCatalogRefreshes(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("mod catalog dispatch failed", "component", "project_index", "error", err)
		}
		if _, err := a.DispatchProjectCatalogPublications(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("project catalog dispatch failed", "component", "project_index", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			periodic = true
		case <-a.mounts.wake:
			periodic = false
		}
	}
}

// HandleProjectIndexTask accepts one checked parse batch under a live lease.
// Directory publication remains a separate step; task success means parsed.
func (a *API) HandleProjectIndexTask(ctx context.Context, ex *task.Execution) error {
	defer a.wakeProjectDispatcher()
	if a == nil || a.repo == nil || ex == nil || ex.Task == nil || ex.Task.PackID == nil || ex.Task.Kind != task.KindIndex {
		return ErrInvalidArgument
	}
	packID := *ex.Task.PackID
	var input projectIndexPayload
	if err := json.Unmarshal(ex.Task.Payload, &input); err != nil || input.RootID == "" || input.Sequence < 1 || resourcefs.ValidatePath(input.Path) != nil {
		return ErrInvalidArgument
	}
	event, err := a.repo.ProjectFileChange(ctx, packID, input.RootID, input.Sequence)
	if err != nil {
		return err
	}
	if event.Path != input.Path || event.Revision != input.Revision {
		return ErrInvalidArgument
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return err
	}
	parser := newProjectResourceParser(pack)
	if parser.Version() != input.ParserVersion {
		return &task.TaskError{Code: "project_parser_changed", Message: "解析规则已变更，文件将按新规则重新处理"}
	}
	revision, err := a.repo.GetPackConfigRevision(ctx, packID)
	if err != nil {
		return err
	}
	journal, err := store.NewProjectFileJournal(a.repo, packID, input.RootID, a.now)
	if err != nil {
		return err
	}
	sink, err := store.NewProjectParseStore(journal, store.ProjectParseLease{TaskID: ex.Task.ID, Owner: ex.WorkerID, Epoch: ex.Epoch, ConfigRevision: revision})
	if err != nil {
		return err
	}
	superseded, err := sink.SupersedeProjectChange(ctx, input.Sequence)
	if err != nil {
		return projectIndexError(err)
	}
	if superseded {
		return ex.Progress(ctx, 100, "文件已变化，跳过旧版本任务")
	}
	binding, err := a.repo.ProjectRoot(ctx, packID, input.RootID)
	if err != nil {
		return err
	}
	if pack.InstanceDir == "" || filepath.Clean(pack.InstanceDir) != binding.Directory {
		return resourcefs.ErrConflict
	}
	limit := int64(modContentMaxJarBytes)
	if parser.Supports(input.Path) {
		limit = parser.MaxInputBytes()
	}
	root, err := blobstore.OpenProjectRoot(binding.Directory, resourcefs.Options{MaxFileBytes: limit})
	if err != nil {
		return projectIndexError(err)
	}
	project, err := resourcefs.NewParsingProject(input.RootID, root, sink, parser)
	if err != nil {
		_ = root.Close()
		return err
	}
	defer project.Close()
	// The metadata pass bounds memory and rejects a newer external file before
	// the parser runs. The core rechecks content after parsing and SQL checks the
	// registered input plus lease again when accepting the batch.
	f, err := project.Inspect(ctx, input.Path, input.Revision)
	if err != nil {
		return projectIndexError(err)
	}
	if parser.Supports(input.Path) {
		err = project.IndexFile(ctx, input.Path)
	} else {
		parseEnvironment, envErr := resourcefs.ParseEnvironmentFor(parser)
		if envErr != nil {
			return envErr
		}
		err = sink.PublishFileWithEnvironment(ctx, input.RootID, f, parser.Version(), parseEnvironment, nil)
	}
	return projectIndexError(err)
}

func projectIndexError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrParseLeaseLost):
		return task.ErrLeaseLost
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, errProjectJSON), errors.Is(err, errProjectRecipe):
		return &task.TaskError{Code: "project_resource_invalid", Message: "资源定义无法解析，请检查文件内容"}
	case errors.Is(err, resourcefs.ErrTooLarge):
		return &task.TaskError{Code: "project_resource_too_large", Message: "资源文件超过单文件解析限制"}
	case resourcefs.IsConflict(err):
		return &task.TaskError{Code: "project_input_changed", Message: "文件或项目设置已变化，稍后重新解析", Retryable: true}
	default:
		return err
	}
}

const projectCatalogKeyPrefix = "project-recipes:"

// DispatchProjectCatalogPublications runs after the parse dispatcher. Durable
// project changes and tombstones remain the scheduling facts across restarts.
func (a *API) DispatchProjectCatalogPublications(ctx context.Context) (int, error) {
	if a == nil || a.repo == nil || a.queue == nil {
		return 0, ErrUnavailable
	}
	targets, err := a.repo.ListProjectCatalogPublications(ctx, projectCatalogKeyPrefix, 40)
	if err != nil {
		return 0, err
	}
	for index, target := range targets {
		payload, _ := json.Marshal(catalogInitPayload{PackID: target.PackID, Locale: a.currentLocale(target.PackID)})
		_, _, err := a.queue.Submit(ctx, task.SubmitRequest{PackID: &target.PackID,
			Kind: task.KindCatalogInit, Title: "刷新项目资源目录", Payload: payload,
			IdempotencyKey: fmt.Sprintf("%s%s:%d", projectCatalogKeyPrefix, target.PackID, target.ConfigRevision), MaxAttempts: 3})
		if err != nil {
			return index, err
		}
	}
	return len(targets), nil
}

func (a *API) wakeProjectDispatcher() {
	if a == nil || a.mounts == nil {
		return
	}
	select {
	case a.mounts.wake <- struct{}{}:
	default:
	}
}

// NotifyCatalogWorkerDone retries pending project changes that arrived
// between publishing a view and retiring the previous queue lease.
func (a *API) NotifyCatalogWorkerDone() { a.wakeProjectDispatcher() }
