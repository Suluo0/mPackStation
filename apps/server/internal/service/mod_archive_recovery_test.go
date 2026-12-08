package service

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

type hashRecoveryProvider struct {
	provider.Adapter
	version   provider.Version
	lookupErr error
}

func (p *hashRecoveryProvider) Name() provider.Name { return provider.Modrinth }
func (p *hashRecoveryProvider) Download(context.Context, provider.DownloadRequest) (provider.DownloadResult, error) {
	return provider.DownloadResult{}, provider.ErrNotFound
}
func (p *hashRecoveryProvider) VersionByFileHash(ctx context.Context, hash string) (provider.Version, error) {
	if err := ctx.Err(); err != nil {
		return provider.Version{}, err
	}
	return p.version, p.lookupErr
}

func missingArchiveFixture(t *testing.T) (*API, store.PackModRecord, string, []byte) {
	t.Helper()
	jar := buildMinimalJar(t)
	a, packID, modID := modContentFixtureWithJar(t, jar)
	ctx := context.Background()
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackModPlatform(ctx, packID, modID, "local", "", "", a.now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	mod.Source, mod.ProjectID, mod.VersionID = "local", "", ""
	mod.Category, mod.Description = "科技", "保留用户描述"
	if err := a.repo.UpdatePackMod(ctx, mod); err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	dir := filepath.Join(instance, "mods")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	return a, mod, dir, jar
}

func TestMissingArchiveRecoverySelectsExactHashAndPersistsSource(t *testing.T) {
	a, mod, dir, jar := missingArchiveFixture(t)
	var requested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		if r.URL.Path != "/exact.jar" {
			t.Error("downloaded wrong primary variant")
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write(jar)
	}))
	defer srv.Close()
	a.SetDirectDownloader(provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, srv.Client()))
	_, sha256, sha512 := measuredArchive(jar)
	ad := &hashRecoveryProvider{version: provider.Version{ID: "exact-release", ProjectID: "exact-project", Files: []provider.File{
		{Primary: true, SHA1: strings.Repeat("0", 40), DownloadURL: srv.URL + "/wrong.jar"},
		{SHA1: mod.SHA1, SHA256: sha256, SHA512: sha512, Size: int64(len(jar)), DownloadURL: srv.URL + "/exact.jar"},
	}}}
	a.SetProviderRegistry(provider.NewRegistry(ad))
	// VCS preview shares the byte reader; it must not restore or mutate source.
	if _, err := a.fetchModJarBytes(context.Background(), mod); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, mod.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview wrote file: %v", err)
	}
	result, err := a.parseAndPersistModContentOpts(context.Background(), mod.PackID, mod.ID, "recover", nil, true)
	if err != nil || result.ParsedCount == 0 {
		t.Fatalf("parse: %+v %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, mod.FileName))
	if err != nil || !bytes.Equal(got, jar) {
		t.Fatalf("restored bytes: %v", err)
	}
	updated, err := a.repo.GetPackModInPack(context.Background(), mod.PackID, mod.ID)
	if err != nil || updated.Source != "modrinth" || updated.ProjectID != "exact-project" || updated.VersionID != "exact-release" || updated.CurrentSelectionID == "" || updated.ModID != "testmod" {
		t.Fatalf("source/identity not persisted: %+v %v", updated, err)
	}
	if updated.Category != mod.Category || updated.Description != mod.Description {
		t.Fatalf("lost user metadata: %+v", updated)
	}
	locations, err := a.repo.ModFileLocations(context.Background(), mod.SHA1)
	if err != nil || !strings.Contains(strings.Join(locations, "\n"), srv.URL+"/exact.jar") {
		t.Fatalf("verified source location: %v %v", locations, err)
	}
	if len(requested) != 2 {
		t.Fatalf("unexpected downloads: %v", requested)
	}
	a.SetProviderRegistry(provider.NewRegistry())
	if _, err := a.parseAndPersistModContentOpts(context.Background(), mod.PackID, mod.ID, "offline-after-recovery", nil, true); err != nil {
		t.Fatalf("restored file unavailable offline: %v", err)
	}
}

func TestMissingArchiveRecoveryRejectsUnverifiedOrConflictingInputs(t *testing.T) {
	for _, scenario := range []string{"no exact file", "changed bytes", "wrong declared identity", "existing changed file", "cancelled", "pinned release mismatch"} {
		t.Run(scenario, func(t *testing.T) {
			a, mod, dir, jar := missingArchiveFixture(t)
			downloaded := jar
			if scenario == "changed bytes" {
				downloaded = []byte("different file")
			}
			if scenario == "wrong declared identity" {
				jar = manifestJar(t, "different_mod", "1.0")
				mod.SHA1, _, _ = measuredArchive(jar)
				if err := a.repo.UpsertJarIndex(context.Background(), store.JarIndexRecord{SHA1: mod.SHA1, FilePath: "test:wrong-id", SizeBytes: int64(len(jar))}); err != nil {
					t.Fatal(err)
				}
				if err := a.repo.UpdatePackMod(context.Background(), mod); err != nil {
					t.Fatal(err)
				}
				downloaded = jar
			}
			if scenario == "existing changed file" {
				if err := os.WriteFile(filepath.Join(dir, mod.FileName), []byte("user file"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(downloaded) }))
			defer srv.Close()
			a.SetDirectDownloader(provider.NewDirectDownloadExecutor(provider.URLPolicy{AllowPrivateNetworks: true}, srv.Client()))
			file := provider.File{SHA1: mod.SHA1, Size: int64(len(jar)), DownloadURL: srv.URL + "/exact.jar"}
			if scenario == "no exact file" {
				file.SHA1 = strings.Repeat("0", 40)
			}
			if scenario == "pinned release mismatch" {
				mod.Source, mod.ProjectID, mod.VersionID = "modrinth", "different-project", "different-release"
				if err := a.repo.SetPackModPlatform(context.Background(), mod.PackID, mod.ID, mod.Source, mod.ProjectID, mod.VersionID, a.now().UnixMilli()); err != nil {
					t.Fatal(err)
				}
			}
			a.SetProviderRegistry(provider.NewRegistry(&hashRecoveryProvider{version: provider.Version{ID: "release", ProjectID: "project", Files: []provider.File{file}}}))
			ctx := context.Background()
			if scenario == "cancelled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			_, err := a.parseAndPersistModContentOpts(ctx, mod.PackID, mod.ID, "rejected-"+scenario, nil, true)
			if scenario == "wrong declared identity" {
				var taskErr *task.TaskError
				if !errors.As(err, &taskErr) || taskErr.Code != "mod_identity_mismatch" {
					t.Fatalf("wrong rejection: %v", err)
				}
			}
			if err == nil {
				t.Fatal("unsafe recovery accepted")
			}
			got, readErr := os.ReadFile(filepath.Join(dir, mod.FileName))
			if scenario == "existing changed file" {
				if readErr != nil || string(got) != "user file" {
					t.Fatalf("overwrote user file: %q %v", got, readErr)
				}
			} else if !errors.Is(readErr, os.ErrNotExist) {
				t.Fatalf("rejected recovery wrote file: %v", readErr)
			}
			updated, _ := a.repo.GetPackModInPack(context.Background(), mod.PackID, mod.ID)
			if updated.Source != mod.Source || updated.ProjectID != mod.ProjectID || updated.VersionID != mod.VersionID {
				t.Fatalf("rejected recovery rewrote source: %+v", updated)
			}
		})
	}
}
