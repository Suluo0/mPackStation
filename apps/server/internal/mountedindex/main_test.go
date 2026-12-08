package mountedindex

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/catalogtext"
)

func fixtureArchive(t *testing.T, file string, changed bool) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	entries := []struct{ path, body string }{
		{"assets/demo/lang/en_us.json", `{"item.demo.diamond":"Diamond","block.demo.diamond_block":"Diamond Block","odd":["non-string"]}`},
		{"assets/demo/lang/zh_cn.json", `{"item.demo.diamond":"钻石","block.demo.diamond_block":"钻石块"}`},
		{"assets/demo/models/item/diamond.json", `{"parent":"minecraft:item/generated"}`},
		{"assets/demo/models/item/diamond_block.json", `{"parent":"demo:block/diamond_block"}`},
		// This body is intentionally not valid JSON. Resource search must only
		// index its locator; it must not read/parse bodies as a hidden cost.
		{"data/demo/recipe/diamond.json", "unparsed-body"},
		{"assets/demo/textures/item/diamond.png", "not-decoded-png"},
	}
	if changed {
		entries[2].body = `{"changed":true}`
	}
	for _, entry := range entries {
		dst, err := w.Create(entry.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dst.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func fixtureIndex(t *testing.T, file string) (*Index, Timing) {
	t.Helper()
	zr, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var result Timing
	idx, err := buildIndex(&zr.Reader, "demo", nil, map[string]catalogtext.PinyinForm{}, &result)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	idx.Version, idx.SHA256 = version, hex.EncodeToString(sum[:])
	return idx, result
}

func TestMountedSearchRestoresAndMatchesIndependentScan(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "demo.jar")
	fixtureArchive(t, file, false)
	idx, result := fixtureIndex(t, file)
	if len(result.LanguageErrors) != 1 || result.LanguagesRead != 2 {
		t.Fatalf("language diagnostics: %+v", result)
	}
	if len(idx.Documents) != 6 {
		t.Fatalf("lost resource locators: %d", len(idx.Documents))
	}
	cache := filepath.Join(dir, "index.gob")
	if err := saveIndex(cache, idx); err != nil {
		t.Fatal(err)
	}
	restored, err := loadIndex(cache)
	if err != nil {
		t.Fatal(err)
	}
	mounts := []Mounted{{Input{ModID: "demo", File: file}, restored}}
	for _, query := range []struct{ text, kind, source string }{
		{"钻石", "", ""}, {"zuanshi", "", ""}, {"zs", "", ""}, {"diamond", "", ""},
		{"demo:diamond", "recipe", "demo"}, {"钻", "", ""}, {"not_present", "", ""},
		{"", "", "missing-source"}, {"", "recipe", ""},
	} {
		hits, total := search(mounts, query.text, query.kind, query.source, 100)
		want := map[string]bool{}
		for _, doc := range idx.Documents {
			// Independent correctness oracle: no gram postings or cached Search.
			fields := []string{doc.ID, doc.Path, "demo", doc.Kind, doc.NameEN, doc.NameZH, doc.Pinyin, doc.Initials}
			matches := false
			for _, field := range fields {
				if strings.Contains(strings.ToLower(field), query.text) {
					matches = true
				}
			}
			if matches && (query.kind == "" || query.kind == doc.Kind) && (query.source == "" || query.source == "demo") {
				want[doc.Path] = true
			}
		}
		if total != len(want) || len(hits) != len(want) {
			t.Fatalf("query %+v: got %d/%d want %d", query, total, len(hits), len(want))
		}
		for _, hit := range hits {
			if !want[hit.Path] {
				t.Fatalf("false match: %+v", hit)
			}
		}
	}
	_, chinese := search(mounts, "钻石", "models/item", "demo", 100)
	if chinese != 2 {
		t.Fatalf("valid language strings or block-name fallback lost: %d", chinese)
	}
	_, pinyin := search(mounts, "zuanshi", "", "", 100)
	if pinyin != 2 {
		t.Fatalf("pinyin unavailable: %d", pinyin)
	}
}

func TestLazyBodyUsesArchiveAndRejectsChangedInput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "demo.jar")
	fixtureArchive(t, file, false)
	idx, _ := fixtureIndex(t, file)
	mounted := Mounted{Input{ModID: "demo", File: file}, idx}
	var doc Document
	for _, candidate := range idx.Documents {
		if candidate.Kind == "recipe" {
			doc = candidate
		}
	}
	body, err := readBody(mounted, doc)
	if err != nil || string(body) != "unparsed-body" {
		t.Fatalf("lazy archive read: %q, %v", body, err)
	}
	fixtureArchive(t, file, true)
	if _, err := readBody(mounted, doc); err == nil || !strings.Contains(err.Error(), "archive changed") {
		t.Fatalf("stale index read accepted: %v", err)
	}
}

func TestLocatorRejectsUnsafeArchivePaths(t *testing.T) {
	for _, p := range []string{"assets/demo/../secret.json", "assets/demo/models/../../secret.json", `assets\demo\secret.json`, "/assets/demo/a.json"} {
		if _, _, _, ok := identity(p); ok {
			t.Fatal("unsafe locator accepted:", p)
		}
	}
}

// Opt-in validation of the actual persisted artifacts against a full scan.
// It does not write caches or use the gram postings to compute expected hits.
func TestRealMountedSearchAgainstFullScan(t *testing.T) {
	manifestFile, cache := os.Getenv("MPACK_REAL_PARSE_INPUTS"), os.Getenv("MPACK_INDEX_DEMO_CACHE_PATH")
	if manifestFile == "" || cache == "" {
		t.Skip("opt-in: real manifest and existing demo cache required")
	}
	body, err := os.ReadFile(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Inputs = append(manifest.Inputs, Input{ModID: "minecraft", File: manifest.MinecraftJar})
	language, err := os.ReadFile(manifest.MinecraftLanguage)
	if err != nil {
		t.Fatal(err)
	}
	languageSum := sha256.Sum256(language)
	var mounts []Mounted
	for _, input := range manifest.Inputs {
		f, err := os.Open(input.File)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		langSum := ""
		if input.ModID == "minecraft" {
			langSum = hex.EncodeToString(languageSum[:])
		}
		key := sha256.Sum256([]byte(version + "\x00" + hex.EncodeToString(h.Sum(nil)) + "\x00" + langSum))
		idx, err := loadIndex(filepath.Join(cache, hex.EncodeToString(key[:])+".gob"))
		if err != nil {
			t.Fatal(err)
		}
		if idx.Source != input.ModID {
			t.Fatal("cross-source artifact:", idx.Source, input.ModID)
		}
		mounts = append(mounts, Mounted{input, idx})
	}
	count := 0
	for _, mounted := range mounts {
		count += len(mounted.Index.Documents)
	}
	t.Logf("real persisted artifacts: archives=%d resource_locators=%d", len(mounts), count)
	for _, query := range []struct{ text, kind, source string }{
		{"minecraft:diamond", "", ""}, {"钻石", "", ""}, {"diamond", "", ""},
		{"zuanshi", "", ""}, {"zs", "", ""}, {"recipe", "recipe", ""}, {"", "", "mekanism"},
		{"不存在的资源_392829", "", ""}, {"diamond", "recipe", "minecraft"},
	} {
		want := 0
		for _, mounted := range mounts {
			if query.source != "" && mounted.Input.ModID != query.source {
				continue
			}
			for _, doc := range mounted.Index.Documents {
				if query.kind != "" && doc.Kind != query.kind {
					continue
				}
				for _, field := range []string{doc.ID, doc.Path, mounted.Input.ModID, doc.Kind, doc.NameEN, doc.NameZH, doc.Pinyin, doc.Initials} {
					if strings.Contains(strings.ToLower(field), query.text) {
						want++
						break
					}
				}
			}
		}
		_, got := search(mounts, query.text, query.kind, query.source, 5)
		if got != want {
			t.Fatalf("real query %+v: indexed=%d full_scan=%d", query, got, want)
		}
		t.Logf("query=%q kind=%q source=%q indexed=%d independent_full_scan=%d", query.text, query.kind, query.source, got, want)
	}
}
