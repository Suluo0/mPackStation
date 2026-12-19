-- Reattachment restarts the seven-day observation window even if the
-- reference disappears again before the next maintenance pass.
CREATE INDEX file_objects_by_sha1 ON file_objects(sha1) WHERE sha1 IS NOT NULL;
CREATE INDEX file_locations_by_path ON file_locations(location);
CREATE INDEX remote_cache_by_path ON remote_cache(payload_path);
CREATE INDEX jar_index_by_path ON jar_index(file_path);
CREATE TRIGGER reset_grace_jar AFTER UPDATE ON jar_index
BEGIN DELETE FROM blob_grace WHERE sha1=OLD.sha1; END;
CREATE TRIGGER reset_grace_pack_insert AFTER INSERT ON pack_mods WHEN NEW.sha1 IS NOT NULL
BEGIN DELETE FROM blob_grace WHERE sha1=NEW.sha1; END;
CREATE TRIGGER reset_grace_pack_update AFTER UPDATE OF sha1 ON pack_mods WHEN NEW.sha1 IS NOT NULL
BEGIN DELETE FROM blob_grace WHERE sha1=NEW.sha1; END;
CREATE TRIGGER reset_grace_file AFTER INSERT ON file_objects WHEN NEW.sha1 IS NOT NULL
BEGIN DELETE FROM blob_grace WHERE sha1=NEW.sha1; END;
