package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// Confirm that FTS5 itself (including the MATCH parser) treats every encoded
// input as exactly one token. This includes operators, punctuation, path
// separators, zero, emoji, nonbreaking space and characters outside the BMP.
func TestCompactGramRoundTrip(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	const pack, gen = "journal-pack", "token-generation"
	if _, err := f.db.Exec("CREATE VIRTUAL TABLE temp.token_probe USING fts5(grams,tokenize='ascii')"); err != nil {
		t.Fatal(err)
	}
	writer := catalogBatchWriter{}
	builder := catalogMatchBuilder{pack: pack, generation: gen}
	grams := []string{"金属", "z真", "😀", "💡🛠", "\uFEFF", "\u00a0", "𐍈", "z0", "ée", "z9", "\u2028", "\uFFFD", "\u0300", "\U0010ffff"}
	for i := 0; i < 128; i++ {
		grams = append(grams, string(rune(i))+"z")
	}
	for i, s := range grams {
		if _, err := f.db.Exec("INSERT INTO token_probe(rowid,grams) VALUES(?,?)", i+1, writer.queryGramText(pack, gen, s, "")); err != nil {
			t.Fatal(err)
		}
	}
	for i, s := range grams {
		var n, id int
		if err := f.db.QueryRow("SELECT count(*),COALESCE(min(rowid),0) FROM token_probe WHERE token_probe MATCH ?", builder.termMatch(s)).Scan(&n, &id); err != nil || id != i+1 || n != 1 {
			t.Fatalf("%q %q n=%d id=%d, err=%v", s, builder.termMatch(s), n, id, err)
		}
	}
}

func TestCompactTermsReadLegacyCursorWithoutCrossVersionBorrowing(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	const pack = "journal-pack"
	c := Catalog{Items: []CatalogItem{{ID: "demo:az-0"}, {ID: "demo:az-1"}}}
	old := publishQueryFixture(t, f, c, "old")
	sum := sha256.Sum256([]byte(pack + "\x00" + old))
	for _, item := range c.Items {
		words := []string{fmt.Sprintf("scope%x", sum)}
		for _, pair := range catalogQueryRawGrams(item.ID, true) {
			words = append(words, "g"+hex.EncodeToString([]byte(pair)))
		}
		if _, err := f.db.Exec("UPDATE catalog_query_terms SET grams=? WHERE generation_id=? AND normalized=?", strings.Join(words, " "), old, item.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.Exec("UPDATE catalog_generations SET query_version=? WHERE id=?", legacyCatalogQueryVersion, old); err != nil {
		t.Fatal(err)
	}
	q := resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "en_us", Text: "az-", Limit: 1, WithTotal: true, Generation: old}
	a, err := f.repo.QueryCatalogResources(t.Context(), pack, q)
	if err != nil || len(a.Resources) != 1 || a.NextCursor == "" || a.Total == nil || *a.Total != 2 {
		t.Fatal("old page", a, err)
	}
	c.Items = append(c.Items, CatalogItem{ID: "demo:az-2"})
	current := publishQueryFixture(t, f, c, "current")
	if n := tagMemberRows(t, f.db, "SELECT count(*) FROM catalog_term_bases WHERE generation_id=?", current); n != 0 {
		t.Fatal("cross-version term reuse")
	}
	q.Cursor = a.NextCursor
	b, err := f.repo.QueryCatalogResources(t.Context(), pack, q)
	if err != nil || len(b.Resources) != 1 || b.NextCursor != "" || b.Total == nil || *b.Total != 2 || b.Resources[0].ID == a.Resources[0].ID {
		t.Fatal("old cursor", b, err)
	}
	q.Generation = current
	q.Cursor = ""
	d, err := f.repo.QueryCatalogResources(t.Context(), pack, q)
	if err != nil || len(d.Resources) != 1 || d.Total == nil || *d.Total != 3 {
		t.Fatal("new projection", d, err)
	}
}
