-- Derived, versioned phonetic projections. Real name terms remain the only
-- display-name authority, with cascading lifetime and synchronized FTS.
CREATE TABLE catalog_query_pinyin (
 term_id INTEGER PRIMARY KEY,
 pack_id TEXT NOT NULL, generation_id TEXT NOT NULL, key_id TEXT NOT NULL,
 full_text TEXT NOT NULL, initials TEXT NOT NULL, grams TEXT NOT NULL,
 FOREIGN KEY(term_id) REFERENCES catalog_query_terms(id) ON DELETE CASCADE,
 FOREIGN KEY(pack_id,generation_id,key_id) REFERENCES catalog_query_entries(pack_id,generation_id,key_id) ON DELETE CASCADE
);
CREATE VIRTUAL TABLE catalog_pinyin_fts USING fts5(grams,content='catalog_query_pinyin',content_rowid='term_id',tokenize='ascii');
CREATE TRIGGER catalog_pinyin_insert AFTER INSERT ON catalog_query_pinyin
BEGIN INSERT INTO catalog_pinyin_fts(rowid,grams) VALUES(NEW.term_id,NEW.grams); END;
CREATE TRIGGER catalog_pinyin_delete AFTER DELETE ON catalog_query_pinyin
BEGIN INSERT INTO catalog_pinyin_fts(catalog_pinyin_fts,rowid,grams) VALUES('delete',OLD.term_id,OLD.grams); END;
CREATE TRIGGER catalog_pinyin_update AFTER UPDATE ON catalog_query_pinyin
BEGIN
 INSERT INTO catalog_pinyin_fts(catalog_pinyin_fts,rowid,grams) VALUES('delete',OLD.term_id,OLD.grams);
 INSERT INTO catalog_pinyin_fts(rowid,grams) VALUES(NEW.term_id,NEW.grams);
END;
CREATE TRIGGER catalog_pinyin_scope_guard BEFORE INSERT ON catalog_query_pinyin
WHEN NOT EXISTS(SELECT 1 FROM catalog_query_terms t WHERE t.id=NEW.term_id AND t.pack_id=NEW.pack_id AND t.generation_id=NEW.generation_id AND t.key_id=NEW.key_id AND t.role='name')
BEGIN SELECT RAISE(ABORT,'pinyin term scope mismatch'); END;
CREATE TRIGGER catalog_pinyin_identity_guard BEFORE UPDATE OF term_id,pack_id,generation_id,key_id ON catalog_query_pinyin
BEGIN SELECT RAISE(ABORT,'pinyin identity is immutable'); END;
CREATE TABLE catalog_query_pinyin_syllables (
 term_id INTEGER NOT NULL, pack_id TEXT NOT NULL, generation_id TEXT NOT NULL,
 syllable_no INTEGER NOT NULL CHECK(syllable_no>=0),
 syllable TEXT NOT NULL CHECK(length(syllable)>0),
 first_letter TEXT NOT NULL CHECK(length(first_letter)=1),
 PRIMARY KEY(term_id,syllable_no),
 FOREIGN KEY(term_id) REFERENCES catalog_query_pinyin(term_id) ON DELETE CASCADE
);
CREATE INDEX catalog_pinyin_seed ON catalog_query_pinyin_syllables(pack_id,generation_id,first_letter,term_id,syllable_no);
CREATE TRIGGER catalog_pinyin_syllable_scope_guard BEFORE INSERT ON catalog_query_pinyin_syllables
WHEN NOT EXISTS(SELECT 1 FROM catalog_query_pinyin p WHERE p.term_id=NEW.term_id AND p.pack_id=NEW.pack_id AND p.generation_id=NEW.generation_id)
BEGIN SELECT RAISE(ABORT,'pinyin syllable scope mismatch'); END;
CREATE TRIGGER catalog_pinyin_syllable_identity_guard BEFORE UPDATE ON catalog_query_pinyin_syllables
BEGIN SELECT RAISE(ABORT,'pinyin syllable is immutable'); END;
