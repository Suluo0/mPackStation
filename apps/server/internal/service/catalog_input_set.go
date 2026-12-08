package service

import (
	"encoding/json"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

const (
	catalogSourceRulesVersion    = "source-adapter-v1"
	catalogConditionRulesVersion = "mc-condition-evidence-v1"
)

func catalogInputSet(snapshot store.CatalogHostSnapshot) store.CatalogInputSet {
	input := store.CatalogInputSet{PackID: snapshot.Pack.ID, ConfigRevision: snapshot.ConfigRevision, ManifestFingerprint: snapshot.ManifestFingerprint, Sources: make([]store.CatalogSourceExpectation, 0, len(snapshot.Sources))}
	for _, member := range snapshot.Sources {
		expectation := store.CatalogSourceExpectation{
			SourceID: member.SourceID, InputFingerprint: member.InputFingerprint,
			EnabledResult: member.EnabledResult, ConditionResult: member.ConditionResult,
			SourceRulesVersion: catalogSourceRulesVersion, ConditionRulesVersion: catalogConditionRulesVersion,
		}
		switch member.Kind {
		case "mod":
			_, expectation.EnvironmentSHA256 = catalogresolver.ModContentEnvironment(snapshot.Pack.MCVersion, snapshot.Pack.Loader, snapshot.Pack.LoaderVersion)
			expectation.ParserVersion = catalogresolver.ModContentParserVersion
		case "document":
			expectation.ParserVersion, _, expectation.EnvironmentSHA256 = catalogresolver.ProjectJSONEnvironment(snapshot.Pack.MCVersion, snapshot.Pack.Loader, snapshot.Pack.LoaderVersion)
		default:
			expectation.SourceRulesVersion = ""
			expectation.ConditionRulesVersion = ""
		}
		expectation.OrderEvidence, _ = json.Marshal(map[string]any{
			"enabled_result":   expectation.EnabledResult,
			"condition_result": expectation.ConditionResult,
			"order":            map[string]any{"known": false, "reason": "no verified order adapter"},
		})
		input.Sources = append(input.Sources, expectation)
	}
	return input
}
