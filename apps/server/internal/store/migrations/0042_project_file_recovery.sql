-- Startup recovery is a lifecycle verdict about one project root, not another content
-- record: it says whether the intents this store still holds have been reconciled against
-- the disk. Write, move and removal intents consult it before being persisted, so a root
-- whose disk cannot be explained cannot take on more work while the durable intents and
-- their recovery copies stay exactly as they are.
CREATE TABLE project_file_recovery (
  pack_id TEXT NOT NULL, root_id TEXT NOT NULL,
  status TEXT NOT NULL CONSTRAINT project_file_recovery_status CHECK(status IN ('reconciling','clear','blocked')),
  -- Only a blocked root may name a cause, and it must name one: a verdict without a reason
  -- could not be reported to whoever has to resolve it.
  reason TEXT NOT NULL DEFAULT '' CONSTRAINT project_file_recovery_reason CHECK(reason IN ('','external_conflict','infrastructure_error') AND ((status='blocked' AND reason<>'') OR (status<>'blocked' AND reason=''))),
  detail TEXT NOT NULL DEFAULT '' CONSTRAINT project_file_recovery_detail CHECK(length(detail)<=512 AND (status='blocked' OR detail='')),
  -- Each count is what this pass found of that kind, so it is a number of intents, never a
  -- negative allowance. Non-negativity is stated per column because a verdict's applied count
  -- is checked against their sum and must not mask which one is impossible.
  writes INTEGER NOT NULL DEFAULT 0 CONSTRAINT project_file_recovery_writes CHECK(writes>=0),
  renames INTEGER NOT NULL DEFAULT 0 CONSTRAINT project_file_recovery_renames CHECK(renames>=0),
  deletes INTEGER NOT NULL DEFAULT 0 CONSTRAINT project_file_recovery_deletes CHECK(deletes>=0),
  -- Applied counts out of what this pass found unfinished, so a report cannot claim to have
  -- replayed work it never saw; reconciling has not finished anything yet.
  applied INTEGER NOT NULL DEFAULT 0 CONSTRAINT project_file_recovery_applied CHECK(applied>=0 AND applied<=writes+renames+deletes AND (status<>'reconciling' OR applied=0)),
  started_at INTEGER NOT NULL, updated_at INTEGER NOT NULL CHECK(updated_at>=started_at),
  PRIMARY KEY(pack_id,root_id),
  FOREIGN KEY(pack_id,root_id) REFERENCES project_roots(pack_id,id) ON DELETE CASCADE
);
CREATE INDEX project_file_recovery_blocked ON project_file_recovery(status,updated_at);
-- Erasing a blocked verdict is not a resolution: the prepared intents underneath it would go
-- back to admitting new work over a disk this store can no longer explain. A clear verdict
-- is history and stays collectable with its root.
CREATE TRIGGER project_file_recovery_blocked_row_retained BEFORE DELETE ON project_file_recovery
WHEN OLD.status='blocked' AND (EXISTS(SELECT 1 FROM project_file_operations WHERE pack_id=OLD.pack_id AND root_id=OLD.root_id AND status='prepared') OR EXISTS(SELECT 1 FROM project_file_renames WHERE pack_id=OLD.pack_id AND root_id=OLD.root_id AND status='prepared') OR EXISTS(SELECT 1 FROM project_file_deletes WHERE pack_id=OLD.pack_id AND root_id=OLD.root_id AND status='prepared'))
BEGIN SELECT RAISE(ABORT,'project file recovery blocked'); END;
-- The verdict is the current lifecycle state of one root, so it is replaced rather than
-- appended to. Re-running recovery re-reads the disk and writes a new one.
CREATE TRIGGER project_file_recovery_scope_immutable BEFORE UPDATE OF pack_id,root_id ON project_file_recovery
BEGIN SELECT RAISE(ABORT,'project file recovery scope immutable'); END;
