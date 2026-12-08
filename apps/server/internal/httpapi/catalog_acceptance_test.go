package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestCatalogStatusAndRebuildNeedsNoToken(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "catalog-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	app := service.New(db)
	app.SetTaskQueue(queue)
	pack, err := app.CreatePack(context.Background(), service.CreatePackInput{Name: "Catalog HTTP", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1"}, "create")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouterWithService(app, "test")
	request := httptest.NewRequest(http.MethodGet, "/api/packs/"+pack.ID+"/mods?includeBuiltin=true", nil)
	request.Host = "localhost"
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"canonicalModId":"minecraft"`) || !strings.Contains(response.Body.String(), `"origin":"builtin"`) {
		t.Fatalf("builtin content source = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/packs/"+pack.ID+"/catalog/status", nil)
	request.Host = "localhost"
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"pending"`) {
		t.Fatalf("status response %d %s", response.Code, response.Body.String())
	}
	// 无鉴权模式（用户 2026-10-03 定调）：本机单用户工具、后端只监听回环，
	// 写操作不再要求 X-MPack-Token。这里断言「不带任何令牌也能提交重建」，
	// 同时保留 Origin 校验：跨站网页仍不能借用户的浏览器写库。
	request = httptest.NewRequest(http.MethodPost, "/api/packs/"+pack.ID+"/catalog/rebuild", strings.NewReader(`{}`))
	request.Host = "localhost"
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"taskId"`) {
		t.Fatalf("rebuild without token = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/api/packs/"+pack.ID+"/catalog/rebuild", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://evil.example")
	request.Host = "localhost"
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin rebuild = %d, want 403", response.Code)
	}
}

func TestCatalogRebuildCoalescesOnlyUnclaimedWork(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "catalog-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	queue, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	app := service.New(db)
	app.SetTaskQueue(queue)
	createPack := func(name string) string {
		t.Helper()
		pack, createErr := app.CreatePack(ctx, service.CreatePackInput{Name: name, MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1"}, "create")
		if createErr != nil {
			t.Fatal(createErr)
		}
		return pack.ID
	}
	packID := createPack("Catalog HTTP coalescing")
	router := NewRouterWithService(app, "test")
	post := func(packID, locale string) (string, error) {
		request := httptest.NewRequest(http.MethodPost, "/api/packs/"+packID+"/catalog/rebuild"+locale, nil).WithContext(ctx)
		request.Host = "localhost"
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		var body struct {
			TaskID string      `json:"taskId"`
			Status task.Status `json:"status"`
		}
		if response.Code != http.StatusAccepted {
			return "", fmt.Errorf("rebuild = %d %s", response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			return "", err
		}
		if body.TaskID == "" || body.Status != task.StatusQueued {
			return "", fmt.Errorf("unexpected task response: %+v", body)
		}
		return body.TaskID, nil
	}
	mustPost := func(packID, locale string) string {
		t.Helper()
		id, postErr := post(packID, locale)
		if postErr != nil {
			t.Fatal(postErr)
		}
		return id
	}
	initial, err := queue.List(ctx, 10)
	if err != nil || len(initial) != 1 {
		t.Fatalf("initial catalog tasks = %v, %v", initial, err)
	}
	const posts = 8
	results := make(chan error, posts)
	for range posts {
		go func() {
			id, postErr := post(packID, "?locale=ZH_CN")
			if postErr == nil && id != initial[0].ID {
				postErr = fmt.Errorf("rebuild created task %q while initial task %q was unclaimed", id, initial[0].ID)
			}
			results <- postErr
		}()
	}
	for range posts {
		if err = <-results; err != nil {
			t.Error(err)
		}
	}
	if t.Failed() {
		return
	}
	queued, err := queue.List(ctx, 10)
	if err != nil || len(queued) != 1 {
		t.Fatalf("catalog tasks after concurrent requests = %v, %v", queued, err)
	}

	const worker = "catalog-test"
	leased, err := queue.Lease(ctx, worker)
	if err != nil || leased.ID != initial[0].ID {
		t.Fatalf("lease initial catalog task = %v, %v", leased, err)
	}
	version := "21.2"
	if _, err = app.UpdatePack(ctx, packID, service.UpdatePackInput{LoaderVersion: &version}, "change"); err != nil {
		t.Fatal(err)
	}
	followUp := mustPost(packID, "")
	if followUp == leased.ID || mustPost(packID, "?locale=zh_cn") != followUp {
		t.Fatal("the configuration change must retain one unclaimed successor to the leased task")
	}
	if err = queue.Cancel(ctx, leased.ID); err != nil {
		t.Fatal(err)
	}
	running, err := queue.Lease(ctx, worker)
	if err != nil || running.ID != followUp {
		t.Fatalf("lease catalog successor = %v, %v", running, err)
	}
	if err = queue.Begin(ctx, running.ID, worker, running.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	version = "21.3"
	if _, err = app.UpdatePack(ctx, packID, service.UpdatePackInput{LoaderVersion: &version}, "change-again"); err != nil {
		t.Fatal(err)
	}
	followUp = mustPost(packID, "")
	if followUp == running.ID || mustPost(packID, "?locale=zh_cn") != followUp {
		t.Fatal("the configuration change must retain one unclaimed successor to the running task")
	}
	if err = queue.Fail(ctx, running.ID, worker, running.LeaseEpoch, &task.TaskError{Code: "fixture_failure"}); err != nil {
		t.Fatal(err)
	}
	if err = queue.Cancel(ctx, followUp); err != nil {
		t.Fatal(err)
	}

	fresh := mustPost(packID, "")
	if fresh == running.ID || fresh == followUp {
		t.Fatal("rebuild after failure and cancellation reused a terminal task")
	}
	completed, err := queue.Lease(ctx, worker)
	if err != nil || completed.ID != fresh {
		t.Fatalf("lease fresh catalog task = %v, %v", completed, err)
	}
	if err = queue.Begin(ctx, completed.ID, worker, completed.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	if err = queue.Succeed(ctx, completed.ID, worker, completed.LeaseEpoch, "published"); err != nil {
		t.Fatal(err)
	}
	fresh = mustPost(packID, "")
	if fresh == completed.ID {
		t.Fatal("rebuild after success reused a terminal task")
	}
	otherLocale := mustPost(packID, "?locale=en_us")
	otherPack := mustPost(createPack("Other catalog HTTP pack"), "")
	if otherLocale == fresh || otherPack == fresh || otherLocale == otherPack {
		t.Fatal("rebuild coalesced requests across packs or locales")
	}

	if err = queue.Cancel(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{"packId": packID, "locale": "zh_cn"})
	if err != nil {
		t.Fatal(err)
	}
	projectRequest := task.SubmitRequest{PackID: &packID, Kind: task.KindCatalogInit, Title: "Refresh project resources", Payload: payload, IdempotencyKey: "project-recipes:77"}
	projectJob, _, err := queue.Submit(ctx, projectRequest)
	if err != nil {
		t.Fatal(err)
	}
	if id := mustPost(packID, ""); id != projectJob.ID {
		t.Fatalf("explicit rebuild task = %q, want queued project task %q", id, projectJob.ID)
	}
	replay, reused, err := queue.Submit(ctx, projectRequest)
	if err != nil || !reused || replay.ID != projectJob.ID {
		t.Fatalf("project request replay = %v, reused=%v, %v", replay, reused, err)
	}
}
