package service

// catalogTagConceptVersion tracks the verified concept expansion shared with the
// frontend. Order is significant for ambiguous distance-one misspellings.
const catalogTagConceptVersion = "frontend-tag-concepts-v1"

type tagConcept struct {
	name string
	tags []string
}

var tagConcepts = []tagConcept{
	{"tools", []string{"minecraft:pickaxes", "minecraft:axes", "minecraft:hoes", "minecraft:swords", "minecraft:shovels"}},
	{"工具", []string{"minecraft:pickaxes", "minecraft:axes", "minecraft:hoes", "minecraft:swords", "minecraft:shovels"}},
	{"swords", []string{"minecraft:swords"}},
	{"axes", []string{"minecraft:axes"}},
	{"pickaxes", []string{"minecraft:pickaxes"}},
	{"镐", []string{"minecraft:pickaxes"}},
	{"斧", []string{"minecraft:axes"}},
	{"剑", []string{"minecraft:swords"}},
	{"armor", []string{"minecraft:head_armor", "minecraft:chest_armor", "minecraft:leg_armor", "minecraft:foot_armor"}},
	{"盔甲", []string{"minecraft:head_armor", "minecraft:chest_armor", "minecraft:leg_armor", "minecraft:foot_armor"}},
}

// TagConcept expands exact concept names and the existing distance-one typo
// rule. Raw tag-ID matching still applies in addition to these concepts.
func catalogTagConcept(query string) []string {
	for _, concept := range tagConcepts {
		if concept.name == query {
			return append([]string(nil), concept.tags...)
		}
	}
	q := []rune(query)
	if len(q) < 3 {
		return nil
	}
	for _, concept := range tagConcepts {
		if distanceOne(q, []rune(concept.name)) {
			return append([]string(nil), concept.tags...)
		}
	}
	return nil
}

func distanceOne(a, b []rune) bool {
	if len(a) > len(b)+1 || len(b) > len(a)+1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if len(a) == len(b) {
			i++
			j++
		} else if len(a) > len(b) {
			i++
		} else {
			j++
		}
	}
	if i < len(a) || j < len(b) {
		edits++
	}
	return edits <= 1
}
