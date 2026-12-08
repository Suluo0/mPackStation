package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

const (
	tagMemberEvidenceTag   = "demo:tools"
	tagMemberPlainTag      = "demo:plain"
	tagMemberEvidenceOver  = catalogTagMemberEvidenceCap + 1
	memberBulkDefinitionID = "bulk-def"
)

var tagMemberCatalogMembers = []string{"demo:m1", "demo:m2", "demo:m3", "demo:m4", "demo:m5", "reference:only"}

// newTagMemberFixture publishes one generation holding two populated tags:
// `demo:tools` comes from a real definition file parsed through the project sink,
// so the publisher records member evidence, while `demo:plain` is catalog-only and
// has membership with no evidence at all. That pair is the point of the fixture:
// the read must distinguish "no evidence recorded" from "nothing loaded".
func newTagMemberFixture(t *testing.T) (*projectJournalFixture, string) {
	t.Helper()
	f, sink, file, _ := newProjectParseFixture(t)
	ctx := context.Background()
	body := []byte(`{"replace":false,"values":["demo:m1","demo:m2","demo:m3","demo:m4","demo:m5","reference:only"]}`)
	tag := resourcefs.ParsedResource{Resource: resourcefs.Resource{ID: tagMemberEvidenceTag, Kind: "tag", Registry: "item", File: file}, Definition: body}
	if err := sink.PublishFile(ctx, "instance", file, "parser", []resourcefs.ParsedResource{tag}); err != nil {
		t.Fatal(err)
	}
	// The fixture explicitly declares its test document source enabled. This does
	// not implement or claim production MC datapack/source enablement rules.
	if _, err := f.db.Exec(`UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_enabled',1) WHERE selection_id IS NULL`); err != nil {
		t.Fatal(err)
	}
	c := Catalog{
		BuiltAt: 1,
		Items: []CatalogItem{
			{ID: "demo:m1", Names: []CatalogName{{Locale: "zh_cn", Name: "甲一"}}},
			{ID: "demo:m3", Names: []CatalogName{{Locale: "en_us", Name: "C Three"}}},
		},
		Icons: []CatalogIcon{{ItemID: "demo:m1", Mime: "image/png", Source: "demo", Data: []byte(detailIconData), Width: 16, Height: 16}},
		Tags: []CatalogTag{
			{ID: tagMemberEvidenceTag, Registry: "item", Status: "resolved", Members: tagMemberCatalogMembers},
			{ID: tagMemberPlainTag, Registry: "item", Status: "resolved", Members: []string{"demo:m1", "demo:m2"}},
			{ID: "demo:empty", Registry: "item", Status: "resolved"},
		},
	}
	return f, publishQueryFixture(t, f, c, "tag-members")
}

func tagMemberKeys(members []CatalogTagMember) []string {
	keys := make([]string, len(members))
	for i, m := range members {
		keys[i] = m.Resource.KeyID
	}
	return keys
}

func byMemberID(members []CatalogTagMember, id string) CatalogTagMember {
	for _, m := range members {
		if m.Resource.ID == id {
			return m
		}
	}
	return CatalogTagMember{}
}

func tagMemberRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// insertTagMemberEvidence writes `rows` evidence rows for one membership. The
// publisher produces at most one per membership today, so a multi-row set is a
// schema-legal state only a test can create; the read must bound it anyway. The
// row id carries the member key because the evidence primary key is the generation.
func insertTagMemberEvidence(t *testing.T, db *sql.DB, generation, tagKeyID, memberKeyID string, rows int) {
	t.Helper()
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?)
 INSERT INTO catalog_tag_member_evidence(pack_id,generation_id,id,tag_key_id,member_key_id,definition_id,entry_ordinal,nested_path)
 SELECT 'journal-pack',?,('ev-'||?||'-'||i),?,?, 'bulk-def',i,'[]' FROM n`, rows, generation, memberKeyID, tagKeyID, memberKeyID); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogTagMemberPagesWalkKeysetAndMatchBrowseOrder(t *testing.T) {
	f, generation := newTagMemberFixture(t)
	ctx := context.Background()
	tagKey := detailKeyID("tag", "item", tagMemberEvidenceTag)
	full, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, tagKey, "zh_cn", "", 200, true)
	if err != nil {
		t.Fatal(err)
	}
	if full.Generation != generation || full.Stale || full.Completeness == "" || full.NextCursor != "" || full.Limit != 200 {
		t.Fatalf("page envelope drifted %#v", full)
	}
	if full.TagKeyID != tagKey || full.TagID != tagMemberEvidenceTag || full.Kind != "tag" || full.Registry != "item" {
		t.Fatalf("tag identity must come from the pinned row %#v", full)
	}
	if len(full.Members) != len(tagMemberCatalogMembers) {
		t.Fatalf("member set %#v", full.Members)
	}
	if !full.HasTotal || full.Total != int64(len(full.Members)) {
		t.Fatalf("total must count the rows the page can return, got %d for %d members", full.Total, len(full.Members))
	}
	sum := sha256.Sum256([]byte(detailIconData))
	m1, m3, m2 := byMemberID(full.Members, "demo:m1"), byMemberID(full.Members, "demo:m3"), byMemberID(full.Members, "demo:m2")
	if m1.Resource.Name != "甲一" || m1.Resource.NameLocale != "zh_cn" {
		t.Fatalf("member name must use the shared fallback chain %#v", m1.Resource)
	}
	if m1.IconStatus != "ready" || m1.IconMime != "image/png" || m1.IconWidth != 16 || m1.IconHeight != 16 || m1.IconRenderer != "item-icon-v3" || m1.IconSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("member icon must come from the pinned generation %#v", m1)
	}
	if m3.Resource.Name != "C Three" || m3.Resource.NameLocale != "en_us" {
		t.Fatalf("en_us fallback differs from the page %#v", m3.Resource)
	}
	if m2.Resource.Name != "demo:m2" || m2.Resource.NameLocale != "" || m2.IconStatus != "" || m2.IconSHA256 != "" {
		t.Fatalf("a member with no term and no icon shows its id and carries no icon facts %#v", m2)
	}
	for _, m := range full.Members {
		if m.Certainty != "confirmed" {
			t.Fatalf("certainty must be forwarded as published %#v", m)
		}
	}
	// Same key, same generation, same row: a member here must equal the detail read
	// of that member's own key, which is the projection the browse page linked to.
	for _, m := range full.Members {
		detail, err := f.repo.ReadCatalogResourceDetail(ctx, "journal-pack", generation, m.Resource.KeyID, "zh_cn")
		if err != nil {
			t.Fatal(err)
		}
		got, want := m.Resource, detail.Resource
		got.Relations, want.Relations = nil, nil
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("member row differs from the detail row for %s\n got %#v\nwant %#v", m.Resource.KeyID, got, want)
		}
	}
	// Member order is the browse page's default order restricted to this tag,
	// because both walk the publisher's (sort_key,key_id).
	browse, err := f.repo.QueryCatalogResources(ctx, "journal-pack", resourcefs.Query{Kind: "item_model", Registry: "item", Locale: "zh_cn", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	inTag := make(map[string]bool, len(full.Members))
	for _, m := range full.Members {
		inTag[m.Resource.KeyID] = true
	}
	var want []string
	for _, res := range browse.Resources {
		if inTag[res.KeyID] {
			want = append(want, res.KeyID)
		}
	}
	if !reflect.DeepEqual(want, tagMemberKeys(full.Members)) {
		t.Fatalf("member order must equal the browse order\n got %v\nwant %v", tagMemberKeys(full.Members), want)
	}
	// Keyset paging over the same generation reproduces that order exactly,
	// repeats nothing, and needs no OFFSET.
	var paged []CatalogTagMember
	cursor := ""
	for i := 0; ; i++ {
		if i > len(want) {
			t.Fatal("cursor loop did not terminate")
		}
		chunk, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, tagKey, "zh_cn", cursor, 2, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(chunk.Members) > 2 || chunk.HasTotal {
			t.Fatalf("page %d broke its bounds: %#v", i, chunk)
		}
		if len(chunk.Members) == 0 && chunk.NextCursor != "" {
			t.Fatalf("page %d offered a cursor with no rows: %#v", i, chunk)
		}
		paged = append(paged, chunk.Members...)
		if chunk.NextCursor == "" {
			break
		}
		if chunk.NextCursor == cursor {
			t.Fatalf("page %d repeated its cursor", i)
		}
		cursor = chunk.NextCursor
	}
	if !reflect.DeepEqual(tagMemberKeys(paged), want) {
		t.Fatalf("keyset walk lost or reordered members\n got %v\nwant %v", tagMemberKeys(paged), want)
	}
	if len(paged) != len(full.Members) {
		t.Fatalf("paging returned %d rows, one page returned %d", len(paged), len(full.Members))
	}
}

func TestCatalogTagMemberEvidenceNamesItsDefinitionOrReportsNone(t *testing.T) {
	f, generation := newTagMemberFixture(t)
	ctx := context.Background()
	tagKey := detailKeyID("tag", "item", tagMemberEvidenceTag)
	plainKey := detailKeyID("tag", "item", tagMemberPlainTag)
	var wantDef, wantPath, wantSourceID, wantSourceName string
	if err := f.db.QueryRow(`SELECT e.winner_definition_id,d.archive_path,pr.source_id,s.display_name FROM catalog_entries e
 JOIN content_definitions d ON d.pack_id=e.pack_id AND d.id=e.winner_definition_id
 JOIN parse_runs pr ON pr.pack_id=d.pack_id AND pr.id=d.run_id
 JOIN pack_content_sources s ON s.pack_id=d.pack_id AND s.id=pr.source_id
 WHERE e.pack_id='journal-pack' AND e.generation_id=? AND e.key_id=?`, generation, tagKey).Scan(&wantDef, &wantPath, &wantSourceID, &wantSourceName); err != nil {
		t.Fatalf("fixture must leave the tag with a winning definition: %v", err)
	}
	page, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, tagKey, "zh_cn", "", 200, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range page.Members {
		if m.EvidenceTruncated || len(m.Evidence) != 1 {
			t.Fatalf("definition-backed membership must report its one evidence row %#v", m)
		}
		ev := m.Evidence[0]
		if ev.DefinitionID != wantDef || ev.DefinitionPath != wantPath || ev.SourceID != wantSourceID || ev.SourceName != wantSourceName {
			t.Fatalf("evidence identity must come from the definition's own run and source\n got %#v\ndefinition %s path %s source %s/%s", ev, wantDef, wantPath, wantSourceID, wantSourceName)
		}
		// The publisher writes ordinal 0 and leaves nested_path at its '[]' default,
		// so the read forwards exactly that and claims nothing deeper.
		if ev.EntryOrdinal != 0 || ev.NestedPath != "[]" {
			t.Fatalf("nested evidence must be forwarded verbatim, got %#v", ev)
		}
	}
	// The catalog-only tag has real membership rows and no evidence rows at all.
	// An empty evidence list there is the truth about that generation, not a miss.
	if got := tagMemberRows(t, f.db, `SELECT count(*) FROM catalog_tag_members WHERE pack_id='journal-pack' AND generation_id=? AND tag_key_id=?`, generation, plainKey); got != 2 {
		t.Fatalf("fixture must publish membership without evidence, got %d rows", got)
	}
	if got := tagMemberRows(t, f.db, `SELECT count(*) FROM catalog_tag_member_evidence WHERE pack_id='journal-pack' AND generation_id=? AND tag_key_id=?`, generation, plainKey); got != 0 {
		t.Fatalf("fixture must write no evidence for the catalog-only tag, got %d rows", got)
	}
	plain, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, plainKey, "zh_cn", "", 200, true)
	if err != nil || len(plain.Members) != 2 || !plain.HasTotal || plain.Total != 2 {
		t.Fatal("catalog-only tag must still page its members", plain, err)
	}
	for _, m := range plain.Members {
		if m.Evidence == nil || len(m.Evidence) != 0 || m.EvidenceTruncated {
			t.Fatalf("absent evidence must be an empty list, never nil or truncated %#v", m)
		}
	}
	// An empty tag is a successful empty page, not a missing key.
	empty, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, detailKeyID("tag", "item", "demo:empty"), "zh_cn", "", 50, true)
	if err != nil || len(empty.Members) != 0 || empty.NextCursor != "" || !empty.HasTotal || empty.Total != 0 || empty.Members == nil {
		t.Fatal("a tag with no members is an empty page", empty, err)
	}
}

func TestCatalogTagMemberEvidenceBudgets(t *testing.T) {
	f, generation := newTagMemberFixture(t)
	ctx := context.Background()
	tagKey := detailKeyID("tag", "item", tagMemberEvidenceTag)
	plainKey := detailKeyID("tag", "item", tagMemberPlainTag)
	memberKey := detailKeyID("item_model", "item", "demo:m1")
	insertTagMemberEvidence(t, f.db, generation, plainKey, memberKey, 5)
	page, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, plainKey, "zh_cn", "", 50, false)
	if err != nil {
		t.Fatal(err)
	}
	kept := byMemberID(page.Members, "demo:m1")
	if len(kept.Evidence) != catalogTagMemberEvidencePer || !kept.EvidenceTruncated {
		t.Fatalf("per-member evidence must cap at %d and flag truncation, got %d truncated=%v", catalogTagMemberEvidencePer, len(kept.Evidence), kept.EvidenceTruncated)
	}
	for i := 1; i < len(kept.Evidence); i++ {
		if kept.Evidence[i-1].EntryOrdinal >= kept.Evidence[i].EntryOrdinal {
			t.Fatalf("evidence must come back in a reproducible order %#v", kept.Evidence)
		}
	}
	if other := byMemberID(page.Members, "demo:m2"); len(other.Evidence) != 0 || other.EvidenceTruncated {
		t.Fatalf("one member's evidence budget must not touch another member %#v", other)
	}
	// Exactly at the row budget the whole page still succeeds.
	deleteTagMemberEvidence(t, f.db)
	insertTagMemberEvidence(t, f.db, generation, plainKey, memberKey, catalogTagMemberEvidenceCap)
	if page, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, plainKey, "zh_cn", "", 50, false); err != nil || len(page.Members) != 2 {
		t.Fatalf("the budget itself must stay answerable: %v %#v", err, page)
	}
	// Over-budget membership fails the whole request instead of quietly reporting
	// fewer members' evidence than the generation actually holds. The budget belongs
	// to the rows on the page, and every page here contains one such member, so no
	// page size is a way around it.
	deleteTagMemberEvidence(t, f.db)
	for _, id := range []string{"demo:m1", "demo:m2"} {
		insertTagMemberEvidence(t, f.db, generation, plainKey, detailKeyID("item_model", "item", id), tagMemberEvidenceOver)
	}
	for _, size := range []int{1, 2, 50} {
		if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, plainKey, "zh_cn", "", size, false); !errors.Is(err, ErrCatalogQueryTooLarge) {
			t.Fatalf("page size %d escaped the evidence budget: %v", size, err)
		}
	}
	// The failure is scoped to that tag: a sibling tag in the same generation keeps
	// answering while the bulk rows exist, because evidence is read per tag key.
	sibling, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, tagKey, "zh_cn", "", 50, false)
	if err != nil || len(sibling.Members) != len(tagMemberCatalogMembers) {
		t.Fatal("another tag must stay answerable", sibling, err)
	}
	for _, m := range sibling.Members {
		if len(m.Evidence) != 1 || m.Evidence[0].DefinitionID == memberBulkDefinitionID {
			t.Fatalf("sibling tag must only see its own evidence %#v", m)
		}
	}
	deleteTagMemberEvidence(t, f.db)
	if page, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, plainKey, "zh_cn", "", 50, false); err != nil || len(page.Members) != 2 {
		t.Fatalf("the rejected request must leave no stuck state behind: %v %#v", err, page)
	}
	pageStmt, _ := catalogTagMemberPageStatement("journal-pack", generation, plainKey, "zh_cn", catalogTagMemberCursor{}, 50)
	evidenceStmt, _ := catalogTagMemberEvidenceStatement("journal-pack", generation, plainKey, []string{memberKey})
	for _, stmt := range []string{pageStmt, catalogTagMemberCountStatement(), evidenceStmt} {
		if strings.Contains(stmt, "raw_text") {
			t.Fatalf("tag member SQL reads definition bodies: %s", stmt)
		}
		if strings.Contains(stmt, "OFFSET") {
			t.Fatalf("member paging must be a keyset walk: %s", stmt)
		}
	}
	if !strings.Contains(pageStmt, catalogQueryDisplayColumns()) {
		t.Fatal("the member page must use the shared display projection")
	}
}

func deleteTagMemberEvidence(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`DELETE FROM catalog_tag_member_evidence WHERE definition_id=?`, memberBulkDefinitionID); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogTagMemberCursorBindingGenerationAndInputs(t *testing.T) {
	f, first := newTagMemberFixture(t)
	ctx := context.Background()
	tagKey := detailKeyID("tag", "item", tagMemberEvidenceTag)
	plainKey := detailKeyID("tag", "item", tagMemberPlainTag)
	page, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", first, tagKey, "zh_cn", "", 2, false)
	if err != nil || page.NextCursor == "" {
		t.Fatal("first page must offer a cursor", page, err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", first, tagKey, "zh_cn", page.NextCursor, 3, false); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("a cursor may not be replayed with another page size", err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", first, plainKey, "zh_cn", page.NextCursor, 2, false); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("a cursor may not move to another tag", err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "other-pack", first, tagKey, "zh_cn", page.NextCursor, 2, false); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("a cursor carries its pack in the scope fingerprint, so a foreign cursor is bad input", err)
	}
	// A rebuild keeps the pinned generation's members and rejects a cursor from a
	// different version instead of silently continuing on the newest catalog.
	second := publishQueryFixture(t, f, Catalog{BuiltAt: 2, Tags: []CatalogTag{{ID: tagMemberPlainTag, Registry: "item", Status: "resolved", Members: []string{"demo:m1"}}}}, "tag-members-second")
	pinned, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", first, tagKey, "zh_cn", page.NextCursor, 2, true)
	if err != nil || pinned.Generation != first || !pinned.Stale || len(pinned.Members) != 2 || !pinned.HasTotal || pinned.Total != int64(len(tagMemberCatalogMembers)) {
		t.Fatalf("pinned paging must stay in its own generation: %#v %v", pinned, err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", second, tagKey, "zh_cn", "", 2, false); !errors.Is(err, ErrCatalogKeyNotFound) || !errors.Is(err, ErrNotFound) {
		t.Fatal("a tag absent from the requested generation must not fall back to the current catalog", err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", first, tagKey, "zh_cn", page.NextCursor, 2, false); err != nil {
		t.Fatal("the same cursor must keep working on its own generation", err)
	}
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", second, tagKey, "zh_cn", page.NextCursor, 2, false); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("a cursor bound to another generation is a conflict", err)
	}
	// Dropping the generation parameter makes the read follow the current catalog, so
	// an old cursor must still be refused here instead of silently continuing on rows
	// this cursor was never issued against.
	if _, err = f.repo.ReadCatalogTagMembers(ctx, "journal-pack", "", tagKey, "zh_cn", page.NextCursor, 2, false); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("a cursor may not page the current generation it did not come from", err)
	}
	// The newest generation's own first page is unaffected by the pinned walk.
	current, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", "", plainKey, "zh_cn", "", 50, true)
	if err != nil || current.Generation != second || current.Stale || len(current.Members) != 1 || current.Total != 1 {
		t.Fatal("the current generation must answer for itself", current, err)
	}
}

func TestCatalogTagMemberRejectsUnknownKeysAndBadInput(t *testing.T) {
	f, generation := newTagMemberFixture(t)
	ctx := context.Background()
	if _, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, detailKeyID("item_model", "item", "demo:m1"), "zh_cn", "", 50, false); !errors.Is(err, ErrCatalogKeyNotFound) {
		t.Fatal("an item key is not a tag and must not leak which kind it is", err)
	}
	if _, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, detailKeyID("tag", "block", tagMemberEvidenceTag), "zh_cn", "", 50, false); !errors.Is(err, ErrCatalogKeyNotFound) {
		t.Fatal("the tag's registry scope must be honoured", err)
	}
	if _, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", "absent-generation", detailKeyID("tag", "item", tagMemberEvidenceTag), "zh_cn", "", 50, false); !errors.Is(err, ErrCatalogCursorConflict) {
		t.Fatal("unknown generation must be a conflict, not an empty page", err)
	}
	if _, err := f.repo.ReadCatalogTagMembers(ctx, "other-pack", generation, detailKeyID("tag", "item", tagMemberEvidenceTag), "zh_cn", "", 50, false); !errors.Is(err, ErrNotFound) {
		t.Fatal("the read stays inside the requested pack", err)
	}
	tagKey := detailKeyID("tag", "item", tagMemberEvidenceTag)
	cases := []struct {
		name   string
		tagKey string
		locale string
		cursor string
		limit  int
	}{
		{"empty tag key", "", "zh_cn", "", 50},
		{"oversized tag key", strings.Repeat("k", 257), "zh_cn", "", 50},
		{"NUL tag key", "a\x00b", "zh_cn", "", 50},
		{"NUL locale", tagKey, "zh\x00cn", "", 50},
		{"limit above budget", tagKey, "zh_cn", "", catalogTagMemberMaxLimit + 1},
		{"limit below budget", tagKey, "zh_cn", "", -1},
		{"NUL cursor", tagKey, "zh_cn", "a\x00b", 50},
		{"undecodable cursor", tagKey, "zh_cn", "not-base64!", 50},
		{"oversized cursor", tagKey, "zh_cn", strings.Repeat("A", 65537), 50},
	}
	for _, tc := range cases {
		if _, err := f.repo.ReadCatalogTagMembers(ctx, "journal-pack", generation, tc.tagKey, tc.locale, tc.cursor, tc.limit, false); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}
	// Budget checks run before the database is consulted at all, so they fail the
	// same way on a pack that has no published catalog yet.
	fresh := newProjectJournalFixture(t, true)
	if _, err := fresh.repo.ReadCatalogTagMembers(ctx, "journal-pack", "", tagKey, "zh_cn", "", catalogTagMemberMaxLimit+1, true); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("input budget must be checked before generation state", err)
	}
	if _, err := fresh.repo.ReadCatalogTagMembers(ctx, "journal-pack", "", tagKey, "zh_cn", "", 50, false); !errors.Is(err, ErrCatalogNotBuilt) {
		t.Fatal("an unbuilt pack must report the build conflict", err)
	}
	validScope := catalogTagMemberFingerprint("journal-pack", tagKey, 50)
	rejected := []string{`{"v":2}`, `{"v":1,"g":"","s":"other","k":"","i":"x"}`, `{"v":1,"g":"","s":"` + validScope + `","k":"","i":""}`, `{"v":1,"g":"","s":"` + validScope + `","k":"","i":"k\x00"}`}
	for _, body := range rejected {
		if _, err := fresh.repo.ReadCatalogTagMembers(ctx, "journal-pack", "", tagKey, "zh_cn", base64.RawURLEncoding.EncodeToString([]byte(body)), 50, false); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("cursor %s accepted", body)
		}
	}
}
