package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mpackstation/internal/store"
)

// CleanupProjectWrites removes only private files from completed write intents.
// The original operation remains available for idempotency and audit.
func (a *API) CleanupProjectWrites(ctx context.Context) (int, error) {
	if a == nil || a.repo == nil {
		return 0, ErrUnavailable
	}
	due, err := a.repo.DueProjectWriteCleanup(ctx, a.now().UnixMilli(), 16)
	if err != nil {
		return 0, err
	}
	cleaned := 0
	var failures []error
	for _, candidate := range due {
		if err := ctx.Err(); err != nil {
			return cleaned, errors.Join(append(failures, err)...)
		}
		if err := a.cleanupProjectWrite(ctx, candidate); err != nil {
			root, op := candidate.Root, candidate.Operation
			delayErr := a.repo.DelayProjectWriteCleanup(ctx, root.PackID, root.ID, op.ID, a.now().Add(time.Minute).UnixMilli())
			failures = append(failures, fmt.Errorf("cleanup completed write %s: %w", op.ID, errors.Join(err, delayErr)))
			continue
		}
		cleaned++
	}
	return cleaned, errors.Join(failures...)
}

func (a *API) cleanupProjectWrite(ctx context.Context, candidate store.ProjectWriteCleanup) error {
	binding := candidate.Root
	root, project, err := a.openBoundProject(ctx, binding.PackID, binding.ID, binding.Directory, binding.Writable)
	if err != nil {
		return err
	}
	defer project.Close()
	if err := root.FinishWrite(candidate.Operation); err != nil {
		return err
	}
	journal, err := store.NewProjectFileJournal(a.repo, binding.PackID, binding.ID, a.now)
	if err != nil {
		return err
	}
	return journal.MarkWriteCleanup(ctx, binding.ID, candidate.Operation.ID)
}
