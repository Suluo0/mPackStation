package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

var errCatalogSearchAdmissionObsolete = errors.New("catalog search admission no longer needed")
var errCatalogSearchConfigChanged = errors.New("catalog search configuration changed")

// CatalogSearchAdmission acknowledges a cross-source search intent. The
// ordinary published catalog endpoints remain the authority for results.
type CatalogSearchAdmission struct {
	Accepted bool   `json:"accepted"`
	State    string `json:"state"`
}

// PrepareCatalogSearch records one automatic idle attempt per input selection
// when the pack's published catalog does not cover a cross-source search.
func (a *API) PrepareCatalogSearch(ctx context.Context, packID string) (CatalogSearchAdmission, error) {
	if err := a.ready(); err != nil {
		return CatalogSearchAdmission{}, err
	}
	defer a.beginIndexForeground()()
	for attempt := 0; attempt < 2; attempt++ {
		state, err := a.prepareCatalogSearch(ctx, packID)
		if errors.Is(err, errCatalogSearchConfigChanged) {
			continue
		}
		if err != nil {
			return CatalogSearchAdmission{}, err
		}
		return CatalogSearchAdmission{Accepted: true, State: state}, nil
	}
	return CatalogSearchAdmission{}, &DomainError{Status: 409, Code: "catalog_search_config_changed", Message: "整合包配置已变化，请重新搜索"}
}

// CatalogSearchCoverageView describes which current inputs the published
// semantic catalog covers. Unsupported recipes can still make it partial.
type CatalogSearchCoverageView struct {
	Current           bool `json:"current"`
	MissingModSources bool `json:"missingModSources"`
}

func (a *API) GetCatalogSearchCoverage(ctx context.Context, packID string) (CatalogSearchCoverageView, error) {
	var result CatalogSearchCoverageView
	if err := a.ready(); err != nil {
		return result, err
	}
	err := a.repo.WithReadTx(ctx, func(tx *store.Repository) error {
		coverage, _, err := readCatalogSearchCoverage(ctx, tx, packID)
		if err != nil {
			return err
		}
		result = CatalogSearchCoverageView{Current: coverage.Current, MissingModSources: coverage.MissingMods}
		return nil
	})
	if IsNotFound(err) {
		return result, NotFoundError("pack_not_found", "pack not found")
	}
	return result, err
}

func readCatalogSearchCoverage(ctx context.Context, repo *store.Repository, packID string) (store.CatalogSearchCoverage, store.CatalogSourceExpectation, error) {
	var parser store.CatalogSourceExpectation
	pack, err := repo.GetPack(ctx, packID)
	if err != nil {
		return store.CatalogSearchCoverage{}, parser, err
	}
	setModCatalogParserExpectation(&parser, pack)
	coverage, err := repo.ReadCatalogSearchCoverage(ctx, packID, parser)
	return coverage, parser, err
}

func (a *API) prepareCatalogSearch(ctx context.Context, packID string) (string, error) {
	var coverage store.CatalogSearchCoverage
	var parser store.CatalogSourceExpectation
	var idempotencyKey, state string
	err := a.repo.WithReadTx(ctx, func(tx *store.Repository) error {
		var err error
		coverage, parser, err = readCatalogSearchCoverage(ctx, tx, packID)
		if err != nil {
			return err
		}
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s\x00%s\x00%s", packID, coverage.ConfigRevision, parser.EnvironmentSHA256, parser.ParserVersion, catalogResolverVersion)))
		idempotencyKey = fmt.Sprintf("catalog-prepare-search:%x", digest)
		state, err = catalogSearchAdmissionState(ctx, tx, packID, "", coverage)
		if err != nil || state != "" {
			return err
		}
		if attempted, err := tx.CatalogSearchAttempted(ctx, idempotencyKey); err != nil {
			return err
		} else if attempted {
			state = "attempted"
		}
		return nil
	})
	if IsNotFound(err) {
		return "", NotFoundError("pack_not_found", "pack not found")
	}
	if err != nil || state != "" {
		return state, err
	}
	if a.queue == nil {
		return "", &DomainError{Status: 503, Code: "task_queue_unavailable", Message: "任务队列不可用"}
	}
	request := task.SubmitRequest{PackID: strPtr(packID), IdempotencyKey: idempotencyKey}
	if coverage.MissingMods {
		request.Kind = task.KindParseModContent
		request.Title = "准备跨模组搜索目录"
		request.MaxAttempts = 1
		request.Payload, _ = json.Marshal(packParsePayload{PackID: packID, Batch: true})
	} else {
		request.Kind = task.KindCatalogInit
		request.Title = "准备搜索目录"
		request.MaxAttempts = 3
		request.Payload, _ = json.Marshal(catalogInitPayload{PackID: packID, Locale: catalogLocale("")})
	}
	_, _, err = a.queue.SubmitWithEffect(ctx, request, func(ctx context.Context, tx *store.Repository, submitted *task.Task, reused bool) error {
		latest, err := tx.ReadCatalogSearchCoverage(ctx, packID, parser)
		if err != nil {
			return err
		}
		if latest.ConfigRevision != coverage.ConfigRevision || latest.MissingMods != coverage.MissingMods {
			return errCatalogSearchConfigChanged
		}
		state, err = catalogSearchAdmissionState(ctx, tx, packID, submitted.ID, latest)
		if err != nil {
			return err
		}
		if state != "" {
			return errCatalogSearchAdmissionObsolete
		}
		state = "pending"
		if reused && (submitted.Status == task.StatusSucceeded || submitted.Status == task.StatusFailed || submitted.Status == task.StatusCanceled) {
			state = "attempted"
		}
		return nil
	})
	if errors.Is(err, errCatalogSearchAdmissionObsolete) {
		return state, nil
	}
	if errors.Is(err, task.ErrIdempotencyConsumed) {
		return "attempted", nil
	}
	if errors.Is(err, task.ErrIdempotencyConflict) {
		return "", errCatalogSearchConfigChanged
	}
	return state, err
}

func catalogSearchAdmissionState(ctx context.Context, repo *store.Repository, packID, exceptTaskID string, coverage store.CatalogSearchCoverage) (string, error) {
	if !coverage.Active {
		return "", &DomainError{Status: 409, Code: "pack_not_active", Message: "整合包已归档"}
	}
	if coverage.Current && !coverage.MissingMods {
		return "ready", nil
	}
	pending, err := repo.CatalogSearchWorkPending(ctx, packID, exceptTaskID, coverage.MissingMods)
	if pending {
		return "pending", nil
	}
	return "", err
}
