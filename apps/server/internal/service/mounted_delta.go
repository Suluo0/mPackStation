package service

import (
	"context"
	"maps"
	"path/filepath"
	"reflect"

	"mpackstation/internal/store"
)

func (src *mountedSource) definition(pack string, e *semanticEntry) *store.MountedDefinition {
	return &store.MountedDefinition{Source: src.Source, Fact: &src.seg.Recipes[e.Index], ID: store.NewScopedID("definition", pack, src.Run+"\x00"+e.Path), Revision: src.Digest, SourceFile: src.mod.FileName, Read: func() ([]byte, error) { return src.read(e) }}
}
func projectRecipe(row store.CatalogContributionRecord) (*store.MountedDefinition, error) {
	fact, err := recipeFact(row.ResourceKey, ContentItem{Path: row.Path, Payload: row.Payload, IsDynamic: row.RuntimeStatus == "dynamic"})
	if err != nil {
		return nil, err
	}
	fact.Recipe.Source = row.SourceID
	return &store.MountedDefinition{Source: row.SourceID, Fact: &fact, ID: row.DefinitionID, Revision: row.ContentSHA256, SourceFile: filepath.Base(row.Path), Read: func() ([]byte, error) { return row.Payload, nil }}, nil
}

// Match every non-recipe semantic input, including language tables. ZIP
// offsets may change on repack so asset locators must always be rebound.
func matchingAssets(prev, src *mountedSource) (map[string]*semanticEntry, bool) {
	if prev.mod.ModID != src.mod.ModID || prev.order != src.order || prev.LanguageDigest != src.LanguageDigest ||
		!reflect.DeepEqual(migratedItemKeys[prev.Digest], migratedItemKeys[src.Digest]) {
		return nil, false
	}
	byPath := map[string]*semanticEntry{}
	for i := range src.seg.Files {
		e := &src.seg.Files[i]
		if e.Kind != "recipe" {
			byPath[e.Path] = e
		}
	}
	count := 0
	for _, e := range prev.seg.Files {
		if e.Kind == "recipe" {
			continue
		}
		other := byPath[e.Path]
		if other == nil || other.Kind != e.Kind || other.Range.Size != e.Range.Size || other.Range.CRC != e.Range.CRC {
			return nil, false
		}
		count++
	}
	return byPath, count == len(byPath)
}

func (s *mountSnapshot) reviseRecipes(ctx context.Context, old *mountSnapshot, locale string, revision int64) (bool, error) {
	if old.catalog == nil || old.catalog.Locale != locale || old.version != s.version || s.dir != old.dir || len(s.sources) != len(old.sources) {
		return false, nil
	}
	touched := map[string]bool{}
	var others [2][]store.CatalogContributionRecord
	for i, docs := range [][]store.CatalogContributionRecord{old.documents, s.documents} {
		for _, d := range docs {
			if d.Kind == "recipe" {
				touched[d.ResourceKey] = true
			} else {
				others[i] = append(others[i], d)
			}
		}
	}
	if !reflect.DeepEqual(others[0], others[1]) {
		return false, nil
	}
	prior := map[string]*mountedSource{}
	for _, p := range old.sources {
		prior[p.Member] = p
	}
	remap, labels := map[string]string{}, map[string]string{}
	paths := map[string]map[string]*semanticEntry{}
	for _, src := range s.sources {
		p := prior[src.Member]
		if p == src {
			continue
		}
		if p == nil || src.mod.ModID == "minecraft" {
			return false, nil
		}
		files, ok := matchingAssets(p, src)
		if !ok {
			return false, nil
		}
		paths[p.Source] = files
		remap[p.Source] = src.Source
		labels[src.Source] = src.mod.DisplayName
		for _, seg := range []*semanticSegment{src.seg, p.seg} {
			for _, f := range seg.Recipes {
				touched[f.Recipe.ID] = true
			}
		}
	}
	defs := map[string]*store.MountedDefinition{}
	ambiguous := map[string]bool{}
	for _, src := range s.sources {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		for i := range src.seg.Files {
			e := &src.seg.Files[i]
			if e.Kind != "recipe" || e.Index < 0 {
				continue
			}
			id := src.seg.Recipes[e.Index].Recipe.ID
			if !touched[id] {
				continue
			}
			if e.Pending || defs[id] != nil || ambiguous[id] {
				ambiguous[id] = true
				delete(defs, id)
				continue
			}
			defs[id] = src.definition(old.catalog.Pack, e)
		}
	}
	selected, unresolved := selectOverlayContributions(s.documents)
	if len(unresolved) > 0 {
		return false, nil
	}
	for _, row := range selected {
		if row.Kind != "recipe" {
			continue
		}
		order := catalogSourceOrder(row.OrderEvidence)
		if !order.Known || order.Scheme != kubeJSDataOrder || order.Rank != 1 {
			return false, nil
		}
		d, err := projectRecipe(row)
		if err != nil {
			return false, err
		}
		defs[row.ResourceKey] = d
		labels[row.SourceID] = row.Path
	}
	for id := range ambiguous {
		if defs[id] != nil {
			continue
		}
		if !old.catalog.PendingRecipe(id) {
			return false, nil
		}
		delete(touched, id)
	}
	if len(defs) != len(touched) {
		return false, nil
	}
	s.catalog = old.catalog.ReviseRecipes(revision, defs, remap, labels)
	if s.catalog == nil {
		return false, nil
	}
	if len(remap) == 0 {
		s.icons = old.icons
	} else {
		bind := func(old map[string]mountedAsset) map[string]mountedAsset {
			next := maps.Clone(old)
			for id, asset := range old {
				if asset.src != nil && remap[asset.src.Source] != "" {
					source := asset.src.Source
					next[id] = mountedAsset{src: s.sources[remap[source]], entry: paths[source][asset.entry.Path]}
				}
			}
			return next
		}
		s.icons.models, s.icons.textures, s.icons.ids = bind(old.icons.models), bind(old.icons.textures), old.icons.ids
	}
	return true, nil
}
