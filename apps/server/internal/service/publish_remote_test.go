package service

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

func TestP7RecoversRealHTTPUploadWithoutRepeatingIt(t *testing.T) {
	for _, outcome := range []string{"truncated", "gateway-timeout", "client-timeout", "processing"} {
		t.Run(outcome, func(t *testing.T) {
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
			archiveBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			hash := sha512.Sum512(archiveBytes)
			archiveSHA512 := hex.EncodeToString(hash[:])
			_, err = store.NewRepository(db).RegisterArtifact(ctx, store.ArtifactRecord{
				ID: "artifact-test", PackID: packID, PackVersionID: versionID, Path: path,
				FileName: "export.mrpack", Kind: "mrpack", SHA256: sha256, SizeBytes: size,
				SourceFingerprint: sha256,
			})
			if err != nil {
				t.Fatal(err)
			}

			var posts atomic.Int64
			var verified atomic.Bool
			version := fmt.Sprintf(`{"id":"remote1","project_id":"canonical","version_number":"v1","status":"listed","files":[{"hashes":{"sha512":%q}}]}`, archiveSHA512)
			receipt := func() string {
				if verified.Load() {
					return version
				}
				return strings.Replace(version, "canonical", "anotherProject", 1)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /v2/project/my-pack", "GET /v2/project/canonical":
					_, _ = io.WriteString(w, `{"id":"canonical","slug":"my-pack","title":"Test pack","project_type":"modpack"}`)
				case "GET /v2/project/canonical/version":
					if posts.Load() == 0 {
						// Swap the mutable export while the upload performs its
						// preflight. The previously verified staged bytes must win.
						if err := os.WriteFile(path, []byte("replaced"), 0600); err != nil {
							t.Error(err)
						}
						_, _ = io.WriteString(w, "[]")
					} else {
						_, _ = io.WriteString(w, "["+receipt()+"]")
					}
				case "GET /v2/version/remote1":
					_, _ = io.WriteString(w, receipt())
				case "POST /v2/version":
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Error(err)
						return
					}
					body, _, err := r.FormFile("pack")
					if err != nil {
						t.Error(err)
						return
					}
					defer body.Close()
					got, err := io.ReadAll(body)
					if err != nil || string(got) != string(archiveBytes) {
						t.Errorf("upload did not use the staged artifact: %v", err)
					}
					posts.Add(1)
					switch outcome {
					case "truncated":
						_, _ = io.WriteString(w, "{")
					case "gateway-timeout":
						w.WriteHeader(http.StatusGatewayTimeout)
					case "client-timeout":
						select {
						case <-r.Context().Done():
						case <-time.After(5 * time.Second):
							t.Error("upload connection stayed open after deadline")
						}
					case "processing":
						_, _ = io.WriteString(w, strings.Replace(version, "listed", "processing", 1))
					}
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			client := server.Client()
			if outcome == "client-timeout" {
				client.Timeout = time.Second
			}
			adapter, err := provider.NewHTTPAdapterWithPolicy(provider.Modrinth, server.URL, "test-token", client, provider.URLPolicy{AllowPrivateNetworks: true})
			if err != nil {
				t.Fatal(err)
			}
			p7 := NewP7Service(db)
			p7.SetProviderRegistry(provider.NewRegistry(adapter))
			input := PublishInput{PackID: packID, PackVersionID: versionID, Provider: "modrinth", ArtifactID: "artifact-test", IdempotencyKey: "first", ProjectID: "my-pack", VersionID: "v1"}
			rel, err := p7.PublishPack(ctx, input)
			if err != nil || rel.Status != "publishing" || posts.Load() != 1 {
				t.Fatalf("upload = %+v, %v", rel, err)
			}
			if outcome == "processing" {
				if rel.RemoteID != "remote1" || rel.ErrorCode != "" {
					t.Fatalf("processing receipt = %+v", rel)
				}
			} else if rel.ErrorCode != "publish_outcome_unknown" || rel.RemoteID != "" {
				t.Fatalf("uncertain upload = %+v", rel)
			}
			if err := os.WriteFile(path, archiveBytes, 0600); err != nil {
				t.Fatal(err)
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
			unverified, err := reopened.RetryPublish(ctx, rel.ID, "", "")
			if !errors.Is(err, ErrProviderStatusUnavailable) || unverified.Status != "publishing" || unverified.RemoteID != rel.RemoteID || posts.Load() != 1 {
				t.Fatalf("foreign receipt = %+v, %v with %d writes", unverified, err, posts.Load())
			}
			verified.Store(true)
			recovered, err := reopened.RetryPublish(ctx, rel.ID, "", "")
			if err != nil || recovered.RemoteID != "remote1" || recovered.Status != "succeeded" || posts.Load() != 1 {
				t.Fatalf("recovery = %+v, %v with %d writes", recovered, err, posts.Load())
			}
		})
	}
}
