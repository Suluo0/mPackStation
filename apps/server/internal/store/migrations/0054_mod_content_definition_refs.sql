-- A legacy directory row can point at the original, immutable definition
-- instead of retaining the same JSON bytes again. Existing inline rows stay
-- valid and are not rewritten as part of this metadata-only upgrade.
CREATE TABLE mod_content_definition_refs (
  mod_content_id TEXT PRIMARY KEY REFERENCES mod_content(id) ON DELETE CASCADE,
  pack_id TEXT NOT NULL,
  definition_id TEXT NOT NULL,
  FOREIGN KEY(pack_id, definition_id) REFERENCES content_definitions(pack_id, id) ON DELETE RESTRICT
);

CREATE INDEX mod_content_definition_refs_target
  ON mod_content_definition_refs(pack_id, definition_id);

CREATE TRIGGER mod_content_definition_ref_insert_guard
BEFORE INSERT ON mod_content_definition_refs
WHEN NOT EXISTS (
  SELECT 1 FROM mod_content c
  JOIN pack_mods m ON m.pack_id=c.pack_id AND m.id=c.mod_id
  JOIN content_definitions d ON d.pack_id=c.pack_id AND d.archive_path=c.path AND d.id=NEW.definition_id
  JOIN content_keys k ON k.pack_id=d.pack_id AND k.id=d.key_id
  JOIN parse_runs r ON r.pack_id=d.pack_id AND r.id=d.run_id
  JOIN pack_content_sources s ON s.pack_id=r.pack_id AND s.id=r.source_id
  WHERE c.id=NEW.mod_content_id AND c.pack_id=NEW.pack_id AND c.payload='{}'
    AND k.kind=c.kind AND k.resource_key=COALESCE(NULLIF(c.key,''),c.path)
    AND r.execution_status='succeeded' AND m.current_selection_id=s.selection_id
    AND d.raw_text IS NOT NULL
)
BEGIN
  SELECT RAISE(ABORT, 'mod content definition reference does not match');
END;

CREATE TRIGGER mod_content_definition_ref_update_guard
BEFORE UPDATE ON mod_content_definition_refs
BEGIN
  SELECT RAISE(ABORT, 'mod content definition reference is immutable');
END;
