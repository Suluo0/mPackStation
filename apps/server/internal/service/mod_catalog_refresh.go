package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// DispatchModCatalogRefreshes sends the latest changed members for each pack to
// the normal parser. Event acknowledgement and durable task insertion commit
// together so a service exit cannot lose the refresh.
func (a *API) DispatchModCatalogRefreshes(ctx context.Context) (int, error) {
	if a == nil || a.repo == nil || a.queue == nil {
		return 0, ErrUnavailable
	}
	targets, err := a.repo.ListModCatalogRefreshes(ctx, 40)
	if err != nil {
		return 0, err
	}
	dispatched := 0
	var failures []error
	for _, target := range targets {
		modIDs, err := a.repo.PendingModCatalogRefreshIDs(ctx, target.PackID)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if len(modIDs) == 0 {
			continue
		}
		payload, _ := json.Marshal(packParsePayload{PackID: target.PackID, Batch: true, ModIDs: modIDs, SelectionRefresh: true})
		_, reused, err := a.queue.SubmitWithEffect(ctx, task.SubmitRequest{
			PackID: &target.PackID, Kind: task.KindParseModContent, Title: "更新已变更的模组内容", Payload: payload,
			IdempotencyKey: fmt.Sprintf("mod-catalog-refresh:%s:%d", target.PackID, target.ConfigRevision), MaxAttempts: 3,
		}, func(txCtx context.Context, tx *store.Repository, _ *task.Task, _ bool) error {
			return tx.AcknowledgeModCatalogRefresh(txCtx, target, a.nowMillis())
		})
		if errors.Is(err, store.ErrConflict) || errors.Is(err, task.ErrIdempotencyConflict) {
			continue // The pack changed, or another dispatcher already delivered this revision.
		}
		if err != nil {
			failures = append(failures, err)
		} else if !reused {
			dispatched++
		}
	}
	return dispatched, errors.Join(failures...)
}

var errModCatalogRefreshSuperseded = errors.New("catalog refresh superseded")

// queueSelectionCatalogPublication leaves a newer selection intent to its own
// parser. Use the enqueue transaction to close the gap between this check and
// publication admission, and reuse the same follow-up across parse retries.
func (a *API) queueSelectionCatalogPublication(ctx context.Context, packID string, execution *task.Execution) error {
	payload, _ := json.Marshal(catalogInitPayload{PackID: packID, Locale: a.currentLocale(packID), SelectionRefresh: true})
	_, _, err := a.queue.SubmitWithEffect(ctx, task.SubmitRequest{
		PackID: &packID, Kind: task.KindCatalogInit, Title: "更新物品目录", Payload: payload,
		IdempotencyKey: "mod-catalog-publish:" + execution.Task.ID, MaxAttempts: 3,
	}, func(ctx context.Context, tx *store.Repository, _ *task.Task, _ bool) error {
		owns, err := tx.OwnsModCatalogRefresh(ctx, packID, store.TaskFence{
			ID: execution.Task.ID, Owner: execution.WorkerID, Epoch: execution.Epoch, At: time.Now().UnixMilli(),
		})
		if err != nil {
			return err
		}
		if !owns {
			return task.ErrCommitNotAuthorized
		}
		pending, err := tx.ModCatalogRefreshPending(ctx, packID)
		if err != nil {
			return err
		}
		current, err := tx.CatalogIsCurrent(ctx, packID)
		if err != nil {
			return err
		}
		if pending || current {
			return errModCatalogRefreshSuperseded
		}
		return nil
	})
	if errors.Is(err, errModCatalogRefreshSuperseded) {
		return nil
	}
	return err
}
