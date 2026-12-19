package store

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type catalogMatchBuilder struct {
	pack, generation, base string
	legacyTerms            bool
	args                   *[]any
	serial                 int
	regexSession           *catalogRegexSession
}

func (b *catalogMatchBuilder) termMatch(text string) string {
	scopeToken := catalogQueryScopeToken
	if b.legacyTerms {
		scopeToken = legacyCatalogQueryScopeToken
	}
	scope := scopeToken(b.pack, b.generation)
	if b.base != "" {
		scope = "(" + scope + " OR " + scopeToken(b.pack, b.base) + ")"
	}
	tokens := []string{scope}
	for _, gram := range catalogQueryRawGrams(text, false) {
		if b.legacyTerms {
			tokens = append(tokens, "g"+hex.EncodeToString([]byte(gram)))
		} else {
			tokens = append(tokens, string(appendCompactGram(nil, gram)))
		}
	}
	return strings.Join(tokens, " AND ")
}

// FTS hits from the base must still belong to a borrowed key in this
// generation. This also excludes labels removed or renamed by the edit.
func (b *catalogMatchBuilder) termOwner(alias string) string {
	return b.projectionOwner(alias, "key_id")
}

func (b *catalogMatchBuilder) projectionOwner(alias, keyColumn string) string {
	if b.base == "" {
		return alias + ".generation_id=:generation"
	}
	return alias + ".generation_id IN (:generation,:term_base) AND EXISTS(SELECT 1 FROM catalog_query_entries active WHERE active.pack_id=:pack AND active.generation_id=:generation AND active.key_id=" + alias + "." + keyColumn + " AND COALESCE(active.term_owner,active.generation_id)=" + alias + ".generation_id)"
}

func catalogFilterAliases(filters []resourcefs.Filter) [][]string {
	aliases := make([][]string, len(filters))
	for i, filter := range filters {
		aliases[i] = filter.Aliases
	}
	return aliases
}

func (b *catalogMatchBuilder) bind(label string, value any) string {
	name := fmt.Sprintf("filter_%s_%d", label, b.serial)
	b.serial++
	*b.args = append(*b.args, sql.Named(name, value))
	return ":" + name
}

func catalogQueryRanked(text string) bool { return text != "" && !strings.HasPrefix(text, "@") }

// namespacePrefix uses the existing ordered ID index, then verifies only the
// namespace portion. @ae must not match a namespace ae:item or a path segment.
func (b *catalogMatchBuilder) namespacePrefix(prefix string) string {
	if prefix == "" {
		return "0"
	}
	lower := b.bind("namespace", prefix)
	bound := b.idPrefixBound(prefix, lower)
	expr := `substr(q.sort_key,1,CASE WHEN instr(q.sort_key,':')>0 THEN instr(q.sort_key,':')-1 ELSE length(q.sort_key) END)`
	return "(" + bound + " AND substr(" + expr + ",1,length(" + lower + "))=" + lower + ")"
}

func (b *catalogMatchBuilder) idPrefix(prefix string) string {
	lower := b.bind("id_prefix", prefix)
	return b.idPrefixBound(prefix, lower)
}
func (b *catalogMatchBuilder) idPrefixBound(prefix, lower string) string {
	condition := "q.sort_key>=" + lower
	runes := []rune(prefix)
	for len(runes) > 0 {
		last := len(runes) - 1
		if runes[last] < unicode.MaxRune {
			runes[last]++
			return condition + " AND q.sort_key<" + b.bind("prefix_end", string(runes))
		}
		runes = runes[:last]
	}
	return condition
}

// text returns one indexed match set. Nested predicates have unique bound
// parameters; no request values become SQL identifiers or SQL fragments.
func (b *catalogMatchBuilder) text(query string) string {
	if strings.HasPrefix(query, "/") {
		return b.regex(query)
	}
	word := b.bind("text", query)
	match := b.bind("match", b.termMatch(query))
	textMatch := `
 SELECT t.key_id,MIN(CASE WHEN t.role='id' AND t.normalized=:text THEN 0 WHEN t.role='name' AND t.normalized=:text THEN 1
   WHEN t.role='id' AND substr(t.normalized,1,length(:text))=:text THEN 2
   WHEN t.role='name' AND t.locale=:locale AND substr(t.normalized,1,length(:text))=:text THEN 3
   WHEN t.role='name' AND substr(t.normalized,1,length(:text))=:text THEN 4 WHEN t.role='id' THEN 5 ELSE 6 END) AS score
 FROM catalog_query_fts JOIN catalog_query_terms t ON t.id=catalog_query_fts.rowid
 WHERE catalog_query_fts MATCH :match AND t.pack_id=:pack AND  ` + b.termOwner("t") + ` AND instr(t.normalized,:text)>0 GROUP BY t.key_id
 `
	prefix := "WITH matches AS (" + textMatch + ") "
	if catalogPinyinQuery(query) {
		walk := catalogPinyinCTEs(query)
		if b.base != "" {
			walk = strings.ReplaceAll(walk, "s.generation_id=:generation", "s.generation_id IN (:generation,:term_base)")
		}
		prefix = "WITH RECURSIVE " + walk + ", text_matches AS (" + textMatch + `), matches AS (
  SELECT key_id,MIN(score) AS score FROM (
    SELECT key_id,score FROM text_matches UNION ALL
    SELECT p.key_id,7 FROM catalog_pinyin_fts JOIN catalog_query_pinyin p ON p.term_id=catalog_pinyin_fts.rowid
    WHERE catalog_pinyin_fts MATCH :match AND p.pack_id=:pack AND ` + b.termOwner("p") + `
      AND (instr(p.full_text,:text)>0 OR instr(p.initials,:text)>0)
    UNION ALL SELECT p.key_id,7 FROM pinyin_walk w JOIN catalog_query_pinyin p ON p.term_id=w.term_id WHERE w.consumed=length(:text) AND ` + b.termOwner("p") + `
  ) GROUP BY key_id
 ) `
	}
	prefix = strings.ReplaceAll(strings.ReplaceAll(prefix, ":text", word), ":match", match)
	return prefix + " SELECT key_id,score FROM matches"
}

func (b *catalogMatchBuilder) tag(query string, concepts []string) string {
	if query == "" {
		return "SELECT NULL AS key_id,0 AS score WHERE 0"
	}
	word := b.bind("tag", query)
	match := b.bind("tag_match", b.termMatch(query))
	segment := `substr(t.normalized,instr(t.normalized,':')+1)`
	stmt := `SELECT t.key_id,CASE WHEN ` + segment + "=" + word + ` THEN 1 WHEN substr(` + segment + ",1,length(" + word + "))=" + word + ` THEN 2 ELSE 3 END AS score
   FROM catalog_query_fts JOIN catalog_query_terms t ON t.id=catalog_query_fts.rowid
   JOIN catalog_query_entries tag ON tag.pack_id=t.pack_id AND tag.generation_id=t.generation_id AND tag.key_id=t.key_id
   WHERE catalog_query_fts MATCH ` + match + ` AND t.pack_id=:pack AND  ` + b.termOwner("t") + ` AND t.role='id' AND tag.kind='tag' AND instr(t.normalized,` + word + `)>0`
	if len(concepts) > 0 {
		parameters := make([]string, len(concepts))
		for i, tag := range concepts {
			parameters[i] = b.bind("concept", tag)
		}
		stmt += ` UNION ALL SELECT key_id,0 AS score FROM catalog_query_entries WHERE pack_id=:pack AND generation_id=:generation AND kind='tag' AND sort_key IN (` + strings.Join(parameters, ",") + ")"
	}
	return `SELECT tm.member_key_id AS key_id,MIN(m.score) AS score FROM catalog_tag_members tm
   JOIN (` + stmt + `) m ON m.key_id=tm.tag_key_id
   WHERE tm.pack_id=:pack AND ` + b.projectionOwner("tm", "tag_key_id") + ` AND tm.certainty='confirmed' GROUP BY tm.member_key_id`
}
