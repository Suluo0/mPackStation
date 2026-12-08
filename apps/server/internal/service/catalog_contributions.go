package service

import (
	"encoding/json"
	"sort"
	"strings"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

const catalogContributionExtractorVersion = "resource-contribution-v1"

func catalogContributionKey(record store.CatalogContributionRecord) string {
	return strings.Join([]string{record.Kind, record.Registry, record.ResourceKey, record.Qualifier}, "\x00")
}

// Raw path keeps model/blockstate or resource subtype components distinct.
// The catalog view may later combine several such components deliberately.
func catalogProjectionPath(record store.CatalogContributionRecord) string {
	if record.Kind == "recipe" && record.Qualifier == "" {
		target, err := recipeOverridePath(record.ResourceKey)
		if err == nil && record.Path == target {
			return strings.TrimPrefix(record.Path, "kubejs/")
		}
	}
	return record.Path
}

func catalogRawComponentKey(record store.CatalogContributionRecord) string {
	return (catalogresolver.RawResourceIdentity{Kind: record.Kind, Registry: record.Registry, Path: catalogProjectionPath(record), Qualifier: record.Qualifier}).Key()
}

func catalogEvidenceTruth(value string) catalogresolver.Truth {
	switch value {
	case "true":
		return catalogresolver.True
	case "false":
		return catalogresolver.False
	default:
		return catalogresolver.Unknown
	}
}

func catalogSourceOrder(raw json.RawMessage) catalogresolver.SourceOrder {
	var evidence struct {
		Order struct {
			Known  bool   `json:"known"`
			Scheme string `json:"scheme"`
			Rank   *int64 `json:"rank"`
		} `json:"order"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &evidence) != nil || !evidence.Order.Known || evidence.Order.Scheme == "" || evidence.Order.Rank == nil {
		return catalogresolver.SourceOrder{}
	}
	return catalogresolver.SourceOrder{Scheme: evidence.Order.Scheme, Rank: *evidence.Order.Rank, Known: true}
}

func catalogContribution(record store.CatalogContributionRecord) catalogResource {
	semantic := catalogContributionKey(record)
	condition := catalogresolver.ConditionParseFact{ParseState: "not-recorded", RuleVersion: record.ConditionRulesVersion}
	if len(record.Conditions) > 0 && string(record.Conditions) != "{}" {
		condition.Expression = append(json.RawMessage(nil), record.Conditions...)
		condition.ParseState = "parsed"
		if !json.Valid(record.Conditions) {
			condition.ParseState = "invalid"
		}
	}
	identity := catalogresolver.ArtifactIdentity{
		ContentSHA256: record.ContentSHA256, ParserVersion: record.ParserVersion,
		ParserEnvironmentSHA256: record.EnvironmentSHA256, ExtractorVersion: catalogContributionExtractorVersion,
		Kind: record.Kind, Registry: record.Registry, ResourceID: record.ResourceKey, SemanticKey: semantic,
	}
	artifact := catalogresolver.ArtifactContribution{Identity: identity, Condition: condition, Payload: append(json.RawMessage(nil), record.Payload...)}
	bound := catalogresolver.BoundContribution{
		Artifact: identity, PackID: record.PackID, PackSourceID: record.SourceID, ParseRunID: record.RunID,
		InputNo: record.InputNo, LogicalPath: record.Path, FileRevision: record.ContentSHA256,
		Activation: catalogEvidenceTruth(record.Enabled), Condition: catalogContributionCondition(record),
		Order: catalogSourceOrder(record.OrderEvidence), SourceRules: record.SourceRulesVersion,
		ConditionRules: record.ConditionRulesVersion,
	}
	return catalogResource{source: record.SourceID, path: record.Path, payload: append(json.RawMessage(nil), record.Payload...), artifact: artifact, bound: bound}
}

func catalogContributionCondition(record store.CatalogContributionRecord) catalogresolver.Truth {
	// Parser/runtime completeness is separate from source activation and load
	// condition evaluation; never infer a condition result from parse status.
	return catalogresolver.DefinitionCondition(catalogEvidenceTruth(record.Condition), record.Conditions, record.Payload)
}

// selectOverlayContributions applies precedence only to ordinary one-winner
// resources. Language and tags have their own contribution semantics.
func selectOverlayContributions(records []store.CatalogContributionRecord) ([]store.CatalogContributionRecord, []string) {
	byDefinition := make(map[string]store.CatalogContributionRecord, len(records))
	inputs := make([]catalogresolver.ProjectionInput, 0, len(records))
	var other []store.CatalogContributionRecord
	var unresolved []string
	for _, record := range records {
		condition := catalogContributionCondition(record)
		if catalogEvidenceTruth(record.Enabled) == catalogresolver.False || condition == catalogresolver.False {
			continue
		}
		if record.Kind == "lang" || record.Kind == "tag" {
			if catalogEvidenceTruth(record.Enabled) != catalogresolver.True || condition != catalogresolver.True {
				unresolved = append(unresolved, catalogRawComponentKey(record))
				continue
			}
			other = append(other, record)
			continue
		}
		if record.Qualifier != "" {
			// Current catalog DTOs address the unqualified identity only. Preserve
			// qualified resources as pending rather than aliasing them.
			unresolved = append(unresolved, catalogRawComponentKey(record))
			continue
		}
		identity := catalogresolver.ArtifactIdentity{ContentSHA256: record.ContentSHA256, ParserVersion: record.ParserVersion,
			ParserEnvironmentSHA256: record.EnvironmentSHA256, ExtractorVersion: catalogContributionExtractorVersion,
			Kind: record.Kind, Registry: record.Registry, ResourceID: record.ResourceKey, SemanticKey: catalogContributionKey(record)}
		inputs = append(inputs, catalogresolver.ProjectionInput{Artifact: catalogresolver.ArtifactContribution{Identity: identity},
			Binding: catalogresolver.BoundContribution{PackID: record.PackID, PackSourceID: record.SourceID, ParseRunID: record.RunID,
				InputNo: record.InputNo, LogicalPath: record.Path, FileRevision: record.ContentSHA256,
				Activation: catalogEvidenceTruth(record.Enabled), Condition: condition,
				Order: catalogSourceOrder(record.OrderEvidence), SourceRules: record.SourceRulesVersion, ConditionRules: record.ConditionRulesVersion},
			Raw:        catalogresolver.RawResourceIdentity{Kind: record.Kind, Registry: record.Registry, Path: catalogProjectionPath(record), Qualifier: record.Qualifier},
			View:       catalogresolver.ProjectedViewIdentity{Kind: record.Kind, Registry: record.Registry, ResourceID: record.ResourceKey},
			Body:       catalogresolver.BodyReference{DefinitionID: record.DefinitionID, ParseRunID: record.RunID, InputNo: record.InputNo, Path: record.Path, SHA256: record.ContentSHA256},
			Definition: record.DefinitionID})
		byDefinition[record.DefinitionID] = record
	}
	projected := catalogresolver.ProjectContributions(inputs)
	selected := append([]store.CatalogContributionRecord(nil), other...)
	for _, resource := range projected.Resources {
		if resource.State != "selected" {
			unresolved = append(unresolved, resource.Raw.Key())
			continue
		}
		record, exists := byDefinition[resource.Definition]
		if !exists {
			unresolved = append(unresolved, resource.Raw.Key())
			continue
		}
		switch record.Kind {
		case "item_model", "recipe", "texture":
			selected = append(selected, record)
		default:
			unresolved = append(unresolved, resource.Raw.Key())
		}
	}
	return selected, unresolved
}

func unresolvedCatalogResources(records []store.CatalogContributionRecord, unresolved []string) []store.CatalogUnresolvedResource {
	wanted := make(map[string]bool, len(unresolved))
	for _, key := range unresolved {
		wanted[key] = true
	}
	byKey := map[string]store.CatalogUnresolvedResource{}
	for _, record := range records {
		key := catalogRawComponentKey(record)
		if wanted[key] {
			reason := "competing active definitions have unknown or incomparable source order"
			if record.Qualifier != "" {
				reason = "qualified resource identity is not projected by the compatibility catalog"
			} else if catalogEvidenceTruth(record.Enabled) != catalogresolver.True || catalogContributionCondition(record) != catalogresolver.True {
				reason = "source activation or definition condition is unresolved"
			} else if record.Kind != "item_model" && record.Kind != "recipe" && record.Kind != "texture" && record.Kind != "lang" && record.Kind != "tag" {
				reason = "resource kind has no generation view projector"
			}
			resource := store.CatalogUnresolvedResource{Kind: record.Kind, Registry: record.Registry, ResourceKey: record.ResourceKey, Qualifier: record.Qualifier, Reason: reason}
			byKey[key] = resource
		}
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]store.CatalogUnresolvedResource, 0, len(keys))
	for _, key := range keys {
		out = append(out, byKey[key])
	}
	return out
}
