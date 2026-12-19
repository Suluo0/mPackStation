-- Only locations originally released by a catalog may enter maintenance.
-- Releasing one extent never grants authority over a whole shared shard.
CREATE TABLE released_icon_locations(
 file_id TEXT NOT NULL, location TEXT NOT NULL, released_at INTEGER NOT NULL, last_error TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(file_id,location),
 FOREIGN KEY(file_id,location) REFERENCES file_locations(file_id,location) ON DELETE CASCADE
);
CREATE INDEX released_icon_due ON released_icon_locations(released_at,location) WHERE last_error='';
CREATE TRIGGER catalog_icon_release AFTER DELETE ON catalog_icons WHEN OLD.file_id IS NOT NULL
BEGIN
 INSERT INTO released_icon_locations(file_id,location,released_at)
 SELECT file_id,location,unixepoch()*1000 FROM file_locations
 WHERE file_id=OLD.file_id AND location GLOB 'blobs/*'
 ON CONFLICT(file_id,location) DO UPDATE SET released_at=excluded.released_at,last_error='';
END;

-- The first 76 characters include the complete shard digest but no offset.
-- A loose blob has a shorter full location.
CREATE INDEX file_location_container ON file_locations(substr(location,1,76));
CREATE INDEX gc_platform_release_files_file ON platform_release_files(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_source_inputs_file ON source_inputs(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_parse_run_inputs_file ON parse_run_inputs(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_content_definitions_file ON content_definitions(raw_file_id) WHERE raw_file_id IS NOT NULL;
CREATE INDEX gc_asset_definitions_file ON asset_definitions(data_file_id) WHERE data_file_id IS NOT NULL;
CREATE INDEX gc_catalog_icons_file ON catalog_icons(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_project_file_entries_file ON project_file_entries(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_project_file_changes_file ON project_file_changes(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_project_file_parses_file ON project_file_parses(file_id) WHERE file_id IS NOT NULL;
CREATE INDEX gc_project_file_observations_file ON project_file_observations(file_id) WHERE file_id IS NOT NULL;

-- A file location is a replica. All other file object foreign keys are roots.
CREATE VIEW file_object_references AS
 SELECT file_id AS file_id FROM version_files WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM platform_release_files WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM source_inputs WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM parse_run_inputs WHERE file_id IS NOT NULL
 UNION ALL
 SELECT raw_file_id AS file_id FROM content_definitions WHERE raw_file_id IS NOT NULL
 UNION ALL
 SELECT data_file_id AS file_id FROM asset_definitions WHERE data_file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM catalog_icons WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM project_file_entries WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM project_file_changes WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM project_file_parses WHERE file_id IS NOT NULL
 UNION ALL
 SELECT file_id AS file_id FROM project_file_observations WHERE file_id IS NOT NULL;
