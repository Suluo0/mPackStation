package store

import (
	"sort"
	"strings"
)

const catalogWriteQualifiedContentKey = `INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,?)`
const catalogWriteSelectedDefinitionDecision = `INSERT INTO catalog_definition_decisions(pack_id,generation_id,definition_id,key_id,decision,precedence,condition_result,reason) VALUES(?,?,?,?,'selected',NULL,'true',?)`

// catalogWriteOrder applies only to SQL templates emitted by the generation
// publisher. Keep exact templates here: unfamiliar SQL remains an ordering
// barrier until its dependencies have been reviewed.
var catalogWriteOrder = map[string]int{
	catalogWriteQualifiedContentKey:        10,
	catalogWriteSelectedDefinitionDecision: 40,
	`INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,'')`:                                                                                                                     10,
	`INSERT INTO catalog_entries(pack_id,generation_id,key_id,winner_definition_id,availability,completeness) VALUES(?,?,?,?,?,?)`:                                                                                                 20,
	`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`:                                        30,
	`UPDATE catalog_query_entries SET source_name=?,path=?,resource_type=? WHERE pack_id=? AND generation_id=? AND key_id=?`:                                                                                                       31,
	`INSERT INTO catalog_definition_decisions(pack_id,generation_id,definition_id,key_id,decision,precedence,condition_result,reason) VALUES(?,?,?,?,'selected',0,'true','current source order')`:                                  40,
	`INSERT INTO catalog_text_resolutions(pack_id,generation_id,key_id,role,requested_locale,text,resolved_locale,fallback_kind) VALUES(?,?,?,'display_name',?,?,?,'translation')`:                                                 40,
	`INSERT OR IGNORE INTO catalog_recipe_bodies(sha256,raw_text,size_bytes) VALUES(?,?,?)`:                                                                                                                                        40,
	`INSERT INTO catalog_recipe_body_bindings(pack_id,generation_id,key_id,id,sha256) VALUES(?,?,?,?,?)`:                                                                                                                           50,
	`INSERT INTO catalog_recipe_presentations(pack_id,generation_id,key_id,presentation) VALUES(?,?,?,?)`:                                                                                                                          50,
	`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,?,?,?,?,?,?)`:                                                                             50,
	`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,'name',?,?,?,?,?)`:                                                                        50,
	`INSERT INTO catalog_query_recipe_refs(pack_id,generation_id,recipe_key_id,ref_no,role,slot,alternative,ref_kind,target_id,count,certainty) VALUES(?,?,?,?,?,?,?,?,?,?,?)`:                                                     50,
	`INSERT OR IGNORE INTO catalog_tag_members(pack_id,generation_id,tag_key_id,member_key_id,certainty) VALUES(?,?,?,?,?)`:                                                                                                        50,
	`INSERT INTO catalog_tag_issues(pack_id,generation_id,id,tag_key_id,definition_id,code,detail) VALUES(?,?,?,?,?,'resolution_warning',?)`:                                                                                       50,
	`INSERT INTO catalog_tag_member_evidence(pack_id,generation_id,id,tag_key_id,member_key_id,definition_id,entry_ordinal) VALUES(?,?,?,?,?,?,0)`:                                                                                 60,
	`INSERT INTO catalog_icons(pack_id,generation_id,key_id,view_kind,status,file_id,width,height,mime,source_kind,renderer_version,input_sha256) VALUES(?,?,?,'inventory','ready',?,?,?,?,?,?,?)`:                                 70,
	`INSERT INTO catalog_icons(pack_id,generation_id,key_id,view_kind,status,file_id,width,height,mime,source_kind,renderer_version,input_sha256,reason) VALUES(?,?,?,'inventory','missing',NULL,NULL,NULL,NULL,'model',?,NULL,?)`: 70,
	`INSERT OR IGNORE INTO catalog_icon_inputs(pack_id,generation_id,key_id,view_kind,definition_id,role) VALUES(?,?,?,'inventory',?,'model')`:                                                                                     80,
}

const catalogPinyinInsertSelect = `INSERT INTO catalog_query_pinyin(term_id,pack_id,generation_id,key_id,full_text,initials,grams) SELECT id,pack_id,generation_id,key_id,?,?,? FROM catalog_query_terms WHERE pack_id=? AND generation_id=? AND key_id=? AND role='name' AND locale=?`

// catalogWriteOrderGroups returns a reordered copy of one already bounded
// writer batch. Only reviewed publisher SQL templates participate. Unknown SQL
// and callbacks split runs and retain their exact position.
func catalogWriteOrderGroups(operations []catalogWriteOperation) []catalogWriteOperation {
	result := make([]catalogWriteOperation, 0, len(operations))
	for i := 0; i < len(operations); {
		if _, ok := catalogWriteOperationRank(operations[i]); !ok {
			result = append(result, operations[i])
			i++
			continue
		}
		end := i + 1
		for end < len(operations) {
			if _, ok := catalogWriteOperationRank(operations[end]); !ok {
				break
			}
			end++
		}
		run := append([]catalogWriteOperation(nil), operations[i:end]...)
		sort.SliceStable(run, func(a, b int) bool {
			ra, _ := catalogWriteOperationRank(run[a])
			rb, _ := catalogWriteOperationRank(run[b])
			if ra != rb {
				return ra < rb
			}
			return run[a].query < run[b].query
		})
		run = catalogMergePinyinInsertSelects(run)
		result = append(result, run...)
		i = end
	}
	return result
}

func catalogWriteOperationRank(operation catalogWriteOperation) (int, bool) {
	if operation.apply != nil {
		return 0, false
	}
	if rank, ok := catalogWriteOrder[operation.query]; ok {
		return rank, len(operation.args) == strings.Count(operation.query, "?")
	}
	if operation.query == catalogPinyinInsertSelect && len(operation.args) == 7 {
		return 60, true
	}
	if count, ok := catalogPinyinSyllableCount(operation.query); ok && len(operation.args) == 3*count+4 {
		return 70, true
	}
	return 0, false
}

func catalogPinyinSyllableCount(query string) (int, bool) {
	const prefix = "WITH syllables(ordinal,value,initial) AS (VALUES "
	const suffix = ")\n INSERT INTO catalog_query_pinyin_syllables(term_id,pack_id,generation_id,syllable_no,syllable,first_letter)\n SELECT t.id,t.pack_id,t.generation_id,s.ordinal,s.value,s.initial FROM catalog_query_terms t CROSS JOIN syllables s\n WHERE t.pack_id=? AND t.generation_id=? AND t.key_id=? AND t.role='name' AND t.locale=?"
	if !strings.HasPrefix(query, prefix) || !strings.HasSuffix(query, suffix) {
		return 0, false
	}
	values := strings.TrimSuffix(strings.TrimPrefix(query, prefix), suffix)
	if values == "" {
		return 0, false
	}
	count := strings.Count(values, "(?,?,?)")
	if count == 0 || strings.ReplaceAll(values, "(?,?,?)", "") != strings.Repeat(",", count-1) {
		return 0, false
	}
	return count, true
}

func catalogMergePinyinInsertSelects(operations []catalogWriteOperation) []catalogWriteOperation {
	result := make([]catalogWriteOperation, 0, len(operations))
	for i := 0; i < len(operations); {
		if operations[i].query != catalogPinyinInsertSelect {
			result = append(result, operations[i])
			i++
			continue
		}
		end := i + 1
		perOperation := len(operations[i].args)
		if perOperation == 0 {
			result = append(result, operations[i])
			i++
			continue
		}
		limit := min(64, 900/perOperation)
		for end < len(operations) && end-i < limit && operations[end].query == catalogPinyinInsertSelect && len(operations[end].args) == perOperation {
			end++
		}
		count := end - i
		if count == 1 {
			result = append(result, operations[i])
			i = end
			continue
		}
		const selectMarker = " SELECT "
		selectAt := strings.Index(operations[i].query, selectMarker)
		if selectAt < 0 {
			result = append(result, operations[i])
			i++
			continue
		}
		prefix, selectSQL := operations[i].query[:selectAt], operations[i].query[selectAt+len(selectMarker):]
		args := make([]any, 0, (end-i)*len(operations[i].args))
		for j := i; j < end; j++ {
			args = append(args, operations[j].args...)
		}
		result = append(result, catalogWriteOperation{query: prefix + " " + strings.Join(repeatString("SELECT "+selectSQL, count), " UNION ALL "), args: args, logicalOperations: count})
		i = end
	}
	return result
}

func repeatString(value string, count int) []string {
	values := make([]string, count)
	for i := range values {
		values[i] = value
	}
	return values
}

// Coalesce only consecutive, independent VALUES inserts. Never reorder parent
// and child writes, combine callbacks, or turn INSERT SELECT into VALUES.
// Each row still passes the original foreign keys and triggers. A failure
// rolls back the same transaction; no group crosses the queue's byte budget.
func catalogWriteGroup(operations []catalogWriteOperation) (catalogWriteOperation, int) {
	first := operations[0]
	if first.apply != nil || !strings.HasPrefix(first.query, "INSERT ") {
		return first, 1
	}
	position := strings.Index(first.query, " VALUES(")
	if position < 0 || !strings.HasSuffix(first.query, ")") || len(first.args) == 0 {
		return first, 1
	}
	prefix, tuple := first.query[:position+7], first.query[position+7:]
	// Bound SQL size and parameters even on older SQLite builds (999 bindings).
	limit := min(64, 900/len(first.args))
	count := 1
	for count < min(limit, len(operations)) {
		next := operations[count]
		if next.apply != nil || next.query != first.query || len(next.args) != len(first.args) {
			break
		}
		count++
	}
	if count == 1 {
		return first, 1
	}
	args := make([]any, 0, len(first.args)*count)
	tuples := make([]string, count)
	for i := 0; i < count; i++ {
		tuples[i] = tuple
		args = append(args, operations[i].args...)
	}
	return catalogWriteOperation{query: prefix + strings.Join(tuples, ","), args: args}, count
}
