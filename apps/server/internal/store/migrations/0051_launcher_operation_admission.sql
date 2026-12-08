-- A task may admit an external launcher effect once, across every lease epoch.
-- An admitted operation with no completion proof is an unknown outcome; retry
-- must not interpret that absence as permission to start a second process.
CREATE TABLE launcher_operations (
    task_id TEXT PRIMARY KEY REFERENCES tasks(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL CHECK(kind IN ('launcher_install', 'launcher_launch')),
    pack_id TEXT NOT NULL DEFAULT '',
    input_version TEXT NOT NULL CHECK(length(input_version)>0),
    minecraft_dir TEXT NOT NULL CHECK(length(minecraft_dir)>0),
    version_id TEXT NOT NULL DEFAULT '',
    session_id TEXT REFERENCES run_sessions(id) ON DELETE RESTRICT,
    status TEXT NOT NULL CHECK(status IN ('admitted', 'started', 'succeeded', 'unknown')),
    admitted_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK((kind='launcher_launch' AND session_id IS NOT NULL) OR
          (kind='launcher_install' AND session_id IS NULL))
);
