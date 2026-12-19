package store

// mod_content_repo.go owns the SQL boundary for extracted mod content.
// Domain validation stays in service; this package only performs parameterized
// SQL and commits the related activity/outbox/audit records atomically.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

var modContentSeq uint64

const modContentColumns = `c.id,c.pack_id,c.mod_id,c.modid,c.version,c.kind,c.path,c.key,COALESCE(d.raw_text,c.payload),c.is_dynamic,c.parse_error,c.parsed_at`

const modContentFrom = ` FROM mod_content c
LEFT JOIN mod_content_definition_refs body ON body.mod_content_id=c.id
LEFT JOIN content_definitions d ON d.pack_id=body.pack_id AND d.id=body.definition_id`

// ModContentRecord is one extracted content row from a mod jar.
type ModContentRecord struct {
	ID, PackID, ModID, Modid, Version, Kind, Path, Key, Payload, ParseError string
	IsDynamic, ParsedAt                                                     int64
}

// ModContentRunRecord is one parse run summary. UNIQUE(mod_id, sha1) makes
// repeat parsing of the same jar version idempotent.
type ModContentRunRecord struct {
	ID, PackID, ModID, SHA1, Status, ErrorMessage     string
	TotalFiles, ParsedCount, DynamicCount, ErrorCount int
	StartedAt, FinishedAt                             int64
}

func ModContentEvidence(packID, requestID string, at int64, action, aggregateID string, detail any) (ActivityRecord, []any, []any) {
	detailJSON, _ := json.Marshal(detail)
	seq := atomic.AddUint64(&modContentSeq, 1)
	return ActivityRecord{ID: fmt.Sprintf("activity-modcontent-%s-%d-%d", aggregateID, at, seq), PackID: packID, Kind: "content", Action: action, Text: action, At: at},
		[]any{fmt.Sprintf("outbox-modcontent-%s-%d-%d", aggregateID, at, seq), packID, "pack_mod", aggregateID, action, string(detailJSON), 0, at},
		[]any{fmt.Sprintf("audit-modcontent-%s-%s-%d-%d", action, aggregateID, at, seq), packID, action, string(detailJSON), requestID, at}
}

func AddModContentEvidence(ctx context.Context, r *Repository, packID, requestID string, at int64, action, aggregateID string, detail any) error {
	a, outbox, audit := ModContentEvidence(packID, requestID, at, action, aggregateID, detail)
	if err := r.AddActivity(ctx, a, detailMap(detail), requestID); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO outbox_events(id,pack_id,aggregate_type,aggregate_id,event_type,payload,attempts,next_attempt_at,created_at) VALUES (?,?,?,?,?,?,0,?,?)`, outbox...); err != nil {
		return fmt.Errorf("insert mod_content outbox: %w", err)
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO audit_events(id,pack_id,principal_kind,principal_id,action,detail,request_id,created_at) VALUES (?,?, 'local','local',?,?,?,?)`, audit...); err != nil {
		return fmt.Errorf("insert mod_content audit: %w", err)
	}
	return nil
}

// UpsertModContentRun inserts or updates a run row. UNIQUE(mod_id, sha1)
// means a re-parse of the same version updates the existing run in place.
func (r *Repository) UpsertModContentRun(ctx context.Context, run ModContentRunRecord) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO mod_content_runs(id,pack_id,mod_id,sha1,status,total_files,parsed_count,dynamic_count,error_count,error_message,started_at,finished_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(mod_id,sha1) DO UPDATE SET status=excluded.status,total_files=excluded.total_files,parsed_count=excluded.parsed_count,dynamic_count=excluded.dynamic_count,error_count=excluded.error_count,error_message=excluded.error_message,finished_at=excluded.finished_at`,
		run.ID, run.PackID, run.ModID, run.SHA1, run.Status, run.TotalFiles, run.ParsedCount, run.DynamicCount, run.ErrorCount, run.ErrorMessage, run.StartedAt, nullInt64(run.FinishedAt))
	return err
}

// GetModContentRun returns the latest run for a mod (any sha1), or ErrNotFound.
func (r *Repository) LatestModContentRun(ctx context.Context, modID string) (ModContentRunRecord, error) {
	var run ModContentRunRecord
	err := r.db.QueryRowContext(ctx, `SELECT id,pack_id,mod_id,sha1,status,total_files,parsed_count,dynamic_count,error_count,error_message,started_at,COALESCE(finished_at,0) FROM mod_content_runs WHERE mod_id=? ORDER BY started_at DESC LIMIT 1`, modID).
		Scan(&run.ID, &run.PackID, &run.ModID, &run.SHA1, &run.Status, &run.TotalFiles, &run.ParsedCount, &run.DynamicCount, &run.ErrorCount, &run.ErrorMessage, &run.StartedAt, &run.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	return run, err
}

// GetModContentRunBySHA returns the run for an exact (mod_id, sha1).
func (r *Repository) GetModContentRunBySHA(ctx context.Context, modID, sha1 string) (ModContentRunRecord, error) {
	var run ModContentRunRecord
	err := r.db.QueryRowContext(ctx, `SELECT id,pack_id,mod_id,sha1,status,total_files,parsed_count,dynamic_count,error_count,error_message,started_at,COALESCE(finished_at,0) FROM mod_content_runs WHERE mod_id=? AND sha1=?`, modID, sha1).
		Scan(&run.ID, &run.PackID, &run.ModID, &run.SHA1, &run.Status, &run.TotalFiles, &run.ParsedCount, &run.DynamicCount, &run.ErrorCount, &run.ErrorMessage, &run.StartedAt, &run.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	return run, err
}

// ReplaceModContent deletes all existing rows for a mod and inserts the new
// set atomically. Called inside the task handler transaction.
func (r *Repository) ReplaceModContent(ctx context.Context, packID, modID string, items []ModContentRecord) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		if _, err := tx.db.ExecContext(ctx, `DELETE FROM mod_content WHERE mod_id=?`, modID); err != nil {
			return fmt.Errorf("delete old mod_content: %w", err)
		}
		for _, it := range items {
			if _, err := tx.db.ExecContext(ctx, `INSERT INTO mod_content(id,pack_id,mod_id,modid,version,kind,path,key,payload,is_dynamic,parse_error,parsed_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
				it.ID, it.PackID, it.ModID, it.Modid, it.Version, it.Kind, it.Path, it.Key, it.Payload, it.IsDynamic, it.ParseError, it.ParsedAt); err != nil {
				return fmt.Errorf("insert mod_content %s: %w", it.Path, err)
			}
		}
		return nil
	})
}

// ReplaceModContentAndFinishRun atomically replaces all mod_content rows for a
// mod and updates the corresponding run row to its terminal state. This
// guarantees that content and run status never diverge (e.g. content replaced
// but run stuck in "running").
func (r *Repository) ReplaceModContentAndFinishRun(ctx context.Context, packID, modID string, items []ModContentRecord, run ModContentRunRecord, definitions ...ScopedDefinition) error {
	if len(definitions) != 0 && len(definitions) != len(items) {
		return ErrInvalidArgument
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		return tx.withPreparedWrites(func(view *Repository) error {
			return view.replaceModContentAndFinishRun(ctx, packID, modID, items, run, definitions)
		})
	})
}

// PublishModContentParse commits immutable evidence, the directory projection,
// and the succeeded run together. A failed projection cannot leave eligible
// immutable evidence behind and make the next attempt skip publication.
func (r *Repository) PublishModContentParse(ctx context.Context, parse ScopedParse, items []ModContentRecord, run ModContentRunRecord, requestID string, detail any) error {
	if len(parse.Definitions) != len(items) || parse.PackID != run.PackID || parse.RunID != run.ID {
		return ErrInvalidArgument
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		return tx.withPreparedWrites(func(view *Repository) error {
			if err := view.persistScopedParse(ctx, parse); err != nil {
				return err
			}
			if parse.SegmentFiles > 0 {
				if len(items) != 0 || parse.SegmentFiles != run.TotalFiles {
					return ErrInvalidArgument
				}
				if err := view.UpsertModContentRun(ctx, run); err != nil {
					return err
				}
			} else if err := view.replaceModContentAndFinishRun(ctx, parse.PackID, run.ModID, items, run, parse.Definitions); err != nil {
				return err
			}
			return AddModContentEvidence(ctx, view, parse.PackID, requestID, parse.CreatedAt, "mod_content.parsed", run.ModID, detail)
		})
	})
}

func (tx *Repository) replaceModContentAndFinishRun(ctx context.Context, packID, modID string, items []ModContentRecord, run ModContentRunRecord, definitions []ScopedDefinition) error {
	if _, err := tx.execPrepared(ctx, `DELETE FROM mod_content WHERE mod_id=?`, modID); err != nil {
		return fmt.Errorf("delete old mod_content: %w", err)
	}
	for start := 0; start < len(items); start += parseWriteBatchSize {
		batch := items[start:min(start+parseWriteBatchSize, len(items))]
		args := make([]any, 0, len(batch)*12)
		for _, it := range batch {
			payload := it.Payload
			if len(definitions) != 0 {
				payload = "{}"
			}
			args = append(args, it.ID, it.PackID, it.ModID, it.Modid, it.Version, it.Kind, it.Path, it.Key, payload, it.IsDynamic, it.ParseError, it.ParsedAt)
		}
		if _, err := tx.execPrepared(ctx, `INSERT INTO mod_content(id,pack_id,mod_id,modid,version,kind,path,key,payload,is_dynamic,parse_error,parsed_at) VALUES `+
			parseWriteValues("(?,?,?,?,?,?,?,?,?,?,?,?)", len(batch)), args...); err != nil {
			return fmt.Errorf("insert mod_content batch beginning at %s: %w", batch[0].Path, err)
		}
	}
	for start := 0; start < len(definitions); start += 512 {
		end := min(start+512, len(definitions))
		pairs := make([][2]string, 0, end-start)
		for i := start; i < end; i++ {
			pairs = append(pairs, [2]string{items[i].ID, definitions[i].ID})
		}
		batch, err := json.Marshal(pairs)
		if err != nil {
			return err
		}
		if _, err := tx.execPrepared(ctx, `INSERT INTO mod_content_definition_refs(mod_content_id,pack_id,definition_id)
			SELECT json_extract(value,'$[0]'),?,json_extract(value,'$[1]') FROM json_each(?)`, packID, string(batch)); err != nil {
			return fmt.Errorf("link mod content definitions: %w", err)
		}
	}
	if _, err := tx.execPrepared(ctx, `INSERT INTO mod_content_runs(id,pack_id,mod_id,sha1,status,total_files,parsed_count,dynamic_count,error_count,error_message,started_at,finished_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(mod_id,sha1) DO UPDATE SET status=excluded.status,total_files=excluded.total_files,parsed_count=excluded.parsed_count,dynamic_count=excluded.dynamic_count,error_count=excluded.error_count,error_message=excluded.error_message,finished_at=excluded.finished_at`,
		run.ID, run.PackID, run.ModID, run.SHA1, run.Status, run.TotalFiles, run.ParsedCount, run.DynamicCount, run.ErrorCount, run.ErrorMessage, run.StartedAt, nullInt64(run.FinishedAt)); err != nil {
		return fmt.Errorf("upsert mod_content_runs: %w", err)
	}
	return nil
}

// Limit the number of bound parameters in a single insert. The statements
// still use ordinary row constraints and require no conversion of raw bodies.
const parseWriteBatchSize = 64

func parseWriteValues(tuple string, size int) string {
	return strings.Repeat(tuple+",", size-1) + tuple
}

// ListModContent returns paginated content rows for a mod, optionally filtered
// by kind. Cursor is the id of the last row from the previous page.
func (r *Repository) ListModContent(ctx context.Context, packID, modID, kind string, limit int, cursor string) ([]ModContentRecord, string, int, error) {
	q := `SELECT ` + modContentColumns + modContentFrom + ` WHERE c.pack_id=? AND c.mod_id=?`
	args := []any{packID, modID}
	if kind != "" {
		q += ` AND c.kind=?`
		args = append(args, kind)
	}
	var total int
	countQ := `SELECT COUNT(*) FROM mod_content WHERE pack_id=? AND mod_id=?`
	countArgs := []any{packID, modID}
	if kind != "" {
		countQ += ` AND kind=?`
		countArgs = append(countArgs, kind)
	}
	if err := r.db.QueryRowContext(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, "", 0, err
	}
	if cursor != "" {
		q += ` AND c.id > ?`
		args = append(args, cursor)
	}
	q += ` ORDER BY c.id LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, "", 0, err
	}
	defer rows.Close()
	out := make([]ModContentRecord, 0, limit)
	for rows.Next() {
		var it ModContentRecord
		if err := rows.Scan(&it.ID, &it.PackID, &it.ModID, &it.Modid, &it.Version, &it.Kind, &it.Path, &it.Key, &it.Payload, &it.IsDynamic, &it.ParseError, &it.ParsedAt); err != nil {
			return nil, "", 0, err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, "", 0, err
	}
	nextCursor := ""
	if len(out) > limit {
		nextCursor = out[limit-1].ID
		out = out[:limit]
	}
	return out, nextCursor, total, nil
}

// GetModContent returns a single content row by id.
func (r *Repository) GetModContent(ctx context.Context, packID, modID, id string) (ModContentRecord, error) {
	var it ModContentRecord
	err := r.db.QueryRowContext(ctx, `SELECT `+modContentColumns+modContentFrom+` WHERE c.pack_id=? AND c.mod_id=? AND c.id=?`, packID, modID, id).
		Scan(&it.ID, &it.PackID, &it.ModID, &it.Modid, &it.Version, &it.Kind, &it.Path, &it.Key, &it.Payload, &it.IsDynamic, &it.ParseError, &it.ParsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	return it, err
}

func nullInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
