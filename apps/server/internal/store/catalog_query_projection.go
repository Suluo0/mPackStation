package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
		out[catalogEntryIdentity(kind, registry, key, qualifier)] = id
	}
	return out, rows.Err()
}

const legacyCatalogQueryVersion = "resource-query-v3-" + catalogtext.PinyinVersion + "-" + catalogtext.SortVersion
const catalogQueryVersion = "resource-query-v4-" + catalogtext.PinyinVersion + "-" + catalogtext.SortVersion

func catalogQueryNormalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

// Search uses indexed rune grams so Chinese one/two-character queries are not
// dependent on a word tokenizer. Exact substring verification removes gram
// false positives; queries never scan all resource bodies or labels.
// Both external-content FTS5 tables use the ascii tokenizer. Non-ASCII
// UTF-8 bytes are token characters. Escape ASCII punctuation, upper case
// and the escape character itself, so no input can supply an FTS operator.
// The x prefix also keeps gram tokens separate from the scope marker.
func appendCompactGram(dst []byte, gram string) []byte {
	const digits = "0123456789abcdef"
	dst = append(dst, 'x')
	for i := 0; i < len(gram); i++ {
		c := gram[i]
		if c >= utf8.RuneSelf || c >= 'a' && c < 'z' || c >= '0' && c <= '9' {
			dst = append(dst, c)
		} else {
			dst = append(dst, 'z', digits[c>>4], digits[c&15])
		}
	}
	return dst
}

func catalogQueryRawGrams(value string, all bool) []string {
	if !utf8.ValidString(value) {
		// Preserve the original rune decoding for callers with ill-formed bytes.
		value = string([]rune(value))
	}
	var offsets []int
	for offset := range value {
		offsets = append(offsets, offset)
	}
	count := len(offsets)
	offsets = append(offsets, len(value))
	// Longer literals are verified by instr/regexp on the FTS candidates.
	// Every old projection also indexed adjacent pairs, so pinned generations
	// stay searchable without rewriting the old FTS tables.
	longest := min(2, count)
	shortest := longest
	if all {
		shortest = 1
	}
	set := make(map[string]struct{}, count)
	for n := max(1, shortest); n <= longest; n++ {
		for i := 0; i+n <= count; i++ {
			set[value[offsets[i]:offsets[i+n]]] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for gram := range set {
		out = append(out, gram)
	}
	sort.Strings(out)
	return out
}

func catalogQueryScopeToken(pack, generation string) string {
	sum := sha256.Sum256([]byte(pack + "\x00" + generation))
	// Only a candidate filter. SQL verifies the exact pack, generation
	// and live owner of every match. The immutable input hashes are separate.
	return "s" + hex.EncodeToString(sum[:12])
}

func legacyCatalogQueryScopeToken(pack, generation string) string {
	sum := sha256.Sum256([]byte(pack + "\x00" + generation))
	return "scope" + hex.EncodeToString(sum[:])
}

func (w *catalogBatchWriter) queryGramText(pack, generation, text, initials string) string {
	if w.gramScope == "" || w.gramPack != pack || w.gramGeneration != generation {
		w.gramPack, w.gramGeneration = pack, generation
		w.gramScope = catalogQueryScopeToken(pack, generation)
	}
	grams := appendCatalogGramText(append([]byte(nil), w.gramScope...), text)
	if initials != "" {
		grams = appendCatalogGramText(grams, initials)
	}
	return string(grams)
}

func appendCatalogGramText(dst []byte, value string) []byte {
	grams := catalogQueryRawGrams(value, true)
	if len(grams) == 0 {
		return append(dst, ' ')
	}
	for _, gram := range grams {
		dst = appendCompactGram(append(dst, ' '), gram)
	}
	return dst
}

func (w *catalogBatchWriter) queryEntry(pack, generation, key, kind, registry, id, resourceType, source, path, mapKey string) error {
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
	digest, owner := w.terms.identity(key, mapKey)
	if err := w.exec(`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order,term_digest,term_owner) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, pack, generation, key, kind, registry, id, catalogQueryNormalize(id), resourceType, source, path, idOrder, bucket+idOrder, digest, owner); err != nil {
		return err
	}
	if owner != nil {
		return nil
	}
	norm := catalogQueryNormalize(id)
	if !utf8.ValidString(norm) || utf8.RuneCountInString(norm) > 1024 {
		return ErrInvalidArgument
	}
	return w.exec(`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,?,?,?,?,?,?)`, pack, generation, key, 0, "id", "", id, norm, w.queryGramText(pack, generation, norm, ""), "")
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
	if w.terms.borrowed[key] {
		return nil
	}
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
		if err := w.exec(`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,'name',?,?,?,?,?)`, pack, generation, key, i+1, name.Locale, name.Name, norm, w.queryGramText(pack, generation, norm, ""), name.Source); err != nil {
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
	grams := w.queryGramText(pack, generation, form.Full, form.Initials)
	if err = w.exec(catalogPinyinInsertSelect, pack, generation, key, locale, form.Full, form.Initials, grams); err != nil {
		return err
	}
	// The ordered array lets SQLite resolve the scoped name once, then expand
	// its syllables without generating SQL specific to the length of the name.
	syllables, err := json.Marshal(form.Syllables)
	if err != nil {
		return err
	}
	return w.exec(catalogPinyinSyllablesInsertSelect, pack, generation, key, locale, string(syllables))
}
