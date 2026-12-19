package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

var (
	// ErrPublishFailed is returned after a provider call failed and the
	// durable release was marked failed. Retrying is always explicit.
	ErrPublishFailed = errors.New("publish failed")
	// ErrPublishIdempotencyConflict means a key was reused for another input.
	ErrPublishIdempotencyConflict = errors.New("publish idempotency key conflict")
	// ErrProviderStatusUnavailable means a remote state probe could not be
	// completed; the existing release state is intentionally preserved.
	ErrProviderStatusUnavailable = errors.New("provider status unavailable")
)

// PublishInput identifies one explicit publication request.
type PublishInput struct {
	PackID, PackVersionID, Provider, ArtifactID, IdempotencyKey string
	ProjectID, VersionID                                        string
}

// Release is the public, credential-free release state.
type Release struct {
	ID             string `json:"id"`
	PackID         string `json:"packId"`
	PackVersionID  string `json:"packVersionId"`
	Provider       string `json:"provider"`
	Status         string `json:"status"`
	RemoteID       string `json:"remoteId"`
	IdempotencyKey string `json:"idempotencyKey"`
	RemoteState    string `json:"remoteState"`
	ArtifactID     string `json:"artifactId"`
	ErrorCode      string `json:"errorCode"`
	ErrorMessage   string `json:"errorMessage"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

// P7Service owns build publication orchestration while SQL remains in store
// and remote HTTP remains behind provider.Adapter.
type P7Service struct {
	repo     *store.Repository
	registry *provider.Registry
	queue    *task.Queue
	now      func() time.Time
	// Only invocation-local copies carry a commit authority. The shared HTTP
	// and task registration object is never mutated by a running handler.
	commitFn func(ctx context.Context, fn func(ctx context.Context, repo *store.Repository) error) error
}

func (s *P7Service) commitRepo(ctx context.Context, fn func(ctx context.Context, repo *store.Repository) error) error {
	return runCommit(ctx, s.repo, s.commitFn, fn)
}

func (s *P7Service) withFencedCommit(ex *task.Execution, auth *task.CommitAuthority, inputVersion string) *P7Service {
	view := *s
	view.commitFn = fencedCommit(s.repo, ex, auth, inputVersion)
	return &view
}

// NewP7Service creates the P7 service over a migrated database.
func NewP7Service(db *sql.DB, readers ...*sql.DB) *P7Service {
	if db == nil {
		return &P7Service{now: time.Now}
	}
	return &P7Service{repo: repositoryWithReaders(db, readers), now: time.Now}
}

// RegisterExportDirectory forwards the explicit destination approval through
// the same API rule set used by non-HTTP callers.
func (s *P7Service) RegisterExportDirectory(ctx context.Context, name, directory string) error {
	if err := s.ready(); err != nil {
		return err
	}
	a := &API{repo: s.repo, now: s.now}
	return a.RegisterExportDirectory(ctx, name, directory)
}

// BuildPack forwards deterministic build orchestration through the service
// boundary. It exists on P7Service so the HTTP composition root can keep P7
// routes independent from the broad dashboard API.
func (s *P7Service) BuildPack(ctx context.Context, in BuildInput) (BuildResult, error) {
	if err := s.ready(); err != nil {
		return BuildResult{}, err
	}
	a := &API{repo: s.repo, now: s.now}
	return a.BuildPack(ctx, in)
}

func (s *P7Service) ListDeliveryChecks(ctx context.Context, packID, versionID string) ([]DeliveryCheck, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	a := &API{repo: s.repo, now: s.now}
	return a.ListDeliveryChecks(ctx, packID, versionID)
}
func (s *P7Service) RunDeliveryChecks(ctx context.Context, packID, versionID string, checks []DeliveryCheck) ([]DeliveryCheck, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	a := &API{repo: s.repo, now: s.now}
	return a.RunDeliveryChecks(ctx, packID, versionID, checks)
}
func (s *P7Service) ListArtifacts(ctx context.Context, packID, versionID string) ([]Artifact, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	a := &API{repo: s.repo, now: s.now}
	return a.ListArtifacts(ctx, packID, versionID)
}
func (s *P7Service) ReadArtifact(ctx context.Context, packID, artifactID string) (Artifact, []byte, error) {
	if err := s.ready(); err != nil {
		return Artifact{}, nil, err
	}
	a := &API{repo: s.repo, now: s.now}
	return a.ReadArtifact(ctx, packID, artifactID)
}

// ArtifactInputs returns the canonical source manifest for a registered artifact.
func (s *P7Service) ArtifactInputs(ctx context.Context, packID, artifactID string) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	artifact, err := s.repo.GetArtifact(ctx, artifactID)
	if IsNotFound(err) || (err == nil && artifact.PackID != packID) {
		return nil, NotFoundError("artifact_not_found", "artifact not found")
	}
	if err != nil {
		return nil, err
	}
	manifest, err := s.repo.BuiltSourceManifest(ctx, artifact)
	if IsNotFound(err) {
		return nil, NotFoundError("artifact_inputs_unavailable", "artifact inputs are unavailable")
	}
	return manifest, err
}

// SetProviderRegistry injects normalized CurseForge/Modrinth adapters.
func (s *P7Service) SetProviderRegistry(registry *provider.Registry) {
	if s != nil {
		s.registry = registry
	}
}

func (s *P7Service) ready() error {
	if s == nil || s.repo == nil {
		return ErrUnavailable
	}
	return nil
}

// PublishPack creates a durable idempotency record and performs one explicit
// provider call. A repeated request for a succeeded, publishing, or failed
// key returns the recorded state without invoking the provider again.
func (s *P7Service) PublishPack(ctx context.Context, in PublishInput) (Release, error) {
	if err := s.ready(); err != nil {
		return Release{}, err
	}
	if err := validatePublishInput(in); err != nil {
		return Release{}, err
	}
	// Reads that decide admission run on their own bounded context: after a
	// cancel the invocation context is dead, and "may I commit?" must still be
	// answerable, otherwise the refusal reads as `context canceled` (B-14).
	admitCtx, cancelAdmit := admissionContext(ctx)
	defer cancelAdmit()
	if _, err := s.repo.GetPackVersion(admitCtx, in.PackID, in.PackVersionID); err != nil {
		if IsNotFound(err) {
			return Release{}, NotFoundError("pack_version_not_found", "pack version not found")
		}
		return Release{}, err
	}
	artifact, err := s.repo.GetArtifact(admitCtx, in.ArtifactID)
	if err != nil {
		if IsNotFound(err) {
			return Release{}, NotFoundError("artifact_not_found", "artifact not found")
		}
		return Release{}, err
	}
	if artifact.PackID != in.PackID || artifact.PackVersionID != in.PackVersionID || artifact.Status != "ready" {
		return Release{}, &DomainError{Status: 422, Code: "release_artifact_not_ready", Message: "artifact is not ready for publication"}
	}
	if existing, err := s.repo.GetReleaseByKey(admitCtx, in.Provider, in.IdempotencyKey); err == nil {
		prior := publicationRequest(existing)
		if existing.PackID != in.PackID || existing.PackVersionID != in.PackVersionID || existing.ArtifactID != in.ArtifactID ||
			(prior.ProjectID != "" && prior.ProjectID != in.ProjectID && prior.SubmittedProjectID != in.ProjectID) ||
			(prior.VersionID != "" && prior.VersionID != in.VersionID) {
			return Release{}, ErrPublishIdempotencyConflict
		}
		if existing.Status != "pending" {
			return releaseDTO(existing), nil
		}
	} else if !IsNotFound(err) {
		return Release{}, err
	}
	now := s.nowMillis()
	target, realUpload, err := s.prepareHTTPRelease(ctx, artifact, in)
	if err != nil {
		return Release{}, err
	}
	requestState, _ := json.Marshal(map[string]releaseRequest{"request": target})
	created := store.ReleaseRecord{ID: newID("release"), PackID: in.PackID, PackVersionID: in.PackVersionID, Provider: in.Provider, Status: "pending", IdempotencyKey: in.IdempotencyKey, RemoteState: string(requestState), ArtifactID: in.ArtifactID, CreatedAt: now, UpdatedAt: now}
	// The release row is the durable admission of the publication and the
	// idempotency record that prevents a second external call. It is written
	// under the caller's fenced commit transaction when a task handler drives
	// the publish, so admission and authority cannot be separated (B-14).
	var rel store.ReleaseRecord
	if err := s.commitRepo(admitCtx, func(ctx context.Context, repo *store.Repository) error {
		var rerr error
		rel, rerr = repo.CreateRelease(ctx, created)
		return rerr
	}); err != nil {
		return Release{}, err
	}
	if rel.PackID != in.PackID || rel.PackVersionID != in.PackVersionID || rel.ArtifactID != in.ArtifactID {
		return Release{}, ErrPublishIdempotencyConflict
	}
	prior := publicationRequest(rel)
	if (prior.ProjectID != "" || prior.VersionID != "") && (prior.ProjectID != target.ProjectID || prior.VersionID != target.VersionID) {
		return Release{}, ErrPublishIdempotencyConflict
	}
	if rel.Status != "pending" || (rel.ID != created.ID && !realUpload) {
		return releaseDTO(rel), nil
	}
	return s.publishOnce(ctx, rel, artifact, target.ProjectID, target.VersionID)
}

// RetryPublish is the only way to retry a failed non-idempotent publication.
// It must be invoked intentionally by an operator or a future task handler.
func (s *P7Service) RetryPublish(ctx context.Context, releaseID, projectID, versionID string) (Release, error) {
	if err := s.ready(); err != nil {
		return Release{}, err
	}
	rel, err := s.repo.GetRelease(ctx, releaseID)
	if err != nil {
		if IsNotFound(err) {
			return Release{}, NotFoundError("release_not_found", "release not found")
		}
		return Release{}, err
	}
	if rel.Status == "publishing" && publicationRequest(rel).SHA512 != "" {
		return s.PollRelease(ctx, releaseID)
	}
	if rel.Status != "failed" {
		return Release{}, &DomainError{Status: 409, Code: "release_not_retryable", Message: "only a failed release can be retried"}
	}
	artifact, err := s.repo.GetArtifact(ctx, rel.ArtifactID)
	if err != nil {
		return Release{}, err
	}
	target := publicationRequest(rel)
	if (projectID != "" && projectID != target.ProjectID && projectID != target.SubmittedProjectID) || (versionID != "" && versionID != target.VersionID) {
		return Release{}, ErrPublishIdempotencyConflict
	}
	return s.publishOnce(ctx, rel, artifact, target.ProjectID, target.VersionID)
}

func (s *P7Service) publishOnce(ctx context.Context, rel store.ReleaseRecord, artifact store.ArtifactRecord, projectID, versionID string) (Release, error) {
	if err := s.commitRepo(ctx, func(ctx context.Context, repo *store.Repository) error {
		return repo.SetReleasePublishing(ctx, rel.ID, s.nowMillis())
	}); err != nil {
		if !errors.Is(err, store.ErrConflict) {
			return Release{}, err
		}
		latest, getErr := s.repo.GetRelease(ctx, rel.ID)
		return releaseDTO(latest), getErr
	}
	// Once admitted, persist the outcome even if the HTTP caller disconnected.
	finishCtx := context.WithoutCancel(ctx)
	if err := verifyArtifactFile(artifact.Path, artifact.SHA256, artifact.SizeBytes); err != nil {
		return s.finishPublishFailure(finishCtx, rel.ID, "artifact_missing")
	}
	if rel.Provider == "local" {
		state, _ := mergeRemoteState(rel.RemoteState, map[string]string{"provider": "local", "status": "succeeded"})
		if err := s.repo.FinishRelease(ctx, rel.ID, "succeeded", artifact.ID, string(state), "", "", s.nowMillis()); err != nil {
			return Release{}, err
		}
		latest, err := s.repo.GetRelease(ctx, rel.ID)
		return releaseDTO(latest), err
	}
	if s.registry == nil {
		return s.finishPublishFailure(ctx, rel.ID, "provider_unavailable")
	}
	adapter, err := s.registry.Get(rel.Provider)
	if err != nil {
		return s.finishPublishFailure(ctx, rel.ID, "provider_unavailable")
	}
	request := provider.PublishRequest{ProjectID: projectID, VersionID: versionID, FilePath: artifact.Path}
	target := publicationRequest(rel)
	if target.SHA512 != "" {
		version, err := s.repo.GetPackVersion(ctx, rel.PackID, rel.PackVersionID)
		if err != nil {
			return s.finishPublishFailure(finishCtx, rel.ID, "publish_failed")
		}
		request.Changelog = version.Changelog
		staged, err := os.CreateTemp("", ".mpack-publish-*")
		if err != nil {
			return s.finishPublishFailure(finishCtx, rel.ID, "artifact_missing")
		}
		defer func() {
			_ = staged.Close()
			_ = os.Remove(staged.Name())
		}()
		sha512, err := readPublicationArtifact(artifact, staged)
		if err != nil || sha512 != target.SHA512 {
			return s.finishPublishFailure(finishCtx, rel.ID, "artifact_missing")
		}
		if _, err := staged.Seek(0, 0); err != nil {
			return s.finishPublishFailure(finishCtx, rel.ID, "artifact_missing")
		}
		request.SHA512 = sha512
		request.FileBody = staged
		request.FileSize = artifact.SizeBytes
		request.FileName = artifact.FileName
		request, err = modrinthArtifactRequest(artifact, staged, request)
		if err != nil {
			return s.finishPublishFailure(finishCtx, rel.ID, "publish_unsupported")
		}
		lookup, ok := adapter.(provider.PublicationLookup)
		if !ok {
			return s.finishPublishFailure(finishCtx, rel.ID, "provider_unavailable")
		}
		remote, err := lookup.FindPublication(ctx, request)
		if err == nil {
			return s.finishRemotePublication(finishCtx, rel, remote)
		}
		if errors.Is(err, provider.ErrPublishTargetConflict) {
			return s.finishPublishFailure(finishCtx, rel.ID, "publish_target_conflict")
		}
		if !errors.Is(err, provider.ErrNotFound) {
			return s.finishPublishFailure(finishCtx, rel.ID, "provider_unavailable")
		}
	}
	result, err := adapter.Publish(ctx, request)
	if errors.Is(err, provider.ErrPublishUnknown) {
		state, _ := mergeRemoteState(rel.RemoteState, map[string]string{"status": "unknown"})
		if err := s.repo.FinishRelease(finishCtx, rel.ID, "publishing", "", string(state), "publish_outcome_unknown", "remote publication needs verification", s.nowMillis()); err != nil && !errors.Is(err, store.ErrConflict) {
			return Release{}, err
		}
		latest, err := s.repo.GetRelease(finishCtx, rel.ID)
		return releaseDTO(latest), err
	}
	if err != nil {
		return s.finishPublishFailure(finishCtx, rel.ID, "publish_failed")
	}
	state, _ := mergeRemoteState(rel.RemoteState, map[string]string{"status": result.Status, "url": result.URL})
	status := normalizeRemoteStatus(result.Status)
	if status == "failed" {
		return s.finishPublishFailureWithState(finishCtx, rel.ID, string(state), "publish_failed")
	}
	if err := s.repo.FinishRelease(finishCtx, rel.ID, status, result.RemoteID, string(state), "", "", s.nowMillis()); err != nil {
		return Release{}, err
	}
	latest, err := s.repo.GetRelease(ctx, rel.ID)
	return releaseDTO(latest), err
}

func (s *P7Service) finishPublishFailure(ctx context.Context, id, code string) (Release, error) {
	return s.finishPublishFailureWithState(ctx, id, `{}`, code)
}

func (s *P7Service) finishPublishFailureWithState(ctx context.Context, id, state, code string) (Release, error) {
	if prior, err := s.repo.GetRelease(ctx, id); err == nil {
		if merged, merr := mergeRemoteState(prior.RemoteState, map[string]string{"errorCode": code}); merr == nil {
			var incoming map[string]any
			_ = json.Unmarshal([]byte(state), &incoming)
			var base map[string]any
			_ = json.Unmarshal(merged, &base)
			for k, v := range incoming {
				base[k] = v
			}
			if b, merr := json.Marshal(base); merr == nil {
				state = string(b)
			}
		}
	}
	if err := s.repo.FinishRelease(ctx, id, "failed", "", state, code, "provider publication failed", s.nowMillis()); err != nil {
		return Release{}, err
	}
	latest, err := s.repo.GetRelease(ctx, id)
	if err != nil {
		return Release{}, err
	}
	return releaseDTO(latest), ErrPublishFailed
}

func mergeRemoteState(existing string, fields map[string]string) ([]byte, error) {
	obj := map[string]any{}
	if existing != "" {
		_ = json.Unmarshal([]byte(existing), &obj)
	}
	for k, v := range fields {
		obj[k] = v
	}
	return json.Marshal(obj)
}

// PollRelease asks the provider for remote state. A transport failure leaves
// the durable state untouched so an explicit later poll/recovery is safe.
func (s *P7Service) PollRelease(ctx context.Context, releaseID string) (Release, error) {
	if err := s.ready(); err != nil {
		return Release{}, err
	}
	rel, err := s.repo.GetRelease(ctx, releaseID)
	if err != nil {
		return Release{}, err
	}
	if rel.Provider == "local" || rel.Status != "publishing" {
		return releaseDTO(rel), nil
	}
	if s.registry == nil {
		return releaseDTO(rel), ErrProviderStatusUnavailable
	}
	adapter, err := s.registry.Get(rel.Provider)
	if err != nil {
		return releaseDTO(rel), ErrProviderStatusUnavailable
	}
	var remote provider.RemoteStatus
	if rel.RemoteID != "" {
		if verifier, ok := adapter.(provider.PublicationVerifier); ok {
			remote, err = verifier.VerifyPublication(ctx, rel.RemoteID, publicationRequest(rel).providerRequest())
		} else {
			remote, err = adapter.RemoteStatus(ctx, rel.RemoteID)
		}
	} else if lookup, ok := adapter.(provider.PublicationLookup); ok {
		remote, err = lookup.FindPublication(ctx, publicationRequest(rel).providerRequest())
	} else {
		err = ErrProviderStatusUnavailable
	}
	if err != nil {
		return releaseDTO(rel), ErrProviderStatusUnavailable
	}
	return s.finishRemotePublication(ctx, rel, remote)
}

// GetRelease returns the credential-free durable release state.
func (s *P7Service) GetRelease(ctx context.Context, releaseID string) (Release, error) {
	if err := s.ready(); err != nil {
		return Release{}, err
	}
	rel, err := s.repo.GetRelease(ctx, releaseID)
	if err != nil {
		if IsNotFound(err) {
			return Release{}, NotFoundError("release_not_found", "release not found")
		}
		return Release{}, err
	}
	return releaseDTO(rel), nil
}

func (s *P7Service) ListReleases(ctx context.Context, packID, versionID string) ([]Release, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListReleases(ctx, packID, versionID)
	if err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(rows))
	for _, r := range rows {
		out = append(out, releaseDTO(r))
	}
	return out, nil
}

func validatePublishInput(in PublishInput) error {
	if strings.TrimSpace(in.PackID) == "" || strings.TrimSpace(in.PackVersionID) == "" || strings.TrimSpace(in.Provider) == "" || strings.TrimSpace(in.ArtifactID) == "" || strings.TrimSpace(in.IdempotencyKey) == "" {
		return ErrInvalidBuildInput
	}
	if in.Provider != "local" && in.Provider != "curseforge" && in.Provider != "modrinth" {
		return ErrInvalidBuildInput
	}
	return nil
}

func normalizeRemoteStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "success", "published", "complete", "completed":
		return "succeeded"
	case "failed", "error", "rejected":
		return "failed"
	default:
		return "publishing"
	}
}

func releaseDTO(r store.ReleaseRecord) Release {
	return Release{ID: r.ID, PackID: r.PackID, PackVersionID: r.PackVersionID, Provider: r.Provider, Status: r.Status, RemoteID: r.RemoteID, IdempotencyKey: r.IdempotencyKey, RemoteState: r.RemoteState, ArtifactID: r.ArtifactID, ErrorCode: r.ErrorCode, ErrorMessage: r.ErrorMessage, CreatedAt: iso(r.CreatedAt), UpdatedAt: iso(r.UpdatedAt)}
}

func (s *P7Service) nowMillis() int64 {
	if s != nil && s.now != nil {
		return s.now().UnixMilli()
	}
	return time.Now().UnixMilli()
}
