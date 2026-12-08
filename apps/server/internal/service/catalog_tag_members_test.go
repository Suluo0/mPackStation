package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

func jsonKeys(value any) []string {
	typ := reflect.TypeOf(value)
	keys := make([]string, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		keys = append(keys, name)
	}
	return keys
}

func memberResource() resourcefs.Resource {
	return resourcefs.Resource{KeyID: "key-member", ID: "demo:m1", Kind: "item_model", Registry: "item", Type: "minecraft:item", Availability: "available",
		SourceName: "Demo", SourceID: "source-1", DefinitionID: "definition-1", DefinitionPath: "data/demo/item/m1.json", Name: "甲一", NameLocale: "zh_cn",
		Relations: []resourcefs.Relation{{Role: "output", Kind: "item", Target: "demo:m1", Count: 1}}}
}

// TestCatalogTagMemberViewMatchesThePageSummary locks the anti-drift promise at the
// DTO level: a member's display fields are the page summary's own fields, and the
// only intentional difference is that this read never claims anything about
// relations, which belong to the member's own detail request.
func TestCatalogTagMemberViewMatchesThePageSummary(t *testing.T) {
	member := store.CatalogTagMember{Resource: memberResource(), SortKey: "demo:m1", Certainty: "confirmed", IconStatus: "ready", IconMime: "image/png", IconWidth: 16, IconHeight: 16, IconRenderer: "item-icon-v3", IconSHA256: strings.Repeat("a", 64)}
	summary := catalogResourceSummary(member.Resource)
	view := catalogTagMemberView(member)
	memberKeys := jsonKeys(view)
	display := []string{"keyId", "id", "kind", "registry", "displayName", "resolvedLocale", "type", "availability", "sourceId", "sourceName", "definitionId", "definitionPath"}
	if !reflect.DeepEqual(jsonKeys(summary), append(append([]string{}, display...), "relations")) {
		t.Fatalf("the page summary grew a field this mapping does not forward: %v", jsonKeys(summary))
	}
	shared := make([]string, 0, len(display))
	for _, key := range jsonKeys(summary) {
		if key != "relations" && contains(memberKeys, key) {
			shared = append(shared, key)
		}
	}
	if !reflect.DeepEqual(shared, display) {
		t.Fatalf("the member view must carry the page summary's display fields, got %v want %v", shared, display)
	}
	if !reflect.DeepEqual(memberKeys, append(append([]string{}, display...), "certainty", "icon", "evidence", "evidenceTruncated")) {
		t.Fatalf("member response shape changed: %v", memberKeys)
	}
	if view.KeyID != summary.KeyID || view.ID != summary.ID || view.Kind != summary.Kind || view.Registry != summary.Registry {
		t.Fatalf("identity fields drifted from the page mapping %#v %#v", view, summary)
	}
	if view.DisplayName != summary.DisplayName || view.ResolvedLocale != summary.ResolvedLocale || view.Type != summary.Type || view.Availability != summary.Availability {
		t.Fatalf("display fields drifted from the page mapping %#v %#v", view, summary)
	}
	if view.SourceID != summary.SourceID || view.SourceName != summary.SourceName || view.DefinitionID != summary.DefinitionID || view.DefinitionPath != summary.DefinitionPath {
		t.Fatalf("source and definition fields drifted from the page mapping %#v %#v", view, summary)
	}
	if contains(memberKeys, "relations") {
		t.Fatal("a member page must not present a relations list it never loaded")
	}
	if !contains(memberKeys, "certainty") || !contains(memberKeys, "icon") || !contains(memberKeys, "evidence") || !contains(memberKeys, "evidenceTruncated") {
		t.Fatalf("membership facts must be part of the response %v", memberKeys)
	}
	if view.Certainty != "confirmed" || view.Icon.Status != "ready" || view.Icon.Width != 16 || view.Icon.RendererVersion != "item-icon-v3" {
		t.Fatalf("certainty and icon must be forwarded %#v", view)
	}
}

func TestCatalogTagMemberViewReportsAbsentEvidenceAndIcon(t *testing.T) {
	member := store.CatalogTagMember{Resource: memberResource(), Certainty: "confirmed"}
	view := catalogTagMemberView(member)
	if view.Icon.Status != "none" || view.Icon.Mime != "" || view.Icon.Width != 0 || view.Icon.InputSHA256 != "" {
		t.Fatalf("an unpublished icon row must read as none with no facts %#v", view.Icon)
	}
	body, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	// A caller distinguishing "no evidence recorded" from "field absent" needs the
	// empty array to survive marshalling, so evidence can never serialise as null.
	if !strings.Contains(string(body), `"evidence":[]`) {
		t.Fatalf("absent evidence must serialise as an empty array, got %s", body)
	}
	page := CatalogTagMemberPage{Generation: "g", Completeness: "complete", Locale: "zh_cn", TagKeyID: "k", Limit: 50, Members: []CatalogTagMemberView{view}}
	body, err = json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), `"total"`) {
		t.Fatalf("total must stay absent until the caller asks for it: %s", body)
	}
	zero := int64(0)
	page.Total = &zero
	body, err = json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"total":0`) {
		t.Fatalf("a counted empty tag must report zero, not an absent total: %s", body)
	}
	var decoded CatalogTagMemberPage
	if err = json.Unmarshal(body, &decoded); err != nil || decoded.Total == nil || *decoded.Total != 0 {
		t.Fatal("the counted zero must round-trip", string(body))
	}
}

// TestCatalogTagMemberEvidenceViewNamesTheDefinitionChain locks the evidence row's
// field names and the fact that nothing about it is rewritten on the way out.
func TestCatalogTagMemberEvidenceViewNamesTheDefinitionChain(t *testing.T) {
	member := store.CatalogTagMember{Resource: memberResource(), Certainty: "confirmed", EvidenceTruncated: true,
		Evidence: []store.CatalogTagMemberEvidence{{DefinitionID: "definition-1", DefinitionPath: "data/demo/tags/tools.json", SourceID: "source-1", SourceName: "Demo", EntryOrdinal: 3, NestedPath: `["values",1]`}}}
	view := catalogTagMemberView(member)
	if want := []string{"definitionId", "definitionPath", "sourceId", "sourceName", "entryOrdinal", "nestedPath"}; !reflect.DeepEqual(jsonKeys(view.Evidence[0]), want) {
		t.Fatalf("the web3 zod boundary parses these exact keys, got %v", jsonKeys(view.Evidence[0]))
	}
	// The entry ordinal and the nested path are what the publisher recorded, so a
	// caller can point at the exact entry inside the definition file.
	if view.Evidence[0].EntryOrdinal != 3 || view.Evidence[0].NestedPath != `["values",1]` || view.Evidence[0].DefinitionPath != "data/demo/tags/tools.json" {
		t.Fatalf("evidence identity must be forwarded verbatim %#v", view.Evidence[0])
	}
	if !view.EvidenceTruncated || len(view.Evidence) != 1 {
		t.Fatalf("truncation must survive the mapping %#v", view)
	}
	body, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"nestedPath":"[\"values\",1]"`) {
		t.Fatalf("the nested path must stay a JSON array string, got %s", body)
	}
}

// TestCatalogIconStatusReportsOnlyPublishedFacts locks the icon contract's three
// states at the DTO level: a recorded success carries its metadata, a recorded failure
// carries the renderer's reason and no bytes, and a key the generation never recorded
// carries neither. Both reads share this mapping, so a member icon and a batch name icon
// cannot drift apart.
func TestCatalogIconStatusReportsOnlyPublishedFacts(t *testing.T) {
	if !reflect.DeepEqual(jsonKeys(CatalogIconStatus{}), []string{"status", "mime", "width", "height", "rendererVersion", "inputSha256", "reason"}) {
		t.Fatalf("icon response shape changed: %v", jsonKeys(CatalogIconStatus{}))
	}
	ready := catalogTagMemberIcon(store.CatalogTagMember{IconStatus: "ready", IconMime: "image/png", IconWidth: 16, IconHeight: 16, IconRenderer: "item-icon-v3", IconSHA256: strings.Repeat("a", 64)})
	if ready.Status != "ready" || ready.Mime != "image/png" || ready.Width != 16 || ready.Height != 16 || ready.RendererVersion != "item-icon-v3" || ready.InputSHA256 == "" || ready.Reason != "" {
		t.Fatalf("a published icon lost or invented a fact %#v", ready)
	}
	failed := catalogTagMemberIcon(store.CatalogTagMember{IconStatus: "missing", IconRenderer: "item-icon-v3", IconReason: "missing_texture"})
	if failed.Status != "missing" || failed.Reason != "missing_texture" || failed.RendererVersion != "item-icon-v3" || failed.Mime != "" || failed.Width != 0 || failed.Height != 0 || failed.InputSHA256 != "" {
		t.Fatalf("a failed icon must state the attempt and nothing else %#v", failed)
	}
	if none := catalogTagMemberIcon(store.CatalogTagMember{}); !reflect.DeepEqual(none, CatalogIconStatus{Status: "none"}) {
		t.Fatalf("a key with no recorded row must claim nothing %#v", none)
	}
	if other := catalogTagMemberIcon(store.CatalogTagMember{IconStatus: "runtime_generated_model", IconReason: "runtime"}); other.Status != "runtime_generated_model" || other.Reason != "runtime" {
		t.Fatalf("a status this service does not know must stay as published %#v", other)
	}
	// The batch name read maps the same row the same way.
	names := catalogIconStatus(store.CatalogNameItem{IconStatus: "missing", IconReason: "missing_texture", IconRenderer: "item-icon-v3"})
	if !reflect.DeepEqual(names, failed) {
		t.Fatalf("name read and member read disagree about one row\n name %#v\n member %#v", names, failed)
	}
}

func contains(haystack []string, needle string) bool {
	for _, item := range haystack {
		if item == needle {
			return true
		}
	}
	return false
}
