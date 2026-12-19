package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"image/color"
	"image/png"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/catalogrecipe"
)

// Compare the selected archives, the assembled catalog and the actual pinned
// read path. This is an offline check, never a RecipeManager observation.
func verifyKindlingSamples(t *testing.T, ctx context.Context, a *API, pack string, c ItemCatalog, files map[string]string) {
	t.Helper()
	read := func(source, path string) []byte {
		t.Helper()
		jar, err := zip.OpenReader(files[source])
		if err != nil {
			t.Fatal(source, err)
		}
		defer jar.Close()
		data, err := fs.ReadFile(jar, path)
		if err != nil {
			t.Fatal(source, path, err)
		}
		return data
	}
	recipes := make(map[string]CatalogRecipeView)
	for _, r := range c.Recipes {
		recipes[r.ID] = r
	}
	for _, sample := range []struct{ id, status, runtimeStatus string }{
		{"mekanism:steel_casing", "parsed", "static"},
		{"ae2:special/facade", "unsupported", "dynamic"},
		{"modern_industrialization:compat/ae2/craft/me_wire_direct", "partial", "pending"},
	} {
		id := sample.id
		source, name, _ := strings.Cut(id, ":")
		original := read(source, "data/"+source+"/recipe/"+name+".json")
		r, ok := recipes[id]
		ref, err := a.repo.ResolveCatalogResourceRef(ctx, pack, "", "recipe", "recipe", id)
		if err != nil {
			t.Errorf("%s key: %v", id, err)
			continue
		}
		detail, err := a.repo.ReadCatalogResourceDetail(ctx, pack, ref.Generation, ref.KeyID, "zh_cn")
		if err != nil {
			t.Errorf("%s detail: %v", id, err)
			continue
		}
		if sample.runtimeStatus == "pending" {
			// A readable layout does not establish that the loader condition
			// holds. The published key must survive without a selected recipe.
			raw, err := catalogrecipe.Parse(original)
			if err != nil || raw.Status != sample.status || !bytes.Contains(original, []byte(`"modern_industrialization:ae_compat_loaded"`)) ||
				!slices.ContainsFunc(raw.References, func(r catalogrecipe.Reference) bool {
					return r.Role == "output" && r.ID == "modern_industrialization:me_wire" && r.Count == 16
				}) {
				t.Errorf("conditional source %s: %v %+v", id, err, raw)
			}
			if ok || detail.Resource.Availability != "pending" || detail.Resource.DefinitionID != "" || detail.DefinitionState != nil ||
				detail.Recipe != nil || len(detail.Resource.Relations) != 0 {
				t.Errorf("condition projected as a winner or lost: %s selected=%t detail=%+v", id, ok, detail)
			}
			t.Logf("sample=%s sha256=%x raw_status=%s raw_refs=%d selected=%t availability=%s", id, sha256.Sum256(original), raw.Status, len(raw.References), ok, detail.Resource.Availability)
			continue
		}
		if !ok {
			t.Errorf("missing %s", id)
			continue
		}
		body, bodyErr := a.GetCatalogDefinition(ctx, pack, ref.Generation, ref.KeyID)
		if bodyErr != nil || !bytes.Equal(original, []byte(body.RawText)) {
			t.Errorf("raw byte mismatch %s %v", id, bodyErr)
		}
		r.Payload = json.RawMessage(body.RawText)
		var expected, actual any
		if json.Unmarshal(original, &expected) != nil || json.Unmarshal(r.Payload, &actual) != nil || !reflect.DeepEqual(expected, actual) {
			t.Errorf("wrong selected definition for %s", id)
		}
		if r.Status != sample.status || (id == "ae2:special/facade" && len(r.Refs) != 0) || (id == "mekanism:steel_casing" && (len(r.Refs) != 10 || len(detail.Resource.Relations) != 10)) {
			t.Errorf("unexpected static interpretation %s: %s %d", id, r.Status, len(r.Refs))
		}
		if detail.Recipe == nil || detail.Recipe.ParseStatus != r.Status || detail.DefinitionState == nil || detail.DefinitionState.RuntimeStatus != sample.runtimeStatus {
			t.Errorf("%s detail: %+v %+v", id, detail.Recipe, detail.DefinitionState)
			continue
		}
		t.Logf("sample=%s sha256=%x status=%s refs=%d selected=%+v availability=%s", id, sha256.Sum256(original), r.Status, len(r.Refs), detail.DefinitionState, detail.Resource.Availability)
	}
	tagFound := false
	for _, tag := range c.Tags {
		if tag.ID != "c:ingots/osmium" || tag.Registry != "item" {
			continue
		}
		tagFound = true
		names := slices.Clone(tag.Members)
		slices.Sort(names)
		for _, member := range names {
			if !slices.ContainsFunc(c.Items, func(it CatalogItemView) bool { return it.ID == member && slices.Contains(it.Tags, tag.ID) }) {
				t.Errorf("missing reverse tag on %s", member)
			}
		}
		t.Logf("tag=%s status=%s members=%v", tag.ID, tag.Status, names)
		if !slices.Equal(names, []string{"mekanism:ingot_osmium", "nuclearcraft:osmium_ingot"}) {
			t.Errorf("unexpected effective osmium members %v", names)
		}
	}
	if !tagFound {
		t.Error("missing osmium tag")
	}
	for _, text := range []string{"steel_casing", "钢质机壳", "minecraft:clock", "钟"} {
		page, err := a.repo.QueryCatalogResources(ctx, pack, resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Text: text, Limit: 100, WithTotal: true})
		if err != nil || page.Total == nil || len(page.Resources) == 0 {
			t.Errorf("missing full-text query %q: %v", text, err)
			continue
		}
		if text == "钢质机壳" && (page.Resources[0].ID != "mekanism:steel_casing" || page.Resources[0].Name != text) {
			t.Error("Chinese exact match missing")
		}
		t.Logf("query=%q total=%d first=%s", text, *page.Total, page.Resources[0].ID)
	}
	icon, err := a.GetCatalogIcon(ctx, pack, "minecraft:clock")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := png.Decode(bytes.NewReader(icon.Data))
	if err != nil {
		t.Fatal(err)
	}
	width, height := preview.Bounds().Dx(), preview.Bounds().Dy()
	if width != 32 || height != 32 {
		t.Fatalf("unexpected preview %dx%d", width, height)
	}
	for _, frame := range []string{"00", "32"} {
		raw := read("minecraft", "assets/minecraft/textures/item/clock_"+frame+".png")
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		diff := 0
		for y := range height {
			for x := range width {
				want := img.At(x*img.Bounds().Dx()/width, y*img.Bounds().Dy()/height)
				if color.RGBAModel.Convert(want) != color.RGBAModel.Convert(preview.At(x, y)) {
					diff++
				}
			}
		}
		t.Logf("clock preview=%dx%d icon_sha256=%x frame=%s frame_sha256=%x differing_pixels=%d", width, height, sha256.Sum256(icon.Data), frame, sha256.Sum256(raw), diff)
		if (frame == "00") != (diff == 0) {
			t.Errorf("unexpected clock preview for frame %s: %d pixels differ", frame, diff)
		}
	}
}
