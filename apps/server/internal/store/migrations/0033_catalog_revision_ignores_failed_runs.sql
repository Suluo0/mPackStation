-- Failed/running diagnostics without any successful run are not catalog inputs.
-- Content rows still invalidate on INSERT/UPDATE/DELETE. Preserve invalidation
-- when successful parse evidence is created, changed, withdrawn or deleted.
DROP TRIGGER catalog_mod_content_runs_INSERT;
DROP TRIGGER catalog_mod_content_runs_UPDATE;
DROP TRIGGER catalog_mod_content_runs_DELETE;

CREATE TRIGGER catalog_mod_content_runs_INSERT AFTER INSERT ON mod_content_runs
WHEN new.status = 'succeeded'
BEGIN
  UPDATE pack_catalog_state SET source_revision=source_revision+1,build_status='pending',last_error='' WHERE pack_id=new.pack_id;
END;

CREATE TRIGGER catalog_mod_content_runs_UPDATE AFTER UPDATE ON mod_content_runs
WHEN old.status = 'succeeded' OR new.status = 'succeeded'
BEGIN
  UPDATE pack_catalog_state SET source_revision=source_revision+1,build_status='pending',last_error='' WHERE pack_id=new.pack_id;
END;

CREATE TRIGGER catalog_mod_content_runs_DELETE AFTER DELETE ON mod_content_runs
WHEN old.status = 'succeeded'
BEGIN
  UPDATE pack_catalog_state SET source_revision=source_revision+1,build_status='pending',last_error='' WHERE pack_id=old.pack_id;
END;
