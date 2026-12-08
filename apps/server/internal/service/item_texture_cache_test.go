package service

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"
)

type sizedTestImage struct{ bounds image.Rectangle }

func (i sizedTestImage) ColorModel() color.Model { return color.NRGBAModel }
func (i sizedTestImage) Bounds() image.Rectangle { return i.bounds }
func (i sizedTestImage) At(int, int) color.Color { return color.NRGBA{} }

func TestDecodedTextureCacheReusesFacesWithoutChangingRenderedBytes(t *testing.T) {
	r := newIconResources()
	var texture bytes.Buffer
	if err := png.Encode(&texture, solidIconTexture(color.NRGBA{R: 180, G: 95, B: 40, A: 255})); err != nil {
		t.Fatal(err)
	}
	r.textures["test:block/shared"] = texture.Bytes()
	m, _ := r.model("minecraft:block/cube_all", map[string]bool{})
	m.Textures["all"] = "test:block/shared"
	for name, face := range m.Elements[0].Faces {
		face.Texture = "#all"
		m.Elements[0].Faces[name] = face
	}
	uncached, reason := renderBlockModel(m, func(ref string) image.Image { return r.texture(ref, m.Textures) })
	if uncached == nil {
		t.Fatalf("uncached render missing: %s", reason)
	}
	cache := newDecodedTextureCache()
	cached, cachedReason := renderBlockModel(m, func(ref string) image.Image { return r.textureWithCache(ref, m.Textures, cache) })
	if cached == nil || cachedReason != reason {
		t.Fatalf("cached render=%v reason=%q; want reason %q", cached, cachedReason, reason)
	}
	var want, got bytes.Buffer
	if err := png.Encode(&want, uncached); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&got, cached); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("cached rendering changed PNG bytes")
	}
	if len(cache.images) != 1 || cache.bytes != 16*16*4 {
		t.Fatalf("cache entries=%d bytes=%d, want one 16x16 RGBA texture", len(cache.images), cache.bytes)
	}
	first, ok := cache.get("test:block/shared")
	if !ok {
		t.Fatal("decoded texture was not retained")
	}
	second := r.textureWithCache("#all", m.Textures, cache)
	if first != second {
		t.Fatal("repeated face texture did not reuse the cached decoded image")
	}

	r.models["test:block/cube"] = json.RawMessage(`{"parent":"block/cube_all","textures":{"all":"test:block/shared"}}`)
	r.models["test:item/shared"] = json.RawMessage(`{"parent":"test:block/cube"}`)
	uncachedIcon, uncachedReason := r.iconWithTextureCache("test:item/shared", nil)
	cachedIcon, cachedIconReason := r.iconWithTextureCache("test:item/shared", newDecodedTextureCache())
	if uncachedIcon == nil || cachedIcon == nil || cachedIconReason != uncachedReason {
		t.Fatalf("cached icon changed outcome: uncached=(%v,%s) cached=(%v,%s)", uncachedIcon, uncachedReason, cachedIcon, cachedIconReason)
	}
	uncachedPayload := encodeItemIcon(uncachedIcon, "test:shared", uncachedReason).Payload
	cachedPayload := encodeItemIcon(cachedIcon, "test:shared", cachedIconReason).Payload
	if !bytes.Equal(cachedPayload, uncachedPayload) {
		t.Fatal("per-icon cached render changed encoded icon bytes")
	}
}

func TestDecodedTextureCacheSkipsEntriesOverCountOrByteBudget(t *testing.T) {
	byCount := newDecodedTextureCache()
	for i := 0; i < decodedTextureCacheEntryBudget+1; i++ {
		img := sizedTestImage{bounds: image.Rect(0, 0, 1, 1)}
		byCount.add(string(rune('a'+i)), img, img)
	}
	if len(byCount.images) != decodedTextureCacheEntryBudget {
		t.Fatalf("entry cache size=%d, want %d", len(byCount.images), decodedTextureCacheEntryBudget)
	}
	if _, ok := byCount.get(string(rune('a' + decodedTextureCacheEntryBudget))); ok {
		t.Fatal("entry beyond count budget was cached")
	}

	byBytes := newDecodedTextureCache()
	over := sizedTestImage{bounds: image.Rect(0, 0, 2049, 2048)}
	byBytes.add("over", over, over)
	if len(byBytes.images) != 0 || byBytes.bytes != 0 {
		t.Fatalf("over-budget image retained: entries=%d bytes=%d", len(byBytes.images), byBytes.bytes)
	}
	// Unknown image types use the conservative eight-byte-per-pixel estimate.
	fits := sizedTestImage{bounds: image.Rect(0, 0, 1024, 2048)}
	after := sizedTestImage{bounds: image.Rect(0, 0, 1, 1)}
	byBytes.add("fits", fits, fits)
	byBytes.add("after-budget", after, after)
	if len(byBytes.images) != 1 || byBytes.bytes != decodedTextureCacheByteBudget {
		t.Fatalf("byte cache state entries=%d bytes=%d", len(byBytes.images), byBytes.bytes)
	}
	if _, ok := byBytes.get("after-budget"); ok {
		t.Fatal("entry beyond byte budget was cached")
	}

	stripCache := newDecodedTextureCache()
	frame := sizedTestImage{bounds: image.Rect(0, 0, 16, 16)}
	backingStrip := sizedTestImage{bounds: image.Rect(0, 0, 2049, 2048)}
	stripCache.add("animated-frame", frame, backingStrip)
	if len(stripCache.images) != 0 || stripCache.bytes != 0 {
		t.Fatal("cache budget counted only the visible frame and retained an oversized backing strip")
	}
}

func TestDecodedTextureCacheAccountsFor16BitBackingStride(t *testing.T) {
	// This backing type is also produced when decoding 16-bit RGBA PNG data.
	// Its Pix uses eight bytes per pixel, so charging four would incorrectly
	// retain this 18 MB image under the 16 MiB cache budget.
	backing := image.NewNRGBA64(image.Rect(0, 0, 1500, 1500))
	if got, want := len(backing.Pix), backing.Stride*backing.Bounds().Dy(); got != want {
		t.Fatalf("decoded backing length=%d, want stride-inclusive %d", got, want)
	}
	if len(backing.Pix) <= int(decodedTextureCacheByteBudget) {
		t.Fatalf("test backing is only %d bytes; expected to exceed %d", len(backing.Pix), decodedTextureCacheByteBudget)
	}

	cache := newDecodedTextureCache()
	cache.add("test:block/rgba64", backing, backing)
	if len(cache.images) != 0 || cache.bytes != 0 {
		t.Fatalf("16-bit over-budget backing retained: entries=%d bytes=%d", len(cache.images), cache.bytes)
	}
}
