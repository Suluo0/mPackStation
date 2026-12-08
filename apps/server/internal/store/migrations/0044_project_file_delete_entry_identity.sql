-- 410 project_file_gone (docs/active/api/project-files.md) promises a caller that an entry id it holds
-- was registered and then removed. A finished delete drops the very row that carried the id
-- (store/project_file_delete.go:147) while 0041 keys the intent by path, so the promise had nothing to
-- read from and every deleted file answered 404. The intent table is the record a removal leaves
-- behind -- 0041:7 writes it as doubling as the tombstone -- so the retired identity belongs on it
-- rather than in a second table that could drift from it.
ALTER TABLE project_file_deletes ADD COLUMN entry_id TEXT CONSTRAINT project_file_delete_entry_id CHECK(entry_id IS NULL OR length(entry_id) BETWEEN 1 AND 128);
-- Deliberately not unique. A path deleted and then re-created with byte-identical content re-mints the
-- same id, because projectFileEntryID mixes the path with the content version at first registration and
-- both inputs are unchanged. Two lawful removals of one identity must therefore record two tombstones,
-- and the read port reports the newest.
CREATE INDEX project_file_delete_entry_lookup ON project_file_deletes(pack_id,root_id,entry_id,created_at,id) WHERE entry_id IS NOT NULL;
-- The write-once shape of project_file_entry_id_immutable (0043:53-55): the completion statement fills
-- the column in, and nothing later may reassign an id a caller is already holding.
CREATE TRIGGER project_file_delete_entry_id_immutable BEFORE UPDATE OF entry_id ON project_file_deletes
WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id
BEGIN SELECT RAISE(ABORT,'project file delete entry id immutable'); END;
-- Retention is the one 0041 already states: an unfinished intent cannot be erased (0041:45-47), a
-- completed tombstone leaves with its root by cascade. Once the root is gone there is no id space left
-- to answer 410 about, so no separate pruning job is introduced here.
