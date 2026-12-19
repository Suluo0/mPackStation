-- A successful repeat build can return an older immutable artifact. Keep the
-- choice for the run panel separate from the artifact's creation timestamp.
CREATE UNIQUE INDEX artifacts_pack_identity ON artifacts(pack_id,id);
CREATE TABLE pack_run_artifacts (
  pack_id TEXT NOT NULL PRIMARY KEY,
  artifact_id TEXT NOT NULL,
  FOREIGN KEY(pack_id,artifact_id) REFERENCES artifacts(pack_id,id) ON DELETE CASCADE
);
