package service

import (
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// ParseCatalogFilters decodes the existing workbench's f=value:on grammar.
// Disabled/malformed entries are ignored as in parseFilterSpec; total input and
// active predicates are bounded. Semantic execution stays in the SQL adapter.
func ParseCatalogFilters(raw string) ([]resourcefs.Filter, error) {
	if len(raw) > 4096 || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return nil, ErrInvalidArgument
	}
	filters := []resourcefs.Filter{}
	for _, part := range strings.Split(raw, ",") {
		last := strings.LastIndex(part, ":")
		if last < 0 || part[last+1:] != "1" {
			continue
		}
		value := strings.TrimSpace(part[:last])
		if value == "" {
			continue
		}
		field := "text"
		if value[0] == '#' {
			field = "tag"
			value = value[1:]
		} else if value[0] == '@' {
			field = "namespace"
			value = value[1:]
		}
		if value == "" {
			continue
		}
		filters = append(filters, resourcefs.Filter{Field: field, Text: value})
		if len(filters) > 16 {
			return nil, ErrInvalidArgument
		}
	}
	return filters, nil
}

// Domain aliases are resolved by service, never invented by the generic module
// or SQL store. Copy the slice so request normalization cannot mutate a caller.
func catalogExpandFilterConcepts(q resourcefs.Query) resourcefs.Query {
	q.Aliases = nil
	if text := strings.TrimSpace(q.Text); strings.HasPrefix(text, "#") {
		q.Aliases = catalogTagConcept(strings.ToLower(strings.TrimSpace(text[1:])))
	}
	q.Filters = append([]resourcefs.Filter(nil), q.Filters...)
	for i, filter := range q.Filters {
		filter.Aliases = nil
		if filter.Field == "tag" {
			filter.Aliases = catalogTagConcept(strings.ToLower(strings.TrimSpace(filter.Text)))
		}
		q.Filters[i] = filter
	}
	return q
}
