package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// DeliveryAuthority captures a version's current database inputs in one read
// snapshot. Sorted semantic inputs avoid invalidating checks on timestamps or
// solver rewrites that produce the same result.
func (r *Repository) DeliveryAuthority(ctx context.Context, packID, versionID string) (json.RawMessage, error) {
	var state string
	err := r.db.QueryRowContext(ctx, `
		SELECT json_object(
			'pack', json_array(p.id,p.name,p.mc_version,p.loader,p.loader_version),
			'version', json_array(v.id,v.version,v.channel,v.lock_id),
			'lock', (SELECT l.snapshot_sha256 FROM pack_locks l WHERE l.pack_id=p.id
				AND v.lock_id=l.id),
			'mods', (SELECT json_group_array(json(item)) FROM (
				SELECT json_array(m.id,m.current_selection_id,m.status,m.file_name,m.sha1,m.required,m.project_id,m.version_id,m.imported_logical_path) item
				FROM pack_mods m WHERE m.pack_id=p.id AND m.status NOT IN ('removed','disabled') ORDER BY m.id)),
			'dependencies', (SELECT json_group_array(json(item)) FROM (
				SELECT DISTINCT json_array(d.from_pack_mod_id,d.to_project_id,d.to_version_id,d.type,d.constraint_text) item
				FROM mod_dependencies d WHERE d.pack_id=p.id
				AND (d.lock_id IS NULL OR d.lock_id=COALESCE(v.lock_id,(
					SELECT l.id FROM pack_locks l WHERE l.pack_id=p.id ORDER BY l.created_at DESC,l.id DESC LIMIT 1)))
				ORDER BY item)),
			'conflicts', (SELECT json_group_array(json(item)) FROM (
				SELECT json_array(c.kind,c.fingerprint,c.severity,c.status,c.summary) item FROM conflicts c
				WHERE c.pack_id=p.id AND c.status='pending' ORDER BY item)),
			'content', (SELECT json_group_array(json(item)) FROM (
				SELECT json_object('id',d.id,'revisionId',c.id,'kind',d.kind,'name',d.slug,'state',c.state,'payload',json(c.payload)) item
				FROM content_documents d LEFT JOIN content_revisions c ON c.document_id=d.id AND c.id=COALESCE(d.active_revision_id,
					(SELECT id FROM content_revisions WHERE document_id=d.id AND state='applied'))
				WHERE d.pack_id=p.id AND (d.active_revision_id IS NOT NULL OR c.id IS NOT NULL) ORDER BY d.id)),
			'quest', (SELECT json_object(
				'id',COALESCE(q.active_revision_id,qr.id),'state',qr.state,'meta',json(qr.meta),
				'chapters',(SELECT json_group_array(json(item)) FROM (
					SELECT json_array(id,title,description,cover_color,position,json(meta)) item FROM quest_chapters WHERE revision_id=qr.id ORDER BY id)),
				'nodes',(SELECT json_group_array(json(item)) FROM (
					SELECT json_array(id,chapter_id,title,description,icon,x,y,json(prerequisites),json(rewards),json(mod_refs),position,json(meta)) item
					FROM quest_nodes WHERE revision_id=qr.id ORDER BY id)),
				'edges',(SELECT json_group_array(json(item)) FROM (
					SELECT json_array(id,from_node_id,to_node_id) item FROM quest_edges WHERE revision_id=qr.id ORDER BY id))
			) FROM quest_books q LEFT JOIN quest_revisions qr ON qr.quest_book_id=q.id
				AND qr.id=COALESCE(q.active_revision_id,(SELECT id FROM quest_revisions WHERE quest_book_id=q.id AND state='applied'))
				WHERE q.pack_id=p.id AND (q.active_revision_id IS NOT NULL OR qr.id IS NOT NULL)),
			'assemblySources', (SELECT json_group_array(json(item)) FROM (
				SELECT json_array(s.id,i.logical_path,i.file_id,s.descriptor) item
				FROM pack_content_sources s JOIN source_inputs i ON i.pack_id=s.pack_id AND i.source_id=s.id
				WHERE s.pack_id=p.id AND (i.role='archive_override' OR json_extract(s.descriptor,'$.assembly_asset')=1)
				ORDER BY s.id,i.input_no)),
			'projectFiles', (SELECT json_group_array(json(item)) FROM (
				SELECT json_array(e.root_id,e.path,e.file_id,e.source_id) item FROM project_file_entries e
				WHERE e.pack_id=p.id ORDER BY e.root_id,e.path))
		)
		FROM pack_versions v JOIN packs p ON p.id=v.pack_id WHERE p.id=? AND v.id=?`, packID, versionID).Scan(&state)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return json.RawMessage(state), err
}

// BuiltSourceManifest ties the artifact fingerprint to the retained file list
// and exact build input metadata.
func (r *Repository) BuiltSourceManifest(ctx context.Context, artifact ArtifactRecord) (json.RawMessage, error) {
	var manifest string
	err := r.db.QueryRowContext(ctx, `SELECT payload FROM pack_version_inputs
		WHERE pack_version_id=? AND kind='build_config' AND input_hash=? AND source_id LIKE 'manifest:%'`,
		artifact.PackVersionID, artifact.SourceFingerprint).Scan(&manifest)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return json.RawMessage(manifest), err
}
