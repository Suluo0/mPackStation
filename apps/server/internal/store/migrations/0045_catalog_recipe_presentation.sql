-- Small immutable recipe display facts. Historical generations remain unknown;
-- never backfill them from the mutable compatibility catalog.
ALTER TABLE catalog_generations ADD COLUMN recipe_presentation_version TEXT NOT NULL DEFAULT '';
CREATE TABLE catalog_recipe_presentations (
  pack_id TEXT NOT NULL,
  generation_id TEXT NOT NULL,
  key_id TEXT NOT NULL,
  presentation TEXT NOT NULL CHECK(json_valid(presentation)),
  PRIMARY KEY(pack_id,generation_id,key_id),
  FOREIGN KEY(pack_id,generation_id,key_id) REFERENCES catalog_entries(pack_id,generation_id,key_id) ON DELETE CASCADE
);
