package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

// One resident workspace per IDE. Readers pin an immutable snapshot by holding
// its pointer. A language change never mutates a page being assembled.
type mountManager struct {
	mu      sync.Mutex
	active  atomic.Pointer[mountSnapshot]
	wake    chan struct{}
	written atomic.Uint64
}
type mountSnapshot struct {
	version, dir string
	head         store.MountHead
	catalog      *store.MemoryCatalog
	sources      map[string]*mountedSource
	languages    map[string]map[string]map[string]string
	icons        *mountIcons
	documents    []store.CatalogContributionRecord
}

func (a *API) mountedReader(ctx context.Context, pack, generation, locale string) (*store.MemoryCatalog, error) {
	h, err := a.repo.MountHead(ctx, pack)
	if err != nil {
		return nil, err
	}
	current := a.mounts.active.Load()
	if generation != "" && !strings.HasPrefix(generation, "view-") {
		return nil, nil
	}
	if h.ID == "" {
		if generation != "" {
			return nil, store.ErrCatalogCursorConflict
		}
		return nil, nil
	}
	if current == nil || current.catalog.Pack != pack || current.head.ID != h.ID || locale != "" && current.catalog.Locale != locale && generation == "" {
		a.mounts.mu.Lock()
		defer a.mounts.mu.Unlock()
		current = a.mounts.active.Load()
		if current == nil || current.catalog.Pack != pack || current.head.ID != h.ID || locale != "" && current.catalog.Locale != locale && generation == "" {
			if h.Stale {
				return nil, store.ErrConflict
			}
			if locale == "" {
				requested := generation
				if requested == "" {
					requested = h.ID
				}
				if i := strings.LastIndexByte(requested, '.'); i >= 0 {
					locale = requested[i+1:]
				}
			}
			locale = catalogLocale(locale)
			if !catalogLocalePattern.MatchString(locale) {
				return nil, store.ErrInvalidArgument
			}
			var next *mountSnapshot
			var inputs store.MountInputs
			if current != nil && current.head.ID == h.ID && current.catalog.Pack == pack {
				next, err = a.switchLocale(ctx, current, locale)
				inputs.Fingerprint = h.Fingerprint
			} else {
				next, _, inputs, err = a.assembleMount(ctx, pack, locale, current, false)
			}
			if err != nil {
				return nil, err
			}
			if inputs.Fingerprint != h.Fingerprint {
				return nil, store.ErrConflict
			}
			check, err := a.repo.MountHead(ctx, pack)
			if err != nil {
				return nil, err
			}
			if check != h {
				return nil, store.ErrConflict
			}
			next.catalog.Data.BuiltAt = h.BuiltAt
			next.bind(h)
			if current != nil && current.head.ID == h.ID && current.catalog.Locale != locale {
				next.catalog.Generation = newID("view") + "." + locale
			}
			a.mounts.active.Store(next)
			current = next
		}
	}
	m := current.catalog
	if generation != "" && generation != m.Generation {
		return nil, store.ErrCatalogCursorConflict
	}
	if h.Stale {
		copy := *m
		copy.Stale = true
		return &copy, nil
	}
	return m, nil
}
func (s *mountSnapshot) bind(h store.MountHead) {
	s.head = h
	m := s.catalog
	m.Generation = h.ID
	if !strings.HasSuffix(h.ID, "."+m.Locale) {
		m.Generation = h.ID + "." + m.Locale
	}
	m.Completeness = h.Completeness
	m.Icon = func(key string) (store.CatalogIconFile, []byte, error) { return s.icons.get(m, key) }
}

func (a *API) buildMounted(ctx context.Context, pack, locale, request string, report func(context.Context, float64, string) error, authority store.CatalogPublicationAuthority) (ItemCatalog, error) {
	locale = catalogLocale(locale)
	if !catalogLocalePattern.MatchString(locale) {
		return ItemCatalog{}, ErrInvalidArgument
	}
	if err := a.ready(); err != nil {
		return ItemCatalog{}, err
	}
	if err := semanticWork.Acquire(ctx, semanticWorkBudget); err != nil {
		return ItemCatalog{}, err
	}
	defer semanticWork.Release(semanticWorkBudget)
	if _, err := a.parseReserved(ctx, pack, "minecraft-"+pack, "catalog:"+request, nil, false, locale); err != nil {
		return ItemCatalog{}, err
	}
	if report != nil {
		if err := report(ctx, 35, "整理物品、标签和配方"); err != nil {
			return ItemCatalog{}, err
		}
	}
	a.mounts.mu.Lock()
	defer a.mounts.mu.Unlock()
	next, input, inputs, err := a.assembleMount(ctx, pack, locale, a.mounts.active.Load(), true)
	if err != nil {
		return ItemCatalog{}, err
	}
	if report != nil {
		if err := report(ctx, 80, "更新目录"); err != nil {
			return ItemCatalog{}, err
		}
	}
	c := next.catalog.Data
	h, err := a.repo.PublishMount(ctx, input, inputs, c, request, locale, authority)
	if err != nil {
		return ItemCatalog{}, catalogReadFailureOrError(err)
	}
	next.bind(h)
	a.mounts.active.Store(next)
	if report != nil {
		if err := report(ctx, 90, "物品目录已更新"); err != nil {
			return ItemCatalog{}, err
		}
	}
	a.trimSegments()
	result := catalogView(c, locale)
	result.Generation = next.catalog.Generation
	return result, nil
}

func catalogReadFailureOrError(err error) error {
	if mapped := catalogReadFailure(err); mapped != nil {
		return mapped
	}
	return err
}

func (a *API) assembleMount(ctx context.Context, pack, locale string, old *mountSnapshot, publishing bool) (*mountSnapshot, store.CatalogInputSet, store.MountInputs, error) {
	at := time.Now()
	step := func(name string) {
		slog.Debug("mount", "stage", name, "ms", time.Since(at).Milliseconds())
		at = time.Now()
	}
	snapshot, err := a.repo.CatalogHostSnapshot(ctx, pack)
	if err != nil {
		return nil, store.CatalogInputSet{}, store.MountInputs{}, err
	}
	if !assetVersionPattern.MatchString(snapshot.Pack.MCVersion) {
		return nil, store.CatalogInputSet{}, store.MountInputs{}, ErrInvalidArgument
	}
	input := catalogInputSet(snapshot)
	inputs, err := a.repo.MountInputs(ctx, input)
	if err != nil {
		return nil, input, inputs, err
	}
	members, err := a.repo.ListPackMembers(ctx, pack)
	if err != nil {
		return nil, input, inputs, err
	}
	mods := map[string]store.PackModRecord{}
	for _, m := range members {
		mods[m.ID] = m
	}
	orders := map[string]catalogresolver.SourceOrder{}
	for _, s := range input.Sources {
		orders[s.SourceID] = catalogSourceOrder(s.OrderEvidence)
	}
	if old == nil || old.catalog.Pack != pack {
		old = &mountSnapshot{}
	}
	next := &mountSnapshot{version: snapshot.Pack.MCVersion, dir: a.packModsDir(ctx, pack, snapshot.Pack.Name), documents: inputs.Documents, sources: map[string]*mountedSource{}, languages: map[string]map[string]map[string]string{}, icons: newMountIcons(a.dataDir)}
	step("inputs")
	var mu sync.Mutex
	var root *os.Root
	if next.dir != "" {
		root, _ = os.OpenRoot(next.dir)
		if root != nil {
			defer root.Close()
		}
	}
	// Decoding short segments must not block on a large JAR's SHA pass.
	// Each source contributes at most one job and holds no waiting FD.
	var verification errgroup.Group
	checks := make(chan func([]byte) error, len(inputs.Bindings))
	for range min(6, runtime.GOMAXPROCS(0), len(inputs.Bindings)) {
		verification.Go(func() error {
			var buf []byte
			for check := range checks {
				if buf == nil {
					buf = make([]byte, 512<<10)
				}
				if e := check(buf); e != nil {
					return e
				}
			}
			return nil
		})
	}
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(min(6, runtime.GOMAXPROCS(0)))
	planKey := segmentParser + "/" + store.MountVersion + "/" + inputs.Fingerprint + "/" + locale
	var plan *bindingPlan
	usePlan := len(inputs.Documents) == 0 && old.catalog == nil
	if usePlan && !publishing {
		group.Go(func() error {
			var saved bindingPlan
			if a.planCache().Load(planKey, &saved) {
				plan = &saved
			}
			return nil
		})
	}
	for _, b := range inputs.Bindings {
		group.Go(func() error {
			if err := gctx.Err(); err != nil {
				return err
			}
			mod := mods[b.Member]
			prev := old.sources[b.Source]
			if prev != nil && prev.MountBinding == b && old.version == next.version && old.dir == next.dir && mod.FileName == prev.mod.FileName && mod.DisplayName == prev.mod.DisplayName && mod.ModID == prev.mod.ModID && prev.order == orders[b.Source] && old.catalog.Locale == locale {
				if f, e := prev.open(); e == nil {
					f.Close()
					mu.Lock()
					next.sources[b.Source] = prev
					next.languages[b.Source] = old.languages[b.Source]
					mu.Unlock()
					return nil
				}
			}
			src, err := a.mountSource(ctx, b, mod, snapshot.Pack.MCVersion, root, prev, checks)
			if err != nil {
				return fmt.Errorf("mount %s: %w", mods[b.Member].ModID, err)
			}
			src.order = orders[b.Source]
			langs := map[string]map[string]string{}
			for _, loc := range []string{"en_us", locale} {
				if _, seen := langs[loc]; seen {
					continue
				}
				if prev := old.sources[b.Source]; prev != nil && prev.seg == src.seg && prev.LanguageDigest == src.LanguageDigest {
					if cached, ok := old.languages[b.Source][loc]; ok {
						langs[loc] = cached
						continue
					}
				}
				values, err := a.readLanguage(src, snapshot.Pack.MCVersion, loc)
				if err != nil {
					return err
				}
				langs[loc] = values
			}
			mu.Lock()
			next.sources[b.Source] = src
			next.languages[b.Source] = langs
			mu.Unlock()
			return nil
		})
	}
	err = group.Wait()
	close(checks)
	step("segments")
	// All work up to the join is private. Even a valid binding plan must
	// never expose a result if a file changed after the last publication.
	var restored bool
	if err == nil && plan != nil {
		restored, err = plan.restore(ctx, next, pack, locale, inputs, snapshot.SourceRevision)
		if !restored {
			next.icons = newMountIcons(a.dataDir)
		}
	}
	if e := verification.Wait(); e != nil {
		return nil, input, inputs, e
	}
	if err != nil {
		return nil, input, inputs, err
	}
	if restored {
		step("bind")
		return next, input, inputs, nil
	}
	if ok, err := next.reviseRecipes(ctx, old, locale, snapshot.SourceRevision); ok || err != nil {
		step("recipe-delta")
		return next, input, inputs, err
	}
	err = next.project(ctx, pack, locale, inputs, snapshot.SourceRevision, old.catalog, step)
	if err == nil && publishing && usePlan && len(next.catalog.Data.Items) > 1000 {
		if e := a.savePlan(planKey, next, inputs); e != nil {
			slog.Warn("skip optional catalog binding plan", "error", e)
		}
	}
	return next, input, inputs, err
}

func addMountedLanguage(b *catalogBuilder, loc, source string, order catalogresolver.SourceOrder, values map[string]string) {
	if b.langs[loc] == nil {
		b.langs[loc] = make(map[string][]catalogLanguage)
	}
	for k, v := range values {
		if v != "" {
			b.langs[loc][k] = append(b.langs[loc][k], catalogLanguage{value: v, source: source, order: order})
		}
		if rest, ok := strings.CutPrefix(k, "item."); ok {
			if id := langKeyToID(rest); id != "" {
				b.item(id, "lang", source, "")
			}
		}
	}
}

// An exact-release migration of historical item-key evidence. No foreign
// display strings, ranking or terms survive. An updated JAR cannot inherit
// these facts and the normal model/reference requirement still applies.
//
//go:embed legacy_item_keys.json
var migratedKeyData []byte
var migratedItemKeys = func() map[string][]string {
	var rows []struct {
		SHA256 string
		Keys   []string
	}
	if err := json.Unmarshal(migratedKeyData, &rows); err != nil {
		panic(err)
	}
	out := map[string][]string{}
	for _, row := range rows {
		for _, key := range row.Keys {
			if rest, ok := strings.CutPrefix(key, "item."); ok {
				out[row.SHA256] = append(out[row.SHA256], langKeyToID(rest))
			}
		}
	}
	return out
}()

func (s *mountSnapshot) project(ctx context.Context, pack, locale string, inputs store.MountInputs, revision int64, prior *store.MemoryCatalog, step func(string)) error {
	b := newCatalogBuilder()
	b.decodedTags = map[string]segmentTag{}
	recipes := map[string]*store.MountedDefinition{}
	pending := map[string]bool{}
	sources := map[string]string{}
	fileCount := 0
	for _, src := range s.sources {
		fileCount += len(src.seg.Files)
	}
	paths := make(map[string]mountedAsset, fileCount/2)
	b.models = make(map[string]string, fileCount/10)
	b.items = make(map[string]*store.CatalogItem, fileCount/10)
	b.blocks = make(map[string]*store.CatalogBlock, fileCount/12)
	b.recipes = make(map[string]*store.CatalogRecipe, fileCount/10)
	b.referenced = make(map[string]bool, fileCount/10)
	s.icons.models = make(map[string]mountedAsset, fileCount/4)
	s.icons.textures = make(map[string]mountedAsset, fileCount/4)
	for _, binding := range inputs.Bindings {
		src := s.sources[binding.Source]
		sources[src.Source] = src.mod.DisplayName
		if src.mod.ModID == "minecraft" {
			sources[src.Source] = "Minecraft"
		}
		for _, id := range migratedItemKeys[src.Digest] {
			b.item(id, "lang", src.Source, "")
		}
		for loc, values := range s.languages[src.Source] {
			addMountedLanguage(b, loc, src.Source, src.order, values)
		}
		for i := range src.seg.Files {
			e := &src.seg.Files[i]
			switch e.Kind {
			case "texture", "item_model":
				if _, seen := paths[e.Path]; seen {
					paths[e.Path] = mountedAsset{}
				} else {
					paths[e.Path] = mountedAsset{src, e, nil}
				}
			case "tag":
				if e.Index < 0 || e.Pending {
					continue
				}
				b.decodedTags[src.Source+"\x00"+e.Path] = src.seg.Tags[e.Index]
				b.add(catalogResource{path: e.Path, source: src.Source, bound: catalogresolver.BoundContribution{Order: src.order}})
			case "recipe":
				if e.Index < 0 {
					continue
				}
				fact := &src.seg.Recipes[e.Index]
				id := fact.Recipe.ID
				if e.Pending || recipes[id] != nil || pending[id] {
					pending[id] = true
					delete(recipes, id)
					continue
				}
				recipes[id] = src.definition(pack, e)
				rec := fact.Recipe
				rec.Source = src.Source
				b.recipes[id] = &rec
			}
		}
	}
	for id := range pending {
		delete(b.recipes, id)
	}
	selected, unresolved := selectOverlayContributions(inputs.Documents)
	for _, row := range selected {
		resource := catalogContribution(row)
		sources[row.SourceID] = row.Path
		switch row.Kind {
		case "recipe":
			id := row.ResourceKey
			if (recipes[id] != nil || pending[id]) && (!resource.bound.Order.Known || resource.bound.Order.Scheme != kubeJSDataOrder || resource.bound.Order.Rank != 1) {
				pending[id] = true
				delete(recipes, id)
				delete(b.recipes, id)
				continue
			}
			d, err := projectRecipe(row)
			if err != nil {
				return err
			}
			recipes[id] = d
			b.recipes[id] = &d.Fact.Recipe
			delete(pending, id)
		case "lang":
			if strings.HasSuffix(row.Path, "/"+locale+".json") || strings.HasSuffix(row.Path, "/en_us.json") {
				b.add(resource)
			}
		case "tag":
			b.add(resource)
		case "item_model", "texture":
			paths[row.Path] = mountedAsset{body: row.Payload}
		}
	}
	for path, asset := range paths {
		if asset.entry == nil && asset.body == nil {
			// Competing models establish that the named item has an asset, but
			// cannot authorize a winner for rendering.
			if id, ok := catalogPathID(path, "assets", "models/item"); ok && b.items[id] != nil {
				b.models[id] = path
			}
			continue
		}
		source := ""
		if asset.src != nil {
			source = asset.src.Source
		}
		if strings.Contains(path, "/textures/") {
			s.icons.textures[assetID(path, "textures/", ".png")] = asset
			continue
		}
		if id := assetID(path, "models/", ".json"); id != "" {
			s.icons.models[id] = asset
		}
		if strings.Contains(path, "/models/item/") || strings.Contains(path, "/blockstates/") {
			if id := assetID(path, "models/item/", ".json"); validCatalogID(id) {
				b.models[id] = path
			} else if id := assetID(path, "blockstates/", ".json"); validCatalogID(id) {
				b.block(id, "blockstate", source, path)
			}
		}
	}
	extra := unresolvedCatalogResources(inputs.Documents, unresolved)
	for _, u := range extra {
		if u.Kind == "recipe" {
			delete(b.recipes, u.ResourceKey)
			delete(recipes, u.ResourceKey)
		}
	}
	for _, r := range b.recipes {
		for _, ref := range r.Refs {
			if ref.Kind == "item" {
				b.item(ref.ID, "reference", r.Source, "")
			} else {
				b.tag("item", ref.ID)
			}
		}
	}
	step("merge")
	c, err := b.finishContext(ctx)
	if err != nil {
		return err
	}
	c.Unresolved = extra
	for id := range pending {
		c.Unresolved = append(c.Unresolved, store.CatalogUnresolvedResource{Kind: "recipe", Registry: "recipe", ResourceKey: id, Reason: "unresolved condition or source order"})
	}
	c.Warnings = []string{"目录来自已验证的 Minecraft 与模组解析批次；运行时脚本注册需要运行时快照才能补齐。"}
	if len(c.Unresolved) > 0 {
		c.Warnings = append(c.Warnings, unresolvedCatalogWarning)
	}
	c.Revision, c.BuiltAt = revision, time.Now().UnixMilli()
	for loc := range b.langs {
		c.AvailableLocales = append(c.AvailableLocales, loc)
	}
	sort.Strings(c.AvailableLocales)
	step("graph")
	rows, err := store.BuildCatalogRows(ctx, pack, locale, c, recipes, sources, prior)
	if err != nil {
		return err
	}
	s.catalog, err = rows.Finish(ctx, c.Tags)
	if err == nil {
		s.icons.bind(c)
		step("search")
	}
	return err
}

func (a *API) currentLocale(pack string) string {
	if a.mounts != nil {
		if s := a.mounts.active.Load(); s != nil && s.catalog.Pack == pack {
			return s.catalog.Locale
		}
	}
	return catalogLocale("")
}
