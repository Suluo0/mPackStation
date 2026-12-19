package service

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
	"mpackstation/internal/workgate"
)

// A receipt contains only identities and counters. No ZIP buffer, parsed
// tree or open handle may wait for a writer or follow a batch into SQLite.
type sourceReceipt struct {
	mod, previous store.PackModRecord
	adopt, force  bool
	selection     store.PackScopedSelection
	jar           store.JarIndexRecord
	parse         store.ScopedParse
	run           store.ModContentRunRecord
}

func (r sourceReceipt) publish(ctx context.Context, tx *store.Repository) error {
	mod := r.mod
	current, err := tx.GetPackModInPack(ctx, mod.PackID, mod.ID)
	if err != nil {
		return err
	}
	if current.Source != r.previous.Source || catalogRelevantModChange(r.previous, current) {
		return &task.TaskError{Code: "selection_write_failed", Message: "selected mod changed while its archive was being read"}
	}
	mod.Category, mod.Description, mod.Required = current.Category, current.Description, current.Required
	bind := func() error {
		if r.adopt {
			if err := tx.SetPackModPlatform(ctx, mod.PackID, mod.ID, mod.Source, mod.ProjectID, mod.VersionID, mod.UpdatedAt); err != nil {
				return err
			}
		}
		if err := tx.UpsertJarIndex(ctx, r.jar); err != nil {
			return err
		}
		if err := tx.UpdatePackMod(ctx, mod); err != nil {
			return err
		}
		return tx.EnsurePackSelection(ctx, r.selection)
	}
	if err := bind(); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return &task.TaskError{Code: "duplicate_mod_identity", Message: "the same mod id already exists in this pack"}
		}
		return &task.TaskError{Code: "selection_write_failed", Message: err.Error()}
	}
	if !r.force {
		if _, current, err := currentSourceRun(ctx, tx, mod, r.parse.EnvironmentSHA256); err != nil || current {
			return err
		}
	}
	// Selection changes can advance the config revision. Pin the value
	// inside this transaction, after binding this exact measured source.
	r.parse.ConfigRevision, err = tx.GetPackConfigRevision(ctx, mod.PackID)
	if err != nil {
		return err
	}
	detail := map[string]any{"mod_id": mod.ID, "sha1": mod.SHA1, "parsed_count": r.run.ParsedCount, "dynamic_count": r.run.DynamicCount, "error_count": r.run.ErrorCount}
	if err = tx.PublishModContentParse(ctx, r.parse, nil, r.run, "task:"+r.parse.TaskID, detail); err != nil {
		return &task.TaskError{Code: "db_error", Message: "failed to persist extracted content: " + err.Error()}
	}
	return nil
}

func (a *API) recordReceiptFailure(ctx context.Context, r sourceReceipt, err error) {
	var failure *task.TaskError
	if errors.As(err, &failure) && failure.Code == "db_error" {
		a.finishModContentRun(ctx, r.run.ID, r.run.PackID, r.run.ModID, r.run.SHA1, "failed", 0, 0, 0, 0, "database write failed", r.run.StartedAt)
	}
}

// Reserve the semantic lane once. Four scans feed a single bounded writer.
// A savepoint isolates each failed selection. No queue or network call runs
// inside the transaction, and progress follows the commit.
func (a *API) parseBatch(ctx context.Context, mods []store.PackModRecord, taskID string, force bool, progress func(int)) ([]error, error) {
	if len(mods) == 0 {
		return nil, nil
	}
	if err := semanticWork.Acquire(ctx, semanticWorkBudget); err != nil {
		return nil, err
	}
	defer semanticWork.Release(semanticWorkBudget)
	ctx, stop := context.WithCancel(ctx)
	const chunkSize = 12
	type scan struct {
		i       int
		receipt sourceReceipt
		err     error
	}
	jobs := make(chan int, len(mods))
	for i := range mods {
		jobs <- i
	}
	close(jobs)
	results := make(chan scan, chunkSize)
	var workers sync.WaitGroup
	defer func() { stop(); workers.Wait() }()
	for range min(runtime.GOMAXPROCS(0), 4, len(mods)) {
		workers.Go(func() {
			for i := range jobs {
				mod := mods[i]
				result := scan{i: i}
				result.err = workgate.Checkpoint(ctx)
				if result.err == nil {
					_, result.err = a.scanSelected(ctx, mod.PackID, mod.ID, taskID, nil, force, "zh_cn", &result.receipt)
				}
				select {
				case results <- result:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	failures := make([]error, len(mods))
	var batch []scan
	for done := 1; done <= len(mods); done++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case result := <-results:
			batch = append(batch, result)
		}
		if len(batch) < chunkSize && done < len(mods) {
			continue
		}
		err := workgate.RetryWhenIdle(ctx, func(commit context.Context) error {
			return a.repo.WithTx(commit, func(tx *store.Repository) error {
				for _, s := range batch {
					if err := commit.Err(); err != nil {
						return err
					}
					failures[s.i] = s.err
					if s.err != nil || s.receipt.run.ID == "" {
						continue
					}
					failures[s.i] = tx.WithTx(commit, func(one *store.Repository) error {
						return s.receipt.publish(commit, one)
					})
				}
				return commit.Err()
			})
		})
		if err != nil {
			return nil, fmt.Errorf("commit parsed sources: %w", err)
		}
		for i, s := range batch {
			if s.err == nil && failures[s.i] != nil {
				a.recordReceiptFailure(ctx, s.receipt, failures[s.i])
			}
			if progress != nil {
				progress(done - len(batch) + i + 1)
			}
		}
		batch = batch[:0]
	}
	return failures, ctx.Err()
}
