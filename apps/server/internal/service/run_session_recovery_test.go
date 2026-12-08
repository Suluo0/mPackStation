package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"mpackstation/internal/service/launcher"
	"mpackstation/internal/task"
)

func TestSameInstanceLaunchIsAdmittedOnceAcrossModes(t *testing.T) {
	ctx := context.Background()
	calls := 0
	var owner launcher.ManagedHandlers
	runner := &admissionRunner{launch: func(_ context.Context, _ launcher.LaunchSpec, handlers launcher.ManagedHandlers) (launcher.LaunchStart, error) {
		calls++
		owner = handlers
		return launcher.LaunchStart{PID: 42, Managed: true}, nil
	}}
	a, q, first, _ := admissionFixture(t, task.KindLauncherLaunch, runner)
	var next LauncherLaunchPayload
	if err := json.Unmarshal(first.Payload, &next); err != nil {
		t.Fatal(err)
	}
	next.AIDebug = true
	payload, _ := json.Marshal(next)
	second, _, err := q.Submit(ctx, task.SubmitRequest{
		Kind: task.KindLauncherLaunch, PackID: first.PackID, Title: "debug", Payload: payload, MaxAttempts: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, worker := range []string{"normal", "debug"} {
		if _, err := q.RunOnce(ctx, worker); err != nil {
			t.Fatal(err)
		}
	}
	failed, err := q.Get(ctx, second.ID)
	if err != nil || failed.Status != task.StatusFailed || calls != 1 {
		t.Fatalf("duplicate launch(s) or missing conflict: calls=%d task=%+v err=%v", calls, failed, err)
	}
	sessions, err := a.repo.ListOpenRunSessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].Status != "running" {
		t.Fatalf("unexpected sessions %+v %v", sessions, err)
	}
	owner.OnExit(0)
	third, _, err := q.Submit(ctx, task.SubmitRequest{
		Kind: task.KindLauncherLaunch, PackID: first.PackID, Title: "reopen", Payload: payload, MaxAttempts: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(ctx, "reopen"); err != nil {
		t.Fatal(err)
	}
	reopened, err := q.Get(ctx, third.ID)
	if err != nil || reopened.Status != task.StatusSucceeded || calls != 2 {
		t.Fatalf("reopen did not run after observed exit: calls=%d task=%+v err=%v", calls, reopened, err)
	}
}

func TestUnverifiableSessionCanBeReleasedOnlyByConfirmation(t *testing.T) {
	ctx := context.Background()
	runner := &admissionRunner{launch: func(context.Context, launcher.LaunchSpec, launcher.ManagedHandlers) (launcher.LaunchStart, error) {
		return launcher.LaunchStart{}, errors.New("launcher disconnected")
	}}
	a, q, _, _ := admissionFixture(t, task.KindLauncherLaunch, runner)
	if _, err := q.RunOnce(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	sessions, err := a.ListRunSessions(ctx, "pack-a", 10)
	if err != nil || len(sessions) != 1 || sessions[0].Status != "lost" || !sessions[0].CanConfirmClosed {
		t.Fatalf("unverifiable sessions = %+v, err = %v", sessions, err)
	}
	first := sessions[0]
	if _, err := a.StopRunSession(ctx, first.ID); err == nil {
		t.Fatal("unsafe stop accepted")
	}
	if err := checkOpenInstanceSession(ctx, a.repo, first.MinecraftDir); err == nil {
		t.Fatal("unverified session did not block another launch")
	}
	closed, err := a.ConfirmRunSessionClosed(ctx, first.ID)
	if err != nil || closed.Status != "exited" || closed.ExitCode != nil || closed.CanConfirmClosed {
		t.Fatalf("manual closure invented exit evidence: %+v, %v", closed, err)
	}
	if err := checkOpenInstanceSession(ctx, a.repo, first.MinecraftDir); err != nil {
		t.Fatalf("confirmed closure did not release instance: %v", err)
	}
}
