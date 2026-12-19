package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"mpackstation/internal/store"
)

func (a *API) readLanguage(s *mountedSource, version, locale string) (map[string]string, error) {
	values, err := s.language(locale)
	if err != nil {
		return nil, err
	}
	if s.mod.ModID == "minecraft" && locale != "en_us" {
		path := filepath.Join(a.dataDir, "cache", "minecraft-assets", version, "lang", locale+".json")
		if st, e := os.Stat(path); e == nil && st.Size() <= 8<<20 {
			body, e := os.ReadFile(path)
			if e != nil {
				return nil, e
			}
			if strings.HasSuffix(s.LanguagePath, "/"+locale+".json") && s.LanguageDigest != "" && fmt.Sprintf("%x", sha256.Sum256(body)) != s.LanguageDigest {
				return nil, store.ErrConflict
			}
			if json.Unmarshal(body, &values) != nil {
				return nil, ErrJarInvalid
			}
		}
	}
	return values, nil
}

// Rebind translations against the pinned source set. This never enumerates
// the ZIP central directories, reparses a recipe, or republishes SQLite.
func (a *API) switchLocale(ctx context.Context, current *mountSnapshot, locale string) (*mountSnapshot, error) {
	next := *current
	next.languages = map[string]map[string]map[string]string{}
	var mu sync.Mutex
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(min(6, runtime.GOMAXPROCS(0)))
	for source, src := range current.sources {
		group.Go(func() error {
			if err := gctx.Err(); err != nil {
				return err
			}
			langs := map[string]map[string]string{"en_us": current.languages[source]["en_us"]}
			if locale != "en_us" {
				values, err := a.readLanguage(src, current.version, locale)
				if err != nil {
					return err
				}
				langs[locale] = values
			}
			mu.Lock()
			next.languages[source] = langs
			mu.Unlock()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	b := newCatalogBuilder()
	for source, langs := range next.languages {
		for loc, values := range langs {
			for k, v := range values {
				if v == "" {
					continue
				}
				if b.langs[loc] == nil {
					b.langs[loc] = map[string][]catalogLanguage{}
				}
				b.langs[loc][k] = append(b.langs[loc][k], catalogLanguage{value: v, source: source, order: next.sources[source].order})
			}
		}
	}
	selected, _ := selectOverlayContributions(current.documents)
	for _, doc := range selected {
		if doc.Kind == "lang" && (strings.HasSuffix(doc.Path, "/"+locale+".json") || strings.HasSuffix(doc.Path, "/en_us.json")) && doc.Enabled == "true" && doc.Condition == "true" {
			b.add(catalogContribution(doc))
		}
	}
	c := current.catalog.Data
	c.Items = append([]store.CatalogItem(nil), c.Items...)
	c.Blocks = append([]store.CatalogBlock(nil), c.Blocks...)
	c.Tags = append([]store.CatalogTag(nil), c.Tags...)
	for i := range c.Items {
		c.Items[i].Names = b.localized(c.Items[i].ID, "item.", "block.")
	}
	for i := range c.Blocks {
		c.Blocks[i].Names = b.localized(c.Blocks[i].ID, "block.", "item.")
	}
	for i := range c.Tags {
		tag := &c.Tags[i]
		tag.Names = b.names("tag." + tag.Registry + "." + strings.ReplaceAll(strings.ReplaceAll(tag.ID, ":", "."), "/", "."))
	}
	c.AvailableLocales = []string{"en_us"}
	if locale != "en_us" {
		c.AvailableLocales = append(c.AvailableLocales, locale)
		sort.Strings(c.AvailableLocales)
	}
	m, err := current.catalog.Localized(ctx, locale, c)
	if err != nil {
		return nil, err
	}
	next.catalog = m
	return &next, nil
}

func (b *catalogBuilder) localized(id, primary, secondary string) []store.CatalogName {
	dotted := strings.ReplaceAll(id, ":", ".")
	if !strings.Contains(dotted, "/") {
		return b.names(primary+dotted, secondary+dotted)
	}
	path := strings.ReplaceAll(dotted, "/", ".")
	return b.names(primary+dotted, secondary+dotted, primary+path, secondary+path)
}
