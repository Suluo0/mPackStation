-- Keep the execution generation after clearing the active lease. Reusing an
-- epoch lets an old invocation of the same worker complete its replacement.
-- Active lease fields retain their existing NULL/state CHECK constraints.
ALTER TABLE tasks ADD COLUMN lease_sequence INTEGER NOT NULL DEFAULT 0
 CHECK(typeof(lease_sequence)='integer' AND lease_sequence>=0);

-- Older queues cleared lease_epoch on every recovery/retry. Historical lease
-- events provide a conservative high-water mark; preserve an active token too.
UPDATE tasks SET lease_sequence=max(coalesce(lease_epoch,0),
 (SELECT count(*) FROM task_events e WHERE e.task_id=tasks.id AND e.status='leased'));

CREATE TRIGGER task_lease_sequence_guard BEFORE UPDATE OF lease_sequence ON tasks
WHEN NEW.lease_sequence<>OLD.lease_sequence AND
 (NEW.lease_sequence<>OLD.lease_sequence+1 OR NEW.status<>'leased' OR NEW.lease_epoch IS NOT NEW.lease_sequence)
BEGIN SELECT RAISE(ABORT,'task execution sequence must advance with a new lease'); END;
