package store

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
)

// iconFileCatalog builds one item whose icon the renderer produced, one icon the
// renderer failed on, and one key the renderer never attempted. withBlob is what the
// service adds once it has written the bytes to the content-addressed store: the SHA-1
// content address and the location the bytes live at.
func iconFileCatalog(data []byte, withBlob bool) Catalog {
	icon := CatalogIcon{ItemID: "demo:door", Mime: "image/png", Source: "generated", Data: data, Width: 32, Height: 32}
	if withBlob {
		sha1Hex := hex.EncodeToString(func() []byte { s := sha1.Sum(data); return s[:] }())
		icon.SHA1 = sha1Hex
		icon.Location = "blobs/" + sha1Hex[:2] + "/" + sha1Hex
	}
	return Catalog{
		BuiltAt: 1,
		Items: []CatalogItem{
			{ID: "demo:door", IconStatus: "ready", Names: []CatalogName{{Locale: "zh_cn", Name: "竹门"}}},
			{ID: "demo:planks", IconStatus: "missing", IconReason: "missing_texture", Names: []CatalogName{{Locale: "zh_cn", Name: "木板"}}},
			{ID: "demo:nomodel", IconStatus: "pending", Names: []CatalogName{{Locale: "zh_cn", Name: "无模型"}}},
		},
		Icons: []CatalogIcon{icon},
	}
}

func TestVerifiedIconRegistrationCompletesOldObjectMetadataWithoutReplacingIdentity(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	data := []byte("legacy-icon-metadata")
	first := publishQueryFixture(t, f, iconFileCatalog(data, false), "unaddressed-object")
	old, err := readIconFile(t, f, first, "demo:door")
	if err != nil || old.SHA1 != "" {
		t.Fatal(old, err)
	}
	next := publishQueryFixture(t, f, iconFileCatalog(data, true), "addressed-object")
	current, err := readIconFile(t, f, next, "demo:door")
	if err != nil || current.FileID != old.FileID || current.SHA256 != old.SHA256 || current.SHA1 == "" || current.Location == "" {
		t.Fatal(old, current, err)
	}
	file := PackScopedFile{ID: current.FileID, SHA256: current.SHA256, SHA1: current.SHA1, SizeBytes: current.SizeBytes, Location: "assets/user-icon.png", Verified: true}
	if err = f.repo.registerScopedFile(ctx, file, 2); err != nil {
		t.Fatal(err)
	}
	preferred, err := readIconFile(t, f, next, "demo:door")
	if err != nil || preferred.Location != current.Location {
		t.Fatal("managed blob lost to a project alias", preferred, err)
	}
	file.SizeBytes++
	if err = f.repo.registerScopedFile(ctx, file, 3); err == nil {
		t.Fatal("same ID accepted different byte length")
	}
	var retained int64
	if err = f.db.QueryRow(`SELECT size_bytes FROM file_objects WHERE id=?`, current.FileID).Scan(&retained); err != nil || retained != current.SizeBytes {
		t.Fatal(retained, err)
	}
}

func TestBatchIconConflictRollsBackAndPreservesCurrentGeneration(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	catalog := iconFileCatalog([]byte("icon-file-identity"), true)
	old := publishQueryFixture(t, f, catalog, "icon-valid")
	first := catalog.Icons[0]
	catalog.BuiltAt++
	catalog.Icons[0].SHA1 = "b" + first.SHA1[1:]
	if catalog.Icons[0].SHA1 == first.SHA1 {
		catalog.Icons[0].SHA1 = "a" + first.SHA1[1:]
	}
	catalog.Icons = append([]CatalogIcon{{
		ItemID: "demo:planks", Data: []byte("new-file-in-conflicting-batch"),
		Location: "assets/new-icon.png", Mime: "image/png", Width: 16, Height: 16,
	}}, catalog.Icons...)
	state, err := f.repo.ReadCatalogState(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Revision = state.SourceRevision
	revision, err := f.repo.GetPackConfigRevision(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.PublishCatalogGeneration(ctx, "journal-pack", revision, catalog, "test", "icon-conflict"); !errors.Is(err, ErrConflict) {
		t.Fatalf("bulk registration accepted a conflicting digest: %v", err)
	}
	current, err := readIconFile(t, f, "", "demo:door")
	if err != nil || current.Generation != old || current.SHA1 != first.SHA1 {
		t.Fatalf("active icon changed after failed publication: %#v, %v", current, err)
	}
	newFile := sha256.Sum256(catalog.Icons[0].Data)
	if got := tagMemberRows(t, f.db, `SELECT count(*) FROM file_objects WHERE sha256=?`, hex.EncodeToString(newFile[:])); got != 0 {
		t.Fatalf("a sibling registration escaped the failing transaction: %d", got)
	}
}

func readIconFile(t *testing.T, f *projectJournalFixture, generation, id string) (CatalogIconFile, error) {
	t.Helper()
	return f.repo.ReadCatalogIconFile(context.Background(), "journal-pack", generation, detailKeyID("item_model", "item", id))
}

func TestCatalogIconFileReadReportsTheBlobItsOwnGenerationRecorded(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	first := []byte("first-icon-bytes")
	generation := publishQueryFixture(t, f, iconFileCatalog(first, true), "icon-blob-first")

	sha256Hex := hex.EncodeToString(func() []byte { s := sha256.Sum256(first); return s[:] }())
	sha1Hex := hex.EncodeToString(func() []byte { s := sha1.Sum(first); return s[:] }())

	// The registration is one file object with a location, not a copy per key.
	var objects, locations int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM file_objects WHERE sha256=? AND sha1=? AND size_bytes=? AND media_type='image/png'`, sha256Hex, sha1Hex, len(first)).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM file_locations fl JOIN file_objects fo ON fo.id=fl.file_id WHERE fo.sha256=? AND fl.availability='available'`, sha256Hex).Scan(&locations); err != nil {
		t.Fatal(err)
	}
	if objects != 1 || locations != 1 {
		t.Fatalf("one blob must be one object with one location, got %d/%d", objects, locations)
	}

	file, err := readIconFile(t, f, "", "demo:door")
	if err != nil {
		t.Fatal(err)
	}
	if file.Generation != generation || file.Status != "ready" || file.Mime != "image/png" || file.Width != 32 || file.Height != 32 {
		t.Fatalf("icon file must report the published icon facts %#v", file)
	}
	if file.RendererVersion != "item-icon-v3" || file.InputSHA256 != sha256Hex || file.Reason != "" {
		t.Fatalf("icon file must name the renderer and its input %#v", file)
	}
	if file.FileID == "" || file.SHA256 != sha256Hex || file.SHA1 != sha1Hex || file.SizeBytes != int64(len(first)) {
		t.Fatalf("icon file must point at the recorded blob %#v", file)
	}
	if file.Location != "blobs/"+sha1Hex[:2]+"/"+sha1Hex || file.Availability != "available" {
		t.Fatalf("icon file must carry the location the bytes live at %#v", file)
	}

	// A failed icon is a published row with no file at all, and a key the renderer
	// never attempted has no row; the read must keep those three cases apart rather
	// than letting a caller guess a failure from an absence.
	failed, err := readIconFile(t, f, "", "demo:planks")
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != "missing" || failed.Reason != "missing_texture" || failed.FileID != "" || failed.SHA256 != "" || failed.SHA1 != "" || failed.Location != "" || failed.Availability != "" || failed.SizeBytes != 0 {
		t.Fatalf("a failure row may not claim a blob %#v", failed)
	}
	absent, err := readIconFile(t, f, "", "demo:nomodel")
	if err != nil {
		t.Fatal(err)
	}
	if absent.Status != "" || absent.FileID != "" || absent.Location != "" || absent.SHA256 != "" {
		t.Fatalf("a key with no icon row must report no status %#v", absent)
	}
	if _, err = readIconFile(t, f, "", "demo:never-published"); !errors.Is(err, ErrCatalogKeyNotFound) {
		t.Fatalf("an unpublished key must not fall through to an empty icon %#v", err)
	}

	// A rebuild writes its own blob and its own location; pinning the older generation
	// must keep reporting the address that generation recorded.
	second := []byte("second-icon-bytes-longer")
	next := publishQueryFixture(t, f, iconFileCatalog(second, true), "icon-blob-second")
	if next == generation {
		t.Fatal("the second publication must be a distinct generation")
	}
	pinned, err := readIconFile(t, f, generation, "demo:door")
	if err != nil {
		t.Fatal(err)
	}
	current, err := readIconFile(t, f, "", "demo:door")
	if err != nil {
		t.Fatal(err)
	}
	secondSHA256 := hex.EncodeToString(func() []byte { s := sha256.Sum256(second); return s[:] }())
	if pinned.SHA256 != sha256Hex || pinned.Generation != generation {
		t.Fatalf("a pinned generation keeps its own blob address %#v", pinned)
	}
	if current.SHA256 != secondSHA256 || current.Generation != next || current.SHA1 == pinned.SHA1 {
		t.Fatalf("the current generation must report the newly written blob %#v vs %#v", current, pinned)
	}
}

// TestCatalogIconFileReadDistinguishesNoBytesFromNoIcon covers the generations the
// publisher wrote before icon bytes were addressed: the row says ready, the file object
// exists, and nothing records where the bytes are. That is a different fact from a key
// with no icon row, and the read has to say so instead of reporting a missing file.
func TestCatalogIconFileReadDistinguishesNoBytesFromNoIcon(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	generation := publishQueryFixture(t, f, iconFileCatalog([]byte("legacy-without-blob"), false), "icon-blob-legacy")
	file, err := readIconFile(t, f, generation, "demo:door")
	if err != nil {
		t.Fatal(err)
	}
	if file.Status != "ready" || file.FileID == "" || file.SHA256 == "" {
		t.Fatalf("the icon row and its file object still exist %#v", file)
	}
	if file.SHA1 != "" || file.Location != "" || file.Availability != "" {
		t.Fatalf("a generation that recorded no location must not invent one %#v", file)
	}
	absent, err := readIconFile(t, f, generation, "demo:nomodel")
	if err != nil {
		t.Fatal(err)
	}
	if absent.Status != "" || absent.FileID != "" {
		t.Fatalf("no-bytes and no-icon must not read the same %#v", absent)
	}
}
