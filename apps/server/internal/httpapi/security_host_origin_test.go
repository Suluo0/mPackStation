package httpapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/store"
)

func secHandler(t *testing.T) http.Handler {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "security.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewRouter(db, "test")
}

func secDo(t *testing.T, h http.Handler, method, path, host, origin string, write bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("X-Request-ID", "sec-"+strings.ReplaceAll(host, ":", "-"))
	if write {
		req.Header.Set("X-MPack-Token", "test")
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func secGuardCode(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	b := res.Body.String()
	switch {
	case strings.Contains(b, `"invalid_host"`):
		return "invalid_host"
	case strings.Contains(b, `"invalid_origin"`):
		return "invalid_origin"
	}
	return ""
}

func TestSecurityRejectsPrivateHostEvenForMatchingOrigin(t *testing.T) {
	h := secHandler(t)
	for _, host := range []string{"192.168.0.100:5271", "10.144.144.4:5271", "172.16.3.4:5271", "[fd00::1]:5271"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			res := secDo(t, h, method, "/api/health", host, "http://"+host, true)
			if res.Code != http.StatusBadRequest || secGuardCode(t, res) != "invalid_host" {
				t.Fatalf("%s with %s: status=%d body=%s", method, host, res.Code, res.Body)
			}
		}
	}
}

// 白名单里的孤儿条目与公网地址必须继续拒绝:这是防 DNS rebinding 的正身。
func TestSecurityHostStillRejectsRebindingVectors(t *testing.T) {
	h := secHandler(t)
	for _, tc := range []struct{ name, host, origin string }{
		{"example_com_leftover", "example.com", ""},
		{"attacker_hostname", "evil.example", ""},
		{"rebind_same_origin", "evil.example:18872", "http://evil.example:18872"},
		{"public_ip_literal", "8.8.8.8:18872", ""},
	} {
		res := secDo(t, h, http.MethodGet, "/api/health", tc.host, tc.origin, false)
		if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), `"invalid_host"`) {
			t.Fatalf("%s: status=%d body=%s, want 400 invalid_host", tc.name, res.Code, res.Body.String())
		}
	}
}

// 回环访问的跨站 Origin 仍然拒绝(自定义头 + Origin 双保险不能退化)。
func TestSecurityCrossSiteOriginRejected(t *testing.T) {
	h := secHandler(t)
	res := secDo(t, h, http.MethodGet, "/api/health", "127.0.0.1:18872", "https://evil.example", false)
	if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), `"invalid_origin"`) {
		t.Fatalf("status=%d body=%s, want 403 invalid_origin", res.Code, res.Body.String())
	}
}

func TestSecurityEnvironmentCannotAdmitNetworkAccess(t *testing.T) {
	t.Setenv("MPACK_ALLOWED_HOSTS", "mpack-box.local,192.168.0.100")
	t.Setenv("MPACK_FRONTEND_ORIGIN", "http://mpack-box.local:5271")
	h := secHandler(t)
	res := secDo(t, h, http.MethodGet, "/api/health", "mpack-box.local:5271", "", false)
	if res.Code != http.StatusBadRequest || secGuardCode(t, res) != "invalid_host" {
		t.Fatalf("environment admitted remote host: status=%d body=%s", res.Code, res.Body)
	}
	res = secDo(t, h, http.MethodGet, "/api/health", "127.0.0.1:18872", "http://mpack-box.local:5271", false)
	if res.Code != http.StatusForbidden || secGuardCode(t, res) != "invalid_origin" {
		t.Fatalf("environment admitted remote origin: status=%d body=%s", res.Code, res.Body)
	}
	for _, host := range []string{"127.0.0.1:18872", "localhost:18872", "[::1]:18872"} {
		res = secDo(t, h, http.MethodGet, "/api/health", host, "http://127.0.0.1:5271", false)
		if res.Code != http.StatusOK {
			t.Fatalf("local request with %s: status=%d body=%s", host, res.Code, res.Body)
		}
	}
}
