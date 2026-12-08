-- Immutable query projections of the existing published generation. No body
-- copy and no second catalog authority: every row belongs to catalog_entries.
ALTER TABLE catalog_generations ADD COLUMN query_version TEXT NOT NULL DEFAULT '';
CREATE TABLE catalog_query_entries (
 pack_id TEXT NOT NULL, generation_id TEXT NOT NULL, key_id TEXT NOT NULL,
 kind TEXT NOT NULL, registry TEXT NOT NULL, resource_id TEXT NOT NULL,
 sort_key TEXT NOT NULL, resource_type TEXT NOT NULL DEFAULT '',
 source_name TEXT NOT NULL DEFAULT '', path TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(pack_id,generation_id,key_id),
 FOREIGN KEY(pack_id,generation_id,key_id) REFERENCES catalog_entries(pack_id,generation_id,key_id) ON DELETE CASCADE
);
CREATE INDEX catalog_query_browse ON catalog_query_entries(pack_id,generation_id,kind,registry,sort_key,key_id);
CREATE INDEX catalog_query_all_browse ON catalog_query_entries(pack_id,generation_id,sort_key,key_id);
CREATE INDEX catalog_query_kind_browse ON catalog_query_entries(pack_id,generation_id,kind,sort_key,key_id);
CREATE TABLE catalog_query_terms (
 id INTEGER PRIMARY KEY,
 pack_id TEXT NOT NULL, generation_id TEXT NOT NULL, key_id TEXT NOT NULL,
 term_no INTEGER NOT NULL CHECK(term_no>=0),
 role TEXT NOT NULL CHECK(role IN('id','name')),
 locale TEXT NOT NULL, value TEXT NOT NULL, normalized TEXT NOT NULL, grams TEXT NOT NULL,
 UNIQUE(pack_id,generation_id,key_id,term_no),
 UNIQUE(pack_id,generation_id,key_id,role,locale),
 FOREIGN KEY(pack_id,generation_id,key_id) REFERENCES catalog_query_entries(pack_id,generation_id,key_id) ON DELETE CASCADE
);
-- ASCII-encoded rune grams preserve Chinese short words and punctuation. FTS
-- compresses postings; source labels remain ordinary scoped rows with FKs.
CREATE VIRTUAL TABLE catalog_query_fts USING fts5(grams,content='catalog_query_terms',content_rowid='id',tokenize='ascii');
CREATE TRIGGER catalog_query_term_insert AFTER INSERT ON catalog_query_terms
BEGIN INSERT INTO catalog_query_fts(rowid,grams) VALUES(NEW.id,NEW.grams); END;
CREATE TRIGGER catalog_query_term_delete AFTER DELETE ON catalog_query_terms
BEGIN INSERT INTO catalog_query_fts(catalog_query_fts,rowid,grams) VALUES('delete',OLD.id,OLD.grams); END;
CREATE TRIGGER catalog_query_term_update AFTER UPDATE ON catalog_query_terms
BEGIN
 INSERT INTO catalog_query_fts(catalog_query_fts,rowid,grams) VALUES('delete',OLD.id,OLD.grams);
 INSERT INTO catalog_query_fts(rowid,grams) VALUES(NEW.id,NEW.grams);
END;
CREATE TABLE catalog_query_recipe_refs (
 pack_id TEXT NOT NULL, generation_id TEXT NOT NULL, recipe_key_id TEXT NOT NULL,
 ref_no INTEGER NOT NULL CHECK(ref_no>=0),
 role TEXT NOT NULL CHECK(role IN('input','output','mention')),
 slot INTEGER NOT NULL, alternative INTEGER NOT NULL, ref_kind TEXT NOT NULL,
 target_id TEXT NOT NULL, count INTEGER NOT NULL CHECK(count>=0), certainty TEXT NOT NULL,
 PRIMARY KEY(pack_id,generation_id,recipe_key_id,ref_no),
 FOREIGN KEY(pack_id,generation_id,recipe_key_id) REFERENCES catalog_query_entries(pack_id,generation_id,key_id) ON DELETE CASCADE
);
CREATE INDEX catalog_query_recipe_reverse ON catalog_query_recipe_refs(pack_id,generation_id,ref_kind,target_id,role,recipe_key_id);
CREATE INDEX catalog_query_tag_reverse ON catalog_tag_members(pack_id,generation_id,member_key_id,tag_key_id);
