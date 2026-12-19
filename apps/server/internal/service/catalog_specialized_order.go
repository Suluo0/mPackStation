package service

import (
	"encoding/json"
	"sort"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

// Language files overlay individual keys. Equal strings need no precedence
// evidence, while a conflict requires all competing sources to be comparable.
func resolveCatalogLanguage(values []catalogLanguage) (catalogLanguage, bool) {
	if len(values) == 0 {
		return catalogLanguage{}, false
	}
	winner := values[0]
	identical := true
	for _, value := range values[1:] {
		identical = identical && value.value == winner.value
		if value.source < winner.source {
			winner = value
		}
	}
	if identical {
		return winner, true
	}
	for _, value := range values {
		if !value.order.Known || value.order.Scheme == "" || value.order.Scheme != winner.order.Scheme {
			return catalogLanguage{}, false
		}
		if value.order.Rank > winner.order.Rank {
			winner = value
		}
	}
	for _, value := range values {
		if value.order.Rank != winner.order.Rank {
			continue
		}
		if value.value != winner.value {
			return catalogLanguage{}, false
		}
		if value.source < winner.source {
			winner = value
		}
	}
	return winner, true
}

// Plain additions at the same rank commute. A replace or removal must still
// have a strictly ordered position relative to every other contributor.
func orderCatalogTagDefinitions(tag *store.CatalogTag, orders []catalogresolver.SourceOrder, decoded ...map[string]segmentTag) bool {
	if len(tag.Definitions) < 2 {
		return true
	}
	destructive := make(map[int]bool)
	for i, definition := range tag.Definitions {
		if len(decoded) > 0 {
			if fact, ok := decoded[0][definition.Source+"\x00"+definition.Path]; ok {
				if fact.Replace {
					destructive[i] = true
				}
				for _, entry := range fact.Entries {
					if entry.Operation == "remove" {
						destructive[i] = true
					}
				}
				continue
			}
		}
		var body struct {
			Replace bool
			Remove  []json.RawMessage
		}
		if json.Unmarshal(definition.Payload, &body) == nil && (body.Replace || len(body.Remove) > 0) {
			destructive[i] = true
		}
	}
	if len(destructive) == 0 {
		return true
	}
	indices := make([]int, len(orders))
	ranks := make(map[int64]bool, len(orders))
	comparable := len(orders) == len(tag.Definitions)
	for i, order := range orders {
		previousDestructive, tied := ranks[order.Rank]
		comparable = comparable && order.Known && order.Scheme != "" && order.Scheme == orders[0].Scheme &&
			(!tied || (!previousDestructive && !destructive[i]))
		indices[i] = i
		ranks[order.Rank] = destructive[i]
	}
	if !comparable {
		catalogDiagnostic(tag, "多来源标签的覆盖或移除需要已确认的加载顺序")
		return false
	}
	sort.SliceStable(indices, func(i, j int) bool { return orders[indices[i]].Rank < orders[indices[j]].Rank })
	sorted := make([]store.CatalogDefinition, len(indices))
	for i, index := range indices {
		sorted[i] = tag.Definitions[index]
	}
	tag.Definitions = sorted
	return true
}
