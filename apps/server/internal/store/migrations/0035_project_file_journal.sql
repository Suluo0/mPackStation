-- Mutable entries reference existing immutable file_objects and source_inputs.
-- No resources or competing catalog are introduced by the file journal.
CREATE TABLE project_roots (
  pack_id TEXT NOT NULL REFERENCES packs(id) ON DELETE CASCADE,
  id TEXT NOT NULL CHECK(length(id)>0),
  directory TEXT NOT NULL CHECK(length(directory)>0),
  writable INTEGER NOT NULL CHECK(writable IN (0,1)),
  created_at INTEGER NOT NULL,
  PRIMARY KEY(pack_id,id), UNIQUE(pack_id,directory)
);
CREATE TABLE project_file_entries (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  path TEXT NOT NULL CHECK(length(path)>0),
  path_key TEXT NOT NULL CHECK(length(path_key)>0),
  file_id TEXT NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
  source_id TEXT NOT NULL,
  mode INTEGER NOT NULL CHECK(mode BETWEEN 0 AND 511),
  modified_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
  PRIMARY KEY(pack_id,root_id,path),
  UNIQUE(pack_id,root_id,path_key),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE,
  FOREIGN KEY(pack_id,source_id) REFERENCES pack_content_sources(pack_id,id) ON DELETE CASCADE
);
CREATE TABLE project_file_operations (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CHECK(length(id) BETWEEN 1 AND 128),
  path TEXT NOT NULL CHECK(length(path)>0),
  path_key TEXT NOT NULL CHECK(length(path_key)>0),
  intent TEXT NOT NULL CHECK(json_valid(intent)),
  status TEXT NOT NULL CHECK(status IN ('prepared','complete')),
  created_at INTEGER NOT NULL, completed_at INTEGER,
  PRIMARY KEY(pack_id,root_id,id),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE,
  CHECK((status='prepared' AND completed_at IS NULL) OR (status='complete' AND completed_at IS NOT NULL)),
  CHECK(json_type(intent)='object' AND json_type(intent,'$.ID') IS 'text' AND json_extract(intent,'$.ID')=id),
  CHECK(json_type(intent,'$.Path') IS 'text' AND json_extract(intent,'$.Path')=path)
);
CREATE UNIQUE INDEX project_file_pending_path ON project_file_operations(pack_id,root_id,path_key) WHERE status='prepared';
CREATE INDEX project_file_pending ON project_file_operations(pack_id,root_id,status,created_at,id);
CREATE TABLE project_file_changes (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL, operation_id TEXT NOT NULL,
  path TEXT NOT NULL, before_sha256 TEXT NOT NULL CHECK(before_sha256='' OR length(before_sha256)=64),
  file_id TEXT NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
  status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','indexed','superseded')),
  created_at INTEGER NOT NULL,
  UNIQUE(pack_id,root_id,operation_id),
  FOREIGN KEY(pack_id,root_id,operation_id) REFERENCES project_file_operations(pack_id,root_id,id) ON DELETE CASCADE
);
CREATE INDEX project_file_changes_pending ON project_file_changes(pack_id,status,sequence);
CREATE TRIGGER project_file_pending_blocks_pack_delete BEFORE DELETE ON packs
WHEN EXISTS(SELECT 1 FROM project_file_operations WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file operation pending'); END;
CREATE TRIGGER project_root_binding_immutable BEFORE UPDATE OF directory,writable ON project_roots
WHEN NEW.directory<>OLD.directory OR NEW.writable<>OLD.writable
BEGIN SELECT RAISE(ABORT,'project root binding immutable'); END;
CREATE TRIGGER project_file_pending_blocks_root_delete BEFORE DELETE ON project_roots
WHEN EXISTS(SELECT 1 FROM project_file_operations WHERE pack_id=OLD.pack_id AND root_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file operation pending'); END;
CREATE TRIGGER project_file_pending_blocks_instance_rebind BEFORE UPDATE OF instance_dir ON packs
WHEN NEW.instance_dir<>OLD.instance_dir AND EXISTS(SELECT 1 FROM project_file_operations WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file operation pending'); END;
CREATE TRIGGER project_file_intent_immutable BEFORE UPDATE OF intent,path,path_key,id,pack_id,root_id ON project_file_operations
BEGIN SELECT RAISE(ABORT,'project file intent immutable'); END;
CREATE TRIGGER project_file_complete_not_reopened BEFORE UPDATE OF status ON project_file_operations
WHEN OLD.status='complete' AND NEW.status<>'complete'
BEGIN SELECT RAISE(ABORT,'project file operation already complete'); END;
