package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"mpackstation/internal/service/launcher"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type admissionRunner struct {
	launch  func(context.Context, launcher.LaunchSpec, launcher.ManagedHandlers) (launcher.LaunchStart, error)
	install func() (json.RawMessage, error)
}

func (r *admissionRunner) LaunchManaged(ctx context.Context, p launcher.LaunchSpec, h launcher.ManagedHandlers) (launcher.LaunchStart, error) {
	return r.launch(ctx, p, h)
}
func (r *admissionRunner) Install(context.Context, string, string, string, string, string, string, launcher.PhaseHandler) (json.RawMessage, error) {
	return r.install()
}
func (r *admissionRunner) InstallFromMrpack(context.Context, string, string, string, string, launcher.PhaseHandler) (json.RawMessage, error) {
	return r.install()
}

func admissionFixture(t *testing.T, kind task.Kind, runner *admissionRunner) (*API, *task.Queue, *task.Task, *sql.DB) {
	t.Helper()
	db, p7, _, _ := independentSharedService(t)
	dir := t.TempDir()
	a := &API{repo: p7.repo, now: time.Now, dataDir: dir, sessions: NewRunSessionHub(dir), launcherFactory: func(string) (launcherTaskRunner, bool) { return runner, true }}
	reg := task.NewRegistry()
	handler := a.HandleLauncherLaunchTask
	var payload any = LauncherLaunchPayload{Version: "1.20.1", PackID: "pack-a", Username: "fixture", AccountType: "offline", MinecraftDir: dir, XmsMB: 512, XmxMB: 1024, JvmArgs: []string{"-XX:+UseG1GC"}}
	if kind == task.KindLauncherInstall {
		handler = a.HandleLauncherInstallTask
		payload = LauncherInstallPayload{Version: "1.20.1", PackID: "pack-a", MinecraftDir: dir}
	}
	if err := reg.Register(kind, task.HandlerFunc(handler)); err != nil {
		t.Fatal(err)
	}
	q, err := task.NewQueue(store.NewTaskStore(db), task.WithRegistry(reg))
	if err != nil {
		t.Fatal(err)
	}
	bytes, _ := json.Marshal(payload)
	item, _, err := q.Submit(context.Background(), task.SubmitRequest{Kind: kind, PackID: strPtr("pack-a"), Title: "launcher admission fixture", Payload: bytes, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	return a, q, item, db
}

func TestLauncherAdmissionPrecedesExternalEffect(t *testing.T) {
	for _, kind := range []task.Kind{task.KindLauncherLaunch, task.KindLauncherInstall} {
		t.Run(string(kind), func(t *testing.T) {
			var api *API
			var item *task.Task
			calls := 0
			check := func() {
				calls++
				op, err := api.repo.GetLauncherOperation(context.Background(), item.ID)
				if err != nil || op.Status != "admitted" || op.PackID != "pack-a" || op.InputVersion == "" {
					t.Errorf("external effect without durable admission: %#v, %v", op, err)
				}
				if kind == task.KindLauncherLaunch {
					session, err := api.repo.GetRunSession(context.Background(), op.SessionID.String)
					if err != nil || session.Status != "starting" {
						t.Errorf("session not atomically admitted: %#v, %v", session, err)
					}
				}
			}
			r := &admissionRunner{launch: func(context.Context, launcher.LaunchSpec, launcher.ManagedHandlers) (launcher.LaunchStart, error) {
				check()
				return launcher.LaunchStart{PID: 42, Managed: true}, nil
			}, install: func() (json.RawMessage, error) { check(); return json.RawMessage(`{"version_id":"1.20.1"}`), nil }}
			var q *task.Queue
			api, q, item, _ = admissionFixture(t, kind, r)
			if _, err := q.RunOnce(context.Background(), "worker-a"); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("external calls=%d", calls)
			}
			op, err := api.repo.GetLauncherOperation(context.Background(), item.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := "started"
			if kind == task.KindLauncherInstall {
				want = "succeeded"
			}
			if op.Status != want {
				t.Fatalf("operation status=%s, want %s", op.Status, want)
			}
			if api.commitFn != nil {
				t.Fatal("handler mutated the shared API's authority")
			}
		})
	}
}

func TestLauncherAdmissionFailureDoesNotStartProcess(t *testing.T) {
	calls := 0
	r := &admissionRunner{launch: func(context.Context, launcher.LaunchSpec, launcher.ManagedHandlers) (launcher.LaunchStart, error) {
		calls++
		return launcher.LaunchStart{}, nil
	}}
	a, q, item, db := admissionFixture(t, task.KindLauncherLaunch, r)
	// Fail the operation insertion after the session was inserted: both must
	// roll back, and the actual production handler must not start a process.
	if _, err := db.Exec(`CREATE TRIGGER reject_start BEFORE INSERT ON launcher_operations BEGIN SELECT RAISE(ABORT,'fixture rejects operation'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatal(err)
	}
	current, err := q.Get(context.Background(), item.ID)
	if err != nil || current.Status != task.StatusFailed {
		t.Fatalf("admission failure task=%#v, %v", current, err)
	}
	if calls != 0 {
		t.Fatalf("process started %d times after admission failure", calls)
	}
	if _, err := a.repo.GetLauncherOperation(context.Background(), item.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("partial admission persisted: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM run_sessions`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("sessions=%d, %v", n, err)
	}
}

func TestLauncherAdmissionRejectsCancelAfterAuthorization(t *testing.T) {
	for _, kind := range []task.Kind{task.KindLauncherInstall, task.KindLauncherLaunch} {
		t.Run(string(kind), func(t *testing.T) {
			db, p7, _, _ := independentSharedService(t)
			a := &API{repo: p7.repo, now: time.Now}
			var q *task.Queue
			result := make(chan error, 1)
			reg := task.NewRegistry()
			if err := reg.Register(kind, task.HandlerFunc(func(ctx context.Context, ex *task.Execution) error {
				version := "fixture-input"
				auth, err := ex.Authorize(ctx, task.Operation{Kind: kind, PackID: ex.Task.PackID, Key: "fixture"}, task.StatusRunning, version)
				if err != nil {
					result <- err
					return err
				}
				if err := q.Cancel(context.Background(), ex.Task.ID); err != nil {
					result <- err
					return err
				}
				var session *store.RunSessionRecord
				if kind == task.KindLauncherLaunch {
					session = &store.RunSessionRecord{ID: "canceled-session", PackID: "pack-a", MinecraftDir: "fixture", VersionID: "1.20.1", Status: "starting", StartedAt: 1}
				}
				err = a.withFencedCommit(ex, auth, version).admitLauncherEffect(ctx, ex, version, "pack-a", "fixture", "1.20.1", session)
				result <- err
				return err
			})); err != nil {
				t.Fatal(err)
			}
			var err error
			q, err = task.NewQueue(store.NewTaskStore(db), task.WithRegistry(reg))
			if err != nil {
				t.Fatal(err)
			}
			item, _, err := q.Submit(context.Background(), task.SubmitRequest{Kind: kind, PackID: strPtr("pack-a"), Title: "cancel admission", MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := q.RunOnce(context.Background(), "worker-a"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-result:
				if !errors.Is(err, task.ErrCommitNotAuthorized) {
					t.Fatalf("canceled admission=%v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("handler did not finish")
			}
			if _, err := a.repo.GetLauncherOperation(context.Background(), item.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("canceled operation persisted: %v", err)
			}
			var n int
			if err := db.QueryRow(`SELECT COUNT(*) FROM run_sessions`).Scan(&n); err != nil || n != 0 {
				t.Fatalf("canceled sessions=%d, %v", n, err)
			}
		})
	}
}

func TestLauncherUnknownOutcomeDoesNotLaunchAgainOnRetry(t *testing.T) {
	calls := 0
	r := &admissionRunner{launch: func(context.Context, launcher.LaunchSpec, launcher.ManagedHandlers) (launcher.LaunchStart, error) {
		calls++
		return launcher.LaunchStart{}, errors.New("fixture observer lost start result")
	}}
	a, q, item, _ := admissionFixture(t, task.KindLauncherLaunch, r)
	if _, err := q.RunOnce(context.Background(), "worker-a"); err != nil {
		t.Fatal(err)
	}
	current, err := q.Get(context.Background(), item.ID)
	if err != nil || current.Status != task.StatusFailed || current.ErrorCode != "launch_failed" {
		t.Fatalf("unknown launch task=%#v, %v", current, err)
	}
	op, err := a.repo.GetLauncherOperation(context.Background(), item.ID)
	if err != nil || op.Status != "unknown" {
		t.Fatalf("unknown record=%#v, %v", op, err)
	}
	if err := q.Retry(context.Background(), item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(context.Background(), "worker-b"); err != nil {
		t.Fatal(err)
	}
	current, err = q.Get(context.Background(), item.ID)
	if err != nil || current.Status != task.StatusFailed || current.ErrorCode != "launcher_operation_recovery_required" {
		t.Fatalf("replayed task=%#v, %v", current, err)
	}
	if calls != 1 {
		t.Fatalf("unknown outcome launched %d processes", calls)
	}
	// A rejected retry must not leave its freshly generated starting session.
	rows, err := a.ListRunSessions(context.Background(), "pack-a", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("sessions after rejected retry=%d, want original one", len(rows))
	}
	if rows[0].Status != "lost" {
		t.Fatalf("unknown launch must retain an unknown session, got %s", rows[0].Status)
	}
}

func TestLauncherInputIdentityIncludesResolvedParameters(t *testing.T) {
	a := LauncherLaunchPayload{Version: "1.20.1", MinecraftDir: "fixture", Username: "a", XmxMB: 1024}
	b := a
	b.XmxMB = 2048
	if launcherEffectVersion(a, "") == launcherEffectVersion(b, "") {
		t.Fatal("different effective launch parameters share an authority input")
	}
	if launcherEffectVersion(a, "artifact-a") == launcherEffectVersion(a, "artifact-b") {
		t.Fatal("changed artifact proof shares an authority input")
	}
}
