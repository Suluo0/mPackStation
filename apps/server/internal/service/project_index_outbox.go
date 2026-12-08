package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

var errInvalidProjectIndexEvent = errors.New("invalid project index event")

// DispatchProjectIndexOutbox delivers project file changes to the local parser
// queue. Durable enqueue and the delivery acknowledgement share one commit.
func (a *API) DispatchProjectIndexOutbox(ctx context.Context) (int, error) {
	if a == nil || a.repo == nil || a.queue == nil {
		return 0, ErrUnavailable
	}
	events, err := a.repo.PendingProjectIndexOutbox(ctx, a.now().UnixMilli(), 32)
	if err != nil {
		return 0, err
	}
	count := 0
	var failures []error
	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return count, errors.Join(append(failures, err)...)
		}
		if err := a.deliverProjectIndexEvent(ctx, event); err != nil {
			now := a.now()
			var next error
			if errors.Is(err, errInvalidProjectIndexEvent) {
				next = a.repo.QuarantineProjectIndexOutbox(ctx, event.ID, event.Attempts, now.UnixMilli())
			} else {
				delay := min(time.Hour, time.Minute<<(min(event.Attempts, 6)))
				next = a.repo.DelayProjectIndexOutbox(ctx, event.ID, event.Attempts, now.UnixMilli(), now.Add(delay).UnixMilli(), "project_index_enqueue_failed")
			}
			failures = append(failures, fmt.Errorf("deliver project index outbox %s: %w", event.ID, errors.Join(err, next)))
			continue
		}
		count++
	}
	return count, errors.Join(failures...)
}

func (a *API) deliverProjectIndexEvent(ctx context.Context, event store.ProjectIndexOutboxEvent) error {
	if event.PackID == "" {
		return a.repo.AcknowledgeProjectIndexOutbox(ctx, event.ID, a.now().UnixMilli())
	}
	var input projectIndexPayload
	if err := json.Unmarshal(event.Payload, &input); err != nil {
		return errors.Join(errInvalidProjectIndexEvent, err)
	}
	if input.RootID == "" || input.Sequence < 1 || resourcefs.ValidatePath(input.Path) != nil {
		return errInvalidProjectIndexEvent
	}
	change, pending, err := a.repo.ProjectIndexOutboxChange(ctx, event.PackID, input.Sequence)
	if errors.Is(err, store.ErrNotFound) {
		return a.repo.AcknowledgeProjectIndexOutbox(ctx, event.ID, a.now().UnixMilli())
	}
	if err != nil {
		return err
	}
	if change.RootID != input.RootID || change.Path != input.Path || change.Revision != input.Revision {
		return errInvalidProjectIndexEvent
	}
	if !pending {
		return a.repo.AcknowledgeProjectIndexOutbox(ctx, event.ID, a.now().UnixMilli())
	}
	pack, err := a.repo.GetPack(ctx, change.PackID)
	if err != nil {
		return err
	}
	return a.submitProjectIndex(ctx, change, newProjectResourceParser(pack).Version(), event.ID)
}
