package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestLaunchRoutesChooseDebugMode(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_BIN", os.Args[0])
	db, err := store.Open(filepath.Join(t.TempDir(), "launch-routes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	handler := NewRouterWithProviders(db, "test", nil, queue)
	for _, route := range []struct {
		name  string
		debug bool
	}{
		{"launch", false},
		{"launch-ai-debug", true},
	} {
		t.Run(route.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{
				"minecraft_dir": t.TempDir(), "version": "neoforge-21.1.247",
				"username": "KindlingQA", "ai_debug": !route.debug,
			})
			if err != nil {
				t.Fatal(err)
			}
			response := p3Do(t, handler, http.MethodPost, "/api/launcher/"+route.name, bytes.NewReader(raw))
			if response.Code != http.StatusAccepted {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body)
			}
			var receipt map[string]string
			p3DecodeJSON(t, response, &receipt)
			queued, err := queue.Get(context.Background(), receipt["taskId"])
			if err != nil {
				t.Fatal(err)
			}
			var payload service.LauncherLaunchPayload
			if err := json.Unmarshal(queued.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.AIDebug != route.debug {
				t.Fatalf("queued AI debug = %v, want %v", payload.AIDebug, route.debug)
			}
		})
	}
}
