-- Workbench organization only: these records never relocate dependency files.
CREATE TABLE workbench_folders (
  id TEXT PRIMARY KEY,
  pack_id TEXT NOT NULL REFERENCES packs(id) ON DELETE CASCADE,
  area TEXT NOT NULL CHECK(area IN ('project','game','mods','items','recipes','assets','quest','content')),
  parent_id TEXT,
  name TEXT NOT NULL CHECK(length(name)>0),
  category_key TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE(pack_id, area, id),
  FOREIGN KEY(pack_id, area, parent_id) REFERENCES workbench_folders(pack_id, area, id) ON DELETE CASCADE,
  CHECK((area='mods' AND length(category_key)>0) OR (area<>'mods' AND category_key=''))
);
-- Preserve case-distinct legacy categories; new mutations additionally check
-- siblings with NOCASE inside the write transaction.
CREATE UNIQUE INDEX workbench_folder_sibling_name ON workbench_folders(pack_id,area,COALESCE(parent_id,''),name);
CREATE UNIQUE INDEX workbench_folder_mod_key ON workbench_folders(pack_id,category_key) WHERE area='mods';
CREATE INDEX workbench_folder_parent ON workbench_folders(pack_id,area,parent_id);

-- Existing categories remain distinct root folders, including legacy labels.
INSERT INTO workbench_folders(id,pack_id,area,parent_id,name,category_key,created_at,updated_at)
SELECT 'wdir-'||lower(hex(randomblob(12))),pack_id,'mods',NULL,trim(category),trim(category),MIN(added_at),MAX(updated_at)
FROM pack_mods WHERE origin<>'builtin' AND status<>'removed' AND trim(COALESCE(category,''))<>''
GROUP BY pack_id,trim(category);
