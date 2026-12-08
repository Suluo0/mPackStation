package service

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/store"
)

const iconBytesData = "a-real-png-would-be-longer"

func TestLegacyIconWithRecordedManagedLocationReadsWithoutMutatingMetadata(t *testing.T) {
	a, pack := newIconBytesAPI(t)
	ctx := context.Background()
	catalog := iconBytesCatalog([]byte(iconBytesData))
	if _, err := a.recordIconBlobs(&catalog); err != nil {
		t.Fatal(err)
	}
	// Recreate the legacy object shape: verified location, missing auxiliary SHA-1.
	catalog.Icons[0].SHA1 = ""
	generation := publishIconGeneration(t, a, pack, "legacy-managed-location", catalog)
	key := iconKeyID(pack, "demo:door")
	before, err := a.repo.ReadCatalogIconFile(ctx, pack, generation, key)
	if err != nil || before.SHA1 != "" || before.Location == "" {
		t.Fatal(before, err)
	}
	read, err := a.ReadCatalogIconBytes(ctx, pack, generation, key)
	if err != nil || string(read.Data) != iconBytesData || read.Generation != generation {
		t.Fatal(read, err)
	}
	after, err := a.repo.ReadCatalogIconFile(ctx, pack, generation, key)
	if err != nil || after.SHA1 != "" {
		t.Fatal("read mutated metadata", after, err)
	}
	// A correct SHA-256 cannot authorize bytes under a different SHA-1 address.
	path := filepath.Join(a.dataDir, filepath.FromSlash(catalog.Icons[0].Location))
	if err = os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	var domain *DomainError
	if _, err = a.ReadCatalogIconBytes(ctx, pack, generation, key); !errors.As(err, &domain) || domain.Code != "icon_blob_corrupt" {
		t.Fatal(err)
	}
}

func newIconBytesAPI(t *testing.T) (*API, string) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "icon-bytes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := New(db)
	pack, err := a.CreatePack(context.Background(), CreatePackInput{Name: "Icons", MCVersion: "1.21.1", Loader: "neoforge", LoaderVersion: "21.1"}, "create")
	if err != nil {
		t.Fatal(err)
	}
	return a, pack.ID
}

// iconBytesCatalog builds one key whose icon was rendered, one whose render failed and
// one the renderer never attempted, matching what the build hands the publisher.
func iconBytesCatalog(data []byte) store.Catalog {
	return store.Catalog{
		BuiltAt: 1,
		Items: []store.CatalogItem{
			{ID: "demo:door", Evidence: "model", IconStatus: "ready", Names: []store.CatalogName{{Locale: "zh_cn", Name: "竹门"}}},
			{ID: "demo:planks", Evidence: "model", IconStatus: "missing", IconReason: "missing_texture", Names: []store.CatalogName{{Locale: "zh_cn", Name: "木板"}}},
			{ID: "demo:nomodel", Evidence: "reference", IconStatus: "pending", Names: []store.CatalogName{{Locale: "zh_cn", Name: "无模型"}}},
		},
		Icons: []store.CatalogIcon{{ItemID: "demo:door", Mime: "image/png", Source: "generated", Data: data, Width: 32, Height: 32}},
	}
}

// publishIconGeneration mirrors the store-side publish sequence: the compatibility
// catalog first, then the immutable generation the read ports serve from.
func publishIconGeneration(t *testing.T, a *API, packID, request string, catalog store.Catalog) string {
	t.Helper()
	ctx := context.Background()
	state, err := a.repo.ReadCatalogState(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	if err = a.repo.ReplaceCatalog(ctx, packID, catalog, request); err != nil {
		t.Fatal(err)
	}
	revision, err := a.repo.GetPackConfigRevision(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.repo.PublishCatalogGeneration(ctx, packID, revision, catalog, "test-resolver", request); err != nil {
		t.Fatal(err)
	}
	published, err := a.ResolveCatalogNames(ctx, packID, []string{"demo:door"}, "item_model", "item", "zh_cn", "")
	if err != nil {
		t.Fatal(err)
	}
	if published.Generation == "" {
		t.Fatal("the published generation must be reportable")
	}
	return published.Generation
}

func iconKeyID(packID, id string) string {
	return store.NewScopedID("key", packID, "item_model\x00item\x00"+id)
}

// iconBytesError reads one icon's bytes and returns only the outcome, so the refusal
// tests can assert on the code without a throwaway value at every call.
func iconBytesError(a *API, packID, generation, keyID string) error {
	_, err := a.ReadCatalogIconBytes(context.Background(), packID, generation, keyID)
	return err
}

func TestRecordIconBlobsAddressesTheBytesItWrites(t *testing.T) {
	a, _ := newIconBytesAPI(t)
	data := []byte(iconBytesData)
	catalog := iconBytesCatalog(data)
	catalog.Icons = append(catalog.Icons, store.CatalogIcon{ItemID: "demo:planks", Mime: "image/png", Source: "generated", Data: data, Width: 32, Height: 32})
	catalog.Icons = append(catalog.Icons, store.CatalogIcon{ItemID: "demo:nomodel", Mime: "image/png", Source: "generated", Data: nil, Width: 32, Height: 32})

	warnings, err := a.recordIconBlobs(&catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("addressing two copies of the same bytes must not warn: %v", warnings)
	}
	sha1Hex := hex.EncodeToString(func() []byte { s := sha1.Sum(data); return s[:] }())
	want := "blobs/" + sha1Hex[:2] + "/" + sha1Hex
	for _, icon := range catalog.Icons {
		if icon.ItemID == "demo:nomodel" {
			if icon.SHA1 != "" || icon.Location != "" {
				t.Fatalf("no bytes must leave no address %#v", icon)
			}
			continue
		}
		if icon.SHA1 != sha1Hex || icon.Location != want {
			t.Fatalf("icon must be addressed by its own bytes %#v", icon)
		}
	}
	body, err := os.ReadFile(filepath.Join(a.dataDir, filepath.FromSlash(want)))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != iconBytesData {
		t.Fatalf("the blob holds the rendered bytes, got %q", body)
	}
}

func TestRecordIconBlobsRefusesToAddressOversizedIcons(t *testing.T) {
	a, _ := newIconBytesAPI(t)
	catalog := iconBytesCatalog(make([]byte, catalogIconMaxBytes+1))
	warnings, err := a.recordIconBlobs(&catalog)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Icons[0].SHA1 != "" || catalog.Icons[0].Location != "" {
		t.Fatalf("an oversized icon must stay unaddressed %#v", catalog.Icons[0])
	}
	if len(warnings) != 1 {
		t.Fatalf("leaving bytes unaddressed must be said out loud, got %v", warnings)
	}
}

func TestReadCatalogIconBytesServesWhatTheGenerationAddressed(t *testing.T) {
	a, packID := newIconBytesAPI(t)
	ctx := context.Background()
	first := []byte(iconBytesData)
	catalog := iconBytesCatalog(first)
	if _, err := a.recordIconBlobs(&catalog); err != nil {
		t.Fatal(err)
	}
	generation := publishIconGeneration(t, a, packID, "icon-bytes-first", catalog)
	keyID := iconKeyID(packID, "demo:door")

	file, err := a.ReadCatalogIconBytes(ctx, packID, "", keyID)
	if err != nil {
		t.Fatal(err)
	}
	sha256Hex := hex.EncodeToString(func() []byte { s := sha256.Sum256(first); return s[:] }())
	if string(file.Data) != iconBytesData || file.Mime != "image/png" || file.SHA256 != sha256Hex || file.Generation != generation || file.Width != 32 || file.Height != 32 {
		t.Fatalf("the served bytes must be the ones this generation addressed %#v", file)
	}

	// A rebuild addresses new bytes; the pinned generation keeps serving its own.
	second := []byte(iconBytesData + "-second")
	next := iconBytesCatalog(second)
	if _, err := a.recordIconBlobs(&next); err != nil {
		t.Fatal(err)
	}
	later := publishIconGeneration(t, a, packID, "icon-bytes-second", next)
	if later == generation {
		t.Fatal("the second publication must be a distinct generation")
	}
	pinned, err := a.ReadCatalogIconBytes(ctx, packID, generation, keyID)
	if err != nil {
		t.Fatal(err)
	}
	current, err := a.ReadCatalogIconBytes(ctx, packID, "", keyID)
	if err != nil {
		t.Fatal(err)
	}
	if string(pinned.Data) != iconBytesData || string(current.Data) != string(second) {
		t.Fatalf("generation pinning must select the bytes, pinned %q current %q", pinned.Data, current.Data)
	}
}

func TestReadCatalogIconBytesKeepsTheFourNoByteFactsApart(t *testing.T) {
	a, packID := newIconBytesAPI(t)
	catalog := iconBytesCatalog([]byte(iconBytesData))
	if _, err := a.recordIconBlobs(&catalog); err != nil {
		t.Fatal(err)
	}
	generation := publishIconGeneration(t, a, packID, "icon-bytes-states", catalog)

	var de *DomainError
	code := func(err error) (int, string) {
		t.Helper()
		if !errors.As(err, &de) {
			t.Fatalf("expected DomainError, got %v", err)
		}
		return de.Status, de.Code
	}
	// The renderer failed: the row exists, so this is a recorded failure, not an absence.
	if s, c := code(mustFail(t, iconBytesError(a, packID, generation, iconKeyID(packID, "demo:planks")))); s != 404 || c != "icon_failed" {
		t.Errorf("failed icon: got %d %s", s, c)
	}
	// The renderer never attempted this key: there is no row at all.
	if s, c := code(mustFail(t, iconBytesError(a, packID, generation, iconKeyID(packID, "demo:nomodel")))); s != 404 || c != "icon_not_recorded" {
		t.Errorf("unattempted icon: got %d %s", s, c)
	}
	// A key this generation does not publish stays a key error rather than an icon error.
	foreign := store.NewScopedID("key", packID, "item_model\x00item\x00demo:never")
	if s, c := code(mustFail(t, iconBytesError(a, packID, generation, foreign))); s != 404 || c != "catalog_key_not_found" {
		t.Errorf("unpublished key: got %d %s", s, c)
	}

	// A generation that published a ready icon without ever addressing its bytes is its
	// own fact: the row and the file object exist, the address does not.
	unaddressed := iconBytesCatalog([]byte("legacy-bytes"))
	unaddressed.Icons[0].SHA1 = ""
	unaddressed.Icons[0].Location = ""
	legacy := publishIconGeneration(t, a, packID, "icon-bytes-legacy", unaddressed)
	if s, c := code(mustFail(t, iconBytesError(a, packID, legacy, iconKeyID(packID, "demo:door")))); s != 404 || c != "icon_bytes_unrecorded" {
		t.Errorf("ready icon with no recorded address: got %d %s", s, c)
	}

	// A blob whose content no longer matches the recorded digest is refused, not served.
	sha1Hex := hex.EncodeToString(func() []byte { s := sha1.Sum([]byte(iconBytesData)); return s[:] }())
	path := filepath.Join(a.dataDir, "blobs", sha1Hex[:2], sha1Hex)
	if err := os.WriteFile(path, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, c := code(mustFail(t, iconBytesError(a, packID, generation, iconKeyID(packID, "demo:door")))); s != 409 || c != "icon_blob_corrupt" {
		t.Errorf("tampered blob: got %d %s", s, c)
	}
	// Removing the file is a different failure from the bytes being wrong.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if s, c := code(mustFail(t, iconBytesError(a, packID, generation, iconKeyID(packID, "demo:door")))); s != 409 || c != "icon_blob_unavailable" {
		t.Errorf("absent blob: got %d %s", s, c)
	}
}
