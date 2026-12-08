package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/store"
)

func TestRunSessionStatusTransitionsPreserveExitAndUnknownEvidence(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db)
	ctx := context.Background()

	fast, err := a.StartRunSession(ctx, "", t.TempDir(), "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.FinishRunSession(ctx, fast.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.MarkRunSessionRunning(ctx, fast.ID, 1234); err != nil {
		t.Fatalf("late MarkRunning should be harmless: %v", err)
	}
	got, err := a.GetRunSession(ctx, fast.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "exited" || got.PID != 0 || got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("quick exit was overwritten: %+v", got)
	}

	lost, err := a.StartRunSession(ctx, "", t.TempDir(), "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MarkRunSessionRunning(ctx, lost.ID, 5678); err != nil {
		t.Fatal(err)
	}
	if err := a.MarkRunSessionLost(ctx, lost.ID, 0, "observer disconnected"); err != nil {
		t.Fatal(err)
	}
	got, err = a.GetRunSession(ctx, lost.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "lost" || got.PID != 5678 || got.ExitCode != nil {
		t.Fatalf("lost state must keep PID and unknown exit: %+v", got)
	}
	// The original observer can later deliver its real protocol exit, refining
	// lost without pretending that the game exited when observation was lost.
	if err := a.FinishRunSession(ctx, lost.ID, 7, ""); err != nil {
		t.Fatal(err)
	}
	got, err = a.GetRunSession(ctx, lost.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "failed" || got.PID != 5678 || got.ExitCode == nil || *got.ExitCode != 7 {
		t.Fatalf("real exit did not refine lost: %+v", got)
	}
}

func TestSubscriberCannotHideUnobservedStartingSessionAfterRestart(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "run-session.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := New(db)
	rec := store.RunSessionRecord{
		ID: "rs-restarted-pidless", MinecraftDir: t.TempDir(), VersionID: "1.21.1",
		Status: "starting", StartedAt: time.Now().Add(-time.Minute).UnixMilli(),
	}
	if err := app.repo.CreateRunSession(ctx, rec); err != nil {
		t.Fatal(err)
	}
	ch, close := app.RunSessions().Subscribe(rec.ID)
	defer close()
	if app.RunSessions().IsLive(rec.ID) {
		t.Fatal("a browser subscription fabricated a process observer")
	}
	session, err := app.GetRunSession(ctx, rec.ID)
	if err != nil || session.Status != "lost" || session.Observing || session.ExitCode != nil || !session.CanConfirmClosed {
		t.Fatalf("PID-less session after restart = %+v, %v", session, err)
	}
	select {
	case _, open := <-ch:
		if open {
			t.Fatal("unobserved session unexpectedly emitted a live log")
		}
	default:
		t.Fatal("a lost session left the stream unsignaled")
	}
}
