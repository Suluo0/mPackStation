-- A move relocates one existing content version between two paths. It changes no
-- bytes, so it cannot satisfy 0035's intent checks on project_file_operations (which
-- require a single $.Path) and it must not invent a file change row for content that
-- never changed. Renames get their own durable intent table: no resources, no parsed
-- definitions and no competing catalog appear here.
CREATE TABLE project_file_renames (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CHECK(length(id) BETWEEN 1 AND 128),
  from_path TEXT NOT NULL CHECK(length(from_path)>0),
  from_key TEXT NOT NULL CHECK(length(from_key)>0),
  to_path TEXT NOT NULL CHECK(length(to_path)>0),
  to_key TEXT NOT NULL CHECK(length(to_key)>0),
  intent TEXT NOT NULL CHECK(json_valid(intent)),
  status TEXT NOT NULL CHECK(status IN ('prepared','complete')),
  created_at INTEGER NOT NULL, completed_at INTEGER,
  PRIMARY KEY(pack_id,root_id,id),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE,
  CHECK((status='prepared' AND completed_at IS NULL) OR (status='complete' AND completed_at IS NOT NULL)),
  CHECK(json_type(intent)='object' AND json_type(intent,'$.ID') IS 'text' AND json_extract(intent,'$.ID')=id),
  CHECK(json_type(intent,'$.From') IS 'text' AND json_extract(intent,'$.From')=from_path),
  CHECK(json_type(intent,'$.To') IS 'text' AND json_extract(intent,'$.To')=to_path),
  CHECK(json_type(intent,'$.Revision') IS 'text' AND length(json_extract(intent,'$.Revision'))=64 AND json_extract(intent,'$.Revision')=lower(json_extract(intent,'$.Revision'))),
  CHECK(json_type(intent,'$.Size') IS 'integer' AND json_extract(intent,'$.Size')>=0)
);
-- One unfinished move per path at each end, mirroring the write journal's pending
-- path rule. The application reports these aborts as conflicts.
CREATE UNIQUE INDEX project_file_rename_pending_from ON project_file_renames(pack_id,root_id,from_key) WHERE status='prepared';
CREATE UNIQUE INDEX project_file_rename_pending_to ON project_file_renames(pack_id,root_id,to_key) WHERE status='prepared';
CREATE INDEX project_file_rename_pending ON project_file_renames(pack_id,root_id,status,created_at,id);
CREATE TRIGGER project_file_rename_pending_blocks_pack_delete BEFORE DELETE ON packs
WHEN EXISTS(SELECT 1 FROM project_file_renames WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file rename pending'); END;
CREATE TRIGGER project_file_rename_pending_blocks_root_delete BEFORE DELETE ON project_roots
WHEN EXISTS(SELECT 1 FROM project_file_renames WHERE pack_id=OLD.pack_id AND root_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file rename pending'); END;
CREATE TRIGGER project_file_rename_pending_blocks_instance_rebind BEFORE UPDATE OF instance_dir ON packs
WHEN NEW.instance_dir<>OLD.instance_dir AND EXISTS(SELECT 1 FROM project_file_renames WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file rename pending'); END;
CREATE TRIGGER project_file_rename_intent_immutable BEFORE UPDATE OF intent,from_path,from_key,to_path,to_key,id,pack_id,root_id ON project_file_renames
BEGIN SELECT RAISE(ABORT,'project file rename intent immutable'); END;
CREATE TRIGGER project_file_rename_complete_not_reopened BEFORE UPDATE OF status ON project_file_renames
WHEN OLD.status='complete' AND NEW.status<>'complete'
BEGIN SELECT RAISE(ABORT,'project file rename already complete'); END;
