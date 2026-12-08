package service

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

type releaseRequest struct {
	ProjectID          string `json:"projectId"`
	SubmittedProjectID string `json:"submittedProjectId,omitempty"`
	VersionID          string `json:"versionId"`
	SHA512             string `json:"sha512,omitempty"`
}

func publicationRequest(rel store.ReleaseRecord) releaseRequest {
	var state struct {
		Request releaseRequest `json:"request"`
	}
	_ = json.Unmarshal([]byte(rel.RemoteState), &state)
	return state.Request
}

func (r releaseRequest) providerRequest() provider.PublishRequest {
	return provider.PublishRequest{ProjectID: r.ProjectID, VersionID: r.VersionID, SHA512: r.SHA512}
}

func modrinthArtifactRequest(artifact store.ArtifactRecord, staged *os.File, in provider.PublishRequest) (provider.PublishRequest, error) {
	if artifact.Kind != "mrpack" {
		return in, provider.ErrPublishUnsupported
	}
	archive, err := zip.NewReader(staged, artifact.SizeBytes)
	if err != nil {
		return in, ErrArtifactMissing
	}
	for _, entry := range archive.File {
		if entry.Name != mrpackManifestPath {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			return in, ErrArtifactMissing
		}
		var index mrpackManifest
		err = json.NewDecoder(io.LimitReader(file, 8<<20)).Decode(&index)
		_ = file.Close()
		if err != nil || index.Game != "minecraft" || index.FormatVersion != 1 {
			return in, provider.ErrPublishUnsupported
		}
		in.GameVersion = index.Dependencies["minecraft"]
		for loader, key := range map[string]string{"fabric": "fabric-loader", "forge": "forge", "neoforge": "neoforge", "quilt": "quilt-loader"} {
			if index.Dependencies[key] != "" {
				if in.Loader != "" {
					return in, provider.ErrPublishUnsupported
				}
				in.Loader = loader
			}
		}
		if in.Loader == "" || in.GameVersion == "" {
			return in, provider.ErrPublishUnsupported
		}
		return in, nil
	}
	return in, provider.ErrPublishUnsupported
}

func readPublicationArtifact(artifact store.ArtifactRecord, dst io.Writer) (string, error) {
	file, err := os.Open(artifact.Path)
	if err != nil {
		return "", ErrArtifactMissing
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != artifact.SizeBytes {
		return "", ErrArtifactMissing
	}
	sha256Hash, sha512Hash := sha256.New(), sha512.New()
	n, err := io.Copy(io.MultiWriter(dst, sha256Hash, sha512Hash), io.LimitReader(file, artifact.SizeBytes+1))
	if err != nil || n != artifact.SizeBytes || !strings.EqualFold(artifact.SHA256, hex.EncodeToString(sha256Hash.Sum(nil))) {
		return "", ErrArtifactMissing
	}
	return hex.EncodeToString(sha512Hash.Sum(nil)), nil
}

func (s *P7Service) prepareHTTPRelease(ctx context.Context, artifact store.ArtifactRecord, in PublishInput) (releaseRequest, bool, error) {
	target := releaseRequest{ProjectID: in.ProjectID, VersionID: in.VersionID}
	adapter, err := s.registry.Get(in.Provider)
	if err != nil {
		return target, false, nil
	}
	httpAdapter, ok := adapter.(*provider.HTTPAdapter)
	if !ok {
		return target, false, nil
	}
	if in.Provider != string(provider.Modrinth) || artifact.Kind != "mrpack" {
		return target, false, &DomainError{Status: 422, Code: "publish_unsupported", Message: "this platform cannot publish the selected artifact"}
	}
	if strings.TrimSpace(in.ProjectID) == "" || strings.TrimSpace(in.VersionID) == "" {
		return target, false, ErrInvalidBuildInput
	}
	target.SHA512, err = readPublicationArtifact(artifact, io.Discard)
	if err != nil {
		return target, false, err
	}
	// Resolve slugs to one immutable project ID before comparing local targets.
	projectID, err := httpAdapter.ResolvePublicationProject(ctx, in.ProjectID)
	if err != nil {
		return target, false, &DomainError{Status: 502, Code: "provider_unavailable", Message: "the target project could not be verified"}
	}
	target.SubmittedProjectID = in.ProjectID
	target.ProjectID = projectID
	return target, true, nil
}

func (s *P7Service) finishRemotePublication(ctx context.Context, rel store.ReleaseRecord, remote provider.RemoteStatus) (Release, error) {
	state, _ := mergeRemoteState(rel.RemoteState, map[string]string{"status": remote.Status, "url": remote.URL, "detail": remote.Detail})
	status := normalizeRemoteStatus(remote.Status)
	if err := s.repo.FinishRelease(ctx, rel.ID, status, remote.ID, string(state), "", "", s.nowMillis()); err != nil && !errors.Is(err, store.ErrConflict) {
		return Release{}, err
	}
	latest, err := s.repo.GetRelease(ctx, rel.ID)
	return releaseDTO(latest), err
}
