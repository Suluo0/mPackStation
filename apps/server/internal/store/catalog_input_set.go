package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// CatalogSourceManifest is the store-owned view of currently contributing
// sources and their exact immutable file inputs. Hosts may attach parser and
// rule expectations, but cannot alter membership or input identity.
type CatalogSourceManifest struct {
	PackID, SourceID, Kind string
	InputFingerprint       string
	EnabledResult          string
	ConditionResult        string
	ProjectPath            string
	KubeJS2101             bool
}

type CatalogHostSnapshot struct {
	Pack                PackRecord
	ConfigRevision      int64
	SourceRevision      int64
	Sources             []CatalogSourceManifest
	ManifestFingerprint string
}

func (r *Repository) CatalogHostSnapshot(ctx context.Context, packID string) (snapshot CatalogHostSnapshot, err error) {
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		snapshot.Pack, err = tx.GetPack(ctx, packID)
		if err != nil {
			return err
		}
		snapshot.ConfigRevision, err = tx.GetPackConfigRevision(ctx, packID)
		if err != nil {
			return err
		}
		if err = tx.db.QueryRowContext(ctx, `SELECT source_revision FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&snapshot.SourceRevision); err != nil {
			return err
		}
		snapshot.Sources, snapshot.ManifestFingerprint, err = tx.CatalogSourceManifest(ctx, packID)
		return err
	})
	return snapshot, err
}

// CatalogSourceExpectation is computed by the parser/source host for one
// member of a store-provided manifest.
type CatalogSourceExpectation struct {
	SourceID, InputFingerprint  string
	ParserVersion               string
	EnvironmentSHA256           string
	CompatibleParserVersion     string
	CompatibleEnvironmentSHA256 string
	SourceRulesVersion          string
	ConditionRulesVersion       string
	EnabledResult               string
	ConditionResult             string
	OrderEvidence               json.RawMessage
}

// CatalogInputSet binds host expectations to one complete store manifest.
type CatalogInputSet struct {
	PackID, ManifestFingerprint string
	ConfigRevision              int64
	Sources                     []CatalogSourceExpectation
}

func expectationFor(input CatalogInputSet, sourceID string) (CatalogSourceExpectation, bool) {
	for _, source := range input.Sources {
		if source.SourceID == sourceID {
			return source, true
		}
	}
	return CatalogSourceExpectation{}, false
}

func (r *Repository) validateCatalogInputSet(ctx context.Context, packID string, input CatalogInputSet, actual []catalogSourceRun) error {
	if input.PackID != packID || input.ConfigRevision < 1 || input.ManifestFingerprint == "" || len(input.Sources) != len(actual) {
		return ErrConflict
	}
	revision, err := r.GetPackConfigRevision(ctx, packID)
	if err != nil {
		return err
	}
	if revision != input.ConfigRevision {
		return ErrConflict
	}
	manifest, fingerprint, err := r.CatalogSourceManifest(ctx, packID)
	if err != nil {
		return err
	}
	if fingerprint != input.ManifestFingerprint || len(manifest) != len(input.Sources) {
		return ErrConflict
	}
	byID := make(map[string]CatalogSourceManifest, len(manifest))
	for _, member := range manifest {
		byID[member.SourceID] = member
	}
	seen := make(map[string]bool, len(input.Sources))
	for _, expected := range input.Sources {
		if !validCatalogSourceExpectation(expected) {
			return ErrInvalidArgument
		}
		member, ok := byID[expected.SourceID]
		if !ok || seen[expected.SourceID] || member.InputFingerprint != expected.InputFingerprint {
			return ErrConflict
		}
		seen[expected.SourceID] = true
	}
	return nil
}

func validCatalogSourceExpectation(source CatalogSourceExpectation) bool {
	if source.SourceID == "" || len(source.ParserVersion) > 256 || len(source.SourceRulesVersion) > 128 || len(source.ConditionRulesVersion) > 128 {
		return false
	}
	if (source.CompatibleParserVersion == "") != (source.CompatibleEnvironmentSHA256 == "") ||
		len(source.CompatibleParserVersion) > 256 {
		return false
	}
	for _, value := range []string{source.EnvironmentSHA256, source.CompatibleEnvironmentSHA256} {
		if value == "" {
			continue
		}
		if len(value) != 64 {
			return false
		}
		if _, err := hex.DecodeString(value); err != nil || strings.ToLower(value) != value {
			return false
		}
	}
	if source.EnabledResult != "true" && source.EnabledResult != "false" && source.EnabledResult != "unknown" {
		return false
	}
	if source.ConditionResult != "true" && source.ConditionResult != "false" && source.ConditionResult != "unknown" {
		return false
	}
	return len(source.OrderEvidence) <= 16*1024 && (len(source.OrderEvidence) == 0 || json.Valid(source.OrderEvidence))
}

func (r *Repository) CatalogSourceManifest(ctx context.Context, packID string) ([]CatalogSourceManifest, string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.kind,
CASE WHEN json_extract(s.descriptor,'$.resource_enabled')=0 THEN 'false' WHEN json_extract(s.descriptor,'$.resource_enabled')=1 THEN 'true' WHEN s.selection_id IS NOT NULL THEN 'true' ELSE 'unknown' END,
CASE WHEN json_extract(s.descriptor,'$.resource_condition_result') IN('true','false','unknown') THEN json_extract(s.descriptor,'$.resource_condition_result') WHEN s.selection_id IS NOT NULL THEN 'true' ELSE 'unknown' END,
COALESCE((SELECT e.path FROM project_file_entries e WHERE e.pack_id=s.pack_id AND e.source_id=s.id),''),
EXISTS(SELECT 1 FROM pack_mods pm WHERE pm.pack_id=s.pack_id AND pm.current_selection_id=s.selection_id
 AND pm.status='installed' AND pm.mod_id='kubejs' AND pm.file_name GLOB 'kubejs-neoforge-2101.*.jar')
FROM pack_content_sources s WHERE s.pack_id=? AND (
(s.selection_id IS NOT NULL AND EXISTS(SELECT 1 FROM pack_mod_selections x JOIN pack_mods pm ON pm.pack_id=x.pack_id AND pm.id=x.pack_mod_id AND pm.current_selection_id=x.id WHERE x.pack_id=s.pack_id AND x.id=s.selection_id AND pm.status='installed'))
OR (s.selection_id IS NULL AND json_extract(s.descriptor,'$.resource_indexed')=1 AND EXISTS(SELECT 1 FROM project_file_entries e JOIN project_roots pr ON pr.pack_id=e.pack_id AND pr.id=e.root_id JOIN packs p ON p.id=e.pack_id WHERE e.pack_id=s.pack_id AND e.source_id=s.id AND pr.directory=p.instance_dir))) ORDER BY s.id`, packID)
	if err != nil {
		return nil, "", err
	}
	var manifest []CatalogSourceManifest
	for rows.Next() {
		var source CatalogSourceManifest
		source.PackID = packID
		if err := rows.Scan(&source.SourceID, &source.Kind, &source.EnabledResult, &source.ConditionResult, &source.ProjectPath, &source.KubeJS2101); err != nil {
			rows.Close()
			return nil, "", err
		}
		manifest = append(manifest, source)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, "", err
	}
	ids := make([]string, len(manifest))
	for i := range manifest {
		ids[i] = manifest[i].SourceID
	}
	parts, err := r.catalogInputTuples(ctx, packID, ids)
	if err != nil {
		return nil, "", err
	}
	for i := range manifest {
		source := &manifest[i]
		sum := sha256.Sum256(parts[source.SourceID])
		source.InputFingerprint = hex.EncodeToString(sum[:])
	}
	body, _ := json.Marshal(manifest)
	digest := sha256.Sum256(body)
	return manifest, hex.EncodeToString(digest[:]), nil
}

// One ordered read for the selected sources, including unresolved inputs.
// JSON tuples keep the legacy fingerprint byte-for-byte even for paths
// containing delimiters. Never fetch historical sources from another view.
func (r *Repository) catalogInputTuples(ctx context.Context, pack string, ids []string) (map[string][]byte, error) {
	selected, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT i.source_id,i.input_no,i.role,i.logical_path,f.sha256
 FROM json_each(?) selected CROSS JOIN source_inputs i JOIN file_objects f ON f.id=i.file_id
 WHERE i.pack_id=? AND i.source_id=selected.value ORDER BY i.source_id,i.input_no`, string(selected), pack)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	parts := make(map[string][]byte, len(ids))
	for rows.Next() {
		var n int
		var id, role, path, digest string
		if err := rows.Scan(&id, &n, &role, &path, &digest); err != nil {
			return nil, err
		}
		part, err := json.Marshal([]any{n, role, path, digest})
		if err != nil {
			return nil, err
		}
		parts[id] = append(parts[id], part...)
	}
	return parts, errors.Join(rows.Err(), rows.Close())
}
