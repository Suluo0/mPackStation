package composition

import (
	"archive/zip"
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/config"
	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestHTTPRegistersAllProcessHandlersOnSharedQueue(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "composition.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	services, err := HTTP(db, nil, provider.NewRegistry(), queue, config.Default())
	if err != nil {
		t.Fatalf("HTTP composition: %v", err)
	}
	if services.API == nil || services.Tasks == nil || services.Publish == nil || services.Importer == nil {
		t.Fatal("composition returned incomplete HTTP services")
	}

	// An actual submission through an HTTP-facing async service must land in
	// the same process queue to which composition registered handlers.
	pack, err := services.API.CreatePack(context.Background(), service.CreatePackInput{Name: "Composition fixture", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "composition-test")
	if err != nil {
		t.Fatalf("create fixture pack: %v", err)
	}
	created, _, err := services.Publish.SubmitBuildTask(context.Background(), service.BuildInput{PackID: pack.ID}, "")
	if err != nil {
		t.Fatalf("publish service did not receive process queue: %v", err)
	}
	if created == nil || created.Kind != task.KindBuild {
		t.Fatalf("unexpected task: %#v", created)
	}
	if _, _, err := services.API.DispatchProjectChanges(context.Background(), 0); err != nil {
		t.Fatalf("API service did not receive process queue: %v", err)
	}
	archive := compositionMrpack(t)
	preview, err := services.Importer.Inspect(context.Background(), service.ImportPreviewInput{Source: service.ImportSourceLocalZip, Content: archive})
	if err != nil {
		t.Fatalf("inspect importer fixture: %v", err)
	}
	importTask, _, err := services.Importer.Confirm(context.Background(), service.ImportConfirmInput{PreviewID: preview.ID, Token: preview.Token, InputHash: preview.InputHash, IdempotencyKey: "composition-import"})
	if err != nil {
		t.Fatalf("import service did not receive process queue: %v", err)
	}
	if importTask == nil || importTask.Kind != task.KindImport {
		t.Fatalf("unexpected import task: %#v", importTask)
	}
	if err := services.API.ScheduleCacheGC(context.Background()); err != nil {
		t.Fatalf("cache GC scheduler did not receive process queue: %v", err)
	}
	kinds := []task.Kind{task.KindCacheGC, task.KindToolInstall, task.KindLauncherInstall, task.KindLauncherLaunch, task.KindParseModContent, task.KindCatalogInit, task.KindBuild, task.KindPublish, task.KindImport, task.KindIndex}
	for _, kind := range kinds {
		if !queue.HasHandler(kind) {
			t.Errorf("handler for %s was not registered on the shared queue", kind)
		}
	}
}

func compositionMrpack(t *testing.T) []byte {
	t.Helper()
	var body bytes.Buffer
	archive := zip.NewWriter(&body)
	entry, err := archive.Create("modrinth.index.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(`{"formatVersion":1,"game":"minecraft","name":"composition fixture","versionId":"1","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15.0"},"files":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

func TestHTTPReturnsHandlerRegistrationError(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "registration-error.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := task.NewQueue(store.NewTaskStore(db), task.WithRegistry(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := HTTP(db, nil, provider.NewRegistry(), queue, config.Default()); err == nil {
		t.Fatal("composition swallowed the handler registration failure")
	}
}

func TestProviderConfigurationErrorsKeepPlatformContext(t *testing.T) {
	_, err := buildProviderRegistry("not a URL", "https://api.curseforge.com", "", "", 4)
	if err == nil || !strings.Contains(err.Error(), "configure Modrinth provider") {
		t.Fatalf("provider construction error = %v, want Modrinth context", err)
	}
	_, err = buildProviderRegistry("https://api.modrinth.com", "not a URL", "", "configured-key", 4)
	if err == nil || !strings.Contains(err.Error(), "configure CurseForge provider") {
		t.Fatalf("provider construction error = %v, want CurseForge context", err)
	}
}
