-- An immutable generation may borrow search, pinyin and ordering rows from
-- one complete projection in the same pack. Old entries remain self-contained.
ALTER TABLE catalog_query_entries ADD COLUMN term_digest BLOB CHECK(term_digest IS NULL OR length(term_digest)=32);
ALTER TABLE catalog_query_entries ADD COLUMN term_owner TEXT;
ALTER TABLE catalog_generations ADD COLUMN superseded_at INTEGER;
ALTER TABLE catalog_generations ADD COLUMN retired_at INTEGER;
UPDATE catalog_generations SET superseded_at=unixepoch()*1000 WHERE status='superseded';

CREATE TABLE catalog_term_bases (
 pack_id TEXT NOT NULL, generation_id TEXT NOT NULL, base_id TEXT NOT NULL,
 PRIMARY KEY(pack_id,generation_id), CHECK(generation_id<>base_id),
 FOREIGN KEY(pack_id,generation_id) REFERENCES catalog_generations(pack_id,id) ON DELETE CASCADE,
 FOREIGN KEY(pack_id,base_id) REFERENCES catalog_generations(pack_id,id) ON DELETE CASCADE
);
CREATE INDEX catalog_term_dependents ON catalog_term_bases(pack_id,base_id);
CREATE TRIGGER catalog_term_base_guard BEFORE INSERT ON catalog_term_bases
WHEN NOT EXISTS (
 SELECT 1 FROM catalog_generations g
 WHERE g.pack_id=NEW.pack_id AND g.id=NEW.base_id AND g.status IN ('ready','superseded') AND g.retired_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM catalog_term_bases b WHERE b.pack_id=g.pack_id AND b.generation_id=g.id)
)
BEGIN SELECT RAISE(ABORT,'invalid catalog term base'); END;

CREATE TRIGGER catalog_term_owner_guard BEFORE INSERT ON catalog_query_entries
WHEN NEW.term_owner IS NOT NULL AND NOT EXISTS (
 SELECT 1 FROM catalog_term_bases b JOIN catalog_query_entries q
 ON q.pack_id=b.pack_id AND q.generation_id=b.base_id AND q.key_id=NEW.key_id
 WHERE b.pack_id=NEW.pack_id AND b.generation_id=NEW.generation_id AND b.base_id=NEW.term_owner
 AND q.term_owner IS NULL AND q.term_digest=NEW.term_digest AND q.resource_id=NEW.resource_id
 AND q.kind=NEW.kind AND q.registry=NEW.registry AND q.sort_key=NEW.sort_key
)
BEGIN SELECT RAISE(ABORT,'invalid catalog term owner'); END;

-- Only consider bodies which lost a binding, after a grace period. Keep the
-- reverse lookup indexed even if multiple packs share the same native bytes.
CREATE INDEX catalog_recipe_body_references ON catalog_recipe_body_bindings(sha256);
CREATE TABLE catalog_recipe_body_gc(
 sha256 TEXT PRIMARY KEY REFERENCES catalog_recipe_bodies(sha256) ON DELETE CASCADE,
 released_at INTEGER NOT NULL
);
CREATE TRIGGER catalog_recipe_body_released AFTER DELETE ON catalog_recipe_body_bindings
WHEN NOT EXISTS(SELECT 1 FROM catalog_recipe_body_bindings WHERE sha256=OLD.sha256)
BEGIN INSERT OR REPLACE INTO catalog_recipe_body_gc VALUES(OLD.sha256,unixepoch()*1000); END;
CREATE TRIGGER catalog_recipe_body_reused AFTER INSERT ON catalog_recipe_body_bindings
BEGIN DELETE FROM catalog_recipe_body_gc WHERE sha256=NEW.sha256; END;
