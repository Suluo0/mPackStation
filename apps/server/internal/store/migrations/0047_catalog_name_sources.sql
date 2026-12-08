-- Preserve the actual contributor of each published translation, independently
-- from the item model's source. Old generations keep an unknown empty source.
ALTER TABLE catalog_query_terms ADD COLUMN source_name TEXT NOT NULL DEFAULT '';
