-- Immutable native recipe bytes for published compatibility recipes without a
-- selected file definition. Equal bodies are retained once across generations.
CREATE TABLE catalog_recipe_bodies (
 sha256 TEXT PRIMARY KEY CHECK(length(sha256)=64),
 raw_text TEXT NOT NULL,
 size_bytes INTEGER NOT NULL CHECK(size_bytes>=0)
);
CREATE TABLE catalog_recipe_body_bindings (
 pack_id TEXT NOT NULL, generation_id TEXT NOT NULL, key_id TEXT NOT NULL,
 id TEXT NOT NULL, sha256 TEXT NOT NULL,
 PRIMARY KEY(pack_id,generation_id,key_id), UNIQUE(pack_id,id),
 FOREIGN KEY(pack_id,generation_id,key_id) REFERENCES catalog_entries(pack_id,generation_id,key_id) ON DELETE CASCADE,
 FOREIGN KEY(sha256) REFERENCES catalog_recipe_bodies(sha256) ON DELETE RESTRICT
);
CREATE TRIGGER immutable_catalog_recipe_body BEFORE UPDATE ON catalog_recipe_bodies
BEGIN SELECT RAISE(ABORT,'immutable recipe body'); END;
CREATE TRIGGER immutable_catalog_recipe_body_binding BEFORE UPDATE ON catalog_recipe_body_bindings
BEGIN SELECT RAISE(ABORT,'immutable recipe body binding'); END;
