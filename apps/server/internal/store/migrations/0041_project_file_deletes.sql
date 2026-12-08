-- A removal retires one existing content version from one path. It is not a new
-- version, so it cannot reuse 0035's project_file_operations intent checks (those
-- describe bytes being written) and it must not append a file change row: the
-- project_file_changes sequence is indexed work, its operation_id belongs to
-- project_file_operations, and its pending rows are read by the parse dispatcher, which
-- would try to index a file that is gone. Deletions get their own durable intent table,
-- which doubles as the tombstone record of what was removed and when.
CREATE TABLE project_file_deletes (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CHECK(length(id) BETWEEN 1 AND 128),
  path TEXT NOT NULL CHECK(length(path)>0),
  path_key TEXT NOT NULL CHECK(length(path_key)>0),
  recovery TEXT NOT NULL CHECK(length(recovery)>0 AND recovery<>path),
  revision TEXT NOT NULL CHECK(length(revision)=64 AND revision=lower(revision)),
  size INTEGER NOT NULL CHECK(size>=0),
  intent TEXT NOT NULL CHECK(json_valid(intent)),
  status TEXT NOT NULL CHECK(status IN ('prepared','complete')),
  created_at INTEGER NOT NULL, completed_at INTEGER,
  PRIMARY KEY(pack_id,root_id,id),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE,
  CHECK((status='prepared' AND completed_at IS NULL) OR (status='complete' AND completed_at IS NOT NULL)),
  CHECK(json_type(intent)='object' AND json_type(intent,'$.ID') IS 'text' AND json_extract(intent,'$.ID')=id),
  CHECK(json_type(intent,'$.Path') IS 'text' AND json_extract(intent,'$.Path')=path),
  CHECK(json_type(intent,'$.Revision') IS 'text' AND json_extract(intent,'$.Revision')=revision),
  CHECK(json_type(intent,'$.Size') IS 'integer' AND json_extract(intent,'$.Size')=size),
  -- The recovery name is the internal copy holding the bytes being removed. SQL asserts
  -- the marker and the tail; the exact sibling-directory shape is validated by
  -- ValidateDeleteOperation on every read of the intent.
  CHECK(json_type(intent,'$.Recovery') IS 'text' AND json_extract(intent,'$.Recovery')=recovery AND substr(recovery,-8)='.deleted' AND instr(recovery,'.resourcefs-')>1)
);
-- One unfinished removal per path, mirroring the write journal's pending path rule.
CREATE UNIQUE INDEX project_file_delete_pending_path ON project_file_deletes(pack_id,root_id,path_key) WHERE status='prepared';
CREATE INDEX project_file_delete_pending ON project_file_deletes(pack_id,root_id,status,created_at,id);
CREATE TRIGGER project_file_delete_pending_blocks_pack_delete BEFORE DELETE ON packs
WHEN EXISTS(SELECT 1 FROM project_file_deletes WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file delete pending'); END;
CREATE TRIGGER project_file_delete_pending_blocks_root_delete BEFORE DELETE ON project_roots
WHEN EXISTS(SELECT 1 FROM project_file_deletes WHERE pack_id=OLD.pack_id AND root_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file delete pending'); END;
CREATE TRIGGER project_file_delete_pending_blocks_instance_rebind BEFORE UPDATE OF instance_dir ON packs
WHEN NEW.instance_dir<>OLD.instance_dir AND EXISTS(SELECT 1 FROM project_file_deletes WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file delete pending'); END;
-- Erasing an unfinished intent would strand the relocated bytes under an internal name
-- that the file list never shows. A completed tombstone is collectable with the root.
CREATE TRIGGER project_file_delete_pending_row_retained BEFORE DELETE ON project_file_deletes
WHEN OLD.status='prepared'
BEGIN SELECT RAISE(ABORT,'project file delete pending'); END;
CREATE TRIGGER project_file_delete_intent_immutable BEFORE UPDATE OF intent,path,path_key,recovery,revision,size,id,pack_id,root_id ON project_file_deletes
BEGIN SELECT RAISE(ABORT,'project file delete intent immutable'); END;
CREATE TRIGGER project_file_delete_complete_not_reopened BEFORE UPDATE OF status ON project_file_deletes
WHEN OLD.status='complete' AND NEW.status<>'complete'
BEGIN SELECT RAISE(ABORT,'project file delete already complete'); END;
