package regexp2

import "testing"

func TestMPSNonUnicodeCanonicalizeAndIdentityEscapes(t *testing.T) {
	for _, test := range []struct {
		pattern, text string
		want          bool
	}{
		{`\w`, "ſ", false}, {`\w`, "K", false}, {`[a-z]`, "ſ", false}, {`s`, "ſ", false}, {`k`, "K", false},
		{`ß`, "ẞ", false}, {`σ`, "ς", true}, {`(k)\1`, "kK", false}, {`(k)\1`, "Kk", true}, {`(σ)\1`, "Σς", true},
		{`\a`, "a", true}, {`\a`, "\a", false}, {`\e`, "e", true},
		{`(?m:^door$)`, "door\r\n", true}, {`(?m:^door$)`, "door\u2028", true},
		{`(?m:^door$)`, "\u2029door", true}, {`^a.b$`, "a\u2028b", false},
		{`^a.b$`, "a\u2029b", false}, {`(?s:^a.b$)`, "a\u2028b", true},
		{`\b`, "竹门", false}, {`\b`, "door", true}, {`\c`, "c", false}, {`\c`, `\c`, true},
	} {
		re, err := Compile(test.pattern, ECMAScript|IgnoreCase)
		if err != nil {
			t.Fatal(err)
		}
		got, err := re.MatchString(test.text)
		if err != nil || got != test.want {
			t.Fatal(test, got, err)
		}
	}
	// Existing Unicode and .NET modes retain their original behavior.
	if got, err := MustCompile(`\w`, ECMAScript|IgnoreCase|Unicode).MatchString("ſ"); err != nil || !got {
		t.Fatal(got, err)
	}
	if got, err := MustCompile(`\a`).MatchString("\a"); err != nil || !got {
		t.Fatal(got, err)
	}
}
