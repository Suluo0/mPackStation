package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// MountVersion intentionally differs from SQL query_version. Older adapters
// must never mistake a manifest-only generation for an empty SQL projection.
const MountVersion = "mounted-v1"

type MountBinding struct{ Source, Member, Digest, Run, LanguageDigest, LanguagePath string }
type MountInputs struct {
	Bindings                  []MountBinding
	Documents                 []CatalogContributionRecord
	Fingerprint, Completeness string
	sources                   []catalogSourceRun
}

func (r *Repository) MountInputs(ctx context.Context, input CatalogInputSet) (m MountInputs, err error) {
	var docs []catalogSourceRun
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		var e error
		m.sources, m.Fingerprint, m.Completeness, e = tx.catalogGenerationInputs(ctx, input.PackID, input)
		if e != nil {
			return e
		}
		runs := map[string]string{}
		for _, s := range m.sources {
			if s.kind == "document" {
				docs = append(docs, s)
			} else if s.enabled == "true" && s.condition == "true" && s.runID != "" {
				runs[s.sourceID] = s.runID
			}
		}
		rows, e := tx.db.QueryContext(ctx, `SELECT s.id,m.id,f.sha256,coalesce(l.sha256,''),coalesce(a.logical_path,'') FROM pack_content_sources s
 JOIN pack_mods m ON m.pack_id=s.pack_id AND m.current_selection_id=s.selection_id AND m.status='installed'
 JOIN source_inputs i ON i.pack_id=s.pack_id AND i.source_id=s.id AND i.input_no=0 JOIN file_objects f ON f.id=i.file_id
 LEFT JOIN source_inputs a ON a.pack_id=s.pack_id AND a.source_id=s.id AND a.role='language'
 LEFT JOIN file_objects l ON l.id=a.file_id WHERE s.pack_id=? AND (coalesce(m.sha1,'')='' OR m.sha1=f.sha1) ORDER BY s.id`, input.PackID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var b MountBinding
			if e = rows.Scan(&b.Source, &b.Member, &b.Digest, &b.LanguageDigest, &b.LanguagePath); e != nil {
				return e
			}
			if b.Run = runs[b.Source]; b.Run != "" {
				m.Bindings = append(m.Bindings, b)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(m.Bindings) != len(runs) {
			return ErrConflict
		}
		return nil
	})
	if err == nil && len(docs) > 0 {
		m.Documents, err = r.sourceContributions(ctx, input.PackID, docs)
	}
	return
}

type MountHead struct {
	ID, Fingerprint, Completeness string
	BuiltAt                       int64
	Stale                         bool
}

func (r *Repository) MountHead(ctx context.Context, pack string) (h MountHead, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT g.id,g.input_sha256,g.completeness,g.finished_at,
 st.source_revision<>st.built_revision OR g.config_revision<>p.config_revision
 FROM packs p JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id
 JOIN pack_catalog_state st ON st.pack_id=p.id WHERE p.id=? AND g.status='ready' AND g.query_version=?`, pack, MountVersion).Scan(&h.ID, &h.Fingerprint, &h.Completeness, &h.BuiltAt, &h.Stale)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// PublishMount commits only the fenced input receipt. A late parser, changed
// selection, expired lease or changed project revision invalidates the build.
func (r *Repository) PublishMount(ctx context.Context, input CatalogInputSet, expected MountInputs, c Catalog, request, locale string, authority CatalogPublicationAuthority) (h MountHead, err error) {
	pack := input.PackID
	err = r.WithTx(ctx, func(tx *Repository) error {
		if e := tx.checkCatalogPublicationAuthority(ctx, pack, input.ConfigRevision, authority); e != nil {
			return e
		}
		if e := tx.checkCatalogGenerationRevision(ctx, pack, input.ConfigRevision, c.Revision); e != nil {
			return e
		}
		sources, digest, complete, e := tx.catalogGenerationInputs(ctx, pack, input)
		if e != nil {
			return e
		}
		if digest != expected.Fingerprint {
			return ErrConflict
		}
		if len(c.Unresolved) > 0 {
			complete = "partial"
		}
		now := time.Now()
		h = MountHead{ID: NewScopedID("view", pack, fmt.Sprintf("%s/%d", digest, now.UnixNano())) + "." + locale, Fingerprint: digest, Completeness: complete, BuiltAt: c.BuiltAt}
		diag, _ := json.Marshal(map[string]any{"warnings": c.Warnings})
		if _, e = tx.db.ExecContext(ctx, `INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at,finished_at,diagnostics,recipe_presentation_version,query_version) VALUES(?,?,?,?,?,'building',?,?,NULL,?,'recipe-display-v1',?)`, pack, h.ID, input.ConfigRevision, digest, MountVersion, complete, c.BuiltAt, string(diag), MountVersion); e != nil {
			return e
		}
		if e = tx.bindGenerationSources(ctx, pack, h.ID, sources); e != nil {
			return e
		}
		if _, e = tx.db.ExecContext(ctx, `UPDATE catalog_generations SET status='superseded',superseded_at=? WHERE pack_id=? AND status='ready'`, now.UnixMilli(), pack); e != nil {
			return e
		}
		if _, e = tx.db.ExecContext(ctx, `UPDATE catalog_generations SET status='ready',finished_at=? WHERE pack_id=? AND id=?`, c.BuiltAt, pack, h.ID); e != nil {
			return e
		}
		if _, e = tx.db.ExecContext(ctx, `UPDATE packs SET current_generation_id=? WHERE id=? AND config_revision=?`, h.ID, pack, input.ConfigRevision); e != nil {
			return e
		}
		return tx.finishCatalogPublicationState(ctx, pack, request, c)
	})
	return
}

func (r *Repository) SetMountedReader(fn func(context.Context, string, string, string) (*MemoryCatalog, error)) {
	r.mounted = fn
}
func (r *Repository) mount(ctx context.Context, pack, generation, locale string) (*MemoryCatalog, error) {
	if r.mounted == nil {
		return nil, nil
	}
	return r.mounted(ctx, pack, generation, locale)
}

// RecipeFacts keeps presentation and mentions separate from crafting edges.
func RecipeFacts(r CatalogRecipe) (CatalogRecipePresentation, []CatalogRecipeRef, error) {
	p, err := recipePresentation(r)
	return p, recipeMentions(r), err
}

// SelectedMount fetches the exact verified file binding for per-mod browsing.
func (r *Repository) SelectedMount(ctx context.Context, pack, member string) (b MountBinding, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT s.id,m.id,f.sha256 FROM pack_mods m
 JOIN pack_content_sources s ON m.pack_id=s.pack_id AND m.current_selection_id=s.selection_id
 JOIN source_inputs i ON i.pack_id=s.pack_id AND i.source_id=s.id AND i.input_no=0
 JOIN file_objects f ON f.id=i.file_id WHERE m.pack_id=? AND m.id=? AND m.sha1=f.sha1`, pack, member).Scan(&b.Source, &b.Member, &b.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}
