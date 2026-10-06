package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/task"
)

// 直链条目：清单只给了 CDN 直链，没有平台 projectID/versionID。
// 这条路必须能在没有适配器（更别提平台凭据）的情况下把文件取回来。
func TestFetchImportFileDirectURLWithoutPlatformIdentity(t *testing.T) {
	body := []byte("curseforge cdn jar bytes")
	sum1 := sha1.Sum(body)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	projDir := t.TempDir()
	spec := &importFileSpec{
		Path: "mods/blockui-1.0.211-1.21.1-snapshot.jar",
		URL:  srv.URL + "/files/7790/469/blockui-1.0.211-1.21.1-snapshot.jar",
		Sha1: hex.EncodeToString(sum1[:]),
	}
	svc := &ImportService{}
	if err := svc.fetchImportFile(context.Background(), nil, spec, "modrinth_index", projDir); err != nil {
		t.Fatalf("fetchImportFile: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(projDir, "mods", "blockui-1.0.211-1.21.1-snapshot.jar"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(body) {
		t.Fatalf("downloaded content mismatch: %q", got)
	}
	if spec.Sha1 != hex.EncodeToString(sum1[:]) || spec.Size != int64(len(body)) {
		t.Fatalf("spec ledger not updated: sha1=%s size=%d", spec.Sha1, spec.Size)
	}

	// 断点续传：同一条目再来一次，盘上的文件已一致，不应再发请求。
	if err := svc.fetchImportFile(context.Background(), nil, spec, "modrinth_index", projDir); err != nil {
		t.Fatalf("second fetchImportFile: %v", err)
	}
	if hits != 1 {
		t.Fatalf("expected exactly 1 download (resume must skip), got %d", hits)
	}
}

// 校验不得被放过：清单 sha1 与拿到的内容不一致时必须失败。
func TestFetchImportFileRejectsSHA1Mismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered payload"))
	}))
	defer srv.Close()

	spec := &importFileSpec{
		Path: "mods/x.jar",
		URL:  srv.URL + "/x.jar",
		Sha1: strings.Repeat("ab", 20),
	}
	svc := &ImportService{}
	err := svc.fetchImportFile(context.Background(), nil, spec, "modrinth_index", t.TempDir())
	if err == nil {
		t.Fatal("expected sha1 mismatch to fail the entry")
	}
}

// 平台 CDN 形式仍应走既有管道：适配器缺失时不能静默降级成直链。
func TestFetchImportFilePlatformEntryStillNeedsAdapter(t *testing.T) {
	spec := &importFileSpec{
		Path: "mods/jei.jar",
		URL:  "https://cdn.modrinth.com/data/abc123/versions/def456/jei.jar",
	}
	svc := &ImportService{}
	err := svc.fetchImportFile(context.Background(), nil, spec, "modrinth_index", t.TempDir())
	var te *task.TaskError
	if !errors.As(err, &te) || te.Code != "import_provider_unavailable" {
		t.Fatalf("got %v, want import_provider_unavailable", err)
	}
}

// 单点抖动不该让整包失败：前两次 502，第三次成功。
func TestFetchImportFileRetriesTransientFailure(t *testing.T) {
	body := []byte("flaky download payload")
	sum1 := sha1.Sum(body)
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	spec := &importFileSpec{
		Path: "mods/flaky.jar",
		URL:  srv.URL + "/flaky.jar",
		Sha1: hex.EncodeToString(sum1[:]),
	}
	if err := (&ImportService{}).fetchImportFile(context.Background(), nil, spec, "modrinth_index", t.TempDir()); err != nil {
		t.Fatalf("expected the retry to succeed, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

// 既非平台形式、又不是可取直链的地址，要给出明确的不支持错误。
func TestFetchImportFileUnsupportedURL(t *testing.T) {
	spec := &importFileSpec{Path: "mods/x.jar", URL: "file:///D:/somewhere/x.jar"}
	svc := &ImportService{}
	err := svc.fetchImportFile(context.Background(), nil, spec, "modrinth_index", t.TempDir())
	var te *task.TaskError
	if !errors.As(err, &te) || te.Code != "import_download_unsupported" {
		t.Fatalf("got %v, want import_download_unsupported", err)
	}
}
