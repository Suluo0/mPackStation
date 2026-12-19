package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	ErrPublishUnsupported    = errors.New("provider does not support publishing this artifact")
	ErrPublishRejected       = errors.New("provider rejected publication")
	ErrPublishUnknown        = errors.New("provider publication outcome is unknown")
	ErrPublishTargetConflict = errors.New("remote project already has a version with this number")
)

var modrinthPublishID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var publicationSHA512 = regexp.MustCompile(`^[0-9a-fA-F]{128}$`)

type modrinthPublication struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	VersionNumber string `json:"version_number"`
	Status        string `json:"status"`
	Files         []struct {
		Hashes struct {
			SHA512 string `json:"sha512"`
		} `json:"hashes"`
	} `json:"files"`
}

func (v modrinthPublication) matches(in PublishRequest) bool {
	if v.ProjectID != in.ProjectID || v.VersionNumber != in.VersionID || !publicationSHA512.MatchString(in.SHA512) {
		return false
	}
	for _, file := range v.Files {
		if strings.EqualFold(file.Hashes.SHA512, in.SHA512) {
			return true
		}
	}
	return false
}

func (v modrinthPublication) remoteStatus() (RemoteStatus, error) {
	if !modrinthPublishID.MatchString(v.ID) {
		return RemoteStatus{}, ErrUnavailable
	}
	status := "publishing"
	switch v.Status {
	case "listed", "unlisted", "archived":
		status = "succeeded"
	case "rejected":
		status = "failed"
	}
	return RemoteStatus{ID: v.ID, Status: status}, nil
}

func (h *HTTPAdapter) Publish(ctx context.Context, in PublishRequest) (PublishResult, error) {
	if h.name != Modrinth || strings.ToLower(filepath.Ext(in.FileName)) != ".mrpack" {
		return PublishResult{}, ErrPublishUnsupported
	}
	if h.token == "" {
		return PublishResult{}, ErrUnauthorized
	}
	if !modrinthPublishID.MatchString(in.ProjectID) || strings.TrimSpace(in.VersionID) == "" || in.GameVersion == "" || in.Loader == "" {
		return PublishResult{}, ErrPublishRejected
	}
	metadata := struct {
		ProjectID    string   `json:"project_id"`
		Name         string   `json:"name"`
		Version      string   `json:"version_number"`
		Changelog    string   `json:"changelog"`
		VersionType  string   `json:"version_type"`
		GameVersions []string `json:"game_versions"`
		Loaders      []string `json:"loaders"`
		Dependencies []any    `json:"dependencies"`
		FileParts    []string `json:"file_parts"`
		PrimaryFile  string   `json:"primary_file"`
		Featured     bool     `json:"featured"`
		Status       string   `json:"status"`
	}{
		ProjectID: in.ProjectID, Name: in.VersionID, Version: in.VersionID, Changelog: in.Changelog,
		VersionType: in.ReleaseType, GameVersions: []string{in.GameVersion},
		Loaders: []string{in.Loader}, Dependencies: []any{}, FileParts: []string{"pack"},
		PrimaryFile: "pack", Status: "listed",
	}
	switch metadata.VersionType {
	case "alpha", "beta", "release":
	default:
		metadata.VersionType = "release"
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return PublishResult{}, ErrPublishRejected
	}
	if in.FileBody == nil || in.FileSize <= 0 || !publicationSHA512.MatchString(in.SHA512) {
		return PublishResult{}, ErrPublishRejected
	}

	var envelope bytes.Buffer
	multipartWriter := multipart.NewWriter(&envelope)
	if err := multipartWriter.WriteField("data", string(data)); err != nil {
		return PublishResult{}, ErrPublishRejected
	}
	if _, err := multipartWriter.CreateFormFile("pack", filepath.Base(in.FileName)); err != nil {
		return PublishResult{}, ErrPublishRejected
	}
	prefix := bytes.NewReader(bytes.Clone(envelope.Bytes()))
	envelope.Reset()
	if err := multipartWriter.Close(); err != nil {
		return PublishResult{}, ErrPublishRejected
	}
	suffix := bytes.NewReader(envelope.Bytes())

	u := *h.base
	u.Path = strings.TrimRight(u.Path, "/") + "/v2/version"
	u.RawQuery = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), io.MultiReader(prefix, in.FileBody, suffix))
	if err != nil {
		return PublishResult{}, ErrPublishRejected
	}
	req.ContentLength = prefix.Size() + in.FileSize + suffix.Size()
	req.Header.Set("Authorization", h.token)
	req.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	req.Header.Set("User-Agent", "mPackStation/mPackStation")
	client := *h.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return PublishResult{}, ErrPublishUnknown
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return PublishResult{}, ErrPublishRejected
	case http.StatusUnauthorized, http.StatusForbidden:
		return PublishResult{}, ErrUnauthorized
	case http.StatusTooManyRequests:
		return PublishResult{}, ErrRateLimited
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return PublishResult{}, ErrPublishUnknown
	}
	var version modrinthPublication
	receipt, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(receipt) > 1<<20 || json.Unmarshal(receipt, &version) != nil {
		return PublishResult{}, ErrPublishUnknown
	}
	remote, err := version.remoteStatus()
	if err != nil || !version.matches(in) {
		return PublishResult{}, ErrPublishUnknown
	}
	return PublishResult{RemoteID: remote.ID, Status: remote.Status}, nil
}

func (h *HTTPAdapter) RemoteStatus(ctx context.Context, id string) (RemoteStatus, error) {
	return h.publicationStatus(ctx, id, nil)
}

// VerifyPublication checks the durable target even when a receipt ID is known.
func (h *HTTPAdapter) VerifyPublication(ctx context.Context, id string, in PublishRequest) (RemoteStatus, error) {
	if !modrinthPublishID.MatchString(in.ProjectID) || strings.TrimSpace(in.VersionID) == "" {
		return RemoteStatus{}, ErrPublishRejected
	}
	return h.publicationStatus(ctx, id, &in)
}

func (h *HTTPAdapter) publicationStatus(ctx context.Context, id string, in *PublishRequest) (RemoteStatus, error) {
	if h.name != Modrinth {
		return RemoteStatus{}, ErrPublishUnsupported
	}
	if !modrinthPublishID.MatchString(id) {
		return RemoteStatus{}, ErrNotFound
	}
	var version modrinthPublication
	if err := h.call(FreshMetadata(ctx), http.MethodGet, "/v2/version/"+url.PathEscape(id), nil, &version); err != nil {
		return RemoteStatus{}, err
	}
	if version.ID != id || (in != nil && !version.matches(*in)) {
		return RemoteStatus{}, ErrUnavailable
	}
	return version.remoteStatus()
}

// FindPublication matches both the version number and artifact bytes under the
// requested project. A negative lookup after a write does not prove rejection.
func (h *HTTPAdapter) FindPublication(ctx context.Context, in PublishRequest) (RemoteStatus, error) {
	if h.name != Modrinth {
		return RemoteStatus{}, ErrPublishUnsupported
	}
	if h.token == "" {
		return RemoteStatus{}, ErrUnauthorized
	}
	if !modrinthPublishID.MatchString(in.ProjectID) || strings.TrimSpace(in.VersionID) == "" || !publicationSHA512.MatchString(in.SHA512) {
		return RemoteStatus{}, ErrPublishRejected
	}
	var versions []modrinthPublication
	if err := h.call(FreshMetadata(ctx), http.MethodGet, "/v2/project/"+url.PathEscape(in.ProjectID)+"/version", nil, &versions); err != nil {
		if errors.Is(err, ErrNotFound) {
			return RemoteStatus{}, ErrUnavailable
		}
		return RemoteStatus{}, err
	}
	// Only a well-formed project list can establish absence before a POST.
	if versions == nil {
		return RemoteStatus{}, ErrUnavailable
	}
	var foundVersion bool
	var match *modrinthPublication
	for _, version := range versions {
		if version.ProjectID != in.ProjectID || !modrinthPublishID.MatchString(version.ID) || strings.TrimSpace(version.VersionNumber) == "" {
			return RemoteStatus{}, ErrUnavailable
		}
		if version.VersionNumber != in.VersionID {
			continue
		}
		foundVersion = true
		if version.matches(in) {
			if match != nil && match.ID != version.ID {
				return RemoteStatus{}, ErrUnavailable
			}
			match = &version
		}
	}
	if match != nil {
		return match.remoteStatus()
	}
	if foundVersion {
		return RemoteStatus{}, ErrPublishTargetConflict
	}
	return RemoteStatus{}, ErrNotFound
}

// ResolvePublicationProject returns the immutable ID of an existing modpack.
func (h *HTTPAdapter) ResolvePublicationProject(ctx context.Context, id string) (string, error) {
	if h.name != Modrinth {
		return "", ErrPublishUnsupported
	}
	if h.token == "" {
		return "", ErrUnauthorized
	}
	if !modrinthPublishID.MatchString(id) {
		return "", ErrPublishRejected
	}
	var project struct {
		ID   string `json:"id"`
		Type string `json:"project_type"`
	}
	if err := h.call(FreshMetadata(ctx), http.MethodGet, "/v2/project/"+url.PathEscape(id), nil, &project); err != nil {
		return "", err
	}
	if !modrinthPublishID.MatchString(project.ID) || project.Type != "modpack" {
		return "", ErrPublishUnsupported
	}
	return project.ID, nil
}
