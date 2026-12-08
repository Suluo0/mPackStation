-- Preserve legacy preview metadata without assuming that its hash represents
-- frozen bytes. New previews opt into fixed archive identity.
ALTER TABLE import_previews ADD COLUMN input_fixed INTEGER NOT NULL DEFAULT 0 CHECK(input_fixed IN (0,1));
-- Keep the result ID even if the result pack is later deleted. Retrying an
-- old operation must not create another pack in that case.
ALTER TABLE import_previews ADD COLUMN result_pack_id TEXT NOT NULL DEFAULT '';
ALTER TABLE import_previews ADD COLUMN result_completed_at INTEGER
	CHECK(result_completed_at IS NULL OR (result_completed_at >= 0 AND result_pack_id <> ''));

CREATE TRIGGER import_preview_result_is_immutable
BEFORE UPDATE OF result_pack_id ON import_previews
WHEN OLD.result_pack_id <> '' AND OLD.result_pack_id <> NEW.result_pack_id
BEGIN
	SELECT RAISE(ABORT, 'import result is immutable');
END;

-- An imported mod can be nested in the instance. Persist the relative path
-- per member instead of deriving it from a base name or a global file cache.
ALTER TABLE pack_mods ADD COLUMN imported_logical_path TEXT NOT NULL DEFAULT '';

