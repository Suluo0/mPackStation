package service

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/mountedindex"
	"mpackstation/internal/store"
)

// An optional acceleration hint for an unedited selection. Ordinals refer to
// the ordered, fingerprinted manifest and to files in its immutable segments.
// There are no ZIP bytes, translations, search terms, collation keys, tag
// members or recipe edges here. Missing plans use the normal merge. Opening,
// editing and swapping sources do not rewrite a plan.
var errPlanMiss = errors.New("invalid binding hint")

type bindingPlan struct {
	Items, Blocks []boundIdentity
	Tags          []boundTag
	Recipes       []boundEntry
	Unresolved    []store.CatalogUnresolvedResource
	Warnings      []string
}
type boundEntry struct{ Source, File int }
type boundIdentity struct {
	ID, Path, Evidence string
	Source             int
	ItemForm           bool
	Names              []boundName
}
type boundName struct {
	Source      int
	Key, Locale string
}
type boundTag struct {
	Registry, ID string
	Names        []boundName
}

func (a *API) planCache() mountedindex.SemanticCache {
	return mountedindex.SemanticCache{Dir: filepath.Join(a.dataDir, "cache", "semantic-bindings")}
}
func (a *API) savePlan(key string, s *mountSnapshot, in store.MountInputs) error {
	c := s.catalog.Data
	p := bindingPlan{Items: make([]boundIdentity, len(c.Items)), Blocks: make([]boundIdentity, len(c.Blocks)), Tags: make([]boundTag, len(c.Tags)), Recipes: make([]boundEntry, len(c.Recipes)), Unresolved: c.Unresolved, Warnings: c.Warnings}
	index := map[string]int{}
	locators := make(map[string]boundEntry, len(c.Recipes))
	for i, b := range in.Bindings {
		index[b.Source] = i
		for j, f := range s.sources[b.Source].seg.Files {
			if f.Kind == "recipe" && f.Index >= 0 {
				locators[b.Source+"\x00"+f.Path] = boundEntry{i, j}
			}
		}
	}
	names := func(list []store.CatalogName) []boundName {
		result := make([]boundName, len(list))
		for i, n := range list {
			result[i] = boundName{index[n.Source], n.Key, n.Locale}
		}
		return result
	}
	for i, it := range c.Items {
		p.Items[i] = boundIdentity{ID: it.ID, Path: it.ModelPath, Evidence: it.Evidence, Source: index[it.Source], Names: names(it.Names)}
	}
	for i, b := range c.Blocks {
		p.Blocks[i] = boundIdentity{ID: b.ID, Path: b.BlockstatePath, Evidence: b.Evidence, Source: index[b.Source], ItemForm: len(b.ItemIDs) > 0, Names: names(b.Names)}
	}
	for i, r := range c.Recipes {
		e, ok := locators[r.Source+"\x00"+r.Path]
		if !ok {
			return nil
		}
		p.Recipes[i] = e
	}
	for i, t := range c.Tags {
		p.Tags[i] = boundTag{t.Registry, t.ID, names(t.Names)}
	}
	cache := a.planCache()
	if err := cache.Save(key, &p); err != nil {
		return err
	}
	return cache.Trim(32<<20, 30*24*time.Hour)
}

func (p *bindingPlan) restore(ctx context.Context, s *mountSnapshot, pack, locale string, in store.MountInputs, revision int64) (bool, error) {
	if len(p.Items) == 0 || len(in.Bindings) == 0 {
		return false, nil
	}
	sources := make([]*mountedSource, len(in.Bindings))
	labels := map[string]string{}
	entries := 0
	for i, b := range in.Bindings {
		src := s.sources[b.Source]
		sources[i] = src
		labels[b.Source] = src.mod.DisplayName
		if src.mod.ModID == "minecraft" {
			labels[b.Source] = "Minecraft"
		}
		entries += len(src.seg.Files)
	}
	names := func(keys []boundName) ([]store.CatalogName, bool) {
		result := make([]store.CatalogName, len(keys))
		for i, k := range keys {
			if k.Source < 0 || k.Source >= len(sources) {
				return nil, false
			}
			id := sources[k.Source].Source
			v, ok := s.languages[id][k.Locale][k.Key]
			if !ok {
				return nil, false
			}
			result[i] = store.CatalogName{Key: k.Key, Locale: k.Locale, Source: id, Name: v}
		}
		return result, true
	}
	c := store.Catalog{Tags: make([]store.CatalogTag, 0, len(p.Tags)), Items: make([]store.CatalogItem, len(p.Items)), Blocks: make([]store.CatalogBlock, len(p.Blocks)), Recipes: make([]store.CatalogRecipe, len(p.Recipes)), Unresolved: p.Unresolved, Warnings: p.Warnings, Revision: revision, BuiltAt: time.Now().UnixMilli(), AvailableLocales: []string{"en_us"}}
	if locale != "en_us" {
		c.AvailableLocales = append(c.AvailableLocales, locale)
		sort.Strings(c.AvailableLocales)
	}
	defs := make(map[string]*store.MountedDefinition, len(p.Recipes))
	b := newCatalogBuilder()
	b.decodedTags = map[string]segmentTag{}
	var group, graph errgroup.Group
	var resolved []store.CatalogTag
	graph.Go(func() error {
		for _, t := range p.Tags {
			b.tag(t.Registry, t.ID)
		}
		for _, src := range sources {
			for _, e := range src.seg.Files {
				if e.Kind == "tag" && e.Index >= 0 && !e.Pending {
					b.decodedTags[src.Source+"\x00"+e.Path] = src.seg.Tags[e.Index]
					b.add(catalogResource{path: e.Path, source: src.Source, bound: catalogresolver.BoundContribution{Order: src.order}})
				}
			}
		}
		result, err := b.resolveTags(ctx)
		if err != nil {
			return err
		}
		if len(result.Tags) != len(p.Tags) {
			return errPlanMiss
		}
		for i, t := range p.Tags {
			if result.Tags[i].ID != t.ID || result.Tags[i].Registry != t.Registry {
				return errPlanMiss
			}
			values, ok := names(t.Names)
			if !ok {
				return errPlanMiss
			}
			result.Tags[i].Names = values
		}
		resolved = result.Tags
		return nil
	})
	group.Go(func() error {
		for i, ref := range p.Recipes {
			if ref.Source < 0 || ref.Source >= len(sources) {
				return errPlanMiss
			}
			src := sources[ref.Source]
			if ref.File < 0 || ref.File >= len(src.seg.Files) {
				return errPlanMiss
			}
			e := &src.seg.Files[ref.File]
			if e.Kind != "recipe" || e.Index < 0 || e.Pending {
				return errPlanMiss
			}
			d := src.definition(pack, e)
			c.Recipes[i] = d.Fact.Recipe
			c.Recipes[i].Source = src.Source
			defs[c.Recipes[i].ID] = d
		}
		return nil
	})
	group.Go(func() error {
		for i, it := range p.Items {
			values, ok := names(it.Names)
			if !ok || it.Source < 0 || it.Source >= len(sources) {
				return errPlanMiss
			}
			c.Items[i] = store.CatalogItem{ID: it.ID, Source: sources[it.Source].Source, ModelPath: it.Path, Evidence: it.Evidence, IconStatus: "pending", Names: values, Tags: []string{}}
		}
		return nil
	})
	group.Go(func() error {
		for i, it := range p.Blocks {
			values, ok := names(it.Names)
			if !ok || it.Source < 0 || it.Source >= len(sources) {
				return errPlanMiss
			}
			ids := []string{}
			if it.ItemForm {
				ids = append(ids, it.ID)
			}
			c.Blocks[i] = store.CatalogBlock{ID: it.ID, Source: sources[it.Source].Source, BlockstatePath: it.Path, Evidence: it.Evidence, ItemIDs: ids, Names: values, Tags: []string{}}
		}
		return nil
	})
	group.Go(func() error {
		icons := s.icons
		icons.models = make(map[string]mountedAsset, entries/4)
		icons.textures = make(map[string]mountedAsset, entries/4)
		for _, src := range sources {
			for i := range src.seg.Files {
				e := &src.seg.Files[i]
				assets := icons.models
				var id string
				if e.Kind == "texture" && strings.Contains(e.Path, "/textures/") {
					id = assetID(e.Path, "textures/", ".png")
					assets = icons.textures
				} else if e.Kind == "item_model" {
					id = assetID(e.Path, "models/", ".json")
				}
				if id == "" {
					continue
				}
				if _, duplicate := assets[id]; duplicate {
					assets[id] = mountedAsset{}
				} else {
					assets[id] = mountedAsset{src: src, entry: e}
				}
			}
		}
		return nil
	})
	err := group.Wait()
	var rows *store.PendingCatalog
	if err == nil {
		rows, err = store.BuildCatalogRows(ctx, pack, locale, c, defs, labels, nil)
	}
	if e := graph.Wait(); err == nil {
		err = e
	}
	if err != nil {
		if err == errPlanMiss {
			return false, nil
		}
		return false, err
	}
	for i, it := range c.Items {
		if v := b.items[it.ID]; v != nil {
			c.Items[i].Tags = v.Tags
		}
	}
	for i, it := range c.Blocks {
		if v := b.blocks[it.ID]; v != nil {
			c.Blocks[i].Tags = v.Tags
		}
	}
	m, err := rows.Finish(ctx, resolved)
	if err != nil {
		return false, err
	}
	s.catalog = m
	s.icons.bind(c)
	return true, nil
}
