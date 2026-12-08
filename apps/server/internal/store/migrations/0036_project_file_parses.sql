-- Accepted per-file parse batches refer to the existing authoritative runs.
-- They do not create a second resource catalog or advance query generations.
CREATE TABLE project_file_parses (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL, path TEXT NOT NULL,
  file_id TEXT NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
  parser_version TEXT NOT NULL CHECK(length(parser_version)>0),
  run_id TEXT NOT NULL, created_at INTEGER NOT NULL,
  PRIMARY KEY(pack_id,root_id,path,file_id,parser_version),
  FOREIGN KEY(pack_id,root_id,path) REFERENCES project_file_entries(pack_id,root_id,path) ON DELETE CASCADE,
  FOREIGN KEY(pack_id,run_id) REFERENCES parse_runs(pack_id,id) ON DELETE CASCADE
);
ALTER TABLE project_file_changes ADD COLUMN parse_run_id TEXT;
CREATE INDEX project_file_unparsed_changes ON project_file_changes(pack_id,sequence) WHERE status='pending' AND parse_run_id IS NULL;
CREATE INDEX recipe_term_reverse ON recipe_terms(pack_id,target_key_id,role,definition_id);
CREATE INDEX scoped_input_run_file ON parse_run_inputs(pack_id,run_id,source_input_no,file_id);
CREATE INDEX source_input_file_path ON source_inputs(pack_id,source_id,input_no,file_id,logical_path);

CREATE TRIGGER project_file_parse_input_guard BEFORE INSERT ON project_file_parses
WHEN NOT EXISTS(
 SELECT 1 FROM project_file_entries e JOIN parse_runs r ON r.pack_id=e.pack_id AND r.source_id=e.source_id
 JOIN parse_run_inputs ri ON ri.pack_id=r.pack_id AND ri.run_id=r.id
 JOIN file_objects f ON f.id=ri.file_id
 WHERE e.pack_id=NEW.pack_id AND e.root_id=NEW.root_id AND e.path=NEW.path
 AND e.file_id=NEW.file_id AND r.id=NEW.run_id AND r.parser_version=NEW.parser_version
 AND r.execution_status='succeeded' AND ri.source_input_no=0 AND ri.file_id=NEW.file_id
 AND ri.logical_path=NEW.path AND ri.actual_sha256=f.sha256
)
BEGIN SELECT RAISE(ABORT,'project parse input mismatch'); END;
CREATE TRIGGER project_file_parse_immutable BEFORE UPDATE ON project_file_parses
BEGIN SELECT RAISE(ABORT,'project parse immutable'); END;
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
