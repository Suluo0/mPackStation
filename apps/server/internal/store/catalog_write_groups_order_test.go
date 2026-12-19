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
	catalogWriteQueryEntries   = `INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order,term_digest,term_owner) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	catalogWriteQueryTermsID   = `INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,?,?,?,?,?,?)`
	catalogWriteQueryTermsName = `INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,'name',?,?,?,?,?)`
)

func TestCatalogPinyinWritesGroupWithBoundedBindingsAndStableArgs(t *testing.T) {
	for _, tc := range []struct {
		query, tuple string
	}{
		{catalogPinyinInsertSelect, "(?,?,?,?,?,?,?)"},
		{catalogPinyinSyllablesInsertSelect, "(?,?,?,?,?)"},
	} {
		input := make([]catalogWriteOperation, 65)
		arity := strings.Count(tc.tuple, "?")
		payload := []byte{0, 1, 2, 255}
		for i := range input {
			args := make([]any, arity)
			args[0], args[arity-1] = i, payload
			input[i] = catalogWriteOperation{query: tc.query, args: args}
		}
		ordered := catalogWriteOrderGroups(input)
		grouped, count := catalogWriteGroup(ordered)
		if count != 64 || len(grouped.args) != 64*arity || strings.Count(grouped.query, tc.tuple) != 64 {
			t.Fatalf("first group includes %d rows, %d bindings", count, len(grouped.args))
		}
		for i := 0; i < count; i++ {
			if grouped.args[i*arity] != i || !bytes.Equal(grouped.args[i*arity+arity-1].([]byte), payload) {
				t.Fatalf("merged argument group %d changed order or bytes", i)
			}
		}
		if !bytes.Equal(payload, []byte{0, 1, 2, 255}) {
			t.Fatal("merge mutated caller-owned byte arguments")
		}
		if _, ok := catalogWriteOperationRank(catalogWriteOperation{query: tc.query, args: make([]any, arity-1)}); ok {
			t.Fatal("SQL with mismatched binding count was recognized")
		}
	}
}
