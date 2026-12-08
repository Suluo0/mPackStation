package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// CatalogContributionRecord is one immutable definition selected by an
// InputSet-matched parse run. Pack/source/run fields bind the reusable parser
// fact to this pack generation; they must not be used in an artifact cache key.
type CatalogContributionRecord struct {
	PackID, SourceID, RunID    string
	InputNo                    int
	ContentSHA256              string
	ParserVersion              string
	EnvironmentSHA256          string
	SourceRulesVersion         string
	ConditionRulesVersion      string
	Enabled, Condition         string
	OrderEvidence              json.RawMessage
	DefinitionID               string
	Kind, Registry, Qualifier  string
	ResourceKey, Path          string
	Payload                    json.RawMessage
	ParseStatus, RuntimeStatus string
	Conditions                 json.RawMessage
}

// CatalogContributions reads definitions only from the exact successful runs
// selected by input. It never falls back to mod_content or a most-recent run
// outside the declared parser/environment and current source input identity.
func (r *Repository) CatalogContributions(ctx context.Context, input CatalogInputSet) ([]CatalogContributionRecord, error) {
	var result []CatalogContributionRecord
	err := r.WithReadTx(ctx, func(tx *Repository) error {
		sources, _, _, err := tx.catalogGenerationInputs(ctx, input.PackID, input)
		if err != nil {
			return err
		}
		for _, source := range sources {
			if source.runID == "" {
				continue
			}
			rows, err := tx.db.QueryContext(ctx, `SELECT d.id,d.input_no,f.sha256,d.parse_status,d.runtime_status,d.conditions,
 k.kind,k.registry,k.resource_key,k.qualifier,d.archive_path,d.raw_text
 FROM content_definitions d
 JOIN content_keys k ON k.pack_id=d.pack_id AND k.id=d.key_id
 JOIN parse_run_inputs i ON i.pack_id=d.pack_id AND i.run_id=d.run_id AND i.input_no=d.input_no
 JOIN file_objects f ON f.id=i.file_id
 WHERE d.pack_id=? AND d.run_id=? AND d.raw_text IS NOT NULL
 ORDER BY d.input_no,d.archive_path,d.id`, input.PackID, source.runID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var row CatalogContributionRecord
				row.PackID, row.SourceID, row.RunID = input.PackID, source.sourceID, source.runID
				row.ParserVersion, row.EnvironmentSHA256 = source.parserVersion, source.environmentSHA256
				row.SourceRulesVersion, row.ConditionRulesVersion = source.sourceRulesVersion, source.conditionRulesVersion
				row.Enabled, row.Condition = source.enabled, source.condition
				row.OrderEvidence = append(json.RawMessage(nil), source.orderEvidence...)
				var conditions, payload string
				if err := rows.Scan(&row.DefinitionID, &row.InputNo, &row.ContentSHA256, &row.ParseStatus, &row.RuntimeStatus, &conditions,
					&row.Kind, &row.Registry, &row.ResourceKey, &row.Qualifier, &row.Path, &payload); err != nil {
					rows.Close()
					return err
				}
				row.Conditions = json.RawMessage(conditions)
				row.Payload = json.RawMessage(payload)
				result = append(result, row)
			}
			if err := errors.Join(rows.Err(), rows.Close()); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return result, err
}
