package store

import (
	"fmt"
	"sort"
)

func (m *MemoryCatalog) members(key, cursor string, limit int, total bool) (out CatalogTagMemberPage, err error) {
	r := m.byKey(key)
	if r == nil || r.tag == nil {
		return out, ErrCatalogKeyNotFound
	}
	if limit == 0 {
		limit = 60
	}
	if limit < 1 || limit > 200 {
		return out, ErrInvalidArgument
	}
	out = CatalogTagMemberPage{TagKeyID: key, TagID: r.id, Kind: "tag", Registry: r.registry, Generation: m.Generation, Stale: m.Stale, Completeness: m.Completeness, Limit: limit, HasTotal: total, Members: []CatalogTagMember{}}
	members := r.tag.Members
	if r.tag.MemberCertainty == "possible" {
		members = nil
	}
	out.Total = int64(len(members))
	lo, hi, next, err := m.window(cursor, []any{key, limit}, limit, len(members))
	if err != nil {
		return out, err
	}
	out.NextCursor = next
	for _, id := range members[lo:hi] {
		item := m.find("item_model", r.registry, id)
		if item == nil {
			continue
		}
		icon, _, err := m.Icon(item.key)
		if err != nil {
			return out, err
		}
		member := CatalogTagMember{Resource: m.resource(item), SortKey: id, Certainty: "confirmed", IconStatus: icon.Status, IconMime: icon.Mime, IconWidth: icon.Width, IconHeight: icon.Height, IconRenderer: icon.RendererVersion, IconSHA256: icon.InputSHA256, IconReason: icon.Reason, Evidence: []CatalogTagMemberEvidence{}}
		for _, entry := range r.tag.Entries {
			if entry.TargetKind != "member" || entry.TargetID != id || entry.Operation != "add" {
				continue
			}
			if len(member.Evidence) >= catalogTagMemberEvidencePer {
				member.EvidenceTruncated = true
				break
			}
			d := r.tag.Definitions[entry.Definition]
			member.Evidence = append(member.Evidence, CatalogTagMemberEvidence{DefinitionID: NewScopedID("definition", m.Pack, d.Source+"\x00"+d.Path), SourceID: d.Source, SourceName: m.SourceNames[d.Source], DefinitionPath: d.Path, EntryOrdinal: entry.Position, NestedPath: "[]"})
		}
		out.Members = append(out.Members, member)
	}
	return out, nil
}

func (m *MemoryCatalog) annotations(key, view, cursor string, limit int) (out CatalogAnnotationPage, err error) {
	r := m.byKey(key)
	if r == nil {
		return out, ErrCatalogKeyNotFound
	}
	out = CatalogAnnotationPage{CatalogGenerationView: m.CatalogGenerationView, KeyID: key, View: view, Limit: limit}
	n := len(r.names)
	if view == "tags" {
		n = len(r.tags)
	}
	lo, hi, next, err := m.window(cursor, fmt.Sprint(key, view, limit), limit, n)
	if err != nil {
		return out, err
	}
	out.NextCursor, out.Total = next, int64(n)
	if view == "tags" {
		tags := []CatalogMembership{}
		for _, id := range r.tags[lo:hi] {
			if tag := m.find("tag", r.registry, id); tag != nil {
				tags = append(tags, CatalogMembership{ID: id, KeyID: tag.key, Certainty: "confirmed"})
			}
		}
		out.Tags = &tags
	} else {
		names := []CatalogTranslation{}
		for _, v := range r.names[lo:hi] {
			names = append(names, CatalogTranslation{Name: v.Name, Locale: v.Locale, Source: v.Source})
		}
		sort.Slice(names, func(i, j int) bool { return names[i].Locale < names[j].Locale })
		out.Names = &names
	}
	return out, nil
}
