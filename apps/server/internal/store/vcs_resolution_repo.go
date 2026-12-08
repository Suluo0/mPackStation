package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// VCSResolution is an append-only recovery journal carried by the existing
// audit stream. Approval and new drafts are committed together; a terminal
// audit record excludes a decision from recovery without altering old evidence.
type VCSResolution struct {
	Format      int                          `json:"format"`
	Token       string                       `json:"token"`
	InstanceKey string                       `json:"instanceKey"`
	Targets     map[string]string            `json:"targets"`
	Backups     map[string]map[string]string `json:"backups"`
}

// RecordVCSResolution requires the same transaction that saved imported drafts.
func (r *Repository) RecordVCSResolution(ctx context.Context, packID string, record VCSResolution, requestID string, at int64) error {
	if _, ok := r.db.(*sql.Tx); !ok {
		return errors.New("VCS resolution requires transaction")
	}
	return addP6Evidence(ctx, r, packID, requestID, at, "content", "vcs.resolve", "pack", packID, "vcs.resolution_approved", record)
}

// PendingVCSResolutions reads all unfinished approvals for this bound instance.
// A backlog must remain recoverable rather than fail at an arbitrary row limit.
func (r *Repository) PendingVCSResolutions(ctx context.Context, packID, key string) ([]VCSResolution, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT r.detail FROM audit_events r WHERE r.pack_id=? AND r.action='vcs.resolve' AND json_extract(r.detail,'$.instanceKey')=? AND NOT EXISTS(SELECT 1 FROM audit_events done WHERE done.pack_id=r.pack_id AND done.action IN('vcs.resolve_applied','vcs.resolve_superseded') AND json_extract(done.detail,'$.token')=json_extract(r.detail,'$.token')) ORDER BY r.created_at,r.id`, packID, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VCSResolution{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var record VCSResolution
		if err := json.Unmarshal([]byte(raw), &record); err != nil {
			return nil, err
		}
		if record.Format != 1 || record.Token == "" || record.InstanceKey != key || len(record.Targets) == 0 {
			return nil, fmt.Errorf("invalid VCS resolution journal")
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// FinishVCSResolution appends a terminal receipt without altering old evidence.
func (r *Repository) FinishVCSResolution(ctx context.Context, packID, token string, applied bool, requestID string, at int64) error {
	action := "vcs.resolve_superseded"
	if applied {
		action = "vcs.resolve_applied"
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		return addP6Evidence(ctx, tx, packID, requestID, at, "content", action, "pack", packID, "vcs.resolution_finished", map[string]any{"token": token})
	})
}
