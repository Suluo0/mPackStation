package catalogresolver

import (
	"sort"
	"strings"
)

// RawResourceIdentity identifies one parser component before any compatibility
// view grouping. Path/component are intentionally part of the resolver key.
type RawResourceIdentity struct {
	Kind, Registry, Path, Component, Qualifier string
}

func (i RawResourceIdentity) Key() string {
	return strings.Join([]string{i.Kind, i.Registry, i.Path, i.Component, i.Qualifier}, "\x00")
}

// ProjectedViewIdentity is the public resource address. Multiple raw components
// may contribute to one view, but are never re-resolved by this key.
type ProjectedViewIdentity struct {
	Kind, Registry, ResourceID, Qualifier string
}

type BodyReference struct {
	DefinitionID, ParseRunID, Path, SHA256 string
	InputNo                                int
}

type ProjectionInput struct {
	Artifact   ArtifactContribution
	Binding    BoundContribution
	Raw        RawResourceIdentity
	View       ProjectedViewIdentity
	Body       BodyReference
	Definition string
}

type ProjectedResource struct {
	Raw          RawResourceIdentity
	View         ProjectedViewIdentity
	Definition   string
	SourceID     string
	State        string // selected or unresolved
	Reason       string
	Completeness string // complete or partial for this resource only
	Body         BodyReference
}

type ProjectionDiagnostic struct {
	Identity RawResourceIdentity
	State    string
	Reason   string
}

type ResolvedView struct {
	Resources    []ProjectedResource
	BodyRefs     []BodyReference
	Diagnostics  []ProjectionDiagnostic
	Completeness string // complete or partial
}

// ProjectContributions resolves ordinary one-winner components and produces
// stable metadata/body-reference output. Resource-specific language and tag
// operations use their own resolvers and must not be passed here.
func ProjectContributions(inputs []ProjectionInput) ResolvedView {
	view := ResolvedView{Resources: []ProjectedResource{}, BodyRefs: []BodyReference{}, Diagnostics: []ProjectionDiagnostic{}, Completeness: "complete"}
	groups := map[string][]ProjectionInput{}
	keys := make([]string, 0, len(inputs))
	for _, input := range inputs {
		key := input.Raw.Key()
		if _, exists := groups[key]; !exists {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], input)
	}
	sort.Strings(keys)
	for _, key := range keys {
		group := groups[key]
		candidates := make([]Contribution, 0, len(group))
		byDefinition := make(map[string]ProjectionInput, len(group))
		for _, input := range group {
			candidates = append(candidates, Contribution{Key: key, Definition: input.Definition, SourceID: input.Binding.PackSourceID,
				Enabled: input.Binding.Activation, Condition: input.Binding.Condition, Order: input.Binding.Order})
			byDefinition[input.Definition] = input
		}
		decisions := ResolveOverlay(candidates)
		if len(decisions) == 0 || decisions[0].State != "selected" {
			reason, state := "no safe resource winner", "unknown"
			if len(decisions) > 0 {
				reason = decisions[0].Reason
				state = decisions[0].State
			}
			input := group[0]
			view.Resources = append(view.Resources, ProjectedResource{Raw: input.Raw, View: input.View, State: "unresolved", Reason: reason, Completeness: "partial", Body: input.Body})
			view.Diagnostics = append(view.Diagnostics, ProjectionDiagnostic{Identity: input.Raw, State: state, Reason: reason})
			view.Completeness = "partial"
			continue
		}
		winner, ok := byDefinition[decisions[0].Definition]
		if !ok {
			input := group[0]
			view.Resources = append(view.Resources, ProjectedResource{Raw: input.Raw, View: input.View, State: "unresolved", Reason: "resolver selected an unknown definition", Completeness: "partial"})
			view.Diagnostics = append(view.Diagnostics, ProjectionDiagnostic{Identity: input.Raw, State: "invalid", Reason: "resolver selected an unknown definition"})
			view.Completeness = "partial"
			continue
		}
		resource := ProjectedResource{Raw: winner.Raw, View: winner.View, Definition: winner.Definition, SourceID: winner.Binding.PackSourceID, State: "selected", Reason: decisions[0].Reason, Completeness: "complete", Body: winner.Body}
		view.Resources = append(view.Resources, resource)
		if winner.Body.DefinitionID != "" {
			view.BodyRefs = append(view.BodyRefs, winner.Body)
		}
	}
	return view
}
