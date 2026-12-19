package service

import (
	"encoding/json"
	"strings"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

const (
	catalogSourceRulesVersion    = "source-adapter-v3"
	catalogConditionRulesVersion = "mc-condition-evidence-v2"
	kubeJSDataOrder              = "neoforge-2101-static"
)

func orderedKubeJSData(path string) bool {
	if !strings.HasPrefix(path, recipeOverridePrefix) {
		return false
	}
	kind, registry, id, ok := projectResourceIdentity(path)
	if !ok {
		return false
	}
	if kind == "tag" && registry == "item" {
		ns, key, found := strings.Cut(id, ":")
		return found && path == recipeOverridePrefix+ns+"/tags/item/"+key+".json"
	}
	canonical, err := recipeOverridePath(id)
	return kind == "recipe" && err == nil && canonical == path
}

func catalogInputSet(snapshot store.CatalogHostSnapshot) store.CatalogInputSet {
	input := store.CatalogInputSet{PackID: snapshot.Pack.ID, ConfigRevision: snapshot.ConfigRevision, ManifestFingerprint: snapshot.ManifestFingerprint, Sources: make([]store.CatalogSourceExpectation, 0, len(snapshot.Sources))}
	kubeJS := false
	if recipeOverrideEnvironment(snapshot.Pack) {
		for _, member := range snapshot.Sources {
			kubeJS = kubeJS || member.KubeJS2101 && member.EnabledResult == "true"
		}
	}
	for _, member := range snapshot.Sources {
		expectation := store.CatalogSourceExpectation{
			SourceID: member.SourceID, InputFingerprint: member.InputFingerprint,
			EnabledResult: member.EnabledResult, ConditionResult: member.ConditionResult,
			SourceRulesVersion: catalogSourceRulesVersion, ConditionRulesVersion: catalogConditionRulesVersion,
		}
		switch member.Kind {
		case "mod":
			setModCatalogParserExpectation(&expectation, snapshot.Pack)
		case "document":
			expectation.ParserVersion, _, expectation.EnvironmentSHA256 = catalogresolver.ProjectJSONEnvironment(snapshot.Pack.MCVersion, snapshot.Pack.Loader, snapshot.Pack.LoaderVersion)
		default:
			expectation.SourceRulesVersion = ""
			expectation.ConditionRulesVersion = ""
		}
		order := map[string]any{"known": false, "reason": "no verified order adapter"}
		if kubeJS {
			switch {
			case member.Kind == "mod":
				order = map[string]any{"known": true, "scheme": kubeJSDataOrder, "rank": 0}
			case member.Kind == "document":
				if member.EnabledResult != "false" && member.ConditionResult != "false" && orderedKubeJSData(member.ProjectPath) {
					expectation.EnabledResult, expectation.ConditionResult = "true", "true"
					order = map[string]any{"known": true, "scheme": kubeJSDataOrder, "rank": 1}
				}
			}
		}
		expectation.OrderEvidence, _ = json.Marshal(map[string]any{
			"enabled_result":   expectation.EnabledResult,
			"condition_result": expectation.ConditionResult,
			"order":            order,
		})
		input.Sources = append(input.Sources, expectation)
	}
	return input
}

func setModCatalogParserExpectation(expectation *store.CatalogSourceExpectation, pack store.PackRecord) {
	_, expectation.EnvironmentSHA256 = modContentEnvironment(pack)
	expectation.ParserVersion = modContentParserVersion
	_, expectation.CompatibleEnvironmentSHA256 = catalogresolver.PriorModContentEnvironment(pack.MCVersion, pack.Loader, pack.LoaderVersion)
	expectation.CompatibleParserVersion = catalogresolver.PriorModContentParserVersion
}
