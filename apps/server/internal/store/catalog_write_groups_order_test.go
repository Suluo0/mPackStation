package store

import (
	"bytes"
	"strings"
	"testing"
)

func TestCatalogWriteOrderGroupsRespectsReviewedDependencies(t *testing.T) {
	makeOp := func(query string, n int) catalogWriteOperation {
		args := make([]any, strings.Count(query, "?"))
		args[0] = n
		return catalogWriteOperation{query: query, args: args}
	}
	input := []catalogWriteOperation{
		{query: catalogPinyinInsertSelect, args: []any{7, "p", "g", 7, "full", "initials", "grams"}},
		makeOp(catalogWriteQueryTermsName, 6),
		makeOp(catalogWriteEntries, 2),
		makeOp(catalogWriteContentKeys, 1),
		makeOp(catalogWriteQueryEntries, 3),
		makeOp(catalogWriteQueryTermsID, 5),
	}
	got := catalogWriteOrderGroups(input)
	want := []string{
		catalogWriteContentKeys,
		catalogWriteEntries,
		catalogWriteQueryEntries,
		catalogWriteQueryTermsName,
		catalogWriteQueryTermsID,
		catalogPinyinInsertSelect,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d ops, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].query != want[i] {
			rank, _ := catalogWriteOperationRank(got[i])
			t.Fatalf("op %d rank=%d query=%q, want %q", i, rank, got[i].query, want[i])
		}
	}
	if input[0].args[0] != 7 || input[0].args[6] != "grams" || input[1].args[0] != 6 {
		t.Fatal("ordering mutated queued arguments")
	}
}

func TestCatalogWriteOrderGroupsTreatUnknownAndCallbacksAsBarriers(t *testing.T) {
	first := catalogWriteOperation{query: catalogWriteEntries, args: make([]any, 6)}
	callback := catalogWriteOperation{apply: func(*Repository) error { return nil }}
	unknown := catalogWriteOperation{query: `INSERT INTO custom_probe(id) VALUES(?)`, args: []any{2}}
	last := catalogWriteOperation{query: catalogWriteContentKeys, args: make([]any, 5)}
	for _, barrier := range []catalogWriteOperation{callback, unknown, {query: catalogWriteEntries + ` RETURNING key_id`}} {
		got := catalogWriteOrderGroups([]catalogWriteOperation{first, barrier, last})
		if len(got) != 3 || got[0].query != first.query || got[2].query != last.query || got[1].query != barrier.query || got[1].apply == nil && barrier.apply != nil {
			t.Fatalf("barrier moved or changed: %#v", got)
		}
	}
}

const (
	catalogWriteContentKeys    = `INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,'')`
	catalogWriteEntries        = `INSERT INTO catalog_entries(pack_id,generation_id,key_id,winner_definition_id,availability,completeness) VALUES(?,?,?,?,?,?)`
	catalogWriteQueryEntries   = `INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`
	catalogWriteQueryTermsID   = `INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,?,?,?,?,?,?)`
	catalogWriteQueryTermsName = `INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,'name',?,?,?,?,?)`
)

func TestCatalogPinyinInsertSelectMergesWithBoundedBindingsAndStableArgs(t *testing.T) {
	input := make([]catalogWriteOperation, 65)
	payload := []byte{0, 1, 2, 255}
	for i := range input {
		input[i] = catalogWriteOperation{query: catalogPinyinInsertSelect, args: []any{i, "p", "g", i, "full", "initials", payload}}
	}
	got := catalogWriteOrderGroups(input)
	if len(got) != 2 {
		t.Fatalf("merged into %d ops, want 64+1 bounded groups", len(got))
	}
	if got[0].logicalOperations != 64 || got[1].logicalOperations != 0 {
		t.Fatal("merged writes lost their original logical operation counts")
	}
	if count := strings.Count(got[0].query, " UNION ALL "); count != 63 {
		t.Fatalf("first group has %d UNION ALL operators, want 63", count)
	}
	if count := strings.Count(got[0].query, "SELECT "); count != 64 {
		t.Fatalf("compound insert contains %d SELECTs, want 64", count)
	}
	if len(got[0].args) != 64*7 || len(got[1].args) != 7 {
		t.Fatalf("binding counts=%d,%d; want 448,7", len(got[0].args), len(got[1].args))
	}
	for i := 0; i < 64; i++ {
		if got[0].args[i*7] != i || !bytes.Equal(got[0].args[i*7+6].([]byte), payload) {
			t.Fatalf("merged argument group %d changed order or bytes", i)
		}
	}
	if !bytes.Equal(payload, []byte{0, 1, 2, 255}) {
		t.Fatal("merge mutated caller-owned byte arguments")
	}
}

func TestCatalogPinyinSyllableInsertMustMatchGeneratedShape(t *testing.T) {
	valid := `WITH syllables(ordinal,value,initial) AS (VALUES (?,?,?),(?,?,?))
 INSERT INTO catalog_query_pinyin_syllables(term_id,pack_id,generation_id,syllable_no,syllable,first_letter)
 SELECT t.id,t.pack_id,t.generation_id,s.ordinal,s.value,s.initial FROM catalog_query_terms t CROSS JOIN syllables s
 WHERE t.pack_id=? AND t.generation_id=? AND t.key_id=? AND t.role='name' AND t.locale=?`
	validOp := catalogWriteOperation{query: valid, args: make([]any, 10)}
	if rank, ok := catalogWriteOperationRank(validOp); !ok || rank != 70 {
		t.Fatal("generated syllable insert was not recognized")
	}
	for _, invalid := range []string{valid + ` LIMIT 1`, strings.Replace(valid, "(?,?,?)", "(1,?,?,?)", 1), strings.Replace(valid, "catalog_query_terms", "custom_table", 1)} {
		if _, ok := catalogPinyinSyllableCount(invalid); ok {
			t.Fatalf("unsupported SQL was recognized: %s", invalid)
		}
	}
	wrongArgs := validOp
	wrongArgs.args = wrongArgs.args[:9]
	if _, ok := catalogWriteOperationRank(wrongArgs); ok {
		t.Fatal("syllable SQL with a mismatched binding count was recognized")
	}
}
