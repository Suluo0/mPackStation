package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func libraryTestJar(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, raw := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func libraryWrapper(t *testing.T, jars map[string][]byte, declared []string) []byte {
	t.Helper()
	entries := []map[string]string{}
	for _, p := range declared {
		entries = append(entries, map[string]string{"path": p})
	}
	index, err := json.Marshal(map[string]any{"jars": entries})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\r\nFMLModType: LIBRARY\r\n\r\n"), "META-INF/jarjar/metadata.json": index}
	for p, raw := range jars {
		files[p] = raw
	}
	return libraryTestJar(t, files)
}

func TestExtractDeclaredLibraryUsesEmbeddedDescriptor(t *testing.T) {
	const p = "META-INF/jarjar/renamed.jar"
	const dep = "META-INF/jarjar/dependency.jar"
	nested := libraryTestJar(t, map[string][]byte{"META-INF/neoforge.mods.toml": []byte("[[mods]]\nmodId=\"kotlinforforge\"\nversion=\"5.12.0\"\n")})
	dependency := libraryTestJar(t, map[string][]byte{"library.class": []byte("not game content")})
	raw := libraryWrapper(t, map[string][]byte{p: nested, dep: dependency}, []string{dep, p})
	out, err := ExtractModContent(bytes.NewReader(raw))
	if err != nil || out.ModID != "kotlinforforge" || out.Version != "5.12.0" || out.Loader != "neoforge" || out.Metadata.Path != p+"!META-INF/neoforge.mods.toml" || out.Stats.ParsedCount != 1 {
		t.Fatalf("identity must come from descriptor with nested provenance: out=%+v err=%v", out, err)
	}
}

func TestExtractDeclaredLibraryRejectsUnsafeAndAmbiguousInputs(t *testing.T) {
	const p = "META-INF/jarjar/mod.jar"
	inner := libraryTestJar(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"testmod","version":"1.0"}`)})
	content := buildMinimalJar(t)
	for _, tc := range []struct {
		name  string
		jars  map[string][]byte
		paths []string
	}{
		{"unsafe path", map[string][]byte{"../mod.jar": inner}, []string{"../mod.jar"}},
		{"missing declared file", map[string][]byte{}, []string{p}},
		{"duplicate declaration", map[string][]byte{p: inner}, []string{p, p}},
		{"multiple game mods", map[string][]byte{p: inner, "META-INF/jarjar/other.jar": inner}, []string{p, "META-INF/jarjar/other.jar"}},
		{"invalid nested zip", map[string][]byte{p: []byte("invalid")}, []string{p}},
		{"unresolved embedded game content", map[string][]byte{p: content}, []string{p}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := ExtractModContent(bytes.NewReader(libraryWrapper(t, tc.jars, tc.paths)))
			if err == nil || out != nil {
				t.Fatalf("unsafe/ambiguous parse succeeded: out=%v err=%v", out, err)
			}
		})
	}
}

func TestExtractDeclaredLibraryDoesNotInventOrRecurseIdentity(t *testing.T) {
	const p = "META-INF/jarjar/mod.jar"
	inner := libraryTestJar(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"testmod","version":"1.0"}`)})
	deep := libraryWrapper(t, map[string][]byte{p: inner}, []string{p})
	for _, raw := range [][]byte{
		libraryWrapper(t, map[string][]byte{p: deep}, []string{p}),
		libraryWrapper(t, map[string][]byte{p: inner}, []string{"META-INF/jarjar/missing.jar"}),
	} {
		out, err := ExtractModContent(bytes.NewReader(raw))
		if err == nil && out.ModID != "" {
			t.Fatalf("invented identity from unlisted/deep archive: %+v", out)
		}
	}
}

func TestExtractMetadataKeepsIdentityAndDescriptorTogether(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	addZipFile(t, z, "META-INF/neoforge.mods.toml", "[[mods]]\nmodId=\"demo\"\nversion=\"1\"\n")
	addZipFile(t, z, "META-INF/mods.toml", "[[mods]]\nmodId=\"demo\"\nversion=\"1\"\n")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := ExtractModContent(bytes.NewReader(buf.Bytes()))
	var meta map[string]string
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Metadata.Payload, &meta); err != nil {
		t.Fatal(err)
	}
	if out.Loader != "neoforge" || meta["loader"] != out.Loader || out.Metadata.Path != "META-INF/neoforge.mods.toml" {
		t.Fatalf("descriptor drifted from selected identity: %+v", out)
	}
}

func TestExtractDeclaredLibraryDoesNotDiscardWrapperContent(t *testing.T) {
	const p = "META-INF/jarjar/mod.jar"
	inner := libraryTestJar(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"testmod","version":"1"}`)})
	raw := libraryTestJar(t, map[string][]byte{
		"META-INF/MANIFEST.MF":          []byte("Manifest-Version: 1.0\r\nFMLModType: LIBRARY\r\n\r\n"),
		"META-INF/jarjar/metadata.json": []byte(`{"jars":[{"path":"META-INF/jarjar/mod.jar"}]}`),
		p:                               inner,
		"data/demo/recipe/outer.json":   []byte(`{"type":"demo:dynamic"}`),
	})
	if out, err := ExtractModContent(bytes.NewReader(raw)); err == nil || out != nil {
		t.Fatalf("discarded wrapper content: %+v %v", out, err)
	}
}

func TestParseDeclaredLibraryKeepsSelectedIdentityCheck(t *testing.T) {
	for _, id := range []string{"testmod", "differentmod"} {
		t.Run(id, func(t *testing.T) {
			a, packID, modID := modContentFixture(t)
			ctx := context.Background()
			inner := libraryTestJar(t, map[string][]byte{"META-INF/neoforge.mods.toml": []byte("[[mods]]\nmodId=\"" + id + "\"\nversion=\"5.12.0\"\n")})
			const p = "META-INF/jarjar/renamed.jar"
			raw := libraryWrapper(t, map[string][]byte{p: inner}, []string{p})
			mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
			if err != nil {
				t.Fatal(err)
			}
			mod.SHA1, _, _ = measuredArchive(raw)
			if err := a.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: mod.SHA1, FilePath: "test:library", SizeBytes: int64(len(raw)), ModIDs: []string{id}, Loaders: []string{"neoforge"}}); err != nil {
				t.Fatal(err)
			}
			if err := a.repo.UpdatePackMod(ctx, mod); err != nil {
				t.Fatal(err)
			}
			a.SetProviderRegistry(provider.NewRegistry(&fakeProvider{jar: raw}))
			result, err := a.ParseModContentSync(ctx, packID, modID)
			if id == "differentmod" {
				var taskErr *task.TaskError
				if !errors.As(err, &taskErr) || taskErr.Code != "mod_identity_mismatch" {
					t.Fatalf("identity mismatch accepted: %v", err)
				}
				return
			}
			if err != nil || result.ParsedCount != 1 {
				t.Fatalf("library metadata was not persisted: result=%v err=%v", result, err)
			}
			items, _, total, run, err := a.ListModContent(ctx, packID, modID, "metadata", 100, "")
			if err != nil || total != 1 || run.Status != "succeeded" || !strings.HasPrefix(items[0].Path, p+"!") {
				t.Fatalf("lost provenance: items=%v run=%v err=%v", items, run, err)
			}
		})
	}
}
