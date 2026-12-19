package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"golang.org/x/sync/errgroup"

	"mpackstation/internal/catalogtext"
)

// MountedRecipe has no raw body. Facts are reusable across packs.
type MountedRecipe struct {
	Recipe           CatalogRecipe
	Presentation     CatalogRecipePresentation
	Mentions         []CatalogRecipeRef
	Dynamic, Invalid bool
}
type MountedDefinition struct {
	Source                   string
	Fact                     *MountedRecipe
	SourceFile, Revision, ID string
	Read                     func() ([]byte, error)
}

type memoryRow struct {
	spawnEgg                                           bool
	id, key, kind, registry, typ, status, source, path string
	names                                              []CatalogName
	tags                                               []string
	recipe                                             *MountedDefinition
	tag                                                *CatalogTag
	text                                               *memoryText
}
type memoryText struct {
	name, locale, normalized, fallback, english, nameOrder, idOrder string
	py                                                              catalogtext.PinyinForm
}

type MemoryCatalog struct {
	CatalogGenerationView
	Pack, Locale string
	Data         Catalog
	SourceNames  map[string]string
	Icon         func(string) (CatalogIconFile, []byte, error)
	keys         map[string]int
	scopes       map[CatalogScope]map[string]int
	rows         []memoryRow
	reverse      map[string][]int
	craftable    int64
}

func memoryKey(pack, kind, registry, id string) string {
	return NewScopedID("key", pack, kind+"\x00"+registry+"\x00"+id)
}

func (m *MemoryCatalog) find(kind, registry, id string) *memoryRow {
	if i, ok := m.scopes[CatalogScope{kind, registry}][id]; ok {
		return &m.rows[i]
	}
	return nil
}

// Identity doesn't change across edits or language switches. Ordinals let
// these snapshots share both indexes without retaining old row storage.
func (m *MemoryCatalog) byKey(key string) *memoryRow {
	if i, ok := m.keys[key]; ok {
		return &m.rows[i]
	}
	return nil
}
func (m *MemoryCatalog) add(kind, registry, id, typ, status, source, path string, names []CatalogName, tags []string) *memoryRow {
	scope := CatalogScope{kind, registry}
	if m.scopes[scope] == nil {
		m.scopes[scope] = map[string]int{}
	}
	if i, ok := m.scopes[scope][id]; ok {
		return &m.rows[i]
	}
	key := memoryKey(m.Pack, kind, registry, id)
	m.rows = append(m.rows, memoryRow{spawnEgg: kind == "item_model" && strings.HasSuffix(id, "_spawn_egg"), id: id, key: key, kind: kind, registry: registry, typ: typ, status: status, source: source, path: path, names: names, tags: tags})
	r := &m.rows[len(m.rows)-1]
	m.scopes[scope][id] = len(m.rows) - 1
	m.keys[key] = len(m.rows) - 1
	return r
}

// PendingCatalog owns its row storage until Finish joins the tag graph.
// Keeping the intermediate type private to the builder prevents publication
// of a catalog with incomplete reverse membership or search keys.
type PendingCatalog struct {
	catalog *MemoryCatalog
	prior   *MemoryCatalog
}

func BuildCatalogRows(ctx context.Context, pack, locale string, data Catalog, recipes map[string]*MountedDefinition, sources map[string]string, prior *MemoryCatalog) (*PendingCatalog, error) {
	n := len(data.Items) + len(data.Blocks) + cap(data.Tags) + len(data.Recipes) + len(data.Unresolved)
	m := &MemoryCatalog{Pack: pack, Locale: locale, Data: data, SourceNames: sources, keys: make(map[string]int, n), scopes: map[CatalogScope]map[string]int{}, rows: make([]memoryRow, 0, n), reverse: make(map[string][]int, len(data.Items))}
	for k, n := range map[CatalogScope]int{{"item_model", "item"}: len(data.Items), {"item_model", "block"}: len(data.Blocks), {"recipe", "recipe"}: len(data.Recipes)} {
		m.scopes[k] = make(map[string]int, n)
	}
	// The backing array has fixed capacity. Prepare text in completed
	// slices while the builder appends the remaining immutable rows.
	var text errgroup.Group
	text.SetLimit(3)
	start := 0
	flush := func(limit int) {
		partial := &MemoryCatalog{Locale: locale, rows: m.rows[start:len(m.rows):len(m.rows)]}
		start = len(m.rows)
		text.Go(func() error { return partial.prepareText(ctx, prior, limit) })
	}
	for i := range data.Items {
		it := &data.Items[i]
		it.KeyID = m.add("item_model", "item", it.ID, "", "available", it.Source, it.ModelPath, it.Names, it.Tags).key
	}
	flush(3)
	for _, b := range data.Blocks {
		m.add("item_model", "block", b.ID, "", "available", b.Source, b.BlockstatePath, b.Names, b.Tags)
	}
	flush(2)
	outputs := make(map[string]bool, len(data.Recipes))
	for _, rec := range data.Recipes {
		r := m.add("recipe", "recipe", rec.ID, rec.Type, mapRecipeAvailability(rec.Status), rec.Source, rec.Path, nil, nil)
		r.recipe = recipes[rec.ID]
		m.indexReferences(len(m.rows)-1, outputs)
	}
	m.craftable = int64(len(outputs))
	flush(2)
	if err := text.Wait(); err != nil {
		return nil, err
	}
	return &PendingCatalog{catalog: m, prior: prior}, nil
}

// Finish takes ownership of tags. For a parallel merge the caller has
// filled item and block memberships after the main rows were already built.
func (pending *PendingCatalog) Finish(ctx context.Context, tags []CatalogTag) (*MemoryCatalog, error) {
	m := pending.catalog
	data := &m.Data
	if len(data.Tags) == 0 && len(tags) > 0 {
		for i := range data.Items {
			m.rows[i].tags = data.Items[i].Tags
		}
		for i := range data.Blocks {
			m.rows[len(data.Items)+i].tags = data.Blocks[i].Tags
		}
	}
	data.Tags = tags
	start := len(m.rows)
	for i := range data.Tags {
		t := &data.Tags[i]
		m.add("tag", t.Registry, t.ID, t.Status, mapTagAvailability(t.Status), "", "", t.Names, nil).tag = t
	}
	for _, u := range data.Unresolved {
		m.add(u.Kind, u.Registry, u.ResourceKey, "", "pending", "", "", nil, nil)
	}
	partial := MemoryCatalog{Locale: m.Locale, rows: m.rows[start:]}
	if err := partial.prepareText(ctx, pending.prior, 2); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *MemoryCatalog) prepareText(ctx context.Context, prior *MemoryCatalog, limit int) error {
	var wg sync.WaitGroup
	workers := min(limit, runtime.GOMAXPROCS(0), len(m.rows)/1024+1)
	errs := make([]error, workers)
	for w := 0; w < workers; w++ {
		wg.Go(func() {
			sorter := catalogtext.NewSorter()
			for i := w * len(m.rows) / workers; i < (w+1)*len(m.rows)/workers; i++ {
				if ctx.Err() != nil {
					return
				}
				r := &m.rows[i]
				if r.text != nil && r.kind == "recipe" {
					continue
				}
				name, locale, english := r.id, "", ""
				for _, n := range r.names {
					if n.Locale == "en_us" {
						english = n.Name
					}
					if n.Locale == m.Locale {
						locale, name = n.Locale, n.Name
					}
				}
				if locale == "" && english != "" {
					locale, name = "en_us", english
				}
				if english == name {
					english = ""
				}
				fallback := catalogQueryNormalize(english)
				if prior != nil {
					if old := prior.byKey(r.key); old != nil && old.text.name == name && old.text.locale == locale && old.text.english == english {
						r.text = old.text
						continue
					}
				}
				t := &memoryText{name: name, locale: locale, normalized: catalogQueryNormalize(name), fallback: fallback, english: english}
				if name == r.id {
					t.nameOrder = sorter.ResourceNameKey(name)
				} else {
					t.nameOrder = string(sorter.NameKeyBytes(name))
				}
				if prior != nil && prior.byKey(r.key) != nil {
					t.idOrder = prior.byKey(r.key).text.idOrder
				} else {
					t.idOrder = sorter.ResourceIDKey(r.id)
				}
				var err error
				if name != r.id {
					t.py, err = catalogtext.Pinyin(name)
				}
				if err != nil {
					errs[w] = err
					return
				}
				r.text = t
			}
		})
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return ctx.Err()
}

func (m *MemoryCatalog) resource(r *memoryRow) resourcefs.Resource {
	out := resourcefs.Resource{KeyID: r.key, ID: r.id, Kind: r.kind, Registry: r.registry, Name: r.text.name, NameLocale: r.text.locale, Type: r.typ, Availability: r.status, SourceID: r.source, SourceName: m.SourceNames[r.source], DefinitionPath: r.path, Relations: []resourcefs.Relation{}}
	if d := r.recipe; d != nil {
		out.DefinitionID = d.ID
		out.File.Path = r.path
		out.File.Revision = d.Revision
		for _, ref := range d.Fact.Recipe.Refs {
			certainty := "confirmed"
			if ref.Kind == "unknown" {
				certainty = "mentioned"
			} else if d.Fact.Recipe.Status != "parsed" {
				certainty = "conditional"
			}
			out.Relations = append(out.Relations, resourcefs.Relation{Kind: ref.Kind, Target: ref.ID, Role: ref.Role, Slot: ref.Slot, Alternative: ref.Alternative, Count: ref.Count, Certainty: certainty})
		}
	}
	return out
}

func (m *MemoryCatalog) detail(key string) (CatalogResourceDetail, error) {
	r := m.byKey(key)
	if r == nil {
		return CatalogResourceDetail{}, ErrCatalogKeyNotFound
	}
	out := CatalogResourceDetail{Generation: m.Generation, Completeness: m.Completeness, Stale: m.Stale, Resource: m.resource(r)}
	if d := r.recipe; d != nil {
		p := d.Fact.Presentation
		if p.Diagnostics == nil {
			p.Diagnostics = []string{}
		}
		if p.Pattern == nil {
			p.Pattern = []string{}
		}
		out.Recipe = &p
		s := &CatalogDefinitionState{SourceFile: d.SourceFile, ParseStatus: "parsed", RuntimeStatus: "static", Diagnostics: json.RawMessage("{}")}
		if d.Fact.Invalid {
			s.ParseStatus = "invalid"
		} else if d.Fact.Dynamic {
			s.ParseStatus = "partial"
			s.RuntimeStatus = "dynamic"
		}
		out.DefinitionState = s
	}
	return out, nil
}

func (m *MemoryCatalog) definition(key string) (resourcefs.Definition, error) {
	r := m.byKey(key)
	if r == nil || r.recipe == nil {
		return resourcefs.Definition{}, ErrCatalogDefinitionNotFound
	}
	data, err := r.recipe.Read()
	if err != nil {
		return resourcefs.Definition{}, ErrCatalogDefinitionIntegrity
	}
	if len(data) > 16<<20 {
		return resourcefs.Definition{}, ErrCatalogQueryTooLarge
	}
	sum := sha256.Sum256(data)
	res := m.resource(r)
	res.File.Revision = hex.EncodeToString(sum[:])
	return resourcefs.Definition{Resource: res, Body: data, Generation: m.Generation, Stale: m.Stale, Origin: "selected_definition"}, nil
}

func (m *MemoryCatalog) legacy(ctx context.Context, workbench bool) (Catalog, string, error) {
	if m.Stale {
		return Catalog{}, "", ErrConflict
	}
	c := m.Data
	c.Recipes = append([]CatalogRecipe{}, c.Recipes...)
	for i := range c.Recipes {
		if err := ctx.Err(); err != nil {
			return Catalog{}, "", err
		}
		r := &c.Recipes[i]
		body, err := m.find("recipe", "recipe", r.ID).recipe.Read()
		if err != nil {
			return Catalog{}, "", ErrCatalogDefinitionIntegrity
		}
		r.Payload = body
	}
	if workbench {
		c.Blocks = []CatalogBlock{}
	}
	return c, m.Generation, nil
}

func (m *MemoryCatalog) names(ids []string, kind, registry string) (CatalogNameBatch, error) {
	out := CatalogNameBatch{Generation: m.Generation, Completeness: m.Completeness, Stale: m.Stale, Missing: []string{}, Items: []CatalogNameItem{}}
	for _, id := range ids {
		r := m.find(kind, registry, id)
		if r == nil {
			out.Missing = append(out.Missing, id)
			continue
		}
		icon, _, err := m.Icon(r.key)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, CatalogNameItem{ID: id, KeyID: r.key, Name: r.text.name, NameLocale: r.text.locale, SourceName: m.SourceNames[r.source], IconStatus: icon.Status, IconMime: icon.Mime, IconWidth: icon.Width, IconHeight: icon.Height, IconRenderer: icon.RendererVersion, IconSHA256: icon.InputSHA256, IconReason: icon.Reason})
	}
	return out, nil
}

func (m *MemoryCatalog) namespaces(q CatalogNamespaceQuery) (CatalogNamespacePage, error) {
	out := CatalogNamespacePage{CatalogGenerationView: m.CatalogGenerationView, Kind: q.Kind, Registry: q.Registry, Prefix: q.Prefix, Namespaces: []CatalogNamespace{}}
	counts := map[string]int64{}
	for id := range m.scopes[CatalogScope{q.Kind, q.Registry}] {
		ns, _, _ := strings.Cut(id, ":")
		if strings.Contains(ns, q.Prefix) {
			counts[ns]++
		}
	}
	for ns, count := range counts {
		out.Namespaces = append(out.Namespaces, CatalogNamespace{Namespace: ns, Count: count})
	}
	rows := out.Namespaces
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Count > rows[j].Count || rows[i].Count == rows[j].Count && rows[i].Namespace < rows[j].Namespace
	})
	cursor := q.Cursor
	q.Cursor = ""
	lo, hi, next, err := m.window(cursor, q, q.Limit, len(rows))
	if err != nil {
		return out, err
	}
	out.Namespaces, out.NextCursor = rows[lo:hi], next
	return out, nil
}
func (m *MemoryCatalog) suggestions(q CatalogTagSuggestionQuery) (CatalogTagSuggestionPage, error) {
	out := CatalogTagSuggestionPage{CatalogGenerationView: m.CatalogGenerationView, Registry: q.Registry, Tags: []CatalogTagSuggestion{}}
	for id, i := range m.scopes[CatalogScope{"tag", q.Registry}] {
		r := &m.rows[i]
		if strings.Contains(id, q.Needle) && r.tag != nil && r.tag.MemberCertainty != "possible" && len(r.tag.Members) > 0 {
			out.Tags = append(out.Tags, CatalogTagSuggestion{KeyID: r.key, ID: id, Members: int64(len(r.tag.Members))})
		}
	}
	rows := out.Tags
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Members > rows[j].Members || rows[i].Members == rows[j].Members && rows[i].ID < rows[j].ID
	})
	out.Tags = rows[:min(len(rows), q.Limit)]
	return out, nil
}

func (m *MemoryCatalog) HasKey(key string) bool { return m.byKey(key) != nil }

// Localized preserves the reverse graph by row ordinal. No reverse edge
// can keep an old language's row storage alive across switches.
func (m *MemoryCatalog) Localized(ctx context.Context, locale string, data Catalog) (*MemoryCatalog, error) {
	next := *m
	next.Locale = locale
	next.Data = data
	next.cloneRows(true)
	if err := next.prepareText(ctx, m, 6); err != nil {
		return nil, err
	}
	return &next, nil
}

func (m *MemoryCatalog) indexReferences(index int, outputs map[string]bool) {
	r := &m.rows[index]
	rec := r.recipe.Fact.Recipe
	for _, refs := range [][]CatalogRecipeRef{rec.Refs, r.recipe.Fact.Mentions} {
		for _, ref := range refs {
			k := ref.Kind + "\x00" + ref.ID
			bucket := m.reverse[k]
			if len(bucket) == 0 || bucket[len(bucket)-1] != index {
				m.reverse[k] = append(bucket, index)
			}
			if ref.Kind == "item" && ref.Role == "output" {
				outputs[ref.ID] = true
			}
		}
	}
}

func (next *MemoryCatalog) cloneRows(refreshNames bool) {
	data := next.Data
	next.rows = append([]memoryRow(nil), next.rows...)
	if !refreshNames {
		return
	}
	for _, item := range data.Items {
		next.byKey(item.KeyID).names = item.Names
	}
	for _, b := range data.Blocks {
		next.find("item_model", "block", b.ID).names = b.Names
	}
	for i := range data.Tags {
		t := &data.Tags[i]
		r := next.find("tag", t.Registry, t.ID)
		r.tag = t
		r.names = t.Names
	}
}
