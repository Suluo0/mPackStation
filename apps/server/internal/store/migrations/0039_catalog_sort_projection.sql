-- Fixed publication-time ordering keys; old generations require explicit
-- rebuild rather than sorting incomplete keys or collating on each query.
ALTER TABLE catalog_query_entries ADD COLUMN id_order TEXT NOT NULL DEFAULT '';
ALTER TABLE catalog_query_entries ADD COLUMN type_order TEXT NOT NULL DEFAULT '';
CREATE INDEX catalog_query_id_order ON catalog_query_entries(pack_id,generation_id,kind,registry,id_order,sort_key,key_id);
CREATE INDEX catalog_query_id_all_order ON catalog_query_entries(pack_id,generation_id,id_order,sort_key,key_id);
CREATE INDEX catalog_query_id_kind_order ON catalog_query_entries(pack_id,generation_id,kind,id_order,sort_key,key_id);
CREATE INDEX catalog_query_type_order ON catalog_query_entries(pack_id,generation_id,kind,registry,type_order,sort_key,key_id);
CREATE INDEX catalog_query_type_all_order ON catalog_query_entries(pack_id,generation_id,type_order,sort_key,key_id);
CREATE INDEX catalog_query_type_kind_order ON catalog_query_entries(pack_id,generation_id,kind,type_order,sort_key,key_id);
CREATE TABLE catalog_query_name_orders (
 pack_id TEXT NOT NULL,generation_id TEXT NOT NULL,key_id TEXT NOT NULL,
 locale TEXT NOT NULL,kind TEXT NOT NULL,registry TEXT NOT NULL,
 name_order TEXT NOT NULL,base_order TEXT NOT NULL,
 PRIMARY KEY(pack_id,generation_id,key_id,locale),
 FOREIGN KEY(pack_id,generation_id,key_id) REFERENCES catalog_query_entries(pack_id,generation_id,key_id) ON DELETE CASCADE
);
CREATE INDEX catalog_query_name_order ON catalog_query_name_orders(pack_id,generation_id,locale,kind,registry,name_order,base_order,key_id);
CREATE INDEX catalog_query_name_all_order ON catalog_query_name_orders(pack_id,generation_id,locale,name_order,base_order,key_id);
CREATE INDEX catalog_query_name_kind_order ON catalog_query_name_orders(pack_id,generation_id,locale,kind,name_order,base_order,key_id);
CREATE TRIGGER catalog_query_name_identity_insert BEFORE INSERT ON catalog_query_name_orders
WHEN NOT EXISTS(SELECT 1 FROM catalog_query_entries q WHERE q.pack_id=NEW.pack_id AND q.generation_id=NEW.generation_id AND q.key_id=NEW.key_id AND q.kind=NEW.kind AND q.registry=NEW.registry AND q.sort_key=NEW.base_order)
BEGIN SELECT RAISE(ABORT,'catalog name order identity mismatch'); END;
CREATE TRIGGER catalog_query_name_identity_update BEFORE UPDATE ON catalog_query_name_orders
WHEN NOT EXISTS(SELECT 1 FROM catalog_query_entries q WHERE q.pack_id=NEW.pack_id AND q.generation_id=NEW.generation_id AND q.key_id=NEW.key_id AND q.kind=NEW.kind AND q.registry=NEW.registry AND q.sort_key=NEW.base_order)
BEGIN SELECT RAISE(ABORT,'catalog name order identity mismatch'); END;
