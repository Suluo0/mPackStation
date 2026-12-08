// Package composition owns process-level wiring between infrastructure,
// application services, task handlers, and the HTTP transport.
package composition

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mpackstation/internal/blobstore"
	"mpackstation/internal/config"
	"mpackstation/internal/httpapi"
	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// HTTP constructs the application services consumed by the HTTP router and
// installs every task handler required by those services. A registration
// failure aborts startup before the server can accept requests.
func HTTP(db, reader *sql.DB, providers *provider.Registry, queue *task.Queue, settings config.Config) (httpapi.Services, error) {
	// Credential sealing is installed before any repository is built, so every
	// view of the data — including the read-only reader — shares one box (B-13).
	installSecretBox()
	api := service.New(db, reader)
	api.SetProviderRegistry(providers)
	api.SetTaskQueue(queue)
	directDownloads := provider.NewDirectDownloadExecutor(provider.URLPolicy{}, nil)
	api.SetDirectDownloader(directDownloads)
	publish := service.NewP7Service(db, reader)
	publish.SetProviderRegistry(providers)
	publish.SetTaskQueue(queue)
	importer := service.NewImportService(db, reader)
	importer.SetProviderRegistry(providers)
	importer.SetDownloadConcurrency(settings.DownloadConcurrency)
	importer.SetTaskQueue(queue)
	importer.SetDirectDownloader(directDownloads)
	if db != nil {
		stager, err := stagingOwner(context.Background(), db)
		if err != nil {
			return httpapi.Services{}, err
		}
		importer.SetStager(stager)
	}
	// The worker queue is the single owner of task state; user controls act on
	// that same instance so pause/cancel reach the executing handler (B-01).
	tasks := service.NewTaskAPI(queue)

	if queue != nil {
		registrations := []struct {
			name     string
			register func(*task.Queue) error
		}{
			{"tool/launcher/catalog/mod handlers", func(q *task.Queue) error {
				for _, item := range []struct {
					kind    task.Kind
					handler task.Handler
				}{
					{task.KindToolInstall, task.HandlerFunc(api.HandleToolInstallTask)},
					{task.KindLauncherInstall, task.HandlerFunc(api.HandleLauncherInstallTask)},
					{task.KindLauncherLaunch, task.HandlerFunc(api.HandleLauncherLaunchTask)},
					{task.KindParseModContent, task.HandlerFunc(api.HandleParseModContentTask)},
					{task.KindCatalogInit, task.HandlerFunc(api.HandleCatalogInitTask)},
					{task.KindCacheGC, task.HandlerFunc(api.HandleCacheGCTask)},
				} {
					if err := q.RegisterHandler(item.kind, item.handler); err != nil {
						return err
					}
				}
				return nil
			}},
			{"build/publish handlers", publish.RegisterTaskHandlersOnQueue},
			{"import handler", importer.RegisterTaskHandlerOnQueue},
			{"project index handler", api.RegisterProjectIndexHandler},
		}
		for _, registration := range registrations {
			if err := registration.register(queue); err != nil {
				return httpapi.Services{}, fmt.Errorf("register %s: %w", registration.name, errors.Join(errors.New("task handler registration failed"), err))
			}
		}
	}
	return httpapi.Services{API: api, Tasks: tasks, Publish: publish, Importer: importer}, nil
}

// RecoverStaging is a separate startup phase. The process entry point calls it
// only after acquiring the single-instance lock and before task recovery or
// serving requests; fixture composition never deletes files implicitly.
func RecoverStaging(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	stager, err := stagingOwner(ctx, db)
	if err != nil {
		return err
	}
	if err := stager.RecoverOrphanStages(ctx); err != nil {
		return fmt.Errorf("recover import staging: %w", err)
	}
	return nil
}

// RecoverCatalogPublications records abandoned builds while the isolated host
// still owns the startup lock and has not started its workers.
func RecoverCatalogPublications(ctx context.Context, db *sql.DB, now int64) error {
	_, err := store.NewRepository(db).FailInterruptedCatalogPublications(ctx, now)
	return err
}

func stagingOwner(ctx context.Context, db *sql.DB) (*blobstore.Stager, error) {
	dataDir, err := store.NewRepository(db).DatabaseDir(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve import staging root: %w", err)
	}
	if dataDir == "" {
		return nil, errors.New("resolve import staging root: database has no filesystem directory")
	}
	stager, err := blobstore.NewStager(dataDir, blobstore.DefaultImportBudget())
	if err != nil {
		return nil, fmt.Errorf("configure import staging: %w", err)
	}
	return stager, nil
}

// ProviderRegistry is the production provider composition point. Secrets and
// adapter selection stay outside both HTTP handlers and service constructors.
func ProviderRegistry(db *sql.DB, metadataQPS int) (*provider.Registry, error) {
	return providerRegistry(db, metadataQPS)
}
