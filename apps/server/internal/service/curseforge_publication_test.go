package service

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

type blockedPublicationTransport struct{ attempts atomic.Int32 }

func (b *blockedPublicationTransport) RoundTrip(*http.Request) (*http.Response, error) {
	b.attempts.Add(1)
	return nil, errors.New("unexpected provider request")
}

// The production adapter has a metadata API key only. It must neither admit
// a new upload nor turn unverifiable prior sends into retryable failures.
func TestCurseForgePublicationRequiresAuthorSupport(t *testing.T) {
	ctx := t.Context()
	db, app, pack, version := newP7Fixture(t)
	defer db.Close()
	if err := app.RegisterExportDirectory(ctx, "tests", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	built, err := app.BuildPack(ctx, BuildInput{
		PackID: pack, PackVersionID: version, ExportDirName: "tests",
		Files:  []BuildFile{{Path: "manifest.json", Content: []byte("{}")}},
		Checks: []DeliveryCheck{{Kind: "version", Status: "passed"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	block := &blockedPublicationTransport{}
	adapter, err := provider.NewHTTPAdapterWithPolicy(provider.CurseForge, "https://127.0.0.1", "fixture-only",
		&http.Client{Transport: block}, provider.URLPolicy{AllowPrivateNetworks: true})
	if err != nil {
		t.Fatal(err)
	}
	s := NewP7Service(db)
	s.SetProviderRegistry(provider.NewRegistry(adapter))
	input := PublishInput{Provider: "curseforge", PackID: pack, PackVersionID: version, ArtifactID: built.Artifact.ID,
		IdempotencyKey: "cf-unsupported", ProjectID: "10001", VersionID: "1.0"}
	if _, err := adapter.Publish(ctx, provider.PublishRequest{
		ProjectID: input.ProjectID, VersionID: input.VersionID, FileName: "pack.zip",
	}); !errors.Is(err, provider.ErrPublishUnsupported) {
		t.Fatalf("unexpected provider response: %v", err)
	}
	var domain *DomainError
	if _, err := s.PublishPack(ctx, input); !errors.As(err, &domain) || domain.Status != 422 || domain.Code != "publish_unsupported" {
		t.Fatalf("unexpected admission: %v", err)
	}
	if rows, err := s.ListReleases(ctx, pack, version); err != nil || len(rows) != 0 {
		t.Fatal("unsupported target reserved a release", rows, err)
	}
	for _, receipt := range []string{"", "92452"} {
		key := "cf-pending-" + receipt
		request := releaseRequest{ProjectID: input.ProjectID, VersionID: input.VersionID + receipt, SHA512: strings.Repeat("1", 128)}
		state, err := json.Marshal(map[string]releaseRequest{"request": request})
		if err != nil {
			t.Fatal(err)
		}
		prior, err := s.repo.CreateRelease(ctx, store.ReleaseRecord{ID: key, PackID: pack, PackVersionID: version,
			ArtifactID: input.ArtifactID, Provider: input.Provider, IdempotencyKey: key, RemoteID: receipt,
			RemoteState: string(state), Status: "publishing", ErrorCode: "publish_outcome_unknown", CreatedAt: 1, UpdatedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.PollRelease(ctx, key); !errors.Is(err, ErrProviderStatusUnavailable) {
			t.Fatal("poll", err)
		}
		if _, err := s.RetryPublish(ctx, key, request.ProjectID, request.VersionID); !errors.Is(err, ErrProviderStatusUnavailable) {
			t.Fatal("retry", err)
		}
		if after, err := s.repo.GetRelease(ctx, key); err != nil || after != prior {
			t.Fatal("unverified receipt changed", after, err)
		}
	}
	if n := block.attempts.Load(); n != 0 {
		t.Fatalf("attempted %d network requests", n)
	}
}
