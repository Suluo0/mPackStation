package store

// Match the existing frontend's pure-ASCII activation rule. Non-letter text
// stays in the ordinary ID/name channel, never interpreted as pinyin syntax.
func catalogPinyinQuery(q string) bool {
	if q == "" {
		return false
	}
	for _, r := range q {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// A mixed query consumes either a complete syllable or its first letter, starts
// at any syllable, and cannot skip one. UNION deduplicates (term,next,consumed)
// states rather than enumerating exponential full/initial combinations.
// Seeds use catalog_pinyin_seed; each continuation is a primary-key lookup.
// No candidate truncation: the entire scoped index participates before paging.
func catalogPinyinCTEs(q string) string {
	if len(q) < 2 {
		return `pinyin_walk(term_id,next_no,consumed) AS (SELECT NULL,0,0 WHERE 0)`
	}
	return `pinyin_choices(mode) AS (VALUES(1),(2)),
    pinyin_walk(term_id,next_no,consumed) AS (
      SELECT s.term_id,s.syllable_no+1,CASE c.mode WHEN 1 THEN 1 ELSE length(s.syllable) END
      FROM catalog_query_pinyin_syllables s CROSS JOIN pinyin_choices c
      WHERE s.pack_id=:pack AND s.generation_id=:generation AND s.first_letter=substr(:text,1,1)
        AND (c.mode=1 OR substr(:text,1,length(s.syllable))=s.syllable)
      UNION
      SELECT s.term_id,s.syllable_no+1,w.consumed+CASE c.mode WHEN 1 THEN 1 ELSE length(s.syllable) END
      FROM pinyin_walk w JOIN catalog_query_pinyin_syllables s ON s.term_id=w.term_id AND s.syllable_no=w.next_no
      CROSS JOIN pinyin_choices c
      WHERE w.consumed<length(:text) AND s.pack_id=:pack AND s.generation_id=:generation
        AND ((c.mode=1 AND substr(:text,w.consumed+1,1)=s.first_letter)
          OR (c.mode=2 AND substr(:text,w.consumed+1,length(s.syllable))=s.syllable))
    )`
}
