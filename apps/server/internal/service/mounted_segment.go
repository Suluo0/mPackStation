package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mpackstation/internal/catalogrecipe"
	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/mountedindex"
	"mpackstation/internal/store"
	"mpackstation/internal/workgate"
)

// Only the semantic facts and exact ZIP ranges are reusable. Activation,
// source order, translated display names and project edits are pack-local.
const segmentParser = "semantic-1/" + modContentParserVersion

type semanticSegment struct {
	ModID, Version, Loader, Descriptor string
	Stats                              ExtractStats
	Files                              []semanticEntry
	Recipes                            []store.MountedRecipe
	Tags                               []segmentTag
}
type semanticEntry struct {
	Path, Kind string
	Range      mountedindex.Locator
	Index      int
	Pending    bool
}
type segmentTag struct {
	Replace, Invalid bool
	Entries          []store.CatalogTagEntry
}

func parseSegmentTag(data []byte) segmentTag {
	var raw struct {
		Values, Remove []json.RawMessage
		Replace        bool
	}
	t := segmentTag{}
	if json.Unmarshal(data, &raw) != nil {
		t.Invalid = true
		return t
	}
	t.Replace = raw.Replace
	for i, values := range [][]json.RawMessage{raw.Values, raw.Remove} {
		for _, v := range values {
			edge, ok := catalogEntry(v, i == 1)
			if !ok {
				t.Invalid = true
				continue
			}
			entry := store.CatalogTagEntry{TargetID: edge.id, Required: edge.required, TargetKind: "member", Operation: "add", Position: len(t.Entries)}
			if edge.tag {
				entry.TargetKind = "tag"
			}
			if edge.remove {
				entry.Operation = "remove"
			}
			t.Entries = append(t.Entries, entry)
		}
	}
	return t
}

func recipeFact(id string, item ContentItem) (store.MountedRecipe, error) {
	parsed, err := catalogrecipe.Parse(item.Payload)
	recipe := store.CatalogRecipe{ID: id, Path: item.Path, Type: parsed.Type, Status: parsed.Status, Diagnostics: parsed.Diagnostics, Refs: []store.CatalogRecipeRef{}, Payload: item.Payload}
	if err != nil {
		recipe.Status = "invalid"
		recipe.Diagnostics = []string{"配方超过解析限制"}
	}
	for _, r := range parsed.References {
		recipe.Refs = append(recipe.Refs, store.CatalogRecipeRef{Role: r.Role, Kind: r.Kind, ID: r.ID, Slot: r.Slot, Alternative: r.Alternative, Count: r.Count})
	}
	p, mentions, err := store.RecipeFacts(recipe)
	recipe.Payload = nil
	return store.MountedRecipe{Recipe: recipe, Presentation: p, Mentions: mentions, Dynamic: item.IsDynamic, Invalid: item.ParseError != ""}, err
}

func (a *API) segmentCache() mountedindex.SemanticCache {
	return mountedindex.SemanticCache{Dir: filepath.Join(a.dataDir, "cache", "semantic")}
}

func (a *API) scanSegment(ctx context.Context, digest string, raw []byte) (*semanticSegment, error) {
	cache := a.segmentCache()
	key := segmentParser + "/" + digest
	var cached semanticSegment
	if cache.Load(key, &cached) {
		return &cached, nil
	}
	if len(raw) > modContentMaxJarBytes {
		return nil, ErrJarTooLarge
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, ErrJarInvalid
	}
	if len(z.File) > modContentMaxEntries {
		return nil, ErrJarTooManyEntries
	}
	s := &semanticSegment{}
	var total uint64
	seen := map[string]bool{}
	for _, f := range z.File {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		if isUnsafeZipPath(f.Name) {
			continue
		}
		kind, ok := kindFromPath(f.Name)
		if !ok {
			continue
		}
		if seen[f.Name] {
			return nil, mountedindex.ErrAmbiguous
		}
		seen[f.Name] = true
		s.Stats.TotalFiles++
		if f.UncompressedSize64 > modContentMaxEntryBytes {
			s.Stats.ErrorCount++
			continue
		}
		total += f.UncompressedSize64
		if total > modContentMaxTotalBytes {
			return nil, ErrJarContentTooLarge
		}
		off, err := f.DataOffset()
		if err != nil || f.CompressedSize64 > uint64(len(raw)) || off < 0 || off+int64(f.CompressedSize64) > int64(len(raw)) {
			return nil, ErrJarInvalid
		}
		e := semanticEntry{Path: f.Name, Kind: kind, Index: -1, Range: mountedindex.Locator{Offset: off, Compressed: uint32(f.CompressedSize64), Size: uint32(f.UncompressedSize64), CRC: f.CRC32, Method: f.Method}}
		var parseError string
		switch kind {
		case "metadata":
			item, _ := classifyAndParse(f)
			parseError = item.ParseError
			if s.ModID == "" {
				ext := &ExtractedContent{}
				applyMetadata(ext, item)
				s.ModID, s.Version, s.Loader, s.Descriptor = ext.ModID, ext.Version, ext.Loader, item.Path
			}
		case "recipe":
			item := parseRecipeFile(f)
			parseError = item.ParseError
			e.Kind = item.Kind
			if item.IsDynamic {
				s.Stats.DynamicCount++
			}
			if id, ok := catalogPathID(f.Name, "data", "recipe", "recipes"); ok && item.Kind == "recipe" {
				fact, err := recipeFact(id, item)
				if err != nil {
					return nil, err
				}
				e.Pending = catalogresolver.DefinitionCondition(catalogresolver.True, nil, item.Payload) != catalogresolver.True
				e.Index = len(s.Recipes)
				s.Recipes = append(s.Recipes, fact)
			}
		case "tag":
			if _, _, ok := catalogTagPath(f.Name); ok {
				data, err := readModContentZipEntry(f)
				if err != nil {
					return nil, err
				}
				e.Pending = catalogresolver.DefinitionCondition(catalogresolver.True, nil, data) != catalogresolver.True
				e.Index = len(s.Tags)
				s.Tags = append(s.Tags, parseSegmentTag(data))
			}
		}
		if parseError == "" {
			s.Stats.ParsedCount++
		} else {
			s.Stats.ErrorCount++
		}
		s.Files = append(s.Files, e)
	}
	if s.ModID == "" {
		nested, err := extractDeclaredLibraryContent(ctx, z)
		if err != nil {
			return nil, err
		}
		if nested != nil {
			if len(s.Files) != 0 {
				return nil, ErrJarInvalid
			}
			s.ModID, s.Version, s.Loader, s.Descriptor, s.Stats = nested.ModID, nested.Version, nested.Loader, nested.Metadata.Path, nested.Stats
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = cache.Save(key, s); err != nil {
		return nil, err
	}
	if a.mounts.written.Add(1)%32 == 0 {
		a.trimSegments()
	}
	return s, nil
}

func (a *API) trimSegments() {
	if err := a.segmentCache().Trim(256<<20, 30*24*time.Hour); err != nil {
		slog.Warn("semantic segment cleanup", "error", err)
	}
}

type mountedSource struct {
	store.MountBinding
	mod   store.PackModRecord
	seg   *semanticSegment
	file  string
	info  os.FileInfo
	order catalogresolver.SourceOrder
}

func (s *mountedSource) open() (*os.File, error) {
	f, err := os.Open(s.file)
	if err != nil {
		return nil, err
	}
	if st, e := f.Stat(); e != nil || !os.SameFile(s.info, st) || st.Size() != s.info.Size() || !st.ModTime().Equal(s.info.ModTime()) {
		f.Close()
		return nil, mountedindex.ErrArchiveChanged
	}
	return f, nil
}
func (s *mountedSource) read(e *semanticEntry) ([]byte, error) {
	f, err := s.open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return e.Range.Read(f, modContentMaxEntryBytes)
}

func (a *API) mountSource(ctx context.Context, b store.MountBinding, mod store.PackModRecord, version string, root *os.Root, old *mountedSource, verification chan<- func([]byte) error) (*mountedSource, error) {
	var f *os.File
	var err error
	if mod.ModID == "minecraft" {
		f, err = os.Open(filepath.Join(a.dataDir, "cache", "minecraft-assets", version+".jar"))
	} else {
		if root == nil {
			f, err = a.openInstanceModArchive(ctx, mod)
		} else {
			f, err = openModAt(root, mod.FileName)
		}
		if err != nil && ctx.Err() == nil {
			if blobs, e := a.iconBlobStore(); e == nil {
				if original, e := blobs.Open(mod.SHA1); e == nil {
					f, err = original, nil
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= 0 || st.Size() > modContentMaxJarBytes {
		return nil, ErrJarInvalid
	}
	if old != nil && old.Digest == b.Digest && old.file == f.Name() && os.SameFile(old.info, st) && st.Size() == old.info.Size() && st.ModTime().Equal(old.info.ModTime()) {
		next := *old
		next.MountBinding = b
		next.mod = mod
		return &next, nil
	}
	s := &mountedSource{MountBinding: b, mod: mod, file: f.Name(), info: st}
	// An old receipt identifies a selection, not the current file. Verify
	// once per fresh mount, in parallel with decoding, before publication.
	// Every later range read still checks the file identity and entry CRC.
	verify := func(buffer []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		reader, err := s.open()
		if err != nil {
			return err
		}
		defer reader.Close()
		h := sha256.New()
		if n, e := io.CopyBuffer(h, io.LimitReader(reader, modContentMaxJarBytes+1), buffer); e != nil || n != st.Size() || fmt.Sprintf("%x", h.Sum(nil)) != b.Digest {
			return mountedindex.ErrArchiveChanged
		}
		return nil
	}
	if verification != nil {
		verification <- verify
	} else if err = verify(nil); err != nil {
		return nil, err
	}
	var seg semanticSegment
	if a.segmentCache().Load(segmentParser+"/"+b.Digest, &seg) {
		s.seg = &seg
	} else {
		raw, err := io.ReadAll(io.LimitReader(f, modContentMaxJarBytes+1))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != b.Digest {
			return nil, mountedindex.ErrArchiveChanged
		}
		s.seg, err = a.scanSegment(ctx, b.Digest, raw)
		if err != nil {
			return nil, err
		}
	}
	if mod.ModID != "minecraft" && normalizeDeclaredModID(s.seg.ModID) != mod.ModID {
		return nil, ErrJarInvalid
	}
	return s, nil
}

func (s *mountedSource) language(locale string) (map[string]string, error) {
	var result map[string]string
	for i := range s.seg.Files {
		e := &s.seg.Files[i]
		if e.Kind != "lang" || !strings.HasSuffix(e.Path, "/lang/"+locale+".json") {
			continue
		}
		data, err := s.read(e)
		if err != nil {
			return nil, err
		}
		var values map[string]string
		if json.Unmarshal(data, &values) != nil {
			continue
		}
		if result == nil {
			result = map[string]string{}
		}
		for k, v := range values {
			if strings.HasPrefix(k, "item.") || strings.HasPrefix(k, "block.") || strings.HasPrefix(k, "tag.") {
				result[k] = v
			}
		}
	}
	return result, nil
}
