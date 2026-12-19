package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"mpackstation/internal/service/launcher"
	"mpackstation/internal/store"
)

var openRunStates = []string{"starting", "running", "lost"}

func readSessionProof(path string) ([]byte, error) {
	stat, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > 1024 {
		return nil, errors.New("invalid game session proof")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, 1025))
}

func (a *API) gameIdentity(rec store.RunSessionRecord) (launcher.GameIdentity, error) {
	var identity launcher.GameIdentity
	if !runSessionIDPattern.MatchString(rec.ID) {
		return identity, ErrInvalidRunSessionID
	}
	data, err := readSessionProof(a.RunSessions().identityPath(rec.ID))
	if err != nil {
		return identity, err
	}
	if err := json.Unmarshal(data, &identity); err != nil {
		return identity, err
	}
	if identity.PID <= 0 || identity.Created == 0 || (rec.PID != 0 && rec.PID != identity.PID) {
		return identity, errors.New("game session identity does not match")
	}
	return identity, nil
}

func (a *API) exitProof(id string) *int {
	if !runSessionIDPattern.MatchString(id) {
		return nil
	}
	path := strings.TrimSuffix(a.RunSessions().identityPath(id), ".identity") + ".exit"
	data, err := readSessionProof(path)
	if err != nil {
		return nil
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return nil
	}
	return &code
}

// refreshRunSession combines the current stream owner with durable process
// evidence. A recovered process can be controlled while its old logs are replayed.
func (a *API) refreshRunSession(ctx context.Context, rec store.RunSessionRecord) (RunSessionState, error) {
	hub := a.RunSessions()
	observing := hub.IsLive(rec.ID)
	canStop, canConfirm := false, false
	switch rec.Status {
	case "starting", "running", "lost":
		identity, identityErr := a.gameIdentity(rec)
		if identityErr == nil {
			alive, inspectErr := launcher.InspectGame(identity, false)
			if inspectErr == nil && alive {
				canStop = true
				if !observing && rec.Status != "running" {
					if _, err := a.repo.TransitionRunSessionStatus(ctx, rec.ID, openRunStates, "running", identity.PID, nil, nil, ""); err != nil {
						return RunSessionState{}, err
					}
				}
			} else if inspectErr == nil && !observing {
				if err := a.finishRecoveredSession(ctx, rec.ID, identity.PID, a.exitProof(rec.ID)); err != nil {
					return RunSessionState{}, err
				}
			}
		}
		if !observing && !canStop && runSessionIDPattern.MatchString(rec.ID) {
			if code := a.exitProof(rec.ID); code != nil {
				if err := a.finishRecoveredSession(ctx, rec.ID, rec.PID, code); err != nil {
					return RunSessionState{}, err
				}
			} else if rec.StartedAt < hub.bornAt.UnixMilli() || rec.StartedAt <= a.nowMillis()-int64((3*time.Minute)/time.Millisecond) || rec.Status == "lost" {
				if err := a.MarkRunSessionLost(ctx, rec.ID, rec.PID, "无法核实游戏进程"); err != nil {
					return RunSessionState{}, err
				}
				canConfirm = identityErr != nil
			}
		}
		latest, err := a.repo.GetRunSession(ctx, rec.ID)
		if err != nil {
			return RunSessionState{}, err
		}
		rec = latest
	}
	return RunSessionState{
		ID: rec.ID, PackID: rec.PackID, MinecraftDir: rec.MinecraftDir, VersionID: rec.VersionID,
		PID: rec.PID, Status: rec.Status, StartedAt: rec.StartedAt, EndedAt: rec.EndedAt,
		ExitCode: rec.ExitCode, Error: rec.Error, LineCount: hub.LineCount(rec.ID),
		Observing:        observing && (rec.Status == "starting" || rec.Status == "running"),
		CanStop:          canStop && (rec.Status == "starting" || rec.Status == "running"),
		CanConfirmClosed: canConfirm && rec.Status == "lost",
		StoppedByUser:    rec.Status == "exited" && rec.ExitCode != nil && launcher.IsGameStop(*rec.ExitCode),
	}, nil
}

func (a *API) finishRecoveredSession(ctx context.Context, id string, pid int, code *int) error {
	now := a.nowMillis()
	status := "exited"
	if code != nil && *code != 0 && !launcher.IsGameStop(*code) {
		status = "failed"
	}
	changed, err := a.repo.TransitionRunSessionStatus(ctx, id, openRunStates, status, pid, code, &now, "")
	if changed {
		a.RunSessions().CloseSession(id)
	}
	return err
}

// StopRunSession terminates only the game whose persisted process identity is
// still valid. Client requests never supply a PID or an executable path.
func (a *API) StopRunSession(ctx context.Context, id string) (RunSessionState, error) {
	state, err := a.GetRunSession(ctx, id)
	if err != nil || state.Status == "exited" || state.Status == "failed" {
		return state, err
	}
	rec, err := a.repo.GetRunSession(ctx, id)
	if err != nil {
		return RunSessionState{}, err
	}
	identity, err := a.gameIdentity(rec)
	if err != nil {
		return RunSessionState{}, &DomainError{Status: 409, Code: "run_session_identity_unknown", Message: "无法核实游戏进程，请在游戏窗口中退出"}
	}
	if _, err := launcher.InspectGame(identity, true); err != nil {
		return RunSessionState{}, &DomainError{Status: 409, Code: "run_session_stop_failed", Message: "无法结束游戏进程，请在游戏窗口中退出", Wrapped: err}
	}
	return a.GetRunSession(ctx, id)
}

// ConfirmRunSessionClosed releases an unverifiable legacy/interrupted session
// only after the operator has checked the game window. It never signals a PID.
func (a *API) ConfirmRunSessionClosed(ctx context.Context, id string) (RunSessionState, error) {
	state, err := a.GetRunSession(ctx, id)
	if err != nil || state.Status == "exited" || state.Status == "failed" {
		return state, err
	}
	if !state.CanConfirmClosed {
		return RunSessionState{}, &DomainError{Status: 409, Code: "run_session_still_open", Message: "游戏仍可能运行，请先关闭游戏"}
	}
	now := a.nowMillis()
	if _, err := a.repo.TransitionRunSessionStatus(ctx, id, []string{"lost"}, "exited", state.PID, nil, &now, ""); err != nil {
		return RunSessionState{}, err
	}
	return a.GetRunSession(ctx, id)
}
