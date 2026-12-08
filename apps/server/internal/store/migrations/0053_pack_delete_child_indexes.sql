-- Explicit child-key indexes keep SQLite's pack-delete cascade from scanning
-- parse run and delivery histories belonging to every other pack.
CREATE INDEX idx_mod_content_runs_pack ON mod_content_runs(pack_id);
CREATE INDEX idx_delivery_checks_pack_fk ON delivery_checks(pack_id);
CREATE INDEX idx_delivery_checks_version_fk ON delivery_checks(pack_version_id) WHERE pack_version_id IS NOT NULL;
