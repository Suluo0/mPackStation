package mountedindex

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"

	"mpackstation/internal/catalogrecipe"
	"mpackstation/internal/workgate"
)

const (
	recipeTagFileBytes   = 1 << 20
	recipeTagSourceBytes = 16 << 20
	recipeTagSourceEdges = 250000
	recipeTagQuerySteps  = 1 << 20
	recipeTagQueryTags   = 2048
)

var recipeRelationTagPath = regexp.MustCompile(`^data/([a-z0-9_.-]+)/tags/items?/([a-z0-9_./-]+)\.json$`)

// Parents indexes an exact item or nested #tag by the enclosing tag IDs.
// Blocked records declarations whose effective additions depend on load order
// or unsupported semantics. One such declaration blocks the tag across sources.
type recipeRelationTagIndex struct {
	Parents map[string][]string
	Blocked map[string]bool
}

func scanRecipeRelationTags(ctx context.Context, session *archiveSession) (recipeRelationTagIndex, error) {
	index := recipeRelationTagIndex{Parents: map[string][]string{}, Blocked: map[string]bool{}}
	paths := make([]string, 0)
	for path, entry := range session.entries {
		if err := workgate.Checkpoint(ctx); err != nil {
			return recipeRelationTagIndex{}, err
		}
		if !entry.FileInfo().IsDir() && recipeRelationTagPath.MatchString(path) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	var bytes uint64
	edges := 0
	for _, path := range paths {
		if err := workgate.Checkpoint(ctx); err != nil {
			return recipeRelationTagIndex{}, err
		}
		parts := recipeRelationTagPath.FindStringSubmatch(path)
		tag := "#" + parts[1] + ":" + parts[2]
		entry := session.entries[path]
		if session.ambiguous[path] || len(tag) > 512 || entry.UncompressedSize64 > recipeTagFileBytes {
			index.Blocked[tag] = true
			continue
		}
		if entry.UncompressedSize64 > recipeTagSourceBytes-bytes {
			return recipeRelationTagIndex{}, catalogrecipe.ErrBudget
		}
		bytes += entry.UncompressedSize64
		body, err := readArchiveEntry(ctx, entry)
		if err != nil {
			return recipeRelationTagIndex{}, err
		}
		values, static := staticRecipeTagValues(body)
		if !static {
			index.Blocked[tag] = true
			continue
		}
		for _, value := range values {
			edges++
			if edges > recipeTagSourceEdges {
				return recipeRelationTagIndex{}, catalogrecipe.ErrBudget
			}
			list := index.Parents[value]
			if len(list) == 0 || list[len(list)-1] != tag {
				index.Parents[value] = append(list, tag)
			}
		}
	}
	return index, nil
}

// staticRecipeTagValues accepts the order-independent part of the item-tag
// format. Optional direct item entries need a runtime registry check to prove
// membership. Optional nested references can be followed from a proven child.
func staticRecipeTagValues(body []byte) ([]string, bool) {
	object, ok := recipeTagObject(body)
	if !ok {
		return nil, false
	}
	for field, raw := range object {
		switch field {
		case "values":
		case "replace":
			if !bytes.Equal(bytes.TrimSpace(raw), []byte("false")) {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	raw := bytes.TrimSpace(object["values"])
	if len(raw) == 0 || raw[0] != '[' {
		return nil, false
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil || len(values) > 16384 {
		return nil, false
	}
	result := make([]string, 0, len(values))
	for _, raw := range values {
		raw = bytes.TrimSpace(raw)
		var id string
		optional := false
		if len(raw) > 0 && raw[0] == '"' {
			if json.Unmarshal(raw, &id) != nil {
				return nil, false
			}
		} else {
			entry, ok := recipeTagObject(raw)
			if !ok || json.Unmarshal(entry["id"], &id) != nil {
				return nil, false
			}
			for field, value := range entry {
				switch field {
				case "id":
				case "required":
					switch string(bytes.TrimSpace(value)) {
					case "true":
					case "false":
						optional = true
					default:
						return nil, false
					}
				default:
					return nil, false
				}
			}
		}
		nested := strings.HasPrefix(id, "#")
		name := strings.TrimPrefix(id, "#")
		if !strings.Contains(name, ":") {
			name = "minecraft:" + name
		}
		if nested {
			name = "#" + name
		}
		if len(name) > 512 || !recipeRelationItem.MatchString(strings.TrimPrefix(name, "#")) {
			return nil, false
		}
		if nested || !optional {
			result = append(result, name)
		}
	}
	return result, true
}

// Duplicate object keys can conceal a replacement or unsupported declaration.
func recipeTagObject(body []byte) (map[string]json.RawMessage, bool) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || fields[key] != nil {
			return nil, false
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return nil, false
		}
		fields[key] = raw
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return fields, true
}

// Probe only the reverse edges reached from the selected item. Every reached
// tag must lack unsafe declarations in all selected, verified sources.
func recipeRelationTagsContaining(ctx context.Context, indices []recipeRelationTagIndex, item string) ([]string, error) {
	reached := []string{item}
	seen := make(map[string]bool)
	steps := 0
	check := func() error {
		steps++
		if steps > recipeTagQuerySteps {
			return catalogrecipe.ErrBudget
		}
		return ctx.Err()
	}
	for i := 0; i < len(reached); i++ {
		for _, index := range indices {
			if err := check(); err != nil {
				return nil, err
			}
			for _, tag := range index.Parents[reached[i]] {
				if err := check(); err != nil {
					return nil, err
				}
				if seen[tag] {
					continue
				}
				if len(seen) >= recipeTagQueryTags {
					return nil, catalogrecipe.ErrBudget
				}
				seen[tag] = true
				blocked := false
				for _, source := range indices {
					if err := check(); err != nil {
						return nil, err
					}
					if source.Blocked[tag] {
						blocked = true
						break
					}
				}
				if !blocked {
					reached = append(reached, tag)
				}
			}
		}
	}
	result := reached[1:]
	slices.Sort(result)
	return result, ctx.Err()
}

// Preserve source-local path order and count each recipe once even if it
// declares both the exact item and one or more of the item's tags as inputs.
func recipeRelationPostingUnion(ctx context.Context, relationMap map[string][]uint32, key, role string, tags []string) ([]uint32, error) {
	direct := relationMap[key]
	if len(tags) == 0 {
		return direct, ctx.Err()
	}
	unique := make(map[uint32]struct{}, len(direct))
	add := func(postings []uint32) error {
		for i, ordinal := range postings {
			if i%256 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			unique[ordinal] = struct{}{}
		}
		return nil
	}
	if err := add(direct); err != nil {
		return nil, err
	}
	for _, tag := range tags {
		if err := add(relationMap[recipeRelationKey(role, tag)]); err != nil {
			return nil, err
		}
	}
	ordered := make([]uint32, 0, len(unique))
	for ordinal := range unique {
		ordered = append(ordered, ordinal)
	}
	slices.Sort(ordered)
	return ordered, ctx.Err()
}
