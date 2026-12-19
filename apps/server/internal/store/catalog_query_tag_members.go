package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

const (
	catalogTagMemberMaxLimit      = 200
	catalogTagMemberEvidenceCap   = 1000
	catalogTagMemberEvidencePer   = 4
	catalogTagMemberEvidenceFetch = catalogTagMemberEvidenceCap + 1
)

// CatalogTagMemberEvidence names the definition row that put one member into one
// tag inside a single generation. entry_ordinal and nested_path are forwarded
// exactly as the publisher wrote them (today always 0 and '[]'), so the presence
// of evidence never implies deep nested-tag support.
type CatalogTagMemberEvidence struct {
	DefinitionID   string
	DefinitionPath string
	SourceID       string
	SourceName     string
	EntryOrdinal   int
	NestedPath     string
}

// CatalogTagMember is one member row of the shared display projection plus the
// membership facts only the tag tables carry. Icon fields mirror the batch name
// read so a member icon status means the same thing in both responses.
type CatalogTagMember struct {
	Resource          resourcefs.Resource
	SortKey           string
	Certainty         string
	IconStatus        string
	IconMime          string
	IconWidth         int
	IconHeight        int
	IconRenderer      string
	IconSHA256        string
	IconReason        string
	Evidence          []CatalogTagMemberEvidence
	EvidenceTruncated bool
}

// CatalogTagMemberPage is one bounded page of a tag's members at a pinned
// generation. Total is only measured when the caller asks for it.
type CatalogTagMemberPage struct {
	Generation   string
	Completeness string
	Stale        bool
	TagKeyID     string
	TagID        string
	Kind         string
	Registry     string
	Limit        int
	NextCursor   string
	Total        int64
	HasTotal     bool
	Members      []CatalogTagMember
}

type catalogTagMemberCursor struct {
	Version    int    `json:"v"`
	Generation string `json:"g"`
	Scope      string `json:"s"`
	SortKey    string `json:"k"`
	KeyID      string `json:"i"`
}

// catalogTagMemberFingerprint binds a cursor to pack, tag key and page size the
// same way the namespace cursor binds its own scope, so a cursor cannot be
// replayed against a different tag or a different limit.
func catalogTagMemberFingerprint(pack, tagKeyID string, limit int) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{pack, tagKeyID, strconv.Itoa(limit)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func decodeCatalogTagMemberCursor(value, fingerprint, generation string) (catalogTagMemberCursor, error) {
	var c catalogTagMemberCursor
	if len(value) > 65536 {
		return c, ErrInvalidArgument
	}
	body, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return c, ErrInvalidArgument
	}
	if err = json.Unmarshal(body, &c); err != nil || c.Version != 1 || c.Scope != fingerprint ||
		!utf8.ValidString(c.SortKey) || len(c.SortKey) > 1024 || strings.ContainsRune(c.SortKey, 0) ||
		!utf8.ValidString(c.KeyID) || len(c.KeyID) == 0 || len(c.KeyID) > 256 || strings.ContainsRune(c.KeyID, 0) {
		return c, ErrInvalidArgument
	}
	if generation != "" && generation != c.Generation {
		return c, ErrCatalogCursorConflict
	}
	return c, nil
}

func encodeCatalogTagMemberCursor(c catalogTagMemberCursor) string {
	body, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(body)
}

// A single owner supplies both the edges and their evidence. The requested
// generation still controls member labels, icons and pagination.
const tagProjectionGeneration = `(SELECT COALESCE(t.term_owner,t.generation_id)
 FROM catalog_query_entries t WHERE t.pack_id=:pack AND t.generation_id=:generation AND t.key_id=:tag AND t.kind='tag')`

// catalogTagMemberPageFrom builds the member page's join graph. tagMembers and
// the icon join are this read's own additions to the shared projection: the
// membership PK gives at most one row per member key and catalog_icons' primary
// key pins view_kind, so neither join can multiply a row the page would show
// twice, and the same graph therefore counts the complete member set.
func catalogTagMemberPageFrom() string {
	return catalogQueryDisplayFrom() + ` JOIN catalog_tag_members tm ON tm.pack_id=q.pack_id AND tm.generation_id=` + tagProjectionGeneration + ` AND tm.member_key_id=q.key_id` +
		` LEFT JOIN catalog_icons ic ON ic.pack_id=q.pack_id AND ic.generation_id=q.generation_id AND ic.key_id=q.key_id AND ic.view_kind='inventory' `
}

// catalogTagMemberPageStatement is the keyset page query. It is exposed as a
// builder so a test can prove it reads no definition bodies, the same way the
// browse page's statement is checked.
func catalogTagMemberPageStatement(packID, generation, tagKeyID, locale string, start catalogTagMemberCursor, limit int) (string, []any) {
	args := append(catalogDisplayArgs(packID, generation, locale), sql.Named("tag", tagKeyID), sql.Named("lim", limit+1),
		sql.Named("cs", start.SortKey), sql.Named("ck", start.KeyID))
	statement := `SELECT ` + catalogQueryDisplayColumns() + `,q.sort_key,tm.certainty,COALESCE(ic.status,''),COALESCE(ic.mime,''),COALESCE(ic.width,0),COALESCE(ic.height,0),COALESCE(ic.renderer_version,''),COALESCE(ic.input_sha256,''),COALESCE(ic.reason,'')` +
		catalogTagMemberPageFrom() +
		` WHERE q.pack_id=:pack AND q.generation_id=:generation AND tm.tag_key_id=:tag` +
		` AND (:cs='' OR q.sort_key>:cs OR (q.sort_key=:cs AND q.key_id>:ck))` +
		` ORDER BY q.sort_key,q.key_id LIMIT :lim`
	return statement, args
}

// catalogTagMemberCountStatement counts the complete member set over exactly the
// page's join graph, so a reported total can only describe rows this endpoint is
// able to hand back.
func catalogTagMemberCountStatement() string {
	return `SELECT COUNT(*)` + catalogTagMemberPageFrom() + ` WHERE q.pack_id=:pack AND q.generation_id=:generation AND tm.tag_key_id=:tag`
}

// catalogTagMemberEvidenceStatement names the definition behind each membership.
// The joins are all LEFT so a definition that has since lost its run or source
// row still reports its id instead of vanishing from the answer.
func catalogTagMemberEvidenceStatement(packID, generation, tagKeyID string, memberKeys []string) (string, []any) {
	holders := make([]string, 0, len(memberKeys))
	args := []any{sql.Named("pack", packID), sql.Named("generation", generation), sql.Named("tag", tagKeyID), sql.Named("lim", catalogTagMemberEvidenceFetch)}
	for i, key := range memberKeys {
		name := fmt.Sprintf("m%d", i)
		holders = append(holders, ":"+name)
		args = append(args, sql.Named(name, key))
	}
	statement := `SELECT em.member_key_id,em.definition_id,COALESCE(d.archive_path,''),COALESCE(pr.source_id,''),COALESCE(s.display_name,''),em.entry_ordinal,em.nested_path` +
		` FROM catalog_tag_member_evidence em` +
		` LEFT JOIN content_definitions d ON d.pack_id=em.pack_id AND d.id=em.definition_id` +
		` LEFT JOIN parse_runs pr ON pr.pack_id=d.pack_id AND pr.id=d.run_id` +
		` LEFT JOIN pack_content_sources s ON s.pack_id=em.pack_id AND s.id=pr.source_id` +
		` WHERE em.pack_id=:pack AND em.generation_id=` + tagProjectionGeneration + ` AND em.tag_key_id=:tag AND em.member_key_id IN (` + strings.Join(holders, ",") + `)` +
		` ORDER BY em.member_key_id,em.definition_id,em.entry_ordinal,em.id LIMIT :lim`
	return statement, args
}

// ReadCatalogTagMembers pages one tag's members inside a single published
// generation. Membership order reuses the publisher's sort_key and the cursor
// compares (sort_key,key_id) directly, so paging is a keyset walk rather than
// OFFSET or a full in-memory tag. Evidence is read only for the members this page
// actually returns, under its own row budget.
func (r *Repository) ReadCatalogTagMembers(ctx context.Context, packID, requested, tagKeyID, locale, cursor string, limit int, wantTotal bool) (result CatalogTagMemberPage, err error) {

	if tagKeyID == "" || len(tagKeyID) > 256 || strings.ContainsRune(tagKeyID, 0) || !utf8.ValidString(tagKeyID) {
		return result, ErrInvalidArgument
	}
	if !utf8.ValidString(locale) || strings.ContainsRune(locale, 0) || !utf8.ValidString(cursor) || strings.ContainsRune(cursor, 0) {
		return result, ErrInvalidArgument
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > catalogTagMemberMaxLimit {
		return result, ErrInvalidArgument
	}
	if m, e := r.mount(ctx, packID, requested, locale); e != nil {
		return result, e
	} else if m != nil {
		return m.members(tagKeyID, cursor, limit, wantTotal)
	}
	fingerprint := catalogTagMemberFingerprint(packID, tagKeyID, limit)
	start := catalogTagMemberCursor{}
	if cursor != "" {
		if start, err = decodeCatalogTagMemberCursor(cursor, fingerprint, requested); err != nil {
			return result, err
		}
	}
	result.Limit, result.TagKeyID = limit, tagKeyID
	result.Members = []CatalogTagMember{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		g, err := tx.queryGeneration(ctx, packID, requested)
		if err != nil {
			return err
		}
		result.Generation, result.Completeness, result.Stale = g.id, g.completeness, g.stale
		// A cursor is only valid inside the generation that issued it. Comparing it
		// against the resolved version also catches a caller who drops the generation
		// parameter after a rebuild, which would otherwise page a newer catalog with
		// an older cursor.
		if cursor != "" && start.Generation != g.id {
			return ErrCatalogCursorConflict
		}
		var tag struct{ id, kind, registry string }
		err = tx.db.QueryRowContext(ctx, `SELECT q.resource_id,q.kind,q.registry FROM catalog_query_entries q WHERE q.pack_id=:pack AND q.generation_id=:generation AND q.key_id=:tag AND q.kind='tag'`,
			sql.Named("pack", packID), sql.Named("generation", g.id), sql.Named("tag", tagKeyID)).Scan(&tag.id, &tag.kind, &tag.registry)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCatalogKeyNotFound
		}
		if err != nil {
			return err
		}
		result.TagID, result.Kind, result.Registry = tag.id, tag.kind, tag.registry
		if wantTotal {
			if err = tx.db.QueryRowContext(ctx, catalogTagMemberCountStatement(),
				sql.Named("pack", packID), sql.Named("generation", g.id), sql.Named("tag", tagKeyID)).Scan(&result.Total); err != nil {
				return err
			}
			result.HasTotal = true
		}
		statement, args := catalogTagMemberPageStatement(packID, g.id, tagKeyID, locale, start, limit)
		rows, err := tx.db.QueryContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var member CatalogTagMember
			var res resourcefs.Resource
			targets := append(catalogDisplayScanTargets(&res), &member.SortKey, &member.Certainty,
				&member.IconStatus, &member.IconMime, &member.IconWidth, &member.IconHeight, &member.IconRenderer, &member.IconSHA256, &member.IconReason)
			if err = rows.Scan(targets...); err != nil {
				return err
			}
			if len(result.Members) == limit {
				// The probe row proves a next page exists; it is not returned, so the
				// cursor must be built from the last kept member instead.
				last := result.Members[limit-1]
				result.NextCursor = encodeCatalogTagMemberCursor(catalogTagMemberCursor{Version: 1, Generation: g.id, Scope: fingerprint, SortKey: last.SortKey, KeyID: last.Resource.KeyID})
				break
			}
			member.Resource = res
			member.Evidence = []CatalogTagMemberEvidence{}
			result.Members = append(result.Members, member)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = tx.readCatalogTagMemberEvidence(ctx, packID, g.id, tagKeyID, result.Members); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return CatalogTagMemberPage{}, err
	}
	return result, nil
}

// readCatalogTagMemberEvidence attaches evidence rows for exactly the members on
// the page. One row is fetched past the budget so an over-budget page fails the
// whole request instead of silently returning fewer members' evidence than exist.
func (r *Repository) readCatalogTagMemberEvidence(ctx context.Context, packID, generation, tagKeyID string, members []CatalogTagMember) error {
	if len(members) == 0 {
		return nil
	}
	positions := make(map[string]int, len(members))
	keys := make([]string, 0, len(members))
	for i := range members {
		key := members[i].Resource.KeyID
		if _, ok := positions[key]; ok {
			continue
		}
		positions[key] = i
		keys = append(keys, key)
	}
	statement, args := catalogTagMemberEvidenceStatement(packID, generation, tagKeyID, keys)
	rows, err := r.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var memberKey, definitionID, definitionPath, sourceID, sourceName, nestedPath string
		var ordinal int
		if err = rows.Scan(&memberKey, &definitionID, &definitionPath, &sourceID, &sourceName, &ordinal, &nestedPath); err != nil {
			return err
		}
		count++
		if count > catalogTagMemberEvidenceCap {
			return ErrCatalogQueryTooLarge
		}
		i := positions[memberKey]
		member := &members[i]
		if len(member.Evidence) == catalogTagMemberEvidencePer {
			member.EvidenceTruncated = true
			continue
		}
		member.Evidence = append(member.Evidence, CatalogTagMemberEvidence{
			DefinitionID: definitionID, DefinitionPath: definitionPath, SourceID: sourceID, SourceName: sourceName,
			EntryOrdinal: ordinal, NestedPath: nestedPath,
		})
	}
	return errors.Join(rows.Err(), rows.Close())
}
