package catalogresolver

import "testing"

func projectionInput(path, definition string, active Truth, order SourceOrder) ProjectionInput {
	return ProjectionInput{Definition: definition,
		Raw:     RawResourceIdentity{Kind: "item_model", Registry: "block", Path: path},
		View:    ProjectedViewIdentity{Kind: "item_model", Registry: "item", ResourceID: "demo:oak"},
		Binding: BoundContribution{PackSourceID: "source-" + definition, Activation: active, Condition: True, Order: order},
		Body:    BodyReference{DefinitionID: definition, ParseRunID: "run-" + definition, Path: path, SHA256: "digest"}}
}

func TestProjectContributionsUsesRawIdentityAndKeepsUnknownLocal(t *testing.T) {
	inputs := []ProjectionInput{
		projectionInput("assets/demo/models/block/wood.json", "block-model", True, SourceOrder{}),
		projectionInput("assets/demo/blockstates/wood.json", "blockstate", True, SourceOrder{}),
		projectionInput("assets/demo/models/item/uncertain.json", "one", True, SourceOrder{}),
		projectionInput("assets/demo/models/item/uncertain.json", "two", True, SourceOrder{}),
	}
	view := ProjectContributions(inputs)
	if view.Completeness != "partial" || len(view.Resources) != 3 || len(view.BodyRefs) != 2 || len(view.Diagnostics) != 1 {
		t.Fatalf("unexpected projection shape: %#v", view)
	}
	selected := map[string]bool{}
	for _, resource := range view.Resources {
		if resource.State == "selected" {
			selected[resource.Definition] = true
		}
	}
	if !selected["block-model"] || !selected["blockstate"] {
		t.Fatalf("different raw components were merged by projected view identity: %#v", view.Resources)
	}
	if selected["one"] || selected["two"] {
		t.Fatalf("unknown competing definitions were selected: %#v", view.Resources)
	}
}

func TestProjectContributionsSelectsOneProvenActiveWithoutOrder(t *testing.T) {
	view := ProjectContributions([]ProjectionInput{projectionInput("assets/demo/models/item/only.json", "only", True, SourceOrder{})})
	if view.Completeness != "complete" || len(view.Resources) != 1 || view.Resources[0].State != "selected" || view.Resources[0].Definition != "only" {
		t.Fatalf("unique proven contribution required artificial source order: %#v", view)
	}
}
