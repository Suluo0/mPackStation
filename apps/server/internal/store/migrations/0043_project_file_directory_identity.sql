-- 0043: a directory becomes an addressable entry and a file row carries an id of its own.
-- The write endpoints in docs/active/api/project-files.md name entries by a stable id, so the
-- identity a caller learned has to survive the move that changes its path. Nothing here registers
-- what is already on disk: both identity columns are nullable because SQLite cannot compute a
-- sha256 during an upgrade, so the ids arrive later with a scan and a NULL is an unregistered
-- row rather than a violation.
CREATE TABLE project_file_directories (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CONSTRAINT project_file_directory_id CHECK(length(id) BETWEEN 1 AND 128),
  path TEXT NOT NULL CONSTRAINT project_file_directory_path CHECK(length(path)>0),
  path_key TEXT NOT NULL CONSTRAINT project_file_directory_path_key CHECK(length(path_key)>0),
  -- The idempotency key that created this directory and the replay proof of that intent. Both are
  -- optional: a directory this store only learned from the disk has no intent behind it, and an
  -- empty string would be a different fact from an absent one, so absence is NULL.
  origin_key TEXT CONSTRAINT project_file_directory_origin CHECK(origin_key IS NULL OR length(origin_key) BETWEEN 1 AND 128),
  payload_sha256 TEXT CONSTRAINT project_file_directory_payload CHECK(payload_sha256 IS NULL OR (length(payload_sha256)=64 AND payload_sha256=lower(payload_sha256))),
  created_at INTEGER NOT NULL,
  PRIMARY KEY(pack_id,root_id,id),
  UNIQUE(pack_id,root_id,path_key),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE
);

-- One path holds one kind of entry, whichever direction the collision arrives from, and a rename
-- is a path change just like a fresh insert is. Each pair is scoped to its root because two roots
-- legitimately carry the same path.
CREATE TRIGGER project_file_directory_occupies_file_path BEFORE INSERT ON project_file_directories
WHEN EXISTS(SELECT 1 FROM project_file_entries WHERE pack_id=NEW.pack_id AND root_id=NEW.root_id AND path_key=NEW.path_key)
BEGIN SELECT RAISE(ABORT,'project file path taken by a file'); END;
CREATE TRIGGER project_file_directory_moves_onto_file_path BEFORE UPDATE OF path,path_key ON project_file_directories
WHEN EXISTS(SELECT 1 FROM project_file_entries WHERE pack_id=NEW.pack_id AND root_id=NEW.root_id AND path_key=NEW.path_key)
BEGIN SELECT RAISE(ABORT,'project file path taken by a file'); END;
CREATE TRIGGER project_file_entry_occupies_directory_path BEFORE INSERT ON project_file_entries
WHEN EXISTS(SELECT 1 FROM project_file_directories WHERE pack_id=NEW.pack_id AND root_id=NEW.root_id AND path_key=NEW.path_key)
BEGIN SELECT RAISE(ABORT,'project file path taken by a directory'); END;
CREATE TRIGGER project_file_entry_moves_onto_directory_path BEFORE UPDATE OF path,path_key ON project_file_entries
WHEN EXISTS(SELECT 1 FROM project_file_directories WHERE pack_id=NEW.pack_id AND root_id=NEW.root_id AND path_key=NEW.path_key)
BEGIN SELECT RAISE(ABORT,'project file path taken by a directory'); END;

-- A move changes path and path_key, never the id, so only the scope columns are frozen here.
CREATE TRIGGER project_file_directory_identity_immutable BEFORE UPDATE OF id,root_id,pack_id ON project_file_directories
BEGIN SELECT RAISE(ABORT,'project file directory identity immutable'); END;
-- Cleanup follows the retention rule of the contract: an unfinishable intent keeps its path
-- reserved, so the directory row that answers to it cannot be dropped while it is prepared.
CREATE TRIGGER project_file_directory_pending_row_retained BEFORE DELETE ON project_file_directories
WHEN EXISTS(SELECT 1 FROM project_file_operations WHERE pack_id=OLD.pack_id AND root_id=OLD.root_id AND path_key=OLD.path_key AND status='prepared')
BEGIN SELECT RAISE(ABORT,'project file directory operation pending'); END;

ALTER TABLE project_file_entries ADD COLUMN entry_id TEXT CONSTRAINT project_file_entry_id CHECK(entry_id IS NULL OR length(entry_id) BETWEEN 1 AND 128);
CREATE UNIQUE INDEX project_file_entry_id_unique ON project_file_entries(pack_id,root_id,entry_id) WHERE entry_id IS NOT NULL;
-- Shaped like project_file_intent_immutable (0035:63) with one disclosed difference: the scan
-- that registers pre-existing files fills this column in, so the very first write of a NULL is
-- legal and only a rewrite of a minted id is refused.
CREATE TRIGGER project_file_entry_id_immutable BEFORE UPDATE OF entry_id ON project_file_entries
WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id
BEGIN SELECT RAISE(ABORT,'project file entry id immutable'); END;
