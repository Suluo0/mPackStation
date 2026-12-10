// index-mount-demo measures a small search-only archive mount. It never opens
// the application database, extracts resource bodies, renders icons or starts
// a service. Its only writes are reusable, per-archive search index artifacts.
package mountedindex

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/catalogtext"
	"mpackstation/internal/workgate"
)

const version = "mounted-search-demo-v2"

type Input struct{ ModID, File, SHA1 string }
type Manifest struct {
	Inputs                          []Input
	Missing                         []string
	MinecraftJar, MinecraftLanguage string
	MinecraftSource                 string
	SourceNamespaces                map[string]string
	SourceSelections                map[string]string
}
type Document struct {
	ID, Kind, Path, NameEN, NameZH, Pinyin, Initials, Search string
	Ordinal                                                  int
}
type Index struct {
	Version, SHA256, LanguageSHA256, Source string
	Documents                               []Document
	Postings                                map[uint64][]uint32
	RecipeRelations                         map[string][]uint32
	RecipeArchiveSHA1                       string
	RecipeRelationTags                      recipeRelationTagIndex
	recipeRelationError                     error
	PartialPath                             string
	Dependencies                            []string
}
type Mounted struct {
	Input Input
	Index *Index
}
type Hit struct{ Source, ID, Kind, Path, NameEN, NameZH string }
type Timing struct {
	Mode                                                    string   `json:"mode"`
	Archives                                                int      `json:"archives"`
	InputBytes                                              int64    `json:"inputBytes"`
	Documents                                               int      `json:"documents"`
	IndexBytes                                              int64    `json:"indexBytes"`
	LanguagesRead                                           int      `json:"languagesRead"`
	LanguageErrors                                          []string `json:"languageErrors,omitempty"`
	HashMS, ScanBuildMS, IndexWriteMS, IndexLoadMS, TotalMS float64
	HeapBytes                                               uint64         `json:"heapBytes"`
	Queries                                                 []QueryTiming  `json:"queries"`
	LazyRead                                                map[string]any `json:"lazyRead"`
	Within60Seconds                                         bool           `json:"within60Seconds"`
	Scope                                                   string         `json:"scope"`
}
type QueryTiming struct {
	Query, Kind, Source            string
	Hits                           int
	BatchMeanP50MS, BatchMeanP95MS float64
	Measurement                    string
	Examples                       []Hit
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// RunCLI runs the index validation and interactive command-line tool.
func RunCLI() {
	manifest := flag.String("manifest", "", "existing real archive manifest")
	cache := flag.String("cache", "", "disposable demo index cache; never use application data")
	mode := flag.String("mode", "cold", "cold|warm|interactive|workspace-smoke|workspace-resume-smoke")
	output := flag.String("output", "", "optional result JSON")
	flag.Parse()
	var result any
	var err error
	if *mode == "interactive" || *mode == "workspace-smoke" || *mode == "workspace-resume-smoke" {
		result, err = dispatchWorkspaceMode(*mode, *manifest, *cache)
		if *mode == "interactive" && err == nil {
			return
		}
	} else {
		result, err = run(*manifest, *cache, *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	body, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *output != "" {
		if err := os.WriteFile(*output, append(body, '\n'), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	fmt.Println(string(body))
}

func run(manifestFile, cache, mode string) (Timing, error) {
	result := Timing{Mode: mode, Scope: "all assets/data archive entries; ID/path/type/source and conventional en_us/zh_cn names, pinyin/initials; no resource body copy, SQL, PNG rendering, recipe relations or runtime registry semantics; OS cache uncontrolled"}
	if manifestFile == "" || cache == "" || (mode != "cold" && mode != "warm") {
		return result, errors.New("manifest, disposable cache, and cold|warm mode required")
	}
	body, err := os.ReadFile(manifestFile)
	if err != nil {
		return result, err
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return result, err
	}
	if len(manifest.Inputs) == 0 || len(manifest.Missing) != 0 {
		return result, errors.New("complete archive manifest required")
	}
	if manifest.MinecraftJar != "" {
		manifest.Inputs = append(manifest.Inputs, Input{ModID: "minecraft", File: manifest.MinecraftJar})
	}
	if mode == "cold" {
		if err := os.MkdirAll(cache, 0700); err != nil {
			return result, err
		}
	}
	start := time.Now()
	var extraZH map[string]string
	languageSHA := ""
	if manifest.MinecraftLanguage != "" {
		b, err := os.ReadFile(manifest.MinecraftLanguage)
		if err != nil {
			return result, err
		}
		if err := json.Unmarshal(b, &extraZH); err != nil {
			return result, err
		}
		h := sha256.Sum256(b)
		languageSHA = hex.EncodeToString(h[:])
		result.LanguagesRead++
	}
	mounts := make([]Mounted, 0, len(manifest.Inputs))
	pinyinCache := map[string]catalogtext.PinyinForm{}
	for _, input := range manifest.Inputs {
		f, err := os.Open(input.File)
		if err != nil {
			return result, err
		}
		at := time.Now()
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return result, err
		}
		h256, h1 := sha256.New(), sha1.New()
		if _, err := io.Copy(io.MultiWriter(h256, h1), f); err != nil {
			f.Close()
			return result, err
		}
		if input.SHA1 != "" && hex.EncodeToString(h1.Sum(nil)) != input.SHA1 {
			f.Close()
			return result, fmt.Errorf("SHA1 mismatch: %s", input.ModID)
		}
		sum := hex.EncodeToString(h256.Sum(nil))
		result.HashMS += ms(time.Since(at))
		result.InputBytes += info.Size()
		langSum := ""
		if input.ModID == "minecraft" {
			langSum = languageSHA
		}
		identity := sha256.Sum256([]byte(version + "\x00" + sum + "\x00" + langSum))
		indexFile := filepath.Join(cache, hex.EncodeToString(identity[:])+".gob")
		var idx *Index
		if mode == "cold" {
			at = time.Now()
			zr, err := zip.NewReader(f, info.Size())
			if err != nil {
				f.Close()
				return result, err
			}
			zh := map[string]string(nil)
			if input.ModID == "minecraft" {
				zh = extraZH
			}
			idx, err = buildIndex(zr, input.ModID, zh, pinyinCache, &result)
			if err != nil {
				f.Close()
				return result, err
			}
			idx.Version, idx.SHA256, idx.LanguageSHA256 = version, sum, langSum
			result.ScanBuildMS += ms(time.Since(at))
			at = time.Now()
			if err := saveIndex(indexFile, idx); err != nil {
				f.Close()
				return result, err
			}
			result.IndexWriteMS += ms(time.Since(at))
		} else {
			at = time.Now()
			idx, err = loadIndex(indexFile)
			if err != nil {
				f.Close()
				return result, err
			}
			if idx.Version != version || idx.SHA256 != sum || idx.LanguageSHA256 != langSum || idx.Source != input.ModID {
				f.Close()
				return result, errors.New("index identity mismatch")
			}
			result.IndexLoadMS += ms(time.Since(at))
		}
		if err := f.Close(); err != nil {
			return result, err
		}
		stat, err := os.Stat(indexFile)
		if err != nil {
			return result, err
		}
		result.IndexBytes += stat.Size()
		result.Documents += len(idx.Documents)
		mounts = append(mounts, Mounted{input, idx})
		if len(mounts)%25 == 0 {
			fmt.Fprintf(os.Stderr, "%s mounted=%d/%d elapsed=%.3fs\n", mode, len(mounts), len(manifest.Inputs), time.Since(start).Seconds())
		}
	}
	result.Archives = len(mounts)
	result.TotalMS = ms(time.Since(start))
	result.Within60Seconds = result.TotalMS <= 60000
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	result.HeapBytes = memory.HeapAlloc
	queries := []struct{ q, kind, source string }{
		{"minecraft:diamond", "", ""}, {"钻石", "", ""}, {"diamond", "", ""},
		{"zuanshi", "", ""}, {"zs", "", ""}, {"recipe", "recipe", ""}, {"", "", "mekanism"},
	}
	for _, query := range queries {
		var durations []float64
		var hits []Hit
		total := 0
		for i := 0; i < 30; i++ {
			at := time.Now()
			for repeat := 0; repeat < 20; repeat++ {
				hits, total = search(mounts, query.q, query.kind, query.source, 5)
			}
			durations = append(durations, ms(time.Since(at))/20)
		}
		sort.Float64s(durations)
		result.Queries = append(result.Queries, QueryTiming{query.q, query.kind, query.source, total, durations[14], durations[28], "30 batches of 20 queries; percentiles of per-batch means, not individual-request P95", hits})
		if total == 0 {
			return result, fmt.Errorf("real-input search returned no hits: %+v", query)
		}
	}
	// Prove the search result locates a real archive member without a saved body.
	for _, mounted := range mounts {
		if mounted.Input.ModID != "minecraft" {
			continue
		}
		for _, doc := range mounted.Index.Documents {
			if doc.Path != "assets/minecraft/models/item/diamond.json" {
				continue
			}
			at := time.Now()
			body, err := readBody(mounted, doc)
			if err != nil {
				return result, err
			}
			if !json.Valid(body) {
				return result, errors.New("lazy body is not JSON")
			}
			sum := sha256.Sum256(body)
			result.LazyRead = map[string]any{"source": "minecraft", "path": doc.Path, "bytes": len(body), "sha256": hex.EncodeToString(sum[:]), "elapsedMS": ms(time.Since(at)), "jsonValid": true}
		}
	}
	if manifest.MinecraftJar != "" && result.LazyRead == nil {
		return result, errors.New("lazy-read validation target missing")
	}
	return result, nil
}

func buildIndex(zr *zip.Reader, source string, extraZH map[string]string, pinyinCache map[string]catalogtext.PinyinForm, result *Timing) (*Index, error) {
	return buildIndexContext(context.Background(), zr, source, extraZH, pinyinCache, result)
}

func buildIndexContext(ctx context.Context, zr *zip.Reader, source string, extraZH map[string]string, pinyinCache map[string]catalogtext.PinyinForm, result *Timing) (*Index, error) {
	return buildIndexSelection(ctx, zr, source, extraZH, pinyinCache, result, nil)
}

func buildIndexSelection(ctx context.Context, zr *zip.Reader, source string, extraZH map[string]string, pinyinCache map[string]catalogtext.PinyinForm, result *Timing, keep func(string) bool) (*Index, error) {
	idx := &Index{Source: source, Postings: map[uint64][]uint32{}}
	translations := map[string]map[string]string{"en_us": {}, "zh_cn": {}}
	for _, file := range zr.File {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		parts := strings.Split(file.Name, "/")
		if len(parts) != 4 || parts[0] != "assets" || parts[2] != "lang" {
			continue
		}
		locale := strings.TrimSuffix(parts[3], ".json")
		if _, ok := translations[locale]; !ok || !strings.HasSuffix(parts[3], ".json") {
			continue
		}
		b, err := zipBytes(file)
		if err != nil {
			return nil, err
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(b, &values); err != nil {
			result.LanguageErrors = append(result.LanguageErrors, source+":"+file.Name+": "+err.Error())
			continue
		}
		for key, value := range values {
			var text string
			if err := json.Unmarshal(value, &text); err != nil {
				result.LanguageErrors = append(result.LanguageErrors, source+":"+file.Name+":"+key+": unsupported non-string translation")
				continue
			}
			translations[locale][key] = text
		}
		result.LanguagesRead++
	}
	for key, value := range extraZH {
		translations["zh_cn"][key] = value
	}
	for ordinal, file := range zr.File {
		if err := workgate.Checkpoint(ctx); err != nil {
			return nil, err
		}
		if keep != nil && !keep(file.Name) {
			continue
		}
		id, kind, translationKey, ok := identity(file.Name)
		if !ok || file.FileInfo().IsDir() {
			continue
		}
		doc := Document{ID: id, Kind: kind, Path: file.Name, Ordinal: ordinal, NameEN: translations["en_us"][translationKey], NameZH: translations["zh_cn"][translationKey]}
		if strings.HasPrefix(translationKey, "item.") {
			blockKey := "block." + strings.TrimPrefix(translationKey, "item.")
			if doc.NameEN == "" {
				doc.NameEN = translations["en_us"][blockKey]
			}
			if doc.NameZH == "" {
				doc.NameZH = translations["zh_cn"][blockKey]
			}
		}
		if doc.NameZH != "" {
			form, ok := pinyinCache[doc.NameZH]
			if !ok {
				var err error
				form, err = catalogtext.Pinyin(doc.NameZH)
				if err != nil {
					return nil, err
				}
				pinyinCache[doc.NameZH] = form
			}
			doc.Pinyin, doc.Initials = form.Full, form.Initials
		}
		doc.Search = strings.ToLower(strings.Join([]string{id, file.Name, source, kind, doc.NameEN, doc.NameZH, doc.Pinyin, doc.Initials}, "\x00"))
		no := uint32(len(idx.Documents))
		idx.Documents = append(idx.Documents, doc)
		for gram := range grams(doc.Search) {
			idx.Postings[gram] = append(idx.Postings[gram], no)
		}
	}
	return idx, nil
}

func identity(p string) (id, kind, translationKey string, ok bool) {
	if resourcefs.ValidatePath(p) != nil || strings.HasSuffix(p, "/") {
		return
	}
	parts := strings.SplitN(p, "/", 3)
	if len(parts) != 3 || (parts[0] != "assets" && parts[0] != "data") {
		return p, "file", "", true
	}
	ns, rest := parts[1], parts[2]
	if ns == "" || rest == "" || path.Clean(p) != p {
		return
	}
	kind = strings.SplitN(rest, "/", 2)[0]
	resource := rest
	for _, prefix := range []string{"models/item/", "models/block/", "blockstates/", "recipe/", "recipes/", "textures/", "lang/", "tags/", "loot_table/", "loot_tables/", "advancement/", "advancements/", "structure/", "structures/", "worldgen/"} {
		if strings.HasPrefix(rest, prefix) {
			resource = strings.TrimPrefix(rest, prefix)
			kind = strings.TrimSuffix(prefix, "/")
			if prefix == "recipe/" || prefix == "recipes/" {
				kind = "recipe"
			}
			if prefix == "models/item/" {
				translationKey = "item." + ns + "." + strings.ReplaceAll(strings.TrimSuffix(resource, path.Ext(resource)), "/", ".")
			}
			if prefix == "models/block/" || prefix == "blockstates/" {
				translationKey = "block." + ns + "." + strings.ReplaceAll(strings.TrimSuffix(resource, path.Ext(resource)), "/", ".")
			}
			break
		}
	}
	id, ok = ns+":"+strings.TrimSuffix(resource, path.Ext(resource)), true
	return
}

func grams(s string) map[uint64]struct{} {
	runes := []rune(s)
	set := map[uint64]struct{}{}
	for i := 1; i < len(runes); i++ {
		set[uint64(runes[i-1])<<32|uint64(runes[i])] = struct{}{}
	}
	return set
}

func search(mounts []Mounted, text, kind, source string, limit int) ([]Hit, int) {
	text = strings.ToLower(strings.TrimSpace(text))
	queryGrams := grams(text)
	hits := []Hit{}
	total := 0
	for _, mounted := range mounts {
		if source != "" && mounted.Input.ModID != source {
			continue
		}
		idx := mounted.Index
		var candidates []uint32
		indexed := len(queryGrams) != 0
		for gram := range queryGrams {
			posting := idx.Postings[gram]
			if candidates == nil || len(posting) < len(candidates) {
				candidates = posting
			}
			if len(posting) == 0 {
				candidates = []uint32{}
				break
			}
		}
		check := func(no uint32) {
			doc := idx.Documents[no]
			if kind != "" && doc.Kind != kind || !strings.Contains(doc.Search, text) {
				return
			}
			total++
			if len(hits) < limit {
				hits = append(hits, Hit{mounted.Input.ModID, doc.ID, doc.Kind, doc.Path, doc.NameEN, doc.NameZH})
			}
		}
		if indexed {
			for _, no := range candidates {
				check(no)
			}
		} else {
			for no := range idx.Documents {
				check(uint32(no))
			}
		}
	}
	return hits, total
}

func zipBytes(file *zip.File) ([]byte, error) {
	const max = 32 << 20
	if file.UncompressedSize64 > max {
		return nil, errors.New("language/body entry exceeds 32MiB demo budget")
	}
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if len(b) > max {
		return nil, errors.New("entry exceeds demo budget")
	}
	return b, err
}
func saveIndex(file string, idx *Index) error {
	f, err := os.CreateTemp(filepath.Dir(file), "index-*")
	if err != nil {
		return err
	}
	temporary := f.Name()
	defer os.Remove(temporary)
	if err := gob.NewEncoder(f).Encode(idx); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(temporary, file)
}
func loadIndex(file string) (*Index, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var idx Index
	if err := gob.NewDecoder(f).Decode(&idx); err != nil {
		return nil, err
	}
	return &idx, nil
}
func readBody(mounted Mounted, doc Document) ([]byte, error) {
	f, err := os.Open(mounted.Input.File)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	if hex.EncodeToString(h.Sum(nil)) != mounted.Index.SHA256 {
		return nil, errors.New("archive changed after indexing")
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, err
	}
	if doc.Ordinal < 0 || doc.Ordinal >= len(zr.File) || zr.File[doc.Ordinal].Name != doc.Path {
		return nil, errors.New("archive locator mismatch")
	}
	return zipBytes(zr.File[doc.Ordinal])
}
