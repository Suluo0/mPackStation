package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// ProjectFileRecoveryReport is the lifecycle verdict the startup sweep reached for one
// project root. Status is "clear" once its durable intents have been replayed, or "blocked"
// with a reason when the disk and the journal cannot both be believed; it is never a retry
// count, because a root whose conflict no one has resolved stays blocked until someone does.
type ProjectFileRecoveryReport struct {
	PackID, RootID           string
	Status, Reason, Detail   string
	Writes, Renames, Deletes int
	Applied                  int
}

// RecoverProjectFiles is the host's lifecycle entry point for project file recovery. It
// reconciles every root still holding an unacknowledged write, move or removal intent, plus
// every root whose previous verdict still refuses it, and returns one report per root. It is
// the reason a prepared intent can be trusted: the store refuses to admit new work to a root
// the sweep has marked reconciling or blocked, so a crash between staging and acknowledgement
// is always finished by this call rather than overtaken by newer work on the same path.
//
// The returned error is the sweep's own failure to enumerate intents or record a verdict.
// A conflicted root is not an error: it is a status, and one unopenable disk must not stop
// the remaining roots from being reconciled in the same pass.
func (a *API) RecoverProjectFiles(ctx context.Context) ([]ProjectFileRecoveryReport, error) {
	if a == nil || a.repo == nil {
		return nil, ErrUnavailable
	}
	directoryRecoveryErr := a.recoverDirectoryCreates(ctx)
	roots, err := a.repo.UnfinishedProjectFileRoots(ctx)
	if err != nil {
		return nil, err
	}
	verdicts, err := a.repo.UnresolvedProjectFileRecoveries(ctx)
	if err != nil {
		return nil, err
	}
	pending := make(map[string]store.ProjectFileUnfinishedRoot, len(roots)+len(verdicts))
	order := make([]string, 0, len(roots)+len(verdicts))
	admit := func(packID, rootID string, counts store.ProjectFileUnfinishedRoot) {
		key := packID + "\x00" + rootID
		// A root listed twice keeps its intent counts: what this pass found to replay is the
		// number the verdict has to account for, not the empty scope a stale verdict brings.
		if _, seen := pending[key]; seen {
			return
		}
		pending[key] = counts
		order = append(order, key)
	}
	for _, unfinished := range roots {
		admit(unfinished.PackID, unfinished.RootID, unfinished)
	}
	for _, verdict := range verdicts {
		admit(verdict.PackID, verdict.RootID, store.ProjectFileUnfinishedRoot{PackID: verdict.PackID, RootID: verdict.RootID})
	}
	reports := make([]ProjectFileRecoveryReport, 0, len(order))
	failures := []error{directoryRecoveryErr}
	for _, key := range order {
		unfinished := pending[key]
		report := ProjectFileRecoveryReport{PackID: unfinished.PackID, RootID: unfinished.RootID, Writes: unfinished.Writes, Renames: unfinished.Renames, Deletes: unfinished.Deletes}
		started := a.now().UnixMilli()
		// The verdict is recorded before the disk is touched. A save submitted while this
		// pass runs then meets the recovery reason instead of racing the replay it is about
		// to lose, and a root the sweep cannot even mark stays exactly as it was found.
		if err = a.repo.SetProjectFileRecovery(ctx, store.ProjectFileRecoveryRecord{PackID: report.PackID, RootID: report.RootID, Status: "reconciling", Writes: report.Writes, Renames: report.Renames, Deletes: report.Deletes, StartedAt: started, UpdatedAt: a.now().UnixMilli()}); err != nil {
			report.Status, report.Reason, report.Detail = "blocked", "infrastructure_error", projectFileRecoveryDetail(err)
			reports = append(reports, report)
			failures = append(failures, fmt.Errorf("project file recovery of %s: %w", report.RootID, err))
			continue
		}
		report.Status, report.Reason, report.Detail, report.Applied = a.recoverProjectRoot(ctx, unfinished)
		verdict := store.ProjectFileRecoveryRecord{PackID: report.PackID, RootID: report.RootID, Status: report.Status, Reason: report.Reason, Detail: report.Detail, Writes: report.Writes, Renames: report.Renames, Deletes: report.Deletes, Applied: report.Applied, StartedAt: started, UpdatedAt: a.now().UnixMilli()}
		if err = a.repo.SetProjectFileRecovery(ctx, verdict); err != nil {
			failures = append(failures, fmt.Errorf("record project file recovery of %s: %w", report.RootID, err))
			// A verdict the store would not hold is worse than an unreported one: the root is
			// still marked reconciling, so say so rather than leaving the report claiming a
			// result nothing persisted.
			report.Status, report.Reason, report.Detail, report.Applied = verdict.Status, verdict.Reason, verdict.Detail, verdict.Applied
		}
		reports = append(reports, report)
	}
	return reports, errors.Join(failures...)
}

// recoverProjectRoot replays one root's intents and classifies what happened. Only a failed
// replay can block a root: a verdict that outlives its intents with nothing left to reconcile
// would refuse this directory forever. The applied count is measured rather than assumed,
// because a pass that stopped at a conflict still replayed whatever came before it.
func (a *API) recoverProjectRoot(ctx context.Context, unfinished store.ProjectFileUnfinishedRoot) (status, reason, detail string, applied int) {
	if failure := a.replayProjectRoot(ctx, unfinished); failure != nil {
		status, reason, detail = "blocked", "infrastructure_error", projectFileRecoveryDetail(failure)
		if resourcefs.IsConflict(failure) {
			reason = "external_conflict"
		}
		return
	}
	status = "clear"
	journal, err := store.NewProjectFileJournal(a.repo, unfinished.PackID, unfinished.RootID, a.now)
	if err != nil {
		return
	}
	counts, err := pendingProjectIntents(ctx, journal, unfinished.RootID)
	if err != nil {
		return
	}
	applied = unfinished.Writes + unfinished.Renames + unfinished.Deletes - counts[0] - counts[1] - counts[2]
	return
}

// replayProjectRoot opens the directory the root is bound to and lets the module settle every
// unacknowledged intent against it. A handle that could not be closed is not a recovery
// failure: the intents are already acknowledged by then, and refusing to start would hide that.
func (a *API) replayProjectRoot(ctx context.Context, unfinished store.ProjectFileUnfinishedRoot) error {
	bound, err := a.repo.ProjectRoot(ctx, unfinished.PackID, unfinished.RootID)
	if err != nil {
		return err
	}
	_, p, err := a.openBoundProject(ctx, unfinished.PackID, unfinished.RootID, bound.Directory, bound.Writable)
	if err != nil {
		return err
	}
	recoveryErr := p.Recover(ctx)
	_ = p.Close()
	return recoveryErr
}

func pendingProjectIntents(ctx context.Context, journal *store.ProjectFileJournal, rootID string) ([3]int, error) {
	var counts [3]int
	writes, err := journal.Pending(ctx, rootID)
	if err != nil {
		return counts, err
	}
	renames, err := journal.PendingRenames(ctx, rootID)
	if err != nil {
		return counts, err
	}
	deletes, err := journal.PendingDeletes(ctx, rootID)
	if err != nil {
		return counts, err
	}
	counts[0], counts[1], counts[2] = len(writes), len(renames), len(deletes)
	return counts, nil
}

// projectFileRecoveryDetail keeps a reportable cause within the column's bound without
// cutting a multi-byte character in half.
func projectFileRecoveryDetail(err error) string {
	message := fmt.Sprintf("project file recovery: %v", err)
	if runes := []rune(message); len(runes) > 512 {
		message = string(runes[:512])
	}
	return message
}
