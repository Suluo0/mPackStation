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
	version := fmt.Sprintf(`{"id":"remote1","project_id":"project","version_number":"1.2.0","status":"listed","files":[{"hashes":{"sha512":%q}}]}`, hash)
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
					first := strings.Replace(strings.Replace(version, hash, strings.Repeat("c", 128), 1), "remote1", "remote2", 1)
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

func TestPublicationRequiresTrustworthyProjectVersionAndDigest(t *testing.T) {
	hash := strings.Repeat("a", 128)
	version := fmt.Sprintf(`{"id":"r1","project_id":"target","version_number":"v1","files":[{"hashes":{"sha512":%q}}],"status":"listed"}`, hash)
	ctx := context.Background()
	for _, tc := range []struct{ name, receipt, list string }{
		{"foreign", strings.Replace(version, "target", "other", 1), ""},
		{"missing-project", strings.Replace(version, `"project_id":"target",`, "", 1), ""},
		{"missing-number", strings.Replace(version, `"version_number":"v1",`, "", 1), ""},
		{"invalid-id", strings.Replace(version, "r1", "..", 1), ""},
		{"null", "null", "null"},
		{"ambiguous", version + "{}", "[" + version + "," + strings.Replace(version, "r1", "r2", 1) + "]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/project/target/version" {
					list := tc.list
					if list == "" {
						list = "[" + tc.receipt + "]"
					}
					_, _ = io.WriteString(w, list)
					return
				}
				_, _ = io.WriteString(w, tc.receipt)
			}))
			defer server.Close()
			h, err := NewHTTPAdapterWithPolicy(Modrinth, server.URL, "token", server.Client(), URLPolicy{AllowPrivateNetworks: true})
			if err != nil {
				t.Fatal(err)
			}
			in := PublishRequest{ProjectID: "target", VersionID: "v1", FileName: "test.mrpack", FileSize: 1,
				FileBody: strings.NewReader("x"), SHA512: hash, GameVersion: "1.21.1", Loader: "fabric"}
			if _, err := h.Publish(ctx, in); !errors.Is(err, ErrPublishUnknown) {
				t.Fatalf("invalid receipt must remain uncertain, got %v", err)
			}
			if _, err := h.FindPublication(ctx, in); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("untrusted list must not permit a write, got %v", err)
			}
			if _, err := h.VerifyPublication(ctx, "r1", in); err == nil {
				t.Fatal("invalid receipt passed verification")
			}
		})
	}
	// Local validation must run before any remote request.
	h := &HTTPAdapter{name: Modrinth, token: "token"}
	in := PublishRequest{ProjectID: "target", VersionID: "v1", FileName: "test.mrpack", FileSize: 1,
		FileBody: strings.NewReader("x"), SHA512: strings.Repeat("z", 128), GameVersion: "1.21.1", Loader: "fabric"}
	if _, err := h.Publish(ctx, in); !errors.Is(err, ErrPublishRejected) {
		t.Fatalf("invalid digest before upload = %v", err)
	}
	if _, err := h.FindPublication(ctx, in); !errors.Is(err, ErrPublishRejected) {
		t.Fatalf("invalid digest before lookup = %v", err)
	}
}
