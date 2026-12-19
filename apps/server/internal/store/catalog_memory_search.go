package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"

	"mpackstation/internal/catalogtext"
)

type memoryCursor struct {
	Token  string
	Offset int
}

func cursorToken(generation string, scope any) string {
	body, _ := json.Marshal([]any{generation, scope})
	return fmt.Sprintf("%x", sha256.Sum256(body))
}
func cursorAt(token string, offset int) string {
	body, _ := json.Marshal(memoryCursor{token, offset})
	return base64.RawURLEncoding.EncodeToString(body)
}
func (m *MemoryCatalog) window(cursor string, scope any, limit, total int) (int, int, string, error) {
	if limit <= 0 || len(cursor) > 8192 {
		return 0, 0, "", ErrInvalidArgument
	}
	token := cursorToken(m.Generation, scope)
	var c memoryCursor
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || json.Unmarshal(raw, &c) != nil || c.Offset < 0 || c.Offset >= total || c.Token != token {
			return 0, 0, "", ErrCatalogCursorConflict
		}
	}
	hi := min(total, c.Offset+limit)
	next := ""
	if hi < total {
		next = cursorAt(token, hi)
	}
	return c.Offset, hi, next, nil
}

func mixedPinyin(p catalogtext.PinyinForm, q string) bool {
	if len(p.Syllables) == 0 {
		return false
	}
	if strings.Contains(p.Full, q) || strings.Contains(p.Initials, q) {
		return true
	}
	if len(q) > len(p.Full) || len(q) > 160 || len(q) < 2 || !strings.Contains(p.Initials, q[:1]) {
		return false
	}
	// Advance consumed lengths in descending order. One syllable can never
	// match twice, and ambiguous prefixes do not create a recursive search.
	var active [161]bool
	top := 0
	for _, syllable := range p.Syllables {
		active[0] = true
		for i := top; i >= 0; i-- {
			if !active[i] {
				continue
			}
			active[i] = false
			if q[i] != syllable[0] {
				continue
			}
			if i+1 == len(q) {
				return true
			}
			active[i+1] = true
			top = max(top, i+1)
			if strings.HasPrefix(q[i:], syllable) {
				n := i + len(syllable)
				if n == len(q) {
					return true
				}
				active[n] = true
				top = max(top, n)
			}
		}
	}
	return false
}

type memoryMatch struct {
	regex *catalogRegexSession
	err   error
}

func (x *memoryMatch) text(r *memoryRow, q string) int {
	if q == "" {
		return 0
	}
	t := r.text
	if q[0] == '/' {
		index, ok := x.regex.patterns[q]
		if !ok || !x.regex.matchers[index].Valid() {
			return -1
		}
		literal := x.regex.matchers[index].RequiredLiteral()
		normalized := [3]string{r.id, t.normalized, t.fallback}
		for i, v := range [3]string{r.id, t.name, t.english} {
			if v == "" || (literal != "" && !strings.Contains(normalized[i], literal)) {
				continue
			}
			ok, err := x.regex.match(index, v)
			if err != nil {
				x.err = err
				return -1
			}
			if ok {
				return 0
			}
		}
		return -1
	}
	switch {
	case r.id == q:
		return 0
	case t.normalized == q || t.fallback == q:
		return 1
	case strings.HasPrefix(r.id, q):
		return 2
	case strings.HasPrefix(t.normalized, q):
		return 3
	case strings.HasPrefix(t.fallback, q):
		return 4
	case strings.Contains(r.id, q):
		return 5
	case strings.Contains(t.normalized, q) || strings.Contains(t.fallback, q):
		return 6
	case catalogPinyinQuery(q) && mixedPinyin(t.py, q):
		return 7
	}
	return -1
}
func (x *memoryMatch) match(r *memoryRow, field, q string, aliases []string) int {
	switch field {
	case "namespace":
		ns, _, _ := strings.Cut(r.id, ":")
		if strings.HasPrefix(ns, q) {
			return 0
		}
		return -1
	case "tag":
		best := 4
		for _, tag := range r.tags {
			for _, alias := range aliases {
				if tag == alias {
					return 0
				}
			}
			if !strings.Contains(tag, q) {
				continue
			}
			_, path, _ := strings.Cut(tag, ":")
			if path == q {
				best = 1
			} else if strings.HasPrefix(path, q) {
				best = min(best, 2)
			} else {
				best = min(best, 3)
			}
		}
		if best == 4 {
			return -1
		}
		return best
	}
	return x.text(r, q)
}
func (m *MemoryCatalog) related(q resourcefs.Query) map[*memoryRow]bool {
	found := map[*memoryRow]bool{}
	add := func(kind, id string) {
		for _, i := range m.reverse[kind+"\x00"+id] {
			r := &m.rows[i]
			if found[r] {
				continue
			}
			for _, refs := range [][]CatalogRecipeRef{r.recipe.Fact.Recipe.Refs, r.recipe.Fact.Mentions} {
				for _, ref := range refs {
					if ref.Kind == kind && ref.ID == id && (q.Role == "all" || q.Role == ref.Role) {
						found[r] = true
						break
					}
				}
			}
		}
	}
	add("item", q.RelatedTo)
	if item := m.find("item_model", "item", q.RelatedTo); item != nil {
		for _, tag := range item.tags {
			add("item_tag", tag)
		}
	}
	return found
}

type memoryHit struct {
	r     *memoryRow
	score int
}

func (m *MemoryCatalog) search(ctx context.Context, q resourcefs.Query, matcher *memoryMatch) ([]memoryHit, error) {
	field, text := "text", q.Text
	if strings.HasPrefix(text, "@") {
		field, text = "namespace", text[1:]
	} else if strings.HasPrefix(text, "#") {
		field, text = "tag", text[1:]
	}
	hits := make([]memoryHit, 0, 128)
	visit := func(r *memoryRow) {
		if matcher.err != nil {
			return
		}
		if q.Kind != "" && r.kind != q.Kind || q.Registry != "" && r.registry != q.Registry || q.Source != "" && r.source != q.Source {
			return
		}
		if q.Namespace != "" && !strings.HasPrefix(r.id, q.Namespace+":") {
			return
		}
		if q.ParseState != "" && (r.recipe == nil || r.recipe.Fact.Recipe.Status == "parsed") {
			return
		}
		score := matcher.match(r, field, text, q.Aliases)
		if score < 0 {
			return
		}
		if len(q.Filters) > 0 {
			or := q.FilterMode == "or"
			ok := !or
			for _, f := range q.Filters {
				ok = matcher.match(r, f.Field, f.Text, f.Aliases) >= 0
				if ok == or {
					break
				}
			}
			if !ok {
				return
			}
		}
		if q.OutputText != "" {
			if r.recipe == nil {
				return
			}
			match := false
			for _, ref := range r.recipe.Fact.Recipe.Refs {
				if ref.Role != "output" {
					continue
				}
				kind := "item_model"
				if ref.Kind == "item_tag" {
					kind = "tag"
				}
				target := m.find(kind, "item", ref.ID)
				if target != nil && matcher.text(target, q.OutputText) >= 0 {
					match = true
					break
				}
			}
			if !match {
				return
			}
		}
		hits = append(hits, memoryHit{r, score})
	}
	if q.RelatedTo != "" {
		for r := range m.related(q) {
			visit(r)
		}
	} else {
		for i := range m.rows {
			if i%1024 == 0 && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			visit(&m.rows[i])
		}
	}
	if matcher.regex != nil && matcher.regex.ctx.Err() != nil {
		return nil, matcher.regex.failure(matcher.regex.ctx.Err())
	}
	return hits, matcher.err
}

func (m *MemoryCatalog) query(ctx context.Context, raw resourcefs.Query) (page resourcefs.Page, err error) {
	q, err := normalizeCatalogQuery(raw)
	if err != nil {
		return page, err
	}
	session, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		return page, err
	}
	if session != nil {
		defer session.close()
	}
	hits, err := m.search(ctx, q, &memoryMatch{regex: session})
	if err != nil {
		return page, err
	}
	ranked := catalogQueryUsesRanking(q)
	sort.Slice(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if q.Order == "desc" {
			a, b = b, a
		}
		if ranked && a.score != b.score {
			return a.score < b.score
		}
		var c int
		switch q.Sort {
		case "name":
			c = cmp.Compare(a.r.text.nameOrder, b.r.text.nameOrder)
		case "id":
			c = cmp.Compare(a.r.text.idOrder, b.r.text.idOrder)
		case "type":
			if a.r.spawnEgg != b.r.spawnEgg {
				return a.r.spawnEgg
			}
			c = cmp.Compare(a.r.text.idOrder, b.r.text.idOrder)
		}
		if c == 0 {
			c = cmp.Compare(a.r.id, b.r.id)
		}
		if c == 0 {
			c = cmp.Compare(a.r.key, b.r.key)
		}
		return c < 0
	})
	page = resourcefs.Page{Generation: m.Generation, Stale: m.Stale, Completeness: m.Completeness, Resources: []resourcefs.Resource{}}
	if q.WithTotal {
		n := int64(len(hits))
		page.Total = &n
	}
	fingerprint := catalogQueryFingerprint(m.Pack, q)
	token := cursorToken(m.Generation, fingerprint)
	lo, hi, next, err := m.window(q.Cursor, fingerprint, q.Limit, len(hits))
	if err != nil {
		return page, err
	}
	if q.Seek == "last" {
		lo = max(len(hits)-q.Limit, 0)
		hi = len(hits)
		next = ""
	}
	if q.Position != nil || q.AtKey != "" {
		pos := -1
		if q.Position != nil {
			pos = *q.Position
		} else {
			for i, h := range hits {
				if h.r.key == q.AtKey {
					pos = i
					break
				}
			}
		}
		if pos < 0 || pos >= len(hits) {
			return page, ErrCatalogKeyNotFound
		}
		lo = pos - pos%q.Limit
		hi = min(len(hits), lo+q.Limit)
		page.Start, page.SelectionIndex = &lo, &pos
		next = ""
		if hi < len(hits) {
			next = cursorAt(token, hi)
		}
	}
	if lo > 0 {
		page.PreviousCursor = cursorAt(token, max(lo-q.Limit, 0))
	}
	page.NextCursor = next
	remaining := 10000
	for _, hit := range hits[lo:hi] {
		if d := hit.r.recipe; d != nil {
			remaining -= len(d.Fact.Recipe.Refs)
			if remaining < 0 {
				return resourcefs.Page{}, ErrCatalogQueryTooLarge
			}
		}
		page.Resources = append(page.Resources, m.resource(hit.r))
	}
	return page, ctx.Err()
}
func (m *MemoryCatalog) filterCounts(ctx context.Context, raw resourcefs.Query) (out CatalogFilterCounts, err error) {
	q, err := normalizeCatalogQuery(raw)
	if err != nil || len(q.Filters) == 0 {
		return out, ErrInvalidArgument
	}
	out.CatalogGenerationView = m.CatalogGenerationView
	out.Kind, out.Registry = q.Kind, q.Registry
	session, err := newCatalogRegexSession(ctx, q)
	if err != nil {
		return out, err
	}
	if session != nil {
		defer session.close()
	}
	matcher := &memoryMatch{regex: session}
	for _, f := range q.Filters {
		one := q
		one.Filters = []resourcefs.Filter{f}
		hits, err := m.search(ctx, one, matcher)
		if err != nil {
			return out, err
		}
		out.Conditions = append(out.Conditions, CatalogConditionCount{Value: f.Text, Count: int64(len(hits))})
	}
	hits, err := m.search(ctx, q, matcher)
	out.Combined = int64(len(hits))
	return out, err
}
