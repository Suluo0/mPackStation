-- A completed operation remains usable as an idempotency receipt. Its private
-- staging files can be removed separately and retried without applying it again.
ALTER TABLE project_file_operations ADD COLUMN cleanup_at INTEGER
  CHECK(cleanup_at IS NULL OR (status='complete' AND cleanup_at>=0));
ALTER TABLE project_file_operations ADD COLUMN cleanup_retry_at INTEGER NOT NULL DEFAULT 0
  CHECK(cleanup_retry_at>=0);
CREATE INDEX project_write_cleanup_due
  ON project_file_operations(cleanup_retry_at,pack_id,root_id,id)
  WHERE status='complete' AND cleanup_at IS NULL;
