package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

func TestP7RecoversRealHTTPUploadWithoutRepeatingIt(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ctx := context.Background()
			db, _, packID, versionID := newP7Fixture(t)
			defer db.Close()

			path := filepath.Join(t.TempDir(), "export.mrpack")
			index, err := json.Marshal(newMrpackManifest(
				store.PackRecord{Name: "Test pack", MCVersion: "1.21.1", Loader: "fabric", LoaderVersion: "0.16.0"},
				"v1", nil,
			))
			if err != nil {
				t.Fatal(err)
			}
			archive, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeDeterministicZip(archive, []normalizedBuildFile{{Path: mrpackManifestPath, Data: index}}); err != nil {
				t.Fatal(err)
			}
			if err := archive.Close(); err != nil {
				t.Fatal(err)
			}
			sha256, size, err := hashFile(path)
			if err != nil {
				t.Fatal(err)
			}
			sha512, err := publicationSHA512(path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = store.NewRepository(db).RegisterArtifact(ctx, store.ArtifactRecord{
				ID: "artifact-test", PackID: packID, PackVersionID: versionID, Path: path,
				FileName: "export.mrpack", Kind: "mrpack", SHA256: sha256, SizeBytes: size,
				SourceFingerprint: sha256,
			})
			if err != nil {
				t.Fatal(err)
			}

			var posts atomic.Int64
			version := fmt.Sprintf(`{"id":"remote1","version_number":"v1","status":"listed","files":[{"hashes":{"sha512":%q}}]}`, sha512)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /v2/project/my-pack", "GET /v2/project/canonical":
					_, _ = io.WriteString(w, `{"id":"canonical","slug":"my-pack","title":"Test pack","project_type":"modpack"}`)
				case "GET /v2/project/canonical/version":
					if posts.Load() == 0 {
						_, _ = io.WriteString(w, "[]")
					} else {
						_, _ = io.WriteString(w, "["+version+"]")
					}
				case "POST /v2/version":
					_, _ = io.Copy(io.Discard, r.Body)
					posts.Add(1)
					w.WriteHeader(status)
					// A successful request can still have a missing/truncated receipt.
					_, _ = io.WriteString(w, "{")
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			adapter, err := provider.NewHTTPAdapterWithPolicy(provider.Modrinth, server.URL, "test-token", server.Client(), provider.URLPolicy{AllowPrivateNetworks: true})
			if err != nil {
				t.Fatal(err)
			}
			p7 := NewP7Service(db)
			p7.SetProviderRegistry(provider.NewRegistry(adapter))
			input := PublishInput{PackID: packID, PackVersionID: versionID, Provider: "modrinth", ArtifactID: "artifact-test", IdempotencyKey: "first", ProjectID: "my-pack", VersionID: "v1"}
			rel, err := p7.PublishPack(ctx, input)
			if err != nil || rel.Status != "publishing" || rel.ErrorCode != "publish_outcome_unknown" {
				t.Fatalf("upload = %+v, %v", rel, err)
			}
			input.IdempotencyKey, input.ProjectID = "second", "canonical"
			duplicate, err := p7.PublishPack(ctx, input)
			if err != nil || duplicate.ID != rel.ID || posts.Load() != 1 {
				t.Fatalf("different key = %+v, %v with %d writes", duplicate, err, posts.Load())
			}

			// Reopening the service is enough: recovery does not consult memory
			// or read the artifact again.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			reopened := NewP7Service(db)
			reopened.SetProviderRegistry(provider.NewRegistry(adapter))
			recovered, err := reopened.RetryPublish(ctx, rel.ID, "", "")
			if err != nil || recovered.RemoteID != "remote1" || recovered.Status != "succeeded" || posts.Load() != 1 {
				t.Fatalf("recovery = %+v, %v with %d writes", recovered, err, posts.Load())
			}
		})
	}
}
