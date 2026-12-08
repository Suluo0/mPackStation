package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/provider"
)

func descriptionJar(t *testing.T, path, body string) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	f, err := zw.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestModDescriptionDeclaredLoaderMetadata(t *testing.T) {
	cases := []struct{ name, path, loader, body, description string }{
		{"fabric", "fabric.mod.json", "fabric", `{"id":"testmod","version":"1.0.0","description":"Tools for your world."}`, "Tools for your world."},
		{"quilt", "quilt.mod.json", "quilt", `{"quilt_loader":{"id":"testmod","version":"1.0.0","metadata":{"description":"Quilt 中文简介。"}}}`, "Quilt 中文简介。"},
		{"neoforge literal", "META-INF/neoforge.mods.toml", "neoforge", "[[mods]]\nmodId=\"testmod\"\nversion=\"1.0.0\"\ndescription='''\nMachines for your world.\n[Tools] and armor.'''\n[[dependencies.testmod]]\nmodId=\"other\"\ndescription='wrong'", "Machines for your world. [Tools] and armor."},
		{"forge basic", "META-INF/mods.toml", "forge", "[[mods]]\nmodId='testmod'\nversion='1.0.0'\ndescription=\"中文 \\u4E16\\u754C \\U0001F600\"", "中文 世界 😀"},
		{"multiline basic", "META-INF/mods.toml", "forge", "[[mods]]\nmodId=\"testmod\"\nversion=\"1.0.0\"\ndescription=\"\"\"\nTools with \"quotes\" \\\n  and armor.\"\"\"", "Tools with \"quotes\" and armor."},
		{"no description", "fabric.mod.json", "fabric", `{"id":"testmod","version":"1.0.0"}`, ""},
		{"dependency description", "META-INF/mods.toml", "forge", "[[mods]]\nmodId=\"testmod\"\nversion=\"1.0.0\"\n[[dependencies.testmod]]\nmodId=\"dep\"\ndescription='wrong'", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := descriptionJar(t, tc.path, tc.body)
			zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			got, err := archiveMetadataDescription(context.Background(), zr, "testmod")
			if err != nil || got != tc.description {
				t.Fatalf("description=%q error=%v", got, err)
			}
			extracted, err := ExtractModContent(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]string
			if err = json.Unmarshal(extracted.Metadata.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if extracted.ModID != "testmod" || payload["description"] != tc.description {
				t.Fatalf("persisted metadata %s; identity %s", extracted.Metadata.Payload, extracted.ModID)
			}
			got, err = archiveMetadataDescription(context.Background(), zr, "different")
			if err != nil || got != "" {
				t.Fatalf("foreign identity description=%q error=%v", got, err)
			}
		})
	}
	if got := briefArchiveDescription(strings.Repeat("字", 400)); len([]rune(got)) != 301 {
		t.Fatalf("unbounded summary length %d", len([]rune(got)))
	}
}

func TestModDescriptionOfflineCacheAndCustomPriority(t *testing.T) {
	jar := descriptionJar(t, "fabric.mod.json", `{"id":"testmod","version":"1.0.0","description":"Local archive summary."}`)
	a, packID, _ := modContentFixtureWithJar(t, jar)
	ctx := context.Background()
	sha1, sha256, _ := measuredArchive(jar)
	local, err := a.AddLocalPackMod(ctx, packID, LocalModInput{DisplayName: "Local", FileName: "local.jar", SHA1: sha1, SHA256: sha256, Size: int64(len(jar))}, "local-description")
	if err != nil {
		t.Fatal(err)
	}
	modID := local.ID
	m, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		t.Fatal(err)
	}
	instance := t.TempDir()
	if err = os.Mkdir(filepath.Join(instance, "mods"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(instance, "mods", m.FileName)
	if err = os.WriteFile(file, jar, 0644); err != nil {
		t.Fatal(err)
	}
	if err = a.repo.SetPackInstanceDir(ctx, packID, instance); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry())
	// Works with no parse run and no platform: old metadata rows need no repair.
	for i := 0; i < 2; i++ {
		got, err := a.GetModDescription(ctx, packID, modID)
		if err != nil || got.Source != "archive" || got.Description == nil || *got.Description != "Local archive summary." {
			t.Fatalf("read: %+v %v", got, err)
		}
	}
	if len(a.modDescriptions.entries) != 1 {
		t.Fatalf("cache entries=%d", len(a.modDescriptions.entries))
	}
	if _, err = a.GetModDescription(ctx, "other-pack", modID); !IsNotFound(err) {
		t.Fatalf("cross-pack %v", err)
	}
	if err = os.WriteFile(file, []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = a.GetModDescription(ctx, packID, modID); err == nil {
		t.Fatal("changed file accepted from stale cache")
	}
	m.Description = "User-owned summary"
	if err = a.repo.UpdatePackMod(ctx, m); err != nil {
		t.Fatal(err)
	}
	got, err := a.GetModDescription(ctx, packID, modID)
	if err != nil || got.Source != "custom" || *got.Description != m.Description {
		t.Fatalf("custom priority: %+v %v", got, err)
	}
	m.Description = ""
	if err = a.repo.UpdatePackMod(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, jar, 0644); err != nil {
		t.Fatal(err)
	}
	wrong, err := a.AddLocalPackMod(ctx, packID, LocalModInput{DisplayName: "Wrong", FileName: m.FileName, SHA1: strings.Repeat("a", 40), Size: int64(len(jar))}, "wrong-description")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.GetModDescription(ctx, packID, wrong.ID); err == nil {
		t.Fatal("wrong selected version accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = a.GetModDescription(cancelled, packID, modID); err == nil {
		t.Fatal("cancelled read accepted")
	}
	// Even a same-size edit invalidates the cache when the modification time changes.
	copyJar := append([]byte(nil), jar...)
	copyJar[0] ^= 1
	if err = os.WriteFile(file, copyJar, 0644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Second)
	if err = os.Chtimes(file, future, future); err != nil {
		t.Fatal(err)
	}
	if _, err = a.GetModDescription(ctx, packID, modID); err == nil {
		t.Fatal("same-size edit accepted")
	}
}

func TestModDescriptionRejectsUnreadableAndOversizedMetadata(t *testing.T) {
	for _, body := range []string{`{broken}`, `{"id":"testmod","description":"` + strings.Repeat("x", modDescriptionMetadataLimit) + `"}`} {
		jar := descriptionJar(t, "fabric.mod.json", body)
		zr, err := zip.NewReader(bytes.NewReader(jar), int64(len(jar)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = archiveMetadataDescription(context.Background(), zr, "testmod"); err == nil {
			t.Fatal("invalid metadata accepted")
		}
	}
	for _, value := range []string{`"unterminated`, `"bad\q"`, `"bad\uD800"`} {
		if got := readTomlDescription(value); got != "" {
			t.Fatalf("invalid TOML returned %q", got)
		}
	}
}
