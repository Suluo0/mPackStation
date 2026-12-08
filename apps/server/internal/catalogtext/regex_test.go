package catalogtext

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRegexMatchesProductionJavaScriptOracle(t *testing.T) {
	body, err := os.ReadFile("../store/testdata/frontend-regex.json")
	if err != nil {
		t.Fatal(err)
	}
	var oracle struct {
		Terms        []string
		MatcherCases []struct {
			Expression string
			Matches    []bool
		}
	}
	if err = json.Unmarshal(body, &oracle); err != nil {
		t.Fatal(err)
	}
	if len(oracle.MatcherCases) < 80 || len(oracle.Terms) < 200 {
		t.Fatal("incomplete production oracle")
	}
	for _, test := range oracle.MatcherCases {
		re := CompileRegex(test.Expression)
		for i, value := range oracle.Terms {
			got, err := re.Match(value)
			if err != nil || got != test.Matches[i] {
				t.Fatalf("expression=%q value=%q got=%v want=%v err=%v", test.Expression, value, got, test.Matches[i], err)
			}
			if got && re.RequiredLiteral() != "" && !strings.Contains(strings.ToLower(strings.TrimSpace(value)), re.RequiredLiteral()) {
				t.Fatal("literal optimization could exclude a valid match", test.Expression, value, re.RequiredLiteral())
			}
		}
	}
}

func TestRegexRequiredLiteralSurvivesNormalizationAndOptionalBranches(t *testing.T) {
	for _, test := range []struct{ expression, literal string }{
		{"bamboo.*door", "bamboo"}, {"(?<=:)door_", "door_"}, {"(?:bamboo)?door", "door"},
		{"(?:bamboo|door)", ""}, {"(?=bamboo).*", ""}, {"(?!bamboo).*", ""}, {"[b]amboo", "bamboo"},
	} {
		if literal := CompileRegex(test.expression).RequiredLiteral(); literal != test.literal {
			t.Fatal(test, literal)
		}
	}
	for _, test := range []struct{ value, normalized string }{{" /^İ$/ ", "/^i\u0307$/"}, {"\ufeff/^ΟΣ$/\ufeff", "/^ος$/"}, {"/^door$\u0085", "/^door$\u0085"}} {
		if got := NormalizeRegexQuery(test.value); got != test.normalized {
			t.Fatal(test, got)
		}
	}
}

func TestRegexBacktrackingFailureIsExplicit(t *testing.T) {
	re := CompileRegex(`^(a+)+$`)
	if !re.Valid() {
		t.Fatal("valid expression rejected")
	}
	if yes, err := re.Match(strings.Repeat("a", 2048) + "!"); yes || err == nil {
		t.Fatal("backtracking exhaustion must return an error", yes, err)
	}
}
