CREATE TABLE project_file_directory_creates (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CHECK(length(id) BETWEEN 1 AND 128),
  path TEXT NOT NULL CHECK(length(path)>0),
  path_key TEXT NOT NULL CHECK(length(path_key)>0),
  payload_sha256 TEXT NOT NULL CHECK(length(payload_sha256)=64),
  proof TEXT NOT NULL CHECK(length(proof)=32),
  status TEXT NOT NULL CHECK(status IN ('prepared','complete','conflict')),
  created_at INTEGER NOT NULL,
  PRIMARY KEY(pack_id,root_id,id),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX project_directory_create_pending_path
ON project_file_directory_creates(pack_id,root_id,path_key) WHERE status='prepared';
CREATE TRIGGER project_directory_create_pending_pack_delete BEFORE DELETE ON packs
WHEN EXISTS(SELECT 1 FROM project_file_directory_creates WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project directory create pending'); END;
CREATE TRIGGER project_directory_create_pending_root_delete BEFORE DELETE ON project_roots
WHEN EXISTS(SELECT 1 FROM project_file_directory_creates WHERE pack_id=OLD.pack_id AND root_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project directory create pending'); END;
CREATE TRIGGER project_directory_create_pending_rebind BEFORE UPDATE OF instance_dir ON packs
WHEN NEW.instance_dir<>OLD.instance_dir AND EXISTS(SELECT 1 FROM project_file_directory_creates WHERE pack_id=OLD.id AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project directory create pending'); END;

