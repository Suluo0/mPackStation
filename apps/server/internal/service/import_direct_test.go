package service

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/blobstore"
	"mpackstation/internal/provider"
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
	svc := &ImportService{directDownloader: provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, srv.Client())}
	op := testImportOperation(t, svc, "direct-resume")
	if err := svc.fetchImportFile(context.Background(), op, nil, spec, "modrinth_index", projDir); err != nil {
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
	if err := svc.fetchImportFile(context.Background(), op, nil, spec, "modrinth_index", projDir); err != nil {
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
	svc := &ImportService{directDownloader: provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, srv.Client())}
	op := testImportOperation(t, svc, "direct-mismatch")
	err := svc.fetchImportFile(context.Background(), op, nil, spec, "modrinth_index", t.TempDir())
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
	err := svc.fetchImportFile(context.Background(), nil, nil, spec, "modrinth_index", t.TempDir())
	var te *task.TaskError
	if !errors.As(err, &te) || te.Code != "import_provider_unavailable" {
		t.Fatalf("got %v, want import_provider_unavailable", err)
	}
}

type streamingImportAdapter struct {
	body        []byte
	legacyCalls int
}

func (a *streamingImportAdapter) Name() provider.Name { return provider.Modrinth }
func (a *streamingImportAdapter) Search(context.Context, provider.SearchRequest) (provider.SearchResult, error) {
	return provider.SearchResult{}, nil
}
func (a *streamingImportAdapter) Project(context.Context, string) (provider.Project, error) {
	return provider.Project{}, nil
}
func (a *streamingImportAdapter) Versions(context.Context, string) ([]provider.Version, error) {
	return nil, nil
}
func (a *streamingImportAdapter) Metadata(context.Context, string, string) (provider.Metadata, error) {
	return provider.Metadata{}, nil
}
func (a *streamingImportAdapter) VersionByFileHash(context.Context, string) (provider.Version, error) {
	return provider.Version{}, nil
}
func (a *streamingImportAdapter) Download(context.Context, provider.DownloadRequest) (provider.DownloadResult, error) {
	a.legacyCalls++
	return provider.DownloadResult{}, fmt.Errorf("legacy buffered Download must not be called")
}
func (a *streamingImportAdapter) DownloadTo(_ context.Context, _ provider.DownloadRequest, dst io.Writer) (provider.DownloadReceipt, error) {
	if _, err := dst.Write(a.body); err != nil {
		return provider.DownloadReceipt{}, err
	}
	sum1, sum256 := sha1.Sum(a.body), sha256.Sum256(a.body)
	return provider.DownloadReceipt{FileName: "streamed.jar", URL: "https://cdn.modrinth.com/data/project/versions/version/streamed.jar", SHA1: hex.EncodeToString(sum1[:]), SHA256: hex.EncodeToString(sum256[:]), Size: int64(len(a.body))}, nil
}
func (a *streamingImportAdapter) Publish(context.Context, provider.PublishRequest) (provider.PublishResult, error) {
	return provider.PublishResult{}, nil
}
func (a *streamingImportAdapter) RemoteStatus(context.Context, string) (provider.RemoteStatus, error) {
	return provider.RemoteStatus{}, nil
}

func TestFetchImportFilePlatformUsesStreamingAdapterAndVerifiedCommit(t *testing.T) {
	body := []byte("platform bytes are streamed straight into staging")
	sum1 := sha1.Sum(body)
	adapter := &streamingImportAdapter{body: body}
	svc := &ImportService{}
	op := testImportOperation(t, svc, "platform-stream")
	projDir := t.TempDir()
	spec := &importFileSpec{Path: "mods/platform.jar", URL: "https://cdn.modrinth.com/data/project/versions/version/platform.jar", Sha1: hex.EncodeToString(sum1[:])}
	if err := svc.fetchImportFile(context.Background(), op, adapter, spec, "modrinth_index", projDir); err != nil {
		t.Fatalf("fetchImportFile: %v", err)
	}
	if adapter.legacyCalls != 0 {
		t.Fatalf("buffered Download called %d times", adapter.legacyCalls)
	}
	got, err := os.ReadFile(filepath.Join(projDir, "mods", "platform.jar"))
	if err != nil || string(got) != string(body) {
		t.Fatalf("downloaded bytes=%q err=%v", got, err)
	}
	if spec.Size != int64(len(body)) || spec.SHA256 == "" || spec.Sha1 != hex.EncodeToString(sum1[:]) {
		t.Fatalf("verified manifest fields not updated: %+v", spec)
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
	svc := &ImportService{directDownloader: provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, srv.Client())}
	op := testImportOperation(t, svc, "direct-retries")
	if err := svc.fetchImportFile(context.Background(), op, nil, spec, "modrinth_index", t.TempDir()); err != nil {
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
	err := svc.fetchImportFile(context.Background(), nil, nil, spec, "modrinth_index", t.TempDir())
	var te *task.TaskError
	if !errors.As(err, &te) || te.Code != "import_download_unsupported" {
		t.Fatalf("got %v, want import_download_unsupported", err)
	}
}

func testImportOperation(t *testing.T, svc *ImportService, id string) *blobstore.Operation {
	t.Helper()
	stager, err := blobstore.NewStager(t.TempDir(), blobstore.DefaultImportBudget())
	if err != nil {
		t.Fatal(err)
	}
	svc.SetStager(stager)
	op, err := stager.Begin(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := op.Close(); err != nil {
			t.Errorf("close import staging operation: %v", err)
		}
	})
	return op
}
