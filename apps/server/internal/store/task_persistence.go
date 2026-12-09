package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TaskStore owns SQLite access for the task queue. The writer and reader are
// separate so inspections can proceed while another operation writes.
type TaskStore struct {
	writer, reader *sql.DB
}

func NewTaskStore(writer *sql.DB, readers ...*sql.DB) *TaskStore {
	if writer == nil {
		return nil
	}
	reader := writer
	if len(readers) > 0 && readers[0] != nil {
		reader = readers[0]
	}
	return &TaskStore{writer: writer, reader: reader}
}

// TaskWrite admits one transaction for task facts and same-transaction
// business writes. It provides no generic SQL methods to callers.
type TaskWrite struct {
	tx *sql.Tx
}

func (s *TaskStore) Begin(ctx context.Context) (*TaskWrite, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &TaskWrite{tx: tx}, nil
}
func (w *TaskWrite) Commit() error   { return w.tx.Commit() }
func (w *TaskWrite) Rollback() error { return w.tx.Rollback() }
func (w *TaskWrite) Repository() *Repository {
	box, err, _ := InstalledSecretBox()
	return &Repository{db: w.tx, secrets: box, secretsErr: err}
}

// OnTaskTransaction binds a service's repository settings to the transaction
// already acquired by task persistence.
func (r *Repository) OnTaskTransaction(tx *Repository) *Repository {
	return r.withExecutor(tx.db)
}

// TaskRow is a durable task projection. Kind and Status are storage values;
// transition errors and retry policy belong to the queue.
type TaskRow struct {
	ID             string
	PackID         *string
	Kind           string
	Title          string
	Status         string
	Progress       float64
	Message        string
	Payload        json.RawMessage
	PayloadPath    string
	ErrorCode      string
	ErrorMessage   string
	Attempt        int
	MaxAttempts    int
	RecoverCount   int
	LeaseOwner     string
	LeaseEpoch     int64
	LeaseExpiresAt *time.Time
	IdempotencyKey string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
}

type TaskEventRow struct {
	ID, TaskID, Status, Message string
	Sequence                    int
	Detail                      json.RawMessage
	CreatedAt                   time.Time
}

type TaskLeaseRow struct {
	Status, Owner string
	Epoch         int64
	ExpiresAt     int64
	HasLease      bool
}

type TaskFence struct {
	ID, Owner string
	Epoch, At int64
}

type TaskIdempotencyRow struct {
	TaskID, PayloadSHA256, Kind string
	HasTask                     bool
}

type TaskExpiredRow struct {
	ID           string
	RecoverCount int
	StartedAt    *time.Time
}

// ErrTaskRowMissing distinguishes missing state from a failed CAS operation.
var ErrTaskRowMissing = errors.New("task storage row missing")

func missingTaskRow(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskRowMissing
	}
	return err
}

func taskTime(raw sql.NullInt64) *time.Time {
	if !raw.Valid {
		return nil
	}
	out := time.UnixMilli(raw.Int64)
	return &out
}

func (s *TaskStore) Read(ctx context.Context, id string) (*TaskRow, error) {
	return readTaskRow(ctx, s.reader, id)
}

func (w *TaskWrite) Read(ctx context.Context, id string) (*TaskRow, error) {
	return readTaskRow(ctx, w.tx, id)
}

func readTaskRow(ctx context.Context, db dbExecutor, id string) (*TaskRow, error) {
	var task TaskRow
	var packID, payloadPath, errorCode, errorMessage, idem, leaseOwner sql.NullString
	var leaseEpoch, leaseExpires, started, finished sql.NullInt64
	var payload string
	var created, updated int64
	err := db.QueryRowContext(ctx, `SELECT id, pack_id, kind, title, status, progress, message, payload, payload_path, error_code, error_message, attempt, max_attempts, recover_count, lease_owner, lease_epoch, lease_expires_at, idempotency_key, created_at, updated_at, started_at, finished_at FROM tasks WHERE id=?`, id).
		Scan(&task.ID, &packID, &task.Kind, &task.Title, &task.Status, &task.Progress, &task.Message, &payload, &payloadPath, &errorCode, &errorMessage, &task.Attempt, &task.MaxAttempts, &task.RecoverCount, &leaseOwner, &leaseEpoch, &leaseExpires, &idem, &created, &updated, &started, &finished)
	if err != nil {
		return nil, missingTaskRow(err)
	}
	if packID.Valid {
		task.PackID = &packID.String
	}
	task.Payload = json.RawMessage(payload)
	task.PayloadPath, task.ErrorCode, task.ErrorMessage = payloadPath.String, errorCode.String, errorMessage.String
	task.IdempotencyKey, task.LeaseOwner, task.LeaseEpoch = idem.String, leaseOwner.String, leaseEpoch.Int64
	task.CreatedAt, task.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	task.LeaseExpiresAt, task.StartedAt, task.FinishedAt = taskTime(leaseExpires), taskTime(started), taskTime(finished)
	return &task, nil
}

func (s *TaskStore) ListIDs(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id FROM tasks ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *TaskStore) Events(ctx context.Context, id string) ([]TaskEventRow, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id, task_id, sequence, status, message, detail, created_at FROM task_events WHERE task_id=? ORDER BY sequence`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TaskEventRow
	for rows.Next() {
		var event TaskEventRow
		var detail string
		var created int64
		if err := rows.Scan(&event.ID, &event.TaskID, &event.Sequence, &event.Status, &event.Message, &detail, &created); err != nil {
			return nil, err
		}
		event.Detail, event.CreatedAt = json.RawMessage(detail), time.UnixMilli(created)
		result = append(result, event)
	}
	return result, rows.Err()
}

func (w *TaskWrite) AppendEvent(ctx context.Context, event TaskEventRow) error {
	var sequence int
	if err := w.tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM task_events WHERE task_id=?`, event.TaskID).Scan(&sequence); err != nil {
		return fmt.Errorf("next task event sequence: %w", err)
	}
	if _, err := w.tx.ExecContext(ctx, `INSERT INTO task_events(id,task_id,sequence,status,message,detail,created_at) VALUES(?,?,?,?,?,?,?)`,
		event.ID, event.TaskID, sequence, event.Status, event.Message, string(event.Detail), event.CreatedAt.UnixMilli()); err != nil {
		return fmt.Errorf("insert task event: %w", err)
	}
	return nil
}

func (w *TaskWrite) Idempotency(ctx context.Context, key string) (TaskIdempotencyRow, error) {
	var row TaskIdempotencyRow
	var taskID sql.NullString
	err := w.tx.QueryRowContext(ctx, `SELECT task_id,payload_hash,kind FROM task_idem_keys WHERE idempotency_key=?`, key).
		Scan(&taskID, &row.PayloadSHA256, &row.Kind)
	row.TaskID, row.HasTask = taskID.String, taskID.Valid
	return row, missingTaskRow(err)
}

// MatchingTaskID finds identical active work in the submission transaction.
// The unclaimed mode excludes recovered leases and queued retries.
func (w *TaskWrite) MatchingTaskID(ctx context.Context, packID *string, kind, payload string, unclaimedOnly bool) (string, error) {
	query := `SELECT id FROM tasks
 WHERE COALESCE(pack_id,'')=COALESCE(?,'') AND kind=? AND payload=?`
	if unclaimedOnly {
		query += ` AND status='queued' AND lease_sequence=0`
	} else {
		query += ` AND status IN ('queued','leased','running','paused')`
	}
	var id string
	err := w.tx.QueryRowContext(ctx, query+` ORDER BY created_at DESC,id DESC LIMIT 1`, packID, kind, payload).Scan(&id)
	return id, missingTaskRow(err)
}

func (w *TaskWrite) InsertQueued(ctx context.Context, row TaskRow) error {
	_, err := w.tx.ExecContext(ctx, `INSERT INTO tasks(id,pack_id,kind,title,status,progress,message,payload,attempt,max_attempts,created_at,updated_at,idempotency_key)
 VALUES(?,?,?,?,'queued',0,'',?,0,?,?,?,?)`,
		row.ID, row.PackID, row.Kind, row.Title, string(row.Payload), row.MaxAttempts, row.CreatedAt.UnixMilli(), row.UpdatedAt.UnixMilli(), nullString(row.IdempotencyKey))
	return err
}

func (w *TaskWrite) InsertIdempotency(ctx context.Context, key, kind, hash, taskID string, at int64) error {
	_, err := w.tx.ExecContext(ctx, `INSERT INTO task_idem_keys(idempotency_key,endpoint,kind,payload_hash,task_id,created_at) VALUES(?,'task.submit',?,?,?,?)`, key, kind, hash, taskID, at)
	return err
}

func (w *TaskWrite) NextQueued(ctx context.Context, at int64, kinds []string, exclude bool) (string, error) {
	statement := `SELECT id FROM tasks WHERE status='queued' AND updated_at<=?`
	args := []any{at}
	if len(kinds) > 0 {
		operator := " IN "
		if exclude {
			operator = " NOT IN "
		}
		placeholders := make([]string, len(kinds))
		for i, kind := range kinds {
			placeholders[i] = "?"
			args = append(args, kind)
		}
		statement += " AND kind" + operator + "(" + strings.Join(placeholders, ",") + ")"
	}
	var id string
	err := w.tx.QueryRowContext(ctx, statement+` ORDER BY created_at,id LIMIT 1`, args...).Scan(&id)
	return id, missingTaskRow(err)
}

func taskAffected(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (w *TaskWrite) Claim(ctx context.Context, id, owner string, expires, at int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='leased',lease_owner=?,lease_epoch=lease_sequence+1,lease_sequence=lease_sequence+1,lease_expires_at=?,attempt=attempt+1,updated_at=? WHERE id=? AND status='queued'`, owner, expires, at, id))
}

func (w *TaskWrite) Start(ctx context.Context, f TaskFence) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='running',started_at=COALESCE(started_at,?),updated_at=? WHERE id=? AND status='leased' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, f.At, f.At, f.ID, f.Owner, f.Epoch, f.At))
}

func (w *TaskWrite) Extend(ctx context.Context, f TaskFence, expires int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=MAX(lease_expires_at,?),updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, expires, f.At, f.ID, f.Owner, f.Epoch, f.At))
}

func (w *TaskWrite) RecordProgress(ctx context.Context, f TaskFence, progress float64, message string, expires int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET progress=?,message=?,updated_at=?,lease_expires_at=MAX(lease_expires_at,?) WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, progress, message, f.At, expires, f.ID, f.Owner, f.Epoch, f.At))
}

func (w *TaskWrite) Cancel(ctx context.Context, id string, at int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='canceled',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,finished_at=?,updated_at=? WHERE id=? AND status IN ('queued','leased','running','paused')`, at, at, id))
}

func (w *TaskWrite) CancelOwned(ctx context.Context, f TaskFence) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='canceled',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,finished_at=?,updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, f.At, f.At, f.ID, f.Owner, f.Epoch, f.At))
}

func (w *TaskWrite) Pause(ctx context.Context, f TaskFence) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='paused',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, f.At, f.ID, f.Owner, f.Epoch, f.At))
}

func (w *TaskWrite) Resume(ctx context.Context, id string, at int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='queued',message='queued',error_code='',error_message='',updated_at=? WHERE id=? AND status='paused'`, at, id))
}

func (w *TaskWrite) Retry(ctx context.Context, id string, at int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='queued',progress=0,message='queued',error_code='',error_message='',attempt=0,recover_count=0,lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,started_at=NULL,finished_at=NULL,updated_at=? WHERE id=? AND status IN ('failed','canceled')`, at, id))
}

func (w *TaskWrite) Expired(ctx context.Context, at int64) ([]TaskExpiredRow, error) {
	rows, err := w.tx.QueryContext(ctx, `SELECT id,recover_count,started_at FROM tasks WHERE status IN ('leased','running') AND lease_expires_at<=? ORDER BY updated_at,id`, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var expired []TaskExpiredRow
	for rows.Next() {
		var row TaskExpiredRow
		var started sql.NullInt64
		if err := rows.Scan(&row.ID, &row.RecoverCount, &started); err != nil {
			return nil, err
		}
		row.StartedAt = taskTime(started)
		expired = append(expired, row)
	}
	return expired, rows.Err()
}

func (w *TaskWrite) FailExpired(ctx context.Context, id string, count int, code, message string, at int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='failed',recover_count=?,lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,error_code=?,error_message=?,finished_at=?,updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_expires_at<=?`, count, code, message, at, at, id, at))
}

func (w *TaskWrite) RequeueExpired(ctx context.Context, id string, count int, at int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='queued',recover_count=?,lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,message='recovered',updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_expires_at<=?`, count, at, id, at))
}

func (w *TaskWrite) Finish(ctx context.Context, f TaskFence, status string, progress float64, code, errorMessage, message string) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status=?,progress=?,message=?,error_code=?,error_message=?,lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,finished_at=?,updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, status, progress, message, code, errorMessage, f.At, f.At, f.ID, f.Owner, f.Epoch, f.At))
}

func (w *TaskWrite) Attempt(ctx context.Context, f TaskFence) (attempt, maximum int, err error) {
	err = w.tx.QueryRowContext(ctx, `SELECT attempt,max_attempts FROM tasks WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, f.ID, f.Owner, f.Epoch, f.At).Scan(&attempt, &maximum)
	return attempt, maximum, missingTaskRow(err)
}

func (w *TaskWrite) RecordFailure(ctx context.Context, f TaskFence, status, message, code, detail string, retryAt int64) (bool, error) {
	if status == "queued" {
		return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='queued',message=?,error_code=?,error_message=?,lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, message, code, detail, retryAt, f.ID, f.Owner, f.Epoch, f.At))
	}
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET status='failed',message=?,error_code=?,error_message=?,lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL,finished_at=?,updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, message, code, detail, f.At, f.At, f.ID, f.Owner, f.Epoch, f.At))
}

func (s *TaskStore) LeaseInfo(ctx context.Context, id string) (TaskLeaseRow, error) {
	return taskLeaseInfo(ctx, s.writer, id)
}

func (w *TaskWrite) LeaseInfo(ctx context.Context, id string) (TaskLeaseRow, error) {
	return taskLeaseInfo(ctx, w.tx, id)
}

func taskLeaseInfo(ctx context.Context, db dbExecutor, id string) (TaskLeaseRow, error) {
	var row TaskLeaseRow
	var owner sql.NullString
	var epoch, expires sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT status,lease_owner,lease_epoch,lease_expires_at FROM tasks WHERE id=?`, id).
		Scan(&row.Status, &owner, &epoch, &expires)
	row.Owner, row.Epoch, row.ExpiresAt = owner.String, epoch.Int64, expires.Int64
	row.HasLease = owner.Valid && epoch.Valid && expires.Valid
	return row, missingTaskRow(err)
}

// PinLease acquires the writer before the queue samples its clock and applies
// the actual expiry fence for the transition.
func (w *TaskWrite) PinLease(ctx context.Context, id, owner string, epoch int64) (bool, error) {
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=lease_expires_at WHERE id=? AND status IN ('leased','running') AND lease_owner=? AND lease_epoch=?`, id, owner, epoch))
}

func (w *TaskWrite) SetRunningLeaseExpiry(ctx context.Context, f TaskFence, expires int64, keepLonger bool) (bool, error) {
	if keepLonger {
		return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=MAX(lease_expires_at,?) WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, expires, f.ID, f.Owner, f.Epoch, f.At))
	}
	return taskAffected(w.tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, expires, f.ID, f.Owner, f.Epoch, f.At))
}
