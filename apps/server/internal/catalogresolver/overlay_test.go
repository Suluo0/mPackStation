package catalogresolver

import "testing"

func TestResolveOverlayUsesOnlyProvenParticipationAndOrder(t *testing.T) {
	candidates := []Contribution{
		{Key: "item/demo", Definition: "old", SourceID: "base", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 10, Known: true}},
		{Key: "item/demo", Definition: "new", SourceID: "override", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 20, Known: true}},
		{Key: "item/unknown", Definition: "known", SourceID: "known", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 10, Known: true}},
		{Key: "item/unknown", Definition: "maybe", SourceID: "maybe", Enabled: Unknown, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 30, Known: true}},
		{Key: "item/tie", Definition: "a", SourceID: "a", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 4, Known: true}},
		{Key: "item/tie", Definition: "b", SourceID: "b", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 4, Known: true}},
		{Key: "item/condition", Definition: "conditional", SourceID: "conditional", Enabled: True, Condition: Unknown, Order: SourceOrder{Scheme: "loader-v1", Rank: 100, Known: true}},
		{Key: "item/single", Definition: "only", SourceID: "single", Enabled: True, Condition: True},
		{Key: "item/disabled", Definition: "disabled", SourceID: "disabled", Enabled: False, Condition: True, Order: SourceOrder{Scheme: "loader-v1", Rank: 100, Known: true}},
	}
	got := ResolveOverlay(candidates)
	if len(got) != 6 {
		t.Fatalf("got %d decisions, want 6: %#v", len(got), got)
	}
	byKey := make(map[string]Decision, len(got))
	for _, decision := range got {
		byKey[decision.Key] = decision
	}
	if d := byKey["item/demo"]; d.State != "selected" || d.Definition != "new" || d.SourceID != "override" {
		t.Fatalf("highest proven precedence not selected: %+v", d)
	}
	for _, key := range []string{"item/unknown", "item/tie", "item/condition"} {
		if d := byKey[key]; d.State != "unknown" || d.Definition != "" {
			t.Fatalf("%s must remain unresolved: %+v", key, d)
		}
	}
	if d := byKey["item/disabled"]; d.State != "excluded" {
		t.Fatalf("disabled source should be excluded: %+v", d)
	}
	if d := byKey["item/single"]; d.State != "selected" || d.Definition != "only" {
		t.Fatalf("unique proven candidate must not require order: %+v", d)
	}
}

func TestResolveOverlayDoesNotUseInputOrderOrCompareDifferentSchemes(t *testing.T) {
	first := Contribution{Key: "k", Definition: "first", SourceID: "one", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-a", Rank: 1, Known: true}}
	second := Contribution{Key: "k", Definition: "second", SourceID: "two", Enabled: True, Condition: True, Order: SourceOrder{Scheme: "loader-b", Rank: 99, Known: true}}
	for _, inputs := range [][]Contribution{{first, second}, {second, first}} {
		got := ResolveOverlay(inputs)
		if len(got) != 1 || got[0].State != "unknown" {
			t.Fatalf("incomparable order must remain unknown: %#v", got)
		}
	}
	first.Order.Known = false
	got := ResolveOverlay([]Contribution{first})
	if len(got) != 1 || got[0].State != "selected" {
		t.Fatalf("a unique proven candidate must not need order evidence: %#v", got)
	}
}
