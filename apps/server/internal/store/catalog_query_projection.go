package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"unicode/utf8"

	"mpackstation/internal/catalogtext"
)

// Existing semantic keys retain their immutable identity across upgrades, even
// if an older writer used a different ID scheme. This is metadata-only work in
// the background publisher, never an interactive query's full-catalog read.
func (r *Repository) catalogContentKeyIDs(ctx context.Context, pack string) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,kind,registry,resource_key,qualifier FROM content_keys WHERE pack_id=?`, pack)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, kind, registry, key, qualifier string
		if err = rows.Scan(&id, &kind, &registry, &key, &qualifier); err != nil {
			return nil, err
		}
		out[kind+"\x00"+registry+"\x00"+key+"\x00"+qualifier] = id
		if qualifier == "" {
			out[kind+"\x00"+registry+"\x00"+key] = id
		}
	}
	return out, rows.Err()
}

const catalogQueryVersion = "resource-query-v3-" + catalogtext.PinyinVersion + "-" + catalogtext.SortVersion

func catalogQueryNormalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

// Search uses indexed rune grams so Chinese one/two-character queries are not
// dependent on a word tokenizer. Exact substring verification removes gram
// false positives; queries never scan all resource bodies or labels.
func catalogQueryGrams(value string, all bool) []string {
	runes := []rune(value)
	set := map[string]bool{}
	lengths := []int{min(3, len(runes))}
	if all {
		lengths = []int{1, 2, 3}
	}
	for _, n := range lengths {
		if n < 1 {
			continue
		}
		for i := 0; i+n <= len(runes); i++ {
			set[string(runes[i:i+n])] = true
		}
	}
	out := make([]string, 0, len(set))
	for g := range set {
		out = append(out, "g"+hex.EncodeToString([]byte(g)))
	}
	sort.Strings(out)
	return out
}

func catalogQueryScopeToken(pack, generation string) string {
	sum := sha256.Sum256([]byte(pack + "\x00" + generation))
	return "scope" + hex.EncodeToString(sum[:])
}
func catalogQueryGramText(pack, generation, norm string) string {
	return catalogQueryScopeToken(pack, generation) + " " + strings.Join(catalogQueryGrams(norm, true), " ")
}

func (w *catalogBatchWriter) queryEntry(pack, generation, key, kind, registry, id, resourceType, source, path string, names []CatalogName) error {
	if !utf8.ValidString(id) || utf8.RuneCountInString(id) > 1024 {
		return ErrInvalidArgument
	}
	if w.sorter == nil {
		w.sorter = catalogtext.NewSorter()
	}
	idOrder := w.sorter.IDKey(id)
	bucket := "1"
	if kind == "item_model" && strings.HasSuffix(strings.ToLower(id), "_spawn_egg") {
		bucket = "0"
	}
	if err := w.exec(`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, pack, generation, key, kind, registry, id, catalogQueryNormalize(id), resourceType, source, path, idOrder, bucket+idOrder); err != nil {
		return err
	}
	terms := []CatalogName{{Name: id}}
	seen := map[string]bool{}
	for _, name := range names {
		if name.Name == "" {
			continue
		}
		if seen[name.Locale] {
			return ErrInvalidArgument
		}
		seen[name.Locale] = true
		terms = append(terms, name)
	}
	for i, term := range terms {
		role := "name"
		if i == 0 {
			role = "id"
		}
		norm := catalogQueryNormalize(term.Name)
		// An excessive label is an explicit indexing failure, never silent truncation.
		if !utf8.ValidString(term.Name) || utf8.RuneCountInString(term.Name) > 1024 || !utf8.ValidString(norm) || utf8.RuneCountInString(norm) > 1024 {
			return ErrInvalidArgument
		}
		if err := w.exec(`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,?,?,?,?,?,?)`, pack, generation, key, i, role, term.Locale, term.Name, norm, catalogQueryGramText(pack, generation, norm), term.Source); err != nil {
			return err
		}
		if role == "name" {
			if err := w.queryPinyin(pack, generation, key, term.Locale, term.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *catalogBatchWriter) queryNames(pack, generation, key, source, path, resourceType string, names []CatalogName) error {
	if err := w.exec(`UPDATE catalog_query_entries SET source_name=?,path=?,resource_type=? WHERE pack_id=? AND generation_id=? AND key_id=?`, source, path, resourceType, pack, generation, key); err != nil {
		return err
	}
	return w.queryTranslatedNames(pack, generation, key, names)
}

// Generation publication supplies metadata in the initial entry INSERT. Keep
// the update wrapper for callers that explicitly replace an existing entry.
func (w *catalogBatchWriter) queryTranslatedNames(pack, generation, key string, names []CatalogName) error {
	seen := map[string]bool{}
	for i, name := range names {
		if name.Name == "" {
			continue
		}
		if seen[name.Locale] {
			return ErrInvalidArgument
		}
		seen[name.Locale] = true
		norm := catalogQueryNormalize(name.Name)
		if !utf8.ValidString(name.Name) || utf8.RuneCountInString(name.Name) > 1024 || !utf8.ValidString(norm) || utf8.RuneCountInString(norm) > 1024 {
			return ErrInvalidArgument
		}
		if err := w.exec(`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,'name',?,?,?,?,?)`, pack, generation, key, i+1, name.Locale, name.Name, norm, catalogQueryGramText(pack, generation, norm), name.Source); err != nil {
			return err
		}
		if err := w.queryPinyin(pack, generation, key, name.Locale, name.Name); err != nil {
			return err
		}
	}
	return nil
}

func (w *catalogBatchWriter) queryPinyin(pack, generation, key, locale, name string) error {
	form, err := catalogtext.Pinyin(name)
	if err != nil {
		return err
	}
	if len(form.Syllables) == 0 {
		return nil
	}
	grams := catalogQueryGramText(pack, generation, form.Full) + " " + strings.Join(catalogQueryGrams(form.Initials, true), " ")
	if err = w.exec(`INSERT INTO catalog_query_pinyin(term_id,pack_id,generation_id,key_id,full_text,initials,grams) SELECT id,pack_id,generation_id,key_id,?,?,? FROM catalog_query_terms WHERE pack_id=? AND generation_id=? AND key_id=? AND role='name' AND locale=?`, form.Full, form.Initials, grams, pack, generation, key, locale); err != nil {
		return err
	}
	// Lookup the term once per bounded group, rather than once per syllable.
	// Keep scope triggers and the original syllable ordinals intact.
	for start := 0; start < len(form.Syllables); start += 64 {
		end := min(start+64, len(form.Syllables))
		values := make([]string, end-start)
		args := make([]any, 0, 3*(end-start)+4)
		for i := start; i < end; i++ {
			syllable := form.Syllables[i]
			first, _ := utf8.DecodeRuneInString(syllable)
			values[i-start] = "(?,?,?)"
			args = append(args, i, syllable, string(first))
		}
		args = append(args, pack, generation, key, locale)
		query := `WITH syllables(ordinal,value,initial) AS (VALUES ` + strings.Join(values, ",") + `)
 INSERT INTO catalog_query_pinyin_syllables(term_id,pack_id,generation_id,syllable_no,syllable,first_letter)
 SELECT t.id,t.pack_id,t.generation_id,s.ordinal,s.value,s.initial FROM catalog_query_terms t CROSS JOIN syllables s
 WHERE t.pack_id=? AND t.generation_id=? AND t.key_id=? AND t.role='name' AND t.locale=?`
		if err = w.exec(query, args...); err != nil {
			return err
		}
	}
	return nil
}
