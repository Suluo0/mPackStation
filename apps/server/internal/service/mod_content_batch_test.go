package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func batchParseFixture(t *testing.T) (*API, *task.Queue, string, string) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	a := New(db)
	a.SetProviderRegistry(provider.NewRegistry(&fakeProvider{jar: buildMinimalJar(t)}))
	ctx := context.Background()
	p, err := a.CreatePack(ctx, CreatePackInput{Name: "Batch", MCVersion: "1.20.1", Loader: "fabric", LoaderVersion: "0.15"}, "batch")
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.AddPackMod(ctx, p.ID, AddModInput{Provider: "modrinth", ProjectID: "test-project", VersionID: "test-version"}, "batch-mod")
	if err != nil {
		t.Fatal(err)
	}
	q, err := task.NewQueue(store.NewTaskStore(db))
	if err != nil {
		t.Fatal(err)
	}
	a.SetTaskQueue(q)
	if err := q.RegisterHandler(task.KindParseModContent, task.HandlerFunc(a.HandleParseModContentTask)); err != nil {
		t.Fatal(err)
	}
	return a, q, p.ID, m.ID
}

func TestBatchParseFailureIsNotSuccessful(t *testing.T) {
	a, q, packID, modID := batchParseFixture(t)
	a.SetProviderRegistry(provider.NewRegistry())
	ctx := context.Background()
	submitted, err := a.SubmitParsePackContent(ctx, packID, PackParseRequest{OnlyModIDs: []string{modID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(ctx, "batch-worker"); err != nil {
		t.Fatal(err)
	}
	completed, err := q.Get(ctx, submitted.ID)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != task.StatusFailed || completed.ErrorCode != "pack_content_parse_failed" {
		t.Fatalf("all archives unavailable: status=%s code=%s, want failed pack_content_parse_failed", completed.Status, completed.ErrorCode)
	}
	if !strings.Contains(completed.ErrorMessage, "失败 1") {
		t.Fatalf("missing failure count: %s", completed.ErrorMessage)
	}
}

func TestBatchParseContinuesAfterFailure(t *testing.T) {
	a, q, packID, badModID := batchParseFixture(t)
	ctx := context.Background()
	good, err := a.repo.GetPackModInPack(ctx, packID, badModID)
	if err != nil {
		t.Fatal(err)
	}
	good.ID, good.Source, good.ProjectID, good.VersionID = "local-working", "local", "", ""
	good.DisplayName, good.FileName, good.ModID = "Working Mod", "working.jar", "working"
	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	addZipFile(t, zipWriter, "fabric.mod.json", `{"id":"working","version":"1.0.0"}`)
	addZipFile(t, zipWriter, "data/working/recipe/example.json", `{"type":"minecraft:crafting_shapeless","ingredients":[],"result":{"id":"working:example"}}`)
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	good.SHA1 = fmt.Sprintf("%x", sha1.Sum(archive.Bytes()))
	if err := a.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: good.SHA1, FilePath: "jar://" + good.SHA1, ParsedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.AddPackMod(ctx, &good); err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err := os.Mkdir(filepath.Join(instance, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instance, "mods", good.FileName), archive.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry())
	submitted, err := a.SubmitParsePackContent(ctx, packID, PackParseRequest{OnlyModIDs: []string{badModID, good.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(ctx, "batch-worker"); err != nil {
		t.Fatal(err)
	}
	completed, err := q.Get(ctx, submitted.ID)
	if err != nil || completed.Status != task.StatusFailed || !strings.Contains(completed.ErrorMessage, "新解析 1") || !strings.Contains(completed.ErrorMessage, "失败 1") {
		t.Fatalf("partial result: %v %v", completed, err)
	}
	run, err := a.repo.LatestModContentRun(ctx, good.ID)
	if err != nil || run.Status != "succeeded" || run.ParsedCount == 0 {
		t.Fatalf("good mod lost after failure: %v %v", run, err)
	}
}

func TestBatchParseCanSubmitAgainAfterCompletion(t *testing.T) {
	a, q, packID, modID := batchParseFixture(t)
	ctx := context.Background()
	first, err := a.SubmitParsePackContent(ctx, packID, PackParseRequest{OnlyModIDs: []string{modID}})
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := a.SubmitParsePackContent(ctx, packID, PackParseRequest{OnlyModIDs: []string{modID}})
	if err != nil || duplicate.ID != first.ID {
		t.Fatalf("active duplicate: %v %v", duplicate, err)
	}
	if _, err := q.RunOnce(ctx, "batch-worker"); err != nil {
		t.Fatal(err)
	}
	second, err := a.SubmitParsePackContent(ctx, packID, PackParseRequest{OnlyModIDs: []string{modID}})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID == first.ID || second.Status != task.StatusQueued {
		t.Fatalf("terminal task reused: %+v", second)
	}
	if second.PackID == nil || *second.PackID != packID {
		t.Fatal("batch lost pack scope")
	}
}

func TestBatchForceActuallyReparsesCurrentArchive(t *testing.T) {
	a, q, packID, modID := batchParseFixture(t)
	ctx := context.Background()
	runParse(t, a, packID, modID)
	before, err := a.repo.LatestModContentRun(ctx, modID)
	if err != nil {
		t.Fatal(err)
	}
	a.now = func() time.Time { return time.UnixMilli(before.FinishedAt + 1000) }
	archive := &countingArchiveProvider{fakeProvider: &fakeProvider{jar: buildMinimalJar(t)}}
	a.SetProviderRegistry(provider.NewRegistry(archive))
	submitted, err := a.SubmitParsePackContent(ctx, packID, PackParseRequest{Force: true, OnlyModIDs: []string{modID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.RunOnce(ctx, "batch-worker"); err != nil {
		t.Fatal(err)
	}
	completed, err := q.Get(ctx, submitted.ID)
	if err != nil || completed.Status != task.StatusSucceeded {
		t.Fatalf("force parse: %v %v", completed, err)
	}
	if archive.downloads != 1 {
		t.Fatalf("force parse downloaded %d times, want fresh archive", archive.downloads)
	}
	after, err := a.repo.LatestModContentRun(ctx, modID)
	if err != nil || after.FinishedAt <= before.FinishedAt {
		t.Fatalf("force fetched bytes but reused old content: before=%v after=%v err=%v", before, after, err)
	}
}

type countingArchiveProvider struct {
	*fakeProvider
	downloads int
}

func (p *countingArchiveProvider) Download(ctx context.Context, request provider.DownloadRequest) (provider.DownloadResult, error) {
	p.downloads++
	return p.fakeProvider.Download(ctx, request)
}

func TestSingleForceActuallyReparsesCurrentArchive(t *testing.T) {
	a, q, packID, modID := batchParseFixture(t)
	ctx := context.Background()
	runParse(t, a, packID, modID)
	before, err := a.repo.LatestModContentRun(ctx, modID)
	if err != nil {
		t.Fatal(err)
	}
	a.now = func() time.Time { return time.UnixMilli(before.FinishedAt + 1000) }
	archive := &countingArchiveProvider{fakeProvider: &fakeProvider{jar: buildMinimalJar(t)}}
	a.SetProviderRegistry(provider.NewRegistry(archive))
	submitted, fresh, err := a.SubmitParseModContentOpts(ctx, packID, modID, true)
	if err != nil || !fresh {
		t.Fatalf("force submit: %v %v", fresh, err)
	}
	if _, err := q.RunOnce(ctx, "single-worker"); err != nil {
		t.Fatal(err)
	}
	completed, err := q.Get(ctx, submitted.ID)
	if err != nil || completed.Status != task.StatusSucceeded || archive.downloads != 1 {
		t.Fatalf("forced single parse: status=%v downloads=%d err=%v", completed, archive.downloads, err)
	}
	after, err := a.repo.LatestModContentRun(ctx, modID)
	if err != nil || after.FinishedAt <= before.FinishedAt {
		t.Fatalf("force fetched bytes but reused old content: before=%v after=%v err=%v", before, after, err)
	}
}
