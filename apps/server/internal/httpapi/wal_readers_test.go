package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestWALReadersKeepWorkbenchHTTPReadableDuringUncommittedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "http-readers.db")
	writer, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := store.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ctx := context.Background()
	app := service.New(writer, reader)
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Old", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1"}, "create")
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepositoryWithReader(writer, reader)
	state, err := repo.ReadCatalogState(ctx, pack.ID)
	if err != nil {
		t.Fatal(err)
	}
	catalog := store.Catalog{Revision: state.SourceRevision, BuiltAt: 1, Items: []store.CatalogItem{{ID: "demo:old", Evidence: "model", Source: "demo", IconStatus: "missing"}}}
	if err := repo.ReplaceCatalog(ctx, pack.ID, catalog, "seed"); err != nil {
		t.Fatal(err)
	}
	revision, err := repo.GetPackConfigRevision(ctx, pack.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.PublishCatalogGeneration(ctx, pack.ID, revision, catalog, "test", "seed"); err != nil {
		t.Fatal(err)
	}
	queue, err := task.NewQueue(writer, task.WithReadDatabase(reader))
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := queue.Submit(ctx, task.SubmitRequest{Kind: task.KindCatalogInit, Title: "Catalog", Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewRouterWithProviders(writer, "test", nil, queue, reader)
	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE packs SET name='Uncommitted' WHERE id=?`, pack.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`DELETE FROM pack_catalog_items WHERE pack_id=?`, pack.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE tasks SET progress=65 WHERE id=?`, item.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/readyz", "/api/tasks", "/api/tasks/" + item.ID, "/api/tasks/" + item.ID + "/log", "/api/packs/" + pack.ID + "/mods?includeBuiltin=true", "/api/packs/" + pack.ID + "/catalog/status", "/api/packs/" + pack.ID + "/catalog"} {
		readCtx, cancel := context.WithTimeout(ctx, time.Second)
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18872"+path, nil).WithContext(readCtx)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		cancel()
		if rec.Code != http.StatusOK {
			t.Fatalf("read blocked during writer transaction %s: %d %s", path, rec.Code, rec.Body.String())
		}
		if path == "/api/tasks/"+item.ID {
			var value struct {
				Progress int `json:"progress"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil || value.Progress != 0 {
				t.Fatalf("uncommitted task leaked: %s %v", rec.Body.String(), err)
			}
		}
		if path == "/api/packs/"+pack.ID+"/catalog" {
			var value struct {
				Items []struct {
					ID string `json:"id"`
				} `json:"items"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil || len(value.Items) != 1 || value.Items[0].ID != "demo:old" {
				t.Fatalf("partial catalog leaked: %s %v", rec.Body.String(), err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	observed, err := queue.Get(ctx, item.ID)
	if err != nil || observed.Progress != 65 {
		t.Fatalf("reader failed to observe commit: %#v %v", observed, err)
	}
}
