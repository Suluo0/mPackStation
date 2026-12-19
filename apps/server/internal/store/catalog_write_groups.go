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
	catalogWriteTagPartial:                 25,
	catalogPinyinInsertSelect:              60,
	catalogPinyinSyllablesInsertSelect:     70,
	catalogWriteVerifiedFileObject:         60,
	catalogWriteAvailableFileLocation:      65,
	`INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,'')`:                                                                                                         10,
	`INSERT INTO catalog_entries(pack_id,generation_id,key_id,winner_definition_id,availability,completeness) VALUES(?,?,?,?,?,?)`:                                                                                     20,
	`INSERT INTO catalog_query_entries(pack_id,generation_id,key_id,kind,registry,resource_id,sort_key,resource_type,source_name,path,id_order,type_order,term_digest,term_owner) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`: 30,
	`UPDATE catalog_query_entries SET source_name=?,path=?,resource_type=? WHERE pack_id=? AND generation_id=? AND key_id=?`:                                                                                           31,
	`INSERT INTO catalog_definition_decisions(pack_id,generation_id,definition_id,key_id,decision,precedence,condition_result,reason) VALUES(?,?,?,?,'selected',0,'true','current source order')`:                      40,
	`INSERT INTO catalog_text_resolutions(pack_id,generation_id,key_id,role,requested_locale,text,resolved_locale,fallback_kind) VALUES(?,?,?,'display_name',?,?,?,'translation')`:                                     40,
	`INSERT OR IGNORE INTO catalog_recipe_bodies(sha256,raw_text,size_bytes) VALUES(?,?,?)`:                                                                                                                            40,
	`INSERT INTO catalog_recipe_body_bindings(pack_id,generation_id,key_id,id,sha256) VALUES(?,?,?,?,?)`:                                                                                                               50,
	`INSERT INTO catalog_recipe_presentations(pack_id,generation_id,key_id,presentation) VALUES(?,?,?,?)`:                                                                                                              50,
	`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,?,?,?,?,?,?)`:                                                                 50,
	`INSERT INTO catalog_query_terms(pack_id,generation_id,key_id,term_no,role,locale,value,normalized,grams,source_name) VALUES(?,?,?,?,'name',?,?,?,?,?)`:                                                            50,
	`INSERT INTO catalog_query_recipe_refs(pack_id,generation_id,recipe_key_id,ref_no,role,slot,alternative,ref_kind,target_id,count,certainty) VALUES(?,?,?,?,?,?,?,?,?,?,?)`:                                         50,
	`INSERT OR IGNORE INTO catalog_tag_members(pack_id,generation_id,tag_key_id,member_key_id,certainty) VALUES(?,?,?,?,?)`:                                                                                            50,
	`INSERT INTO catalog_tag_issues(pack_id,generation_id,id,tag_key_id,definition_id,code,detail) VALUES(?,?,?,?,?,'resolution_warning',?)`:                                                                           50,
	catalogWriteTagMemberEvidence: 60,
	`INSERT INTO catalog_icons(pack_id,generation_id,key_id,view_kind,status,file_id,width,height,mime,source_kind,renderer_version,input_sha256) VALUES(?,?,?,'inventory','ready',?,?,?,?,?,?,?)`:                                 70,
	`INSERT INTO catalog_icons(pack_id,generation_id,key_id,view_kind,status,file_id,width,height,mime,source_kind,renderer_version,input_sha256,reason) VALUES(?,?,?,'inventory','missing',NULL,NULL,NULL,NULL,'model',?,NULL,?)`: 70,
	`INSERT OR IGNORE INTO catalog_icon_inputs(pack_id,generation_id,key_id,view_kind,definition_id,role) VALUES(?,?,?,'inventory',?,'model')`:                                                                                     80,
}

const catalogWriteTagMemberEvidence = `INSERT OR IGNORE INTO catalog_tag_member_evidence(pack_id,generation_id,id,tag_key_id,member_key_id,definition_id,entry_ordinal) VALUES(?,?,?,?,?,?,0)`

const (
	catalogWriteTagPartialPrefix = `WITH tags(pack_id,generation_id,key_id) AS (VALUES`
	catalogWriteTagPartialSuffix = `) UPDATE catalog_entries SET completeness='partial' WHERE (pack_id,generation_id,key_id) IN (SELECT pack_id,generation_id,key_id FROM tags)`
	catalogWriteTagPartial       = catalogWriteTagPartialPrefix + `(?,?,?)` + catalogWriteTagPartialSuffix

	catalogPinyinInsertPrefix = `WITH labels(pack_id,generation_id,key_id,locale,full_text,initials,grams) AS (VALUES`
	catalogPinyinInsertSuffix = `) INSERT INTO catalog_query_pinyin(term_id,pack_id,generation_id,key_id,full_text,initials,grams)
 SELECT t.id,t.pack_id,t.generation_id,t.key_id,l.full_text,l.initials,l.grams
 FROM labels l CROSS JOIN catalog_query_terms t
 WHERE t.pack_id=l.pack_id AND t.generation_id=l.generation_id AND t.key_id=l.key_id AND t.role='name' AND t.locale=l.locale`
	catalogPinyinInsertSelect = catalogPinyinInsertPrefix + `(?,?,?,?,?,?,?)` + catalogPinyinInsertSuffix

	catalogPinyinSyllablesPrefix = `WITH labels(pack_id,generation_id,key_id,locale,syllables) AS (VALUES`
	catalogPinyinSyllablesSuffix = `) INSERT INTO catalog_query_pinyin_syllables(term_id,pack_id,generation_id,syllable_no,syllable,first_letter)
 SELECT t.id,t.pack_id,t.generation_id,s.key,s.value,substr(s.value,1,1)
 FROM labels l CROSS JOIN catalog_query_terms t CROSS JOIN json_each(l.syllables) s
 WHERE t.pack_id=l.pack_id AND t.generation_id=l.generation_id AND t.key_id=l.key_id AND t.role='name' AND t.locale=l.locale`
	catalogPinyinSyllablesInsertSelect = catalogPinyinSyllablesPrefix + `(?,?,?,?,?)` + catalogPinyinSyllablesSuffix

	catalogWriteFileObjectPrefix      = `INSERT INTO file_objects(id,sha256,sha1,size_bytes,media_type,created_at) VALUES`
	catalogWriteFileObjectConflict    = ` ON CONFLICT(id) DO UPDATE SET sha1=CASE WHEN file_objects.sha1 IS NULL AND `
	catalogWriteFileObjectConflictEnd = ` THEN excluded.sha1 ELSE file_objects.sha1 END
 WHERE file_objects.sha256=excluded.sha256 AND file_objects.size_bytes=excluded.size_bytes
 AND (file_objects.sha1 IS NULL OR excluded.sha1 IS NULL OR lower(file_objects.sha1)=lower(excluded.sha1))`
	catalogWriteVerifiedFileObjectSuffix = catalogWriteFileObjectConflict + `1` + catalogWriteFileObjectConflictEnd
	catalogWriteVerifiedFileObject       = catalogWriteFileObjectPrefix + `(?,?,?,?,?,?)` + catalogWriteVerifiedFileObjectSuffix

	catalogWriteFileLocationPrefix    = `INSERT INTO file_locations(file_id,location,availability,verified_at) VALUES`
	catalogWriteFileLocationSuffix    = ` ON CONFLICT(file_id,location) DO UPDATE SET availability=excluded.availability,verified_at=excluded.verified_at`
	catalogWriteAvailableFileLocation = catalogWriteFileLocationPrefix + `(?,?,'available',?)` + catalogWriteFileLocationSuffix
)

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
			ra := catalogWriteOrder[run[a].query]
			rb := catalogWriteOrder[run[b].query]
			if ra != rb {
				return ra < rb
			}
			return run[a].query < run[b].query
		})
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
	return 0, false
}

// Combine consecutive reviewed set writes and independent VALUES inserts.
// Each row still passes the original foreign keys and triggers, and a group
// stays within the byte budget of its original queue batch.
func catalogWriteGroup(operations []catalogWriteOperation) (catalogWriteOperation, int) {
	first := operations[0]
	if first.apply != nil || len(first.args) == 0 {
		return first, 1
	}
	var prefix, tuple, suffix string
	switch first.query {
	case catalogPinyinInsertSelect:
		prefix, tuple, suffix = catalogPinyinInsertPrefix, `(?,?,?,?,?,?,?)`, catalogPinyinInsertSuffix
	case catalogPinyinSyllablesInsertSelect:
		prefix, tuple, suffix = catalogPinyinSyllablesPrefix, `(?,?,?,?,?)`, catalogPinyinSyllablesSuffix
	case catalogWriteVerifiedFileObject:
		prefix, tuple, suffix = catalogWriteFileObjectPrefix, `(?,?,?,?,?,?)`, catalogWriteVerifiedFileObjectSuffix
	case catalogWriteAvailableFileLocation:
		prefix, tuple, suffix = catalogWriteFileLocationPrefix, `(?,?,'available',?)`, catalogWriteFileLocationSuffix
	case catalogWriteTagPartial:
		prefix, tuple, suffix = catalogWriteTagPartialPrefix, `(?,?,?)`, catalogWriteTagPartialSuffix
	default:
		position := strings.Index(first.query, " VALUES(")
		if !strings.HasPrefix(first.query, "INSERT ") || position < 0 || !strings.HasSuffix(first.query, ")") {
			return first, 1
		}
		prefix, tuple = first.query[:position+7], first.query[position+7:]
	}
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
	return catalogWriteOperation{query: prefix + strings.Join(tuples, ",") + suffix, args: args}, count
}
