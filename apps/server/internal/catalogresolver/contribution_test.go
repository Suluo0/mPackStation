package catalogresolver

import "testing"

func TestArtifactCacheIdentityExcludesPackBinding(t *testing.T) {
	identity := ArtifactIdentity{
		ContentSHA256:           "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ParserVersion:           "parser-v1",
		ParserEnvironmentSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		ExtractorVersion:        "extract-v1",
		Kind:                    "recipe",
		Registry:                "recipe",
		ResourceID:              "demo:stick",
		SemanticKey:             "demo:stick",
	}
	first, err := identity.CacheKey()
	if err != nil {
		t.Fatal(err)
	}
	secondBinding := BoundContribution{Artifact: identity, PackID: "pack-b", PackSourceID: "source-b", ParseRunID: "run-b"}
	if secondBinding.PackSourceID == "" || secondBinding.ParseRunID == "" {
		t.Fatal("binding fixture is incomplete")
	}
	second, err := secondBinding.Artifact.CacheKey()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("pack binding changed reusable artifact key: %q != %q", first, second)
	}
	identity.ContentSHA256 = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	changed, err := identity.CacheKey()
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Fatal("content change reused artifact identity")
	}
}

func TestConditionParseFactIsNotEvaluationEvidence(t *testing.T) {
	fact := ConditionParseFact{Expression: []byte(`{"type":"unknown:codec"}`), ParseState: "unsupported", RuleVersion: "conditions-v1"}
	contribution := ArtifactContribution{Condition: fact, Payload: []byte(`{}`)}
	bound := BoundContribution{Condition: Unknown}
	if contribution.Condition.ParseState != "unsupported" || bound.Condition != Unknown {
		t.Fatalf("parse/evaluation facts collapsed: contribution=%+v bound=%+v", contribution.Condition, bound.Condition)
	}
}
