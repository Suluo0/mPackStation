-- Observation is a DB admission of already existing bytes, never a disk write.
CREATE TABLE project_file_registration_batches (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CHECK(length(id) BETWEEN 1 AND 128),
  payload_sha256 TEXT NOT NULL CHECK(length(payload_sha256)=64),
  result_json TEXT NOT NULL CHECK(json_valid(result_json)), created_at INTEGER NOT NULL,
  PRIMARY KEY(pack_id,root_id,id),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE
);
CREATE TRIGGER project_file_registration_batch_immutable BEFORE UPDATE ON project_file_registration_batches
BEGIN SELECT RAISE(ABORT,'project registration immutable'); END;
CREATE TABLE project_file_observations (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  id TEXT NOT NULL CHECK(length(id) BETWEEN 1 AND 128), batch_id TEXT NOT NULL,
  path TEXT NOT NULL, before_sha256 TEXT NOT NULL CHECK(before_sha256='' OR length(before_sha256)=64),
  file_id TEXT NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
  created_at INTEGER NOT NULL, PRIMARY KEY(pack_id,root_id,id),
  FOREIGN KEY(pack_id,root_id,batch_id) REFERENCES project_file_registration_batches(pack_id,root_id,id)
    ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
CREATE TRIGGER project_file_observation_immutable BEFORE UPDATE ON project_file_observations
BEGIN SELECT RAISE(ABORT,'project observation immutable'); END;

-- Preserve the shared event sequence, its FK protections and accepted parses.
DROP TRIGGER project_file_run_deleted;
CREATE TABLE project_file_changes_v48 (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL, operation_id TEXT, observation_id TEXT,
  path TEXT NOT NULL, before_sha256 TEXT NOT NULL CHECK(before_sha256='' OR length(before_sha256)=64),
  file_id TEXT NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
  status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','indexed','superseded')),
  created_at INTEGER NOT NULL, parse_run_id TEXT,
  CHECK((operation_id IS NOT NULL AND observation_id IS NULL) OR (operation_id IS NULL AND observation_id IS NOT NULL)),
  UNIQUE(pack_id,root_id,operation_id), UNIQUE(pack_id,root_id,observation_id),
  FOREIGN KEY(pack_id,root_id,operation_id) REFERENCES project_file_operations(pack_id,root_id,id) ON DELETE CASCADE,
  FOREIGN KEY(pack_id,root_id,observation_id) REFERENCES project_file_observations(pack_id,root_id,id) ON DELETE CASCADE
);
INSERT INTO project_file_changes_v48(sequence,pack_id,root_id,operation_id,path,before_sha256,file_id,status,created_at,parse_run_id)
SELECT sequence,pack_id,root_id,operation_id,path,before_sha256,file_id,status,created_at,parse_run_id FROM project_file_changes;
INSERT INTO sqlite_sequence(name,seq)
SELECT 'project_file_changes_v48',seq FROM sqlite_sequence WHERE name='project_file_changes'
AND NOT EXISTS(SELECT 1 FROM sqlite_sequence WHERE name='project_file_changes_v48');
UPDATE sqlite_sequence SET seq=MAX(seq,COALESCE((SELECT seq FROM sqlite_sequence WHERE name='project_file_changes'),0))
WHERE name='project_file_changes_v48';
DROP TABLE project_file_changes;
ALTER TABLE project_file_changes_v48 RENAME TO project_file_changes;
CREATE INDEX project_file_changes_pending ON project_file_changes(pack_id,status,sequence);
CREATE INDEX project_file_unparsed_changes ON project_file_changes(pack_id,sequence) WHERE status='pending' AND parse_run_id IS NULL;
CREATE TRIGGER project_file_change_observation_insert_guard BEFORE INSERT ON project_file_changes
WHEN NEW.observation_id IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM project_file_observations o WHERE o.pack_id=NEW.pack_id AND o.root_id=NEW.root_id
 AND o.id=NEW.observation_id AND o.path=NEW.path AND o.file_id=NEW.file_id AND o.before_sha256=NEW.before_sha256
)
BEGIN SELECT RAISE(ABORT,'project observation input mismatch'); END;
CREATE TRIGGER project_file_change_parse_guard BEFORE UPDATE OF parse_run_id ON project_file_changes
WHEN NEW.parse_run_id IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM project_file_parses p WHERE p.pack_id=NEW.pack_id AND p.root_id=NEW.root_id
 AND p.path=NEW.path AND p.file_id=NEW.file_id AND p.run_id=NEW.parse_run_id
)
BEGIN SELECT RAISE(ABORT,'project change parse mismatch'); END;
CREATE TRIGGER project_file_change_parse_insert_guard BEFORE INSERT ON project_file_changes
WHEN NEW.parse_run_id IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM project_file_parses p WHERE p.pack_id=NEW.pack_id AND p.root_id=NEW.root_id
 AND p.path=NEW.path AND p.file_id=NEW.file_id AND p.run_id=NEW.parse_run_id
)
BEGIN SELECT RAISE(ABORT,'project change parse mismatch'); END;
CREATE TRIGGER project_file_run_deleted BEFORE DELETE ON parse_runs
BEGIN UPDATE project_file_changes SET parse_run_id=NULL WHERE pack_id=OLD.pack_id AND parse_run_id=OLD.id; END;
