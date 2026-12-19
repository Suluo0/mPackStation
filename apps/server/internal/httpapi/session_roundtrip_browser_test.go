package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/service"
	"mpackstation/internal/service/launcher"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestWorkbenchSessionRoundTrip(t *testing.T) {
	if os.Getenv("MPACK_BROWSER_SESSION") != "1" {
		t.Skip("opt in after building apps/web3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	bin := filepath.Join(root, "session-fixture.exe")
	instance := filepath.Join(root, "test-instance")
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./testdata/launcher-simulator")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("test helper: %s %v", out, err)
	}
	t.Setenv("MPACK_LAUNCHER_BIN", bin)
	t.Setenv("MPACK_TEST_SESSION_DIR", instance)
	if launcher.NewRunner(root).BinPath != bin {
		t.Fatal("refusing to run a non-fixture launcher")
	}
	const version = "neoforge-21.1.247"
	check(os.MkdirAll(filepath.Join(instance, "mods"), 0700))
	db, err := store.Open(filepath.Join(root, "sessions.db"))
	check(err)
	defer db.Close()
	app := service.New(db)
	defer app.CloseArchiveIndexes()
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Session fixture", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.247"}, "create")
	check(err)
	check(store.NewRepository(db).SetPackInstanceDir(ctx, pack.ID, instance))
	queue, err := task.NewQueue(store.NewTaskStore(db))
	check(err)
	check(queue.RegisterHandler(task.KindLauncherLaunch, task.HandlerFunc(app.HandleLauncherLaunchTask)))
	check(queue.RegisterHandler(task.KindLauncherInstall, task.HandlerFunc(app.HandleLauncherInstallTask)))
	app.SetTaskQueue(queue)
	first, _, err := app.SubmitLauncherInstall(ctx, service.LauncherInstallPayload{
		PackID: pack.ID, MinecraftDir: instance, Version: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1.247",
	})
	check(err)
	_, err = queue.RunOnce(ctx, "interrupted")
	check(err)
	failed, err := queue.Get(ctx, first.ID)
	check(err)
	installs, err := app.ListLauncherInstalls(ctx, pack.ID, instance)
	check(err)
	if failed.Status != task.StatusFailed || !strings.Contains(failed.ErrorMessage, "interrupted") || len(installs) != 0 {
		t.Fatal("expected an interrupted installation", failed, installs)
	}
	recovered := false
	router := newRouter(app, service.NewTaskAPI(queue), service.NewP7Service(db), nil, "test")
	modes := []string{"normal", "debug"}
	count := 0
	runWorkbenchPipe(t, ctx, router, "session-roundtrip.mjs", pack.ID, func(req workbenchRequest, w *httptest.ResponseRecorder, at time.Time) {
		if req.Method != http.MethodPost {
			return
		}
		if req.Path == "/api/launcher/install/"+first.ID+"/recover" {
			if recovered || count != 0 || w.Code != http.StatusAccepted {
				t.Fatal("unexpected recovery", w.Code, w.Body)
			}
			var receipt struct{ TaskID string }
			check(json.Unmarshal(w.Body.Bytes(), &receipt))
			repeat := httptest.NewRequest(http.MethodPost, req.Path, strings.NewReader(req.Body))
			repeat.Host = "localhost"
			repeat.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, repeat)
			if response.Code != http.StatusAccepted || w.Body.String() != response.Body.String() || receipt.TaskID == first.ID {
				t.Fatal("recovery was not idempotent", w.Body, response.Code, response.Body)
			}
			job, err := queue.RunOnce(ctx, "resume-test")
			check(err)
			if job == nil || job.ID != receipt.TaskID {
				t.Fatal("missing recovery", job)
			}
			saved, err := queue.Get(ctx, job.ID)
			check(err)
			installs, err := app.ListLauncherInstalls(ctx, pack.ID, instance)
			check(err)
			pending, err := store.NewRepository(db).ListPendingLauncherInstalls(ctx)
			check(err)
			if saved.Status != task.StatusSucceeded || len(installs) != 1 || installs[0].VersionID != version || len(pending) != 0 {
				t.Fatal("invalid recovered install", saved, installs, pending)
			}
			t.Logf("interrupted=%s recovered=%s duplicate=same installs=1 pending=0", first.ID, job.ID)
			recovered = true
			return
		}
		if !recovered || count >= len(modes) || w.Code != http.StatusAccepted || !strings.HasPrefix(req.Path, "/api/launcher/launch") {
			t.Fatalf("unexpected launch %s %d %s", req.Path, w.Code, w.Body)
		}
		mode := modes[count]
		count++
		var receipt struct {
			TaskID string `json:"taskId"`
		}
		check(json.Unmarshal(w.Body.Bytes(), &receipt))
		job, err := queue.RunOnce(ctx, "session-test")
		check(err)
		if job == nil || job.ID != receipt.TaskID {
			t.Fatal("missing launch job", job, receipt)
		}
		saved, err := queue.Get(ctx, job.ID)
		check(err)
		if saved.Status != task.StatusSucceeded {
			t.Fatal(saved.Status, saved.ErrorMessage)
		}
		closeFile := filepath.Join(instance, "close-"+mode)
		defer os.WriteFile(closeFile, nil, 0600)
		sessions, err := app.ListRunSessions(ctx, pack.ID, 10)
		check(err)
		if len(sessions) != count || sessions[0].Status != "running" || sessions[0].VersionID != version {
			t.Fatal("admission", sessions)
		}
		id := sessions[0].ID
		duplicate := httptest.NewRequest(http.MethodPost, req.Path, strings.NewReader(req.Body))
		duplicate.Host = "localhost"
		duplicate.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, duplicate)
		if response.Code != http.StatusConflict {
			t.Fatalf("duplicate %d %s", response.Code, response.Body)
		}
		check(os.WriteFile(closeFile, nil, 0600))
		until := time.Now().Add(5 * time.Second)
		for {
			session, err := app.GetRunSession(ctx, id)
			check(err)
			if session.Status == "exited" && session.ExitCode != nil && *session.ExitCode == 0 {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("missing exit: %+v", session)
			}
			time.Sleep(20 * time.Millisecond)
		}
		replay, err := app.RunSessionReplay(ctx, id, 0, 100)
		check(err)
		ready := 0
		for _, line := range replay.Lines {
			if line.Text == "fixture-ready-"+mode {
				ready++
			}
		}
		if ready != 1 || replay.ReplayGap {
			t.Fatal("unexpected replay", replay)
		}
		t.Logf("mode=%s task=%s session=%s duplicate=409 replay=%d exit=0 elapsed=%s", mode, job.ID, id, len(replay.Lines), time.Since(at))
	})
	sessions, err := app.ListRunSessions(ctx, pack.ID, 10)
	check(err)
	if count != 2 || len(sessions) != 2 || sessions[0].ID == sessions[1].ID {
		t.Fatal("expected two separate sessions", sessions)
	}
	check(store.CheckIntegrity(db))
}
