-- The archive and other audit events share this outbox. Polling for semantic
-- selection changes only needs the undelivered members of this event type.
CREATE INDEX idx_mod_catalog_refresh_pending ON outbox_events(pack_id, aggregate_id)
WHERE event_type='mod.catalog.refresh' AND delivered_at IS NULL;
