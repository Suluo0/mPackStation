package httpapi

import (
	"database/sql"
	"net/http"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/task"
)

// These helpers are test fixtures only. Production construction lives in
// internal/application/composition, keeping infrastructure out of httpapi.
func NewRouter(db *sql.DB, version string) http.Handler {
	return NewRouterWithProviders(db, version, nil, nil)
}

func NewRouterWithService(app *service.API, version string) http.Handler {
	return NewRouterWithServices(Services{API: app}, version)
}

func NewRouterWithProviders(db *sql.DB, version string, reg *provider.Registry, q *task.Queue, readers ...*sql.DB) http.Handler {
	importQueue := q
	if importQueue == nil && db != nil {
		var err error
		importQueue, err = task.NewQueue(db)
		if err != nil {
			panic(err)
		}
	}
	app := service.New(db, readers...)
	app.SetProviderRegistry(reg)
	app.SetTaskQueue(q)
	p7 := service.NewP7Service(db, readers...)
	p7.SetProviderRegistry(reg)
	p7.SetTaskQueue(q)
	importer := service.NewImportService(db, readers...)
	importer.SetProviderRegistry(reg)
	importer.SetTaskQueue(importQueue)
	if importQueue != nil {
		mustRegister := func(err error) {
			if err != nil {
				panic(err)
			}
		}
		for _, item := range []struct {
			kind    task.Kind
			handler task.Handler
		}{
			{task.KindToolInstall, task.HandlerFunc(app.HandleToolInstallTask)},
			{task.KindLauncherInstall, task.HandlerFunc(app.HandleLauncherInstallTask)},
			{task.KindLauncherLaunch, task.HandlerFunc(app.HandleLauncherLaunchTask)},
			{task.KindParseModContent, task.HandlerFunc(app.HandleParseModContentTask)},
			{task.KindCatalogInit, task.HandlerFunc(app.HandleCatalogInitTask)},
		} {
			mustRegister(importQueue.RegisterHandler(item.kind, item.handler))
		}
		mustRegister(p7.RegisterTaskHandlersOnQueue(importQueue))
		mustRegister(importer.RegisterTaskHandlerOnQueue(importQueue))
		mustRegister(app.RegisterProjectIndexHandler(importQueue))
	}
	return NewRouterWithServices(Services{API: app, Tasks: newTaskAPIForTest(db, readers...), Publish: p7, Importer: importer}, version)
}

// newTaskAPIForTest builds the task facade over a queue, mirroring production
// composition: user controls and execution share one queue instance, so pause
// and cancel reach the handler that is actually running (B-01).
func newTaskAPIForTest(db *sql.DB, readers ...*sql.DB) *service.TaskAPI {
	if db == nil {
		return service.NewTaskAPI(nil)
	}
	options := make([]task.Option, 0, 1)
	if len(readers) > 0 && readers[0] != nil {
		options = append(options, task.WithReadDatabase(readers[0]))
	}
	queue, err := task.NewQueue(db, options...)
	if err != nil {
		panic(err)
	}
	return service.NewTaskAPI(queue)
}

func TestTestFixtureConstructsRouter(t *testing.T) {
	if NewRouter(nil, "test") == nil {
		t.Fatal("router is nil")
	}
}
