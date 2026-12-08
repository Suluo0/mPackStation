package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModrinthPublishHTTP(t *testing.T) {
	hash := strings.Repeat("a", 128)
	version := fmt.Sprintf(`{"id":"remote1","version_number":"1.2.0","status":"listed","files":[{"hashes":{"sha512":%q}}]}`, hash)
	for _, outcome := range []string{"success", "lost-receipt", "http-timeout", "rejected"} {
		t.Run(outcome, func(t *testing.T) {
			added := false
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "test-token" {
					t.Error("missing authorization header")
				}
				switch r.Method + " " + r.URL.Path {
				case "POST /v2/version":
					posts++
					if err := r.ParseMultipartForm(128 << 10); err != nil {
						t.Errorf("parse upload: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					var data map[string]any
					if err := json.Unmarshal([]byte(r.FormValue("data")), &data); err != nil || data["project_id"] != "project" || data["version_number"] != "1.2.0" {
						t.Errorf("invalid metadata: %v", err)
					}
					file, header, err := r.FormFile("pack")
					if err != nil {
						t.Errorf("read upload: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					defer file.Close()
					payload, err := io.ReadAll(file)
					if err != nil || header.Filename != "pack.mrpack" || string(payload) != "archive bytes" {
						t.Errorf("invalid upload file: %v", err)
					}
					if outcome == "rejected" {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					added = true
					switch outcome {
					case "lost-receipt":
						_, _ = io.WriteString(w, "{}")
					case "http-timeout":
						w.WriteHeader(http.StatusGatewayTimeout)
					default:
						_, _ = io.WriteString(w, version)
					}
				case "GET /v2/project/project/version":
					if !added {
						_, _ = io.WriteString(w, "[]")
						return
					}
					first := strings.Replace(version, hash, strings.Repeat("c", 128), 1)
					_, _ = io.WriteString(w, "["+first+","+version+"]")
				case "GET /v2/version/remote1":
					_, _ = io.WriteString(w, version)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			adapter, err := NewHTTPAdapterWithPolicy(Modrinth, server.URL, "test-token", server.Client(), URLPolicy{AllowPrivateNetworks: true})
			if err != nil {
				t.Fatal(err)
			}
			archive := "archive bytes"
			in := PublishRequest{ProjectID: "project", VersionID: "1.2.0", FileName: "pack.mrpack",
				FileSize: int64(len(archive)), FileBody: strings.NewReader(archive),
				SHA512: hash, GameVersion: "1.21.1", Loader: "fabric"}
			ctx := context.Background()
			result, err := adapter.Publish(ctx, in)
			if outcome == "rejected" {
				if !errors.Is(err, ErrPublishRejected) {
					t.Fatalf("expected confirmed rejection, got %v", err)
				}
				return
			}
			if outcome == "success" {
				if err != nil || result.RemoteID != "remote1" || result.Status != "succeeded" {
					t.Fatalf("result = %+v, %v", result, err)
				}
			} else if !errors.Is(err, ErrPublishUnknown) {
				t.Fatalf("expected uncertain outcome, got %v", err)
			}
			recovered, err := adapter.FindPublication(ctx, in)
			if err != nil || recovered.ID != "remote1" || posts != 1 {
				t.Fatalf("recovery = %+v, %v with %d writes", recovered, err, posts)
			}
			in.SHA512 = strings.Repeat("b", 128)
			if _, err := adapter.FindPublication(ctx, in); !errors.Is(err, ErrPublishTargetConflict) {
				t.Fatalf("different file must conflict, got %v", err)
			}
			if status, err := adapter.RemoteStatus(ctx, "remote1"); err != nil || status.Status != "succeeded" {
				t.Fatalf("remote status = %+v, %v", status, err)
			}
		})
	}
}
