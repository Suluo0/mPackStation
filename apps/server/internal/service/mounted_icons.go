package service

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mpackstation/internal/mountedindex"
	"mpackstation/internal/store"
)

type mountedAsset struct {
	src   *mountedSource
	entry *semanticEntry
	body  []byte
}
type mountIcons struct {
	mu               sync.Mutex
	cache            mountedindex.SemanticCache
	models, textures map[string]mountedAsset
	ids              map[string]string
	ready            map[string]store.CatalogIconFile
	writes           int
}

func newMountIcons(dir string) *mountIcons {
	return &mountIcons{cache: mountedindex.SemanticCache{Dir: filepath.Join(dir, "cache", "semantic-icons")}, models: map[string]mountedAsset{}, textures: map[string]mountedAsset{}, ids: map[string]string{}, ready: map[string]store.CatalogIconFile{}}
}
func (i *mountIcons) bind(c store.Catalog) {
	for _, item := range c.Items {
		if item.ModelPath != "" {
			i.ids[item.KeyID] = strings.Replace(item.ID, ":", ":item/", 1)
		}
	}
}
func (i *mountIcons) get(m *store.MemoryCatalog, key string) (store.CatalogIconFile, []byte, error) {
	out := store.CatalogIconFile{KeyID: key, Generation: m.Generation, Completeness: m.Completeness, Stale: m.Stale}
	model, ok := i.ids[key]
	if !ok {
		if !m.HasKey(key) {
			return out, nil, store.ErrCatalogKeyNotFound
		}
		return out, nil, nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if hit, ok := i.ready[key]; ok {
		hit.Generation, hit.Completeness, hit.Stale = m.Generation, m.Completeness, m.Stale
		if hit.Status == "missing" {
			return hit, nil, nil
		}
		if data, ok := i.cache.Icon(hit.Location); ok {
			return hit, data, nil
		}
	}
	hash := sha256.New()
	var failure error
	budget := int64(64 << 20)
	resources := newIconResources()
	resources.load = func(id string, texture bool) []byte {
		assets := i.models
		if texture {
			assets = i.textures
		}
		a, ok := assets[id]
		if !ok || failure != nil {
			return nil
		}
		raw := a.body
		if a.entry != nil {
			budget -= int64(a.entry.Range.Size)
			if budget < 0 {
				failure = store.ErrCatalogQueryTooLarge
				return nil
			}
			raw, failure = a.src.read(a.entry)
		}
		hash.Write([]byte(id))
		hash.Write(raw)
		return raw
	}
	img, reason := resources.icon(model)
	if failure != nil {
		return out, nil, failure
	}
	out.RendererVersion = "item-icon-v3"
	if img == nil {
		out.Status = "missing"
		out.Reason = reason
		i.ready[key] = out
		return out, nil, nil
	}
	out.InputSHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	data := encodeIconPNG(img)
	if len(data) == 0 {
		return out, nil, store.ErrCatalogDefinitionIntegrity
	}
	name, err := i.cache.PutIcon(data)
	if err != nil {
		return out, nil, err
	}
	out.Location, out.SHA256 = name, strings.TrimSuffix(name, ".png")
	out.Status, out.Mime, out.Width, out.Height = "ready", "image/png", 32, 32
	out.SizeBytes = int64(len(data))
	i.ready[key] = out
	if i.writes%64 == 0 {
		if err = i.cache.Trim(16<<20, 14*24*time.Hour); err != nil {
			return out, nil, err
		}
	}
	i.writes++
	return out, data, nil
}
func (r *iconResources) textureBytes(id string) []byte {
	data, ok := r.textures[id]
	if !ok && r.load != nil {
		data = r.load(id, true)
		r.textures[id] = data
	}
	return data
}
