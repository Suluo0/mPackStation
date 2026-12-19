package httpapi

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// Exercise the real workers independently of Chromium. The pipe never
// advances jobs on PUT/DELETE. Only the application can refresh the UI.
func TestMountedWorkbenchReal(t *testing.T) {
	if os.Getenv("MPACK_BROWSER_MOUNTED_REAL") != "1" {
		t.Skip("requires offline archives and built web3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	fixture := createRealArchiveFixture(t, ctx, true)
	app, p := fixture.app, fixture.pack.ID
	app.SetProviderRegistry(provider.NewRegistry())
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	q, err := task.NewQueue(store.NewTaskStore(fixture.db))
	check(err)
	app.SetTaskQueue(q)
	check(app.RegisterProjectIndexHandler(q))
	check(q.RegisterHandler(task.KindParseModContent, task.HandlerFunc(app.HandleParseModContentTask)))
	check(q.RegisterHandler(task.KindCatalogInit, task.HandlerFunc(app.HandleCatalogInitTask)))
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	for i, id := range []string{"browser-general", "browser-catalog"} {
		w := task.NewWorker(q, id)
		w.Kinds = []task.Kind{task.KindParseModContent, task.KindCatalogInit}
		w.ExcludeKinds = i == 0
		if i == 1 {
			w.AfterRun = app.NotifyCatalogWorkerDone
		}
		wg.Go(func() {
			if err := w.Run(ctx); err != nil && ctx.Err() == nil {
				t.Error(err)
			}
		})
	}
	wg.Go(func() { app.RunProjectFileDispatcher(ctx) })
	at := time.Now()
	state, err := app.PrepareCatalogSearch(ctx, p)
	check(err)
	if !state.Accepted {
		t.Fatal(state)
	}
	for {
		status, e := app.GetCatalogSearchCoverage(ctx, p)
		check(e)
		if status.Current && !status.MissingModSources {
			break
		}
		if time.Since(at) > 60*time.Second {
			t.Fatalf("coverage %+v", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("cold with worker scheduling and coverage poll=%v", time.Since(at))
	router := newRouter(app, service.NewTaskAPI(q), service.NewP7Service(fixture.db), nil, "test")
	writes, requests := 0, 0
	observe := func(req workbenchRequest, w *httptest.ResponseRecorder, _ time.Time) {
		requests++
		if w.Code >= 400 {
			t.Errorf("%s %s: %d", req.Method, req.Path, w.Code)
		}
		if req.Method == "PUT" || req.Method == "DELETE" {
			writes++
			if (req.Method == "PUT" && !strings.Contains(req.Path, "iron_block")) || (req.Method == "DELETE" && !strings.Contains(req.Path, "/project-files/")) {
				t.Error("unexpected edit", req.Path)
			}
		}
	}
	runWorkbenchPipe(t, ctx, router, "mounted-real.mjs", p, observe)
	runWorkbenchPipe(t, ctx, router, "recipe-roundtrip.mjs", p, observe)
	if writes != 2 {
		t.Errorf("expected two changes, got %d", writes)
	}
	t.Logf("workbench real requests=%d mutations=%d", requests, writes)
	check(store.CheckIntegrity(fixture.db))
}
