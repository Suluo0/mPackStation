package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

// A3 回归：模组搜索 + 添加这条链路上，任何可预期的失败都必须是 4xx，
// 不能塌成 500 internal_error。500 意味着「有分支没被映射」，
// 用户看到的是无信息的一句话，日志里（修 B1 之前）也没有任何上下文。
func newAddModRouter(t *testing.T) (http.Handler, *service.API, string) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "addmod.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	app := service.New(db)
	p, err := app.CreatePack(context.Background(), service.CreatePackInput{
		Name: "A3", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15",
	}, "req-a3-setup")
	if err != nil {
		t.Fatal(err)
	}
	fixture := []byte(`{
      "projects":[{"id":"p1","name":"Alpha Mod"}],
      "versions":[{"id":"v1","projectId":"p1","name":"1.0","gameVersions":["1.20.1"],"loaders":["fabric"],
        "files":[{"name":"alpha.jar","sha1":"1111111111111111111111111111111111111111","size":12,"primary":true}]}],
      "metadata":[{"project":{"id":"p1","name":"Alpha Mod","slug":"alpha-mod"},"version":{"id":"v1","versionNumber":"1.0"},
        "dependencies":[]}]
    }`)
	ad, err := provider.NewCurseForgeFixture(fixture)
	if err != nil {
		t.Fatal(err)
	}
	reg := provider.NewRegistry(ad)
	app.SetProviderRegistry(reg)
	// 与生产同一条装配路径：带上 providers 的 router。
	handler := NewRouterWithProviders(db, "test", reg, nil)
	return handler, app, p.ID
}

func postJSON(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Host = "127.0.0.1:18871" // 安全中间件只放行回环/私网 Host
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func getLocal(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "127.0.0.1:18871"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestA3AddModNeverReturns500(t *testing.T) {
	h, _, packID := newAddModRouter(t)

	valid := map[string]any{"provider": "curseforge", "projectId": "p1", "versionId": "v1", "required": true}

	// 1. 正常添加
	rec := postJSON(t, h, "/api/packs/"+packID+"/mods", valid)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid add = %d %s", rec.Code, rec.Body.String())
	}
	// 2. 重复添加：必须是 409（唯一约束），不能是 500
	rec = postJSON(t, h, "/api/packs/"+packID+"/mods", valid)
	if rec.Code >= 500 {
		t.Fatalf("duplicate add leaked a 500: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate add = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	// 3. 包不存在 → 404
	rec = postJSON(t, h, "/api/packs/pack-does-not-exist/mods", valid)
	if rec.Code >= 500 {
		t.Fatalf("missing pack leaked a 500: %d %s", rec.Code, rec.Body.String())
	}
	// 4. 参数缺失 → 400/422，不能 500
	for _, bad := range []map[string]any{
		{"provider": "", "projectId": "p1", "versionId": "v1"},
		{"provider": "curseforge", "projectId": "", "versionId": "v1"},
		{"provider": "curseforge", "projectId": "p1", "versionId": ""},
	} {
		rec = postJSON(t, h, "/api/packs/"+packID+"/mods", bad)
		if rec.Code >= 500 {
			t.Fatalf("bad input %v leaked a 500: %d %s", bad, rec.Code, rec.Body.String())
		}
	}
	// 5. 未知平台 → 400/502
	rec = postJSON(t, h, "/api/packs/"+packID+"/mods", map[string]any{"provider": "nope", "projectId": "p1", "versionId": "v1"})
	if rec.Code >= 500 {
		t.Fatalf("unknown provider leaked a 500: %d %s", rec.Code, rec.Body.String())
	}
	// 6. 平台找不到该模组 → 404/502
	rec = postJSON(t, h, "/api/packs/"+packID+"/mods", map[string]any{"provider": "curseforge", "projectId": "missing", "versionId": "v9"})
	if rec.Code >= 500 {
		t.Fatalf("unknown project leaked a 500: %d %s", rec.Code, rec.Body.String())
	}
}

// 搜索链路：provider 缺省走扇出，只有一个平台配置时也要给出结果而不是 500。
func TestA3ModSearchNeverReturns500(t *testing.T) {
	h, _, packID := newAddModRouter(t)
	for _, q := range []string{
		"/api/packs/" + packID + "/mod-search?q=a",
		"/api/packs/" + packID + "/mod-search?q=alpha",
		"/api/packs/" + packID + "/mod-search?q=alpha&provider=curseforge",
		"/api/packs/" + packID + "/mod-search?q=alpha&provider=nope",
		"/api/packs/" + packID + "/mod-search?q=alpha&limit=999",
		"/api/packs/" + packID + "/mod-search",
	} {
		rec := getLocal(t, h, q)
		if rec.Code >= 500 {
			t.Fatalf("search %q leaked a 500: %d %s", q, rec.Code, rec.Body.String())
		}
	}
}
