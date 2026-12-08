package service

import (
	"context"
	"fmt"
	"time"

	"mpackstation/internal/store"
)

// StartRunSession creates a session for an upcoming launch and marks it live so
// subscribers can attach before the first line arrives.
func (a *API) StartRunSession(ctx context.Context, packID, minecraftDir, versionID string) (*RunSessionState, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	id := newID("rs")
	rec := store.RunSessionRecord{
		ID:           id,
		PackID:       packID,
		MinecraftDir: minecraftDir,
		VersionID:    versionID,
		Status:       "starting",
		StartedAt:    a.nowMillis(),
	}
	if err := a.repo.CreateRunSession(ctx, rec); err != nil {
		return nil, err
	}
	a.RunSessions().StartSession(id)
	return &RunSessionState{
		ID: id, PackID: packID, MinecraftDir: minecraftDir, VersionID: versionID,
		Status: "starting", StartedAt: rec.StartedAt,
	}, nil
}

// MarkRunSessionRunning records the pid once the kernel reported it.
func (a *API) MarkRunSessionRunning(ctx context.Context, id string, pid int) error {
	if err := a.ready(); err != nil {
		return err
	}
	changed, err := a.repo.TransitionRunSessionStatus(ctx, id, []string{"starting"}, "running", pid, nil, nil, "")
	if err != nil || changed {
		return err
	}
	// A fast game can emit exit before LaunchManaged returns. Treat that race as
	// already handled; never resurrect a final state by marking it running.
	rec, err := a.repo.GetRunSession(ctx, id)
	if err != nil {
		return err
	}
	if rec.Status == "running" && rec.PID == pid || isRunSessionTerminal(rec.Status) {
		return nil
	}
	return fmt.Errorf("run session %s cannot transition from %s to running", id, rec.Status)
}

// FinishRunSession closes a session with its exit code. A non-zero code is a
// failed session, which is exactly the signal G-008 was missing: the old path
// reported success as soon as the process existed, crash or not.
func (a *API) FinishRunSession(ctx context.Context, id string, exitCode int, errText string) error {
	if err := a.ready(); err != nil {
		return err
	}
	status := "exited"
	if exitCode != 0 || errText != "" {
		status = "failed"
	}
	now := a.nowMillis()
	code := exitCode
	// pid 要留着：会话结束后运行栏还在展示「这一场是 pid 几」，清成 0 等于
	// 把刚拿到的证据又抹掉。
	pid := 0
	if rec, rerr := a.repo.GetRunSession(ctx, id); rerr == nil {
		pid = rec.PID
	}
	changed, err := a.repo.TransitionRunSessionStatus(ctx, id, []string{"starting", "running", "lost"}, status, pid, &code, &now, errText)
	if err != nil {
		return err
	}
	if !changed {
		rec, err := a.repo.GetRunSession(ctx, id)
		if err != nil {
			return err
		}
		if isRunSessionTerminal(rec.Status) {
			return nil
		}
		return fmt.Errorf("run session %s cannot finish from %s", id, rec.Status)
	}
	a.RunSessions().CloseSession(id)
	return nil
}

// MarkRunSessionLost records that observation ended without proof that the
// game process exited. A later exit from the same observer may refine lost to
// exited/failed; the unknown state is never treated as an exit code.
func (a *API) MarkRunSessionLost(ctx context.Context, id string, pid int, errText string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if rec, err := a.repo.GetRunSession(ctx, id); err == nil && rec.PID > 0 {
		pid = rec.PID
	} else if err != nil {
		return err
	}
	now := a.nowMillis()
	changed, err := a.repo.TransitionRunSessionStatus(ctx, id, []string{"starting", "running"}, "lost", pid, nil, &now, errText)
	if err != nil {
		return err
	}
	if !changed {
		rec, err := a.repo.GetRunSession(ctx, id)
		if err != nil {
			return err
		}
		if isRunSessionTerminal(rec.Status) {
			return nil
		}
		return fmt.Errorf("run session %s cannot mark lost from %s", id, rec.Status)
	}
	a.RunSessions().CloseSession(id)
	return nil
}

func isRunSessionTerminal(status string) bool {
	return status == "exited" || status == "failed" || status == "lost"
}

// ListRunSessions returns the most recent sessions for a pack.
func (a *API) ListRunSessions(ctx context.Context, packID string, limit int) ([]RunSessionState, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	recs, err := a.repo.ListRunSessions(ctx, packID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]RunSessionState, 0, len(recs))
	for _, r := range recs {
		out = append(out, RunSessionState{
			ID: r.ID, PackID: r.PackID, MinecraftDir: r.MinecraftDir, VersionID: r.VersionID,
			PID: r.PID, Status: r.Status, StartedAt: r.StartedAt, EndedAt: r.EndedAt,
			ExitCode: r.ExitCode, Error: r.Error,
			LineCount: a.RunSessions().LineCount(r.ID),
		})
	}
	return out, nil
}

// GetRunSession reads one session, including how many lines it produced.
func (a *API) GetRunSession(ctx context.Context, id string) (RunSessionState, error) {
	if err := a.ready(); err != nil {
		return RunSessionState{}, err
	}
	rec, err := a.repo.GetRunSession(ctx, id)
	if err != nil {
		return RunSessionState{}, err
	}
	return RunSessionState{
		ID: rec.ID, PackID: rec.PackID, MinecraftDir: rec.MinecraftDir, VersionID: rec.VersionID,
		PID: rec.PID, Status: rec.Status, StartedAt: rec.StartedAt, EndedAt: rec.EndedAt,
		ExitCode: rec.ExitCode, Error: rec.Error,
		LineCount: a.RunSessions().LineCount(rec.ID),
	}, nil
}

// RunSessionLines replays output, optionally after a sequence number so the run
// bar can poll incrementally instead of re-rendering the world every tick.
func (a *API) RunSessionLines(ctx context.Context, id string, since int64, limit int) ([]RunSessionLine, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if _, err := a.repo.GetRunSession(ctx, id); err != nil {
		return nil, err
	}
	return a.RunSessions().ReadLines(id, since, limit)
}

// RunSessionReplay returns a bounded replay together with explicit history-gap
// information and a sequence watermark for race-free SSE handoff.
func (a *API) RunSessionReplay(ctx context.Context, id string, since int64, limit int) (RunSessionReplay, error) {
	if err := a.ready(); err != nil {
		return RunSessionReplay{}, err
	}
	if _, err := a.repo.GetRunSession(ctx, id); err != nil {
		return RunSessionReplay{}, err
	}
	return a.RunSessions().ReadReplay(id, since, limit)
}

// StaleRunSessions sweeps sessions that are still marked running but whose
// process is gone (server restarted mid-game, kernel killed by hand). Without
// this the run bar would show a permanently live session.
func (a *API) StaleRunSessions(ctx context.Context, packID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	recs, err := a.repo.ListRunSessions(ctx, packID, 50)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for _, r := range recs {
		if r.Status != "running" && r.Status != "starting" {
			continue
		}
		if r.StartedAt > now-60_000 {
			continue
		}
		if a.RunSessions().LineCount(r.ID) == 0 && r.PID == 0 {
			continue
		}
		// The hub only tracks sessions created in this process; anything else
		// with a started_at in the past cannot still be streaming.
		if a.RunSessions().IsLive(r.ID) {
			continue
		}
		ended := now
		// The server lost its observer; that does not prove the game exited.
		// Keep the PID as evidence and leave exit_code empty.
		_, _ = a.repo.TransitionRunSessionStatus(ctx, r.ID, []string{"starting", "running"}, "lost", r.PID, nil, &ended, "server 重启后会话观察已丢失")
	}
	return nil
}
