// Package task implements the durable task queue and its worker protocol.
//
// The package owns all writes to tasks, task_events and task_idem_keys. Domain
// handlers are registered by service packages; this package knows only about
// task lifecycle, leases and fencing.
package task

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Kind is the stable internal task kind.
type Kind string

const (
	KindResolve  Kind = "resolve"
	KindDownload Kind = "download"
	KindIndex    Kind = "index"
	KindBuild    Kind = "build"
	KindPublish  Kind = "publish"
	KindImport   Kind = "import"
	// KindToolInstall installs workbench tools (e.g. Prism Launcher) as a
	// first-class task so success is judged from the task log, not hope.
	KindToolInstall Kind = "tool_install"
	KindCacheGC     Kind = "cache_gc"
	// KindLauncherInstall installs a Minecraft version via mPackLauncher.
	KindLauncherInstall Kind = "launcher_install"
	// KindLauncherLaunch launches Minecraft via mPackLauncher.
	KindLauncherLaunch Kind = "launcher_launch"
	// KindParseModContent extracts data-driven game content from a mod jar.
	KindParseModContent Kind = "parse_mod_content"
	// KindCatalogInit imports the selected Minecraft version into the pack catalog.
	KindCatalogInit Kind = "catalog_init"
)

// Status is the durable lifecycle state of a task.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusLeased    Status = "leased"
	StatusRunning   Status = "running"
	StatusPaused    Status = "paused"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCanceled  Status = "canceled"
)

const (
	defaultLeaseTTL      = 30 * time.Second
	maxAtomicLeaseWindow = 2 * time.Minute
	defaultTaskDeadline  = 2 * time.Hour
	maxRecoveryCount     = 10
	maxBackoff           = 300 * time.Second
	// defaultDrainGrace bounds how long the queue waits for handler work that
	// outlived its turn before that work is quarantined. It is a budget, not a
	// promise: waiting forever would let one hung handler wedge the queue.
	defaultDrainGrace = 5 * time.Second
)

var (
	// ErrNotFound means that a task does not exist.
	ErrNotFound = errors.New("task not found")
	// ErrInvalidTransition means that the requested state transition is illegal.
	ErrInvalidTransition = errors.New("invalid task state transition")
	// ErrLeaseLost means that the worker no longer owns the task lease.
	ErrLeaseLost = errors.New("task lease lost")
	// ErrIdempotencyConflict means the key was previously used with another request.
	ErrIdempotencyConflict = errors.New("idempotency key payload conflict")
	// ErrIdempotencyConsumed means the key is retained but its task was removed.
	ErrIdempotencyConsumed = errors.New("idempotency key already consumed")
	// ErrNoTaskAvailable means no queued task is ready for this worker.
	ErrNoTaskAvailable = errors.New("no task available")
	// ErrUnknownKind means a task kind has no registered handler.
	ErrUnknownKind = errors.New("unknown task kind")
	// ErrExecutionTimeout means the handler exceeded its execution deadline.
	// The runner converts it into a durable failure so a hung handler can never
	// hold a lease indefinitely.
	ErrExecutionTimeout = errors.New("task execution deadline exceeded")
	// ErrOrphanWorkActive means handler work from a previous attempt of the
	// same task is still running. Starting another attempt would overlap two
	// executions of one business operation, so the attempt is refused.
	ErrOrphanWorkActive = errors.New("previous handler work is still active")
	// ErrCommitNotAuthorized means a handler tried to commit a business side
	// effect without owning the operation: the row is in another state, is
	// owned by another epoch, or the input changed since it was validated
	// (B-14).
	ErrCommitNotAuthorized = errors.New("business commit not authorized")
)

// Clock makes time-dependent state transitions deterministic in tests.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// IDGenerator supplies IDs for task and event rows.
type IDGenerator func() string

var generatedIDSequence atomic.Uint64

func randomID() string {
	// The timestamp plus a process-local counter is sufficient for the durable
	// primary key because SQLite uniqueness remains the final guard. The queue
	// never exposes this format as an API contract.
	return fmt.Sprintf("t-%d-%d", time.Now().UnixNano(), generatedIDSequence.Add(1))
}

// SubmitRequest describes a new durable task.
type SubmitRequest struct {
	PackID         *string
	Kind           Kind
	Title          string
	Payload        json.RawMessage
	IdempotencyKey string
	MaxAttempts    int
}

// Task is the task row and its current lease metadata.
type Task struct {
	ID             string
	PackID         *string
	Kind           Kind
	Title          string
	Status         Status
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

// Event is an append-only, human-readable task lifecycle record.
type Event struct {
	ID        string
	TaskID    string
	Sequence  int
	Status    Status
	Message   string
	Detail    json.RawMessage
	CreatedAt time.Time
}

// TaskError allows a handler to return stable, user-facing failure metadata.
type TaskError struct {
	Code      string
	Message   string
	Detail    json.RawMessage
	Retryable bool
}

func (e *TaskError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

// Handler is implemented by a service package. It must not write task tables
// directly; Execution methods are the only lifecycle write boundary.
type Handler interface {
	Handle(context.Context, *Execution) error
}

// HandlerFunc adapts a function into a Handler.
type HandlerFunc func(context.Context, *Execution) error

// Handle implements Handler.
func (f HandlerFunc) Handle(ctx context.Context, e *Execution) error { return f(ctx, e) }

// Registry maps task kinds to domain handlers. It intentionally has no domain
// imports so service packages can register handlers without a dependency cycle.
type Registry struct {
	mu       sync.RWMutex
	handlers map[Kind]Handler
}

// NewRegistry creates an empty handler registry.
func NewRegistry() *Registry { return &Registry{handlers: make(map[Kind]Handler)} }

// Register associates kind with handler, replacing any previous handler.
func (r *Registry) Register(kind Kind, handler Handler) error {
	if !validKind(kind) || handler == nil {
		return fmt.Errorf("register handler: %w", ErrUnknownKind)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[kind] = handler
	return nil
}

func (r *Registry) get(kind Kind) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[kind]
	return h, ok
}

// RegisterHandler adds a domain handler to this queue's registry.
func (q *Queue) RegisterHandler(kind Kind, handler Handler) error {
	if q == nil || q.registry == nil {
		return ErrUnknownKind
	}
	return q.registry.Register(kind, handler)
}

// HasHandler reports whether this queue's registry currently contains a
// handler. It is intended for composition diagnostics and tests; execution
// continues to resolve handlers through RunOnce.
func (q *Queue) HasHandler(kind Kind) bool {
	if q == nil || q.registry == nil {
		return false
	}
	_, ok := q.registry.get(kind)
	return ok
}

// Queue is the durable task state machine.
type Queue struct {
	db       *sql.DB
	reader   *sql.DB
	clock    Clock
	id       IDGenerator
	leaseTTL time.Duration
	deadline time.Duration
	// executionTimeout bounds one handler invocation. A handler that ignores
	// context cancellation still loses its lease when the runner gives up, and
	// the durable state becomes failed instead of running forever (B-12).
	executionTimeout time.Duration
	registry         *Registry
	// drainGrace bounds the unwind window of handler work that outlived its
	// turn. Leftover work is supervised, never silently dropped (B-12).
	drainGrace time.Duration

	mu      sync.Mutex
	running map[string]runningCancel

	orphanMu sync.Mutex
	orphans  map[string][]*supervisedExecution
}

// Option customizes a Queue. Options are primarily useful for deterministic tests.
type Option func(*Queue)

// WithReadDatabase supplies read-only WAL connections for task inspection.
// State transitions, lease renewal and fenced writes remain on the writer.
func WithReadDatabase(reader *sql.DB) Option {
	return func(q *Queue) {
		if reader != nil {
			q.reader = reader
		}
	}
}

// WithClock sets the queue clock.
func WithClock(clock Clock) Option {
	return func(q *Queue) {
		if clock != nil {
			q.clock = clock
		}
	}
}

// WithIDGenerator sets the ID source.
func WithIDGenerator(generator IDGenerator) Option {
	return func(q *Queue) {
		if generator != nil {
			q.id = generator
		}
	}
}

// WithLeaseTTL sets the worker lease duration.
func WithLeaseTTL(ttl time.Duration) Option {
	return func(q *Queue) {
		if ttl > 0 {
			q.leaseTTL = ttl
		}
	}
}

// WithTaskDeadline sets the maximum running duration used by recovery.
func WithTaskDeadline(deadline time.Duration) Option {
	return func(q *Queue) {
		if deadline > 0 {
			q.deadline = deadline
		}
	}
}

// WithExecutionTimeout bounds a single handler invocation independent of the
// recovery deadline. A non-positive value keeps the recovery deadline, so a
// handler can never outlive the window in which recovery would fail it anyway.
func WithExecutionTimeout(timeout time.Duration) Option {
	return func(q *Queue) {
		if timeout > 0 {
			q.executionTimeout = timeout
		}
	}
}

// WithDrainGrace bounds how long a new attempt waits for handler work left
// behind by a previous attempt of the same task before that work is
// quarantined and the new attempt is refused.
func WithDrainGrace(grace time.Duration) Option {
	return func(q *Queue) {
		if grace > 0 {
			q.drainGrace = grace
		}
	}
}

// WithRegistry connects a worker runner to a handler registry.
func WithRegistry(registry *Registry) Option { return func(q *Queue) { q.registry = registry } }

// NewQueue creates a queue over the canonical SQLite schema.
func NewQueue(db *sql.DB, options ...Option) (*Queue, error) {
	if db == nil {
		return nil, errors.New("task queue database is nil")
	}
	q := &Queue{
		db: db, reader: db, clock: systemClock{}, id: randomID,
		leaseTTL: defaultLeaseTTL, deadline: defaultTaskDeadline,
		registry: NewRegistry(), running: make(map[string]runningCancel),
		drainGrace: defaultDrainGrace, orphans: make(map[string][]*supervisedExecution),
	}
	for _, option := range options {
		if option != nil {
			option(q)
		}
	}
	if q.executionTimeout <= 0 {
		q.executionTimeout = q.deadline
	}
	return q, nil
}

// Submit persists a queued task and its first event. Idempotency keys are
// retained forever and bind an endpoint/kind to the canonical payload hash.
func (q *Queue) Submit(ctx context.Context, request SubmitRequest) (*Task, bool, error) {
	return q.submit(ctx, request, false, nil)
}

// SubmitTransaction is the transaction executor used by repository adapters
// that atomically bind a task to a domain operation. The caller never owns its
// commit or rollback.
type SubmitTransaction interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// SubmitWithEffect runs effect after the task and initial event are durable
// within the submission transaction. It runs for a new task and an
// idempotency replay. It must return promptly and perform no external I/O.
func (q *Queue) SubmitWithEffect(ctx context.Context, request SubmitRequest, effect func(context.Context, SubmitTransaction, *Task, bool) error) (*Task, bool, error) {
	return q.submit(ctx, request, false, effect)
}

// SubmitActive coalesces identical in-flight work inside the submission transaction.
// Unlike a permanent idempotency key, completed work can be submitted again.
// The returned bool is true when an existing task was reused.
// An explicit permanent key retains Submit's permanent idempotency semantics.
func (q *Queue) SubmitActive(ctx context.Context, request SubmitRequest) (*Task, bool, error) {
	if request.IdempotencyKey != "" {
		return q.Submit(ctx, request)
	}
	return q.submit(ctx, request, true, nil)
}

func (q *Queue) submit(ctx context.Context, request SubmitRequest, reuseActive bool, effect func(context.Context, SubmitTransaction, *Task, bool) error) (*Task, bool, error) {
	if err := validateSubmit(request); err != nil {
		return nil, false, err
	}
	now := q.clock.Now().UnixMilli()
	payload, hash, err := canonicalPayload(request.Payload)
	if err != nil {
		return nil, false, err
	}
	maxAttempts := request.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 3
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("begin submit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if request.IdempotencyKey != "" {
		var existingID sql.NullString
		var existingHash, existingKind string
		err = tx.QueryRowContext(ctx, `SELECT task_id, payload_hash, kind FROM task_idem_keys WHERE idempotency_key = ?`, request.IdempotencyKey).Scan(&existingID, &existingHash, &existingKind)
		if err == nil {
			// The operation identity is the key plus the business operation it
			// names: endpoint, kind, pack scope and canonical payload. A key
			// reused for a different kind or pack is a request conflict, not a
			// replay of the same operation (B-17).
			if existingHash != hash || existingKind != string(request.Kind) {
				return nil, false, ErrIdempotencyConflict
			}
			if !existingID.Valid {
				return nil, false, ErrIdempotencyConsumed
			}
			existing, loadErr := q.loadTask(ctx, tx, existingID.String)
			if loadErr != nil {
				return nil, false, loadErr
			}
			if existing.Kind != request.Kind || !samePackScope(existing.PackID, request.PackID) {
				return nil, false, ErrIdempotencyConflict
			}
			return commitSubmission(ctx, tx, existing, true, effect)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("read idempotency key: %w", err)
		}
	}
	if reuseActive {
		var activeID string
		err = tx.QueryRowContext(ctx, `SELECT id FROM tasks WHERE COALESCE(pack_id,'')=COALESCE(?,'') AND kind=? AND payload=? AND status IN ('queued','leased','running','paused') ORDER BY created_at DESC, id DESC LIMIT 1`, request.PackID, request.Kind, string(payload)).Scan(&activeID)
		if err == nil {
			existing, loadErr := q.loadTask(ctx, tx, activeID)
			if loadErr != nil {
				return nil, false, loadErr
			}
			return commitSubmission(ctx, tx, existing, true, effect)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("read active task: %w", err)
		}
	}
	id := q.id()
	if _, err := tx.ExecContext(ctx, `INSERT INTO tasks
        (id, pack_id, kind, title, status, progress, message, payload, attempt, max_attempts, created_at, updated_at, idempotency_key)
        VALUES (?, ?, ?, ?, 'queued', 0, '', ?, 0, ?, ?, ?, ?)`,
		id, request.PackID, string(request.Kind), request.Title, string(payload), maxAttempts, now, now, nullString(request.IdempotencyKey)); err != nil {
		return nil, false, fmt.Errorf("insert task: %w", err)
	}
	if request.IdempotencyKey != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_idem_keys(idempotency_key, endpoint, kind, payload_hash, task_id, created_at) VALUES (?, 'task.submit', ?, ?, ?, ?)`, request.IdempotencyKey, request.Kind, hash, id, now); err != nil {
			return nil, false, fmt.Errorf("insert idempotency key: %w", err)
		}
	}
	if err := q.appendEvent(ctx, tx, id, StatusQueued, "queued", []byte(`{}`), now); err != nil {
		return nil, false, err
	}
	persisted, err := q.loadTask(ctx, tx, id)
	if err != nil {
		return nil, false, err
	}
	result, _, err := commitSubmission(ctx, tx, persisted, false, effect)
	if err == nil && result != nil {
		// 任务入队是「产生后端处理的交互行为」的起点（B1 / C4）：
		// 每条任务都留一条，含 kind 与 pack，便于按包回溯整轮操作。
		slog.Info("task submitted", "task_id", id, "kind", string(request.Kind),
			"title", request.Title, "pack_id", packIDOf(request.PackID),
			"max_attempts", maxAttempts, "idempotent", request.IdempotencyKey != "")
	}
	return result, false, err
}

func commitSubmission(ctx context.Context, tx *sql.Tx, persisted *Task, reused bool, effect func(context.Context, SubmitTransaction, *Task, bool) error) (*Task, bool, error) {
	if effect != nil {
		if err := effect(ctx, tx, persisted, reused); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit submit: %w", err)
	}
	return persisted, reused, nil
}

func packIDOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// samePackScope reports whether two optional pack identifiers denote the same
// business scope. Absent on both sides means the operation is pack-global.
func samePackScope(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Get returns one task by ID.
func (q *Queue) Get(ctx context.Context, id string) (*Task, error) {
	return q.loadTask(ctx, q.reader, id)
}

// List returns recent tasks in stable creation order. A non-positive limit uses
// the bounded default of 100 to prevent an unbounded API read.
func (q *Queue) List(ctx context.Context, limit int) ([]*Task, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := q.reader.QueryContext(ctx, `SELECT id FROM tasks ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan task id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("list task rows: %w", err)
	}
	_ = rows.Close()
	var result []*Task
	for _, id := range ids {
		item, err := q.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, nil
}

// Events returns append-only lifecycle events for one task.
func (q *Queue) Events(ctx context.Context, id string) ([]Event, error) {
	if _, err := q.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := q.reader.QueryContext(ctx, `SELECT id, task_id, sequence, status, message, detail, created_at FROM task_events WHERE task_id=? ORDER BY sequence`, id)
	if err != nil {
		return nil, fmt.Errorf("list task events: %w", err)
	}
	defer rows.Close()
	var result []Event
	for rows.Next() {
		var event Event
		var status string
		var detail string
		var created int64
		if err := rows.Scan(&event.ID, &event.TaskID, &event.Sequence, &status, &event.Message, &detail, &created); err != nil {
			return nil, fmt.Errorf("scan task event: %w", err)
		}
		event.Status = Status(status)
		event.Detail = json.RawMessage(detail)
		event.CreatedAt = time.UnixMilli(created)
		result = append(result, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read task events: %w", err)
	}
	return result, nil
}

// Lease atomically claims one ready queued task for workerID and increments its epoch.
func (q *Queue) Lease(ctx context.Context, workerID string) (*Task, error) {
	if workerID == "" {
		return nil, errors.New("worker id is empty")
	}
	if _, err := q.Recover(ctx); err != nil {
		return nil, err
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin lease: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := q.clock.Now().UnixMilli()
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM tasks WHERE status = 'queued' AND updated_at <= ? ORDER BY created_at, id LIMIT 1`, now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoTaskAvailable
	}
	if err != nil {
		return nil, fmt.Errorf("select queued task: %w", err)
	}
	// Active lease_epoch is cleared by the state CHECK when work stops. The
	// persistent sequence must survive recovery, pause and manual retry so an
	// old invocation of this same worker can never own its replacement's token.
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='leased', lease_owner=?, lease_epoch=lease_sequence+1, lease_sequence=lease_sequence+1, lease_expires_at=?, attempt=attempt+1, updated_at=? WHERE id=? AND status='queued'`, workerID, now+q.leaseTTL.Milliseconds(), now, id)
	if err != nil {
		return nil, fmt.Errorf("claim task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return nil, ErrLeaseLost
	}
	if err := q.appendEvent(ctx, tx, id, StatusLeased, "leased", jsonDetail("worker", workerID), now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit lease: %w", err)
	}
	return q.Get(ctx, id)
}

// Begin transitions a leased task to running, fenced by owner and epoch.
func (q *Queue) Begin(ctx context.Context, id, workerID string, epoch int64) error {
	if err := q.preflightLease(ctx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='running', started_at=COALESCE(started_at,?), updated_at=? WHERE id=? AND status='leased' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, now, now, id, workerID, epoch, now)
	if err != nil {
		return fmt.Errorf("start task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResult(ctx, id, workerID, epoch)
	}
	if err := q.appendEvent(ctx, tx, id, StatusRunning, "running", []byte(`{}`), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit begin: %w", err)
	}
	slog.Info("task started", "task_id", id, "worker", workerID, "epoch", epoch, "kind", q.kindOf(ctx, id))
	return nil
}

// kindOf 尽力取一次 kind，只用于日志上下文；取不到就留空，不影响主流程。
func (q *Queue) kindOf(ctx context.Context, id string) string {
	t, err := q.Get(ctx, id)
	if err != nil || t == nil {
		return ""
	}
	return string(t.Kind)
}

// Heartbeat extends a live lease. It accepts leased and running states.
func (q *Queue) Heartbeat(ctx context.Context, id, workerID string, epoch int64) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin heartbeat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := q.lockLeaseTx(ctx, tx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=MAX(lease_expires_at, ?), updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, now+q.leaseTTL.Milliseconds(), now, id, workerID, epoch, now)
	if err != nil {
		return fmt.Errorf("heartbeat: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	return tx.Commit()
}

// Progress updates a running task and appends a human-readable event.
func (q *Queue) Progress(ctx context.Context, id, workerID string, epoch int64, progress float64, message string) error {
	if progress < 0 || progress > 100 {
		return errors.New("task progress must be between 0 and 100")
	}
	if err := q.preflightLease(ctx, id, workerID, epoch); err != nil {
		return err
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin progress: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := q.lockLeaseTx(ctx, tx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	// 进度上报同时续租（心跳）：长任务（导入大包要逐个下载模组，几分钟起步）
	// 若不续租，超过 leaseTTL 后下一次 Progress 就会被租约护栏击杀，任务永远
	// 跑不完（2026-10-05 导入 37 模组实测踩中：三轮重试每轮死在 30 秒处）。
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET progress=?, message=?, updated_at=?, lease_expires_at=MAX(lease_expires_at, ?) WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, progress, message, now, now+q.leaseTTL.Milliseconds(), id, workerID, epoch, now)
	if err != nil {
		return fmt.Errorf("update progress: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	if err := q.appendEvent(ctx, tx, id, StatusRunning, message, jsonDetail("progress", progress), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit progress: %w", err)
	}
	return nil
}

// Succeed completes a running task, fenced by owner and epoch.
func (q *Queue) Succeed(ctx context.Context, id, workerID string, epoch int64, message string) error {
	return q.finish(ctx, id, workerID, epoch, StatusSucceeded, "", "", message)
}

// Fail completes or schedules retry for a running task. Retryable errors use
// 1/2/4/8 second exponential backoff, capped at five minutes.
func (q *Queue) Fail(ctx context.Context, id, workerID string, epoch int64, taskErr *TaskError) error {
	if taskErr == nil {
		taskErr = &TaskError{Code: "task_failed", Message: "task failed"}
	}
	if taskErr.Code == "" {
		taskErr.Code = "task_failed"
	}
	if taskErr.Message == "" {
		taskErr.Message = "task failed"
	}
	return q.failWithRetry(ctx, id, workerID, epoch, taskErr)
}

// Cancel cooperatively cancels a queued, leased, running or paused task and
// clears its lease so an old worker can no longer write. The canonical schema
// requires all lease columns to be NULL outside leased/running states.
func (q *Queue) Cancel(ctx context.Context, id string) error {
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cancel: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='canceled', lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, finished_at=?, updated_at=? WHERE id=? AND status IN ('queued','leased','running','paused')`, now, now, id)
	if err != nil {
		return fmt.Errorf("cancel task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.taskTransitionStatusTx(ctx, tx, id)
	}
	if err := q.appendEvent(ctx, tx, id, StatusCanceled, "canceled", []byte(`{}`), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit cancel: %w", err)
	}
	q.stopRunning(id)
	return nil
}

// cancelOwned applies a cancellation only while this worker and epoch still
// own the row. Unlike Cancel it never overrides a newer owner, a resumed
// execution or a user transition, so a stale handler cannot cancel work it no
// longer owns.
func (q *Queue) cancelOwned(ctx context.Context, id, workerID string, epoch int64) error {
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin owned cancel: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='canceled', lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, finished_at=?, updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_owner=? AND lease_epoch=?`, now, now, id, workerID, epoch)
	if err != nil {
		return fmt.Errorf("cancel owned task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		// Someone else already decided: a newer execution, a user control or a
		// recovery transition. Leaving it untouched is the correct outcome.
		slog.Info("skip stale cancellation", "task_id", id, "worker", workerID, "epoch", epoch)
		return nil
	}
	if err := q.appendEvent(ctx, tx, id, StatusCanceled, "canceled", []byte(`{}`), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit owned cancel: %w", err)
	}
	q.stopRunning(id)
	return nil
}

// Pause pauses only task kinds that can safely resume from a queued boundary.
func (q *Queue) Pause(ctx context.Context, id, workerID string, epoch int64) error {
	task, err := q.Get(ctx, id)
	if err != nil {
		return err
	}
	if task.Kind == KindPublish {
		return fmt.Errorf("%w: publish cannot be paused", ErrInvalidTransition)
	}
	if err := q.preflightLease(ctx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin pause: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='paused', lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, now, id, workerID, epoch, now)
	if err != nil {
		return fmt.Errorf("pause task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	if err := q.appendEvent(ctx, tx, id, StatusPaused, "paused", []byte(`{}`), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit pause: %w", err)
	}
	q.stopRunning(id)
	return nil
}

// Resume moves a paused task back to the ready queue.
func (q *Queue) Resume(ctx context.Context, id string) error {
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin resume: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='queued', message='queued', error_code='', error_message='', updated_at=? WHERE id=? AND status='paused'`, now, id)
	if err != nil {
		return fmt.Errorf("resume task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.taskTransitionStatusTx(ctx, tx, id)
	}
	if err := q.appendEvent(ctx, tx, id, StatusQueued, "queued", jsonDetail("resumed", true), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit resume: %w", err)
	}
	return nil
}

// Retry requeues a failed or canceled task as a fresh logical attempt while retaining its history.
func (q *Queue) Retry(ctx context.Context, id string) error {
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin retry: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='queued', progress=0, message='queued', error_code='', error_message='', attempt=0, recover_count=0, lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, started_at=NULL, finished_at=NULL, updated_at=? WHERE id=? AND status IN ('failed','canceled')`, now, id)
	if err != nil {
		return fmt.Errorf("retry task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.taskTransitionStatusTx(ctx, tx, id)
	}
	if err := q.appendEvent(ctx, tx, id, StatusQueued, "queued", jsonDetail("retried", true), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit retry: %w", err)
	}
	return nil
}

// Recover requeues expired leases and fails tasks that exceed the recovery budget.
// A running task older than the configured deadline is failed rather than requeued.
func (q *Queue) Recover(ctx context.Context) (int, error) {
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin recovery: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id, status, recover_count, started_at FROM tasks WHERE status IN ('leased','running') AND lease_expires_at <= ? ORDER BY updated_at, id`, now)
	if err != nil {
		return 0, fmt.Errorf("scan expired tasks: %w", err)
	}
	defer rows.Close()
	type expired struct {
		id           string
		status       Status
		recoverCount int
		startedAt    sql.NullInt64
	}
	var expiredTasks []expired
	for rows.Next() {
		var item expired
		if err := rows.Scan(&item.id, &item.status, &item.recoverCount, &item.startedAt); err != nil {
			return 0, fmt.Errorf("read expired task: %w", err)
		}
		expiredTasks = append(expiredTasks, item)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("read expired tasks: %w", err)
	}
	count := 0
	for _, item := range expiredTasks {
		newCount := item.recoverCount + 1
		deadlineExceeded := item.startedAt.Valid && now-item.startedAt.Int64 >= q.deadline.Milliseconds()
		if newCount >= maxRecoveryCount || deadlineExceeded {
			code, message := "recovery_budget_exhausted", "task recovery budget exhausted"
			if deadlineExceeded {
				code, message = "task_deadline_exceeded", "task deadline exceeded"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE tasks SET status='failed', recover_count=?, lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, error_code=?, error_message=?, finished_at=?, updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_expires_at<=?`, newCount, code, message, now, now, item.id, now); err != nil {
				return 0, fmt.Errorf("fail recovered task %s: %w", item.id, err)
			}
			if err := q.appendEvent(ctx, tx, item.id, StatusFailed, message, jsonDetail("recover_count", newCount), now); err != nil {
				return 0, err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE tasks SET status='queued', recover_count=?, lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, message='recovered', updated_at=? WHERE id=? AND status IN ('leased','running') AND lease_expires_at<=?`, newCount, now, item.id, now); err != nil {
				return 0, fmt.Errorf("requeue recovered task %s: %w", item.id, err)
			}
			if err := q.appendEvent(ctx, tx, item.id, StatusQueued, "recovered", jsonDetail("recover_count", newCount), now); err != nil {
				return 0, err
			}
		}
		q.stopRunning(item.id)
		count++
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit recovery: %w", err)
	}
	if count > 0 {
		// 租约恢复是 G-013 的现场：一次误恢复 = 多拉起一个游戏窗口。
		// 记一条汇总，出问题时能对上「什么时候恢复过几个任务」。
		slog.Warn("expired task leases recovered", "count", count)
	}
	return count, nil
}

// Execution is the fenced capability passed to a domain handler.
//
// Exactly one writer may commit a terminal state for one invocation. If the
// handler commits through Succeed/Fail, the runner must not commit again: a
// second terminal write is fenced out and used to surface as a spurious
// ErrLeaseLost on a task whose durable state was already correct (B-18).
type Execution struct {
	queue       *Queue
	Task        *Task
	WorkerID    string
	Epoch       int64
	phaseMu     sync.Mutex
	phaseActive bool

	terminalMu   sync.Mutex
	terminalSet  bool
	terminalKind terminalKind
	terminalErr  error
}

type terminalKind string

const (
	terminalNone    terminalKind = ""
	terminalSuccess terminalKind = "succeeded"
	terminalFailure terminalKind = "failed"
)

// BeginAtomicPhase temporarily extends a live task lease for one indivisible
// database write phase. The caller must pair a successful call with EndAtomicPhase.
func (e *Execution) BeginAtomicPhase(ctx context.Context, window time.Duration) error {
	if window <= 0 || window > maxAtomicLeaseWindow {
		return fmt.Errorf("atomic lease window must be in (0,%s]", maxAtomicLeaseWindow)
	}
	e.phaseMu.Lock()
	defer e.phaseMu.Unlock()
	if e.phaseActive {
		return ErrInvalidTransition
	}
	if err := e.queue.setLeaseWindow(ctx, e.Task.ID, e.WorkerID, e.Epoch, window, false); err != nil {
		return err
	}
	e.phaseActive = true
	return nil
}

// EndAtomicPhase restores the ordinary lease after an explicitly opened phase.
func (e *Execution) EndAtomicPhase(ctx context.Context) error {
	e.phaseMu.Lock()
	defer e.phaseMu.Unlock()
	if !e.phaseActive {
		return ErrInvalidTransition
	}
	if err := e.queue.setLeaseWindow(ctx, e.Task.ID, e.WorkerID, e.Epoch, 0, true); err != nil {
		return err
	}
	e.phaseActive = false
	return nil
}

// Progress records handler progress.
func (e *Execution) Progress(ctx context.Context, progress float64, message string) error {
	return e.queue.Progress(ctx, e.Task.ID, e.WorkerID, e.Epoch, progress, message)
}

// Operation names one business operation independently of the task row: what is
// being done, for which pack, and under which operation key.
type Operation struct {
	Kind   Kind
	PackID *string
	Key    string
}

// CommitAuthority is the proof that one invocation may commit one business side
// effect. It binds four things that a bare context check cannot express:
//
//   - the operation identity (kind, pack, key),
//   - the lease owner and epoch that still own the row,
//   - the durable status the commit expects,
//   - the version of the input that was actually validated.
//
// A live context is not an authorization (B-14). After a timeout, pause or
// cancel the handler goroutine can still be running while the row already
// belongs to another attempt; a handler that checks only ctx.Err() would keep
// writing files for work it no longer owns.
type CommitAuthority struct {
	Operation      Operation
	Owner          string
	Epoch          int64
	ExpectedStatus Status
	InputVersion   string
	execution      *Execution
}

// Authorize proves that this invocation still owns the operation and records
// the input version that was validated. It must be called after the handler has
// read its input and before it commits anything.
//
// The durable row is read on a fresh bounded context, not on the invocation
// context: after a pause or a cancel the invocation context is already dead,
// and that is exactly the situation this check exists to detect. A handler that
// only sees "context canceled" would never learn that it lost the authority to
// commit (B-14).
func (e *Execution) Authorize(ctx context.Context, op Operation, expected Status, inputVersion string) (*CommitAuthority, error) {
	if e == nil || e.queue == nil {
		return nil, errors.New("execution is not bound to a task queue")
	}
	probeCtx, cancelProbe := authorityContext(ctx)
	defer cancelProbe()
	ctx = probeCtx
	if inputVersion == "" {
		return nil, fmt.Errorf("%w: input version is empty", ErrCommitNotAuthorized)
	}
	if op.Kind != "" && op.Kind != e.Task.Kind {
		return nil, fmt.Errorf("%w: operation %q does not match task kind %q", ErrCommitNotAuthorized, op.Kind, e.Task.Kind)
	}
	if !samePackScope(op.PackID, e.Task.PackID) {
		return nil, fmt.Errorf("%w: operation pack scope does not match the task", ErrCommitNotAuthorized)
	}
	current, err := e.queue.Get(ctx, e.Task.ID)
	if err != nil {
		return nil, err
	}
	if err := e.queue.assertAuthority(current, e.WorkerID, e.Epoch, expected); err != nil {
		return nil, err
	}
	return &CommitAuthority{
		Operation: op, Owner: e.WorkerID, Epoch: e.Epoch,
		ExpectedStatus: expected, InputVersion: inputVersion, execution: e,
	}, nil
}

// Commit re-validates an authority and records the commit inside one write
// transaction. The caller passes the input version again: if the input was
// replaced while the handler worked, the authority no longer describes what is
// about to be written.
//
// The re-validation happens *inside* the write transaction, not in a read that
// precedes it: a cancel, pause or lease expiry landing between a separate read
// and the write would otherwise be observed by neither, and the commit would be
// recorded against a row this invocation no longer owns (B-14).
func (e *Execution) Commit(ctx context.Context, auth *CommitAuthority, inputVersion string) error {
	return e.CommitEffect(ctx, auth, inputVersion, nil)
}

// CommitEffect runs fn inside the same write transaction that re-validates the
// authority and records the commit, so a business database mutation cannot be
// separated from the permission to perform it.
//
// External work (files, provider calls, a game process) must not live in this
// transaction. A handler that owns such work records its durable admission here
// — the row that makes the operation recoverable — and performs the external
// steps after the transaction commits. Unknown external outcomes are the
// subject of B-20, not of this boundary.
func (e *Execution) CommitEffect(ctx context.Context, auth *CommitAuthority, inputVersion string, fn func(context.Context, *sql.Tx) error) error {
	if e == nil || e.queue == nil {
		return fmt.Errorf("%w: execution is not bound to a task queue", ErrCommitNotAuthorized)
	}
	if auth == nil {
		return fmt.Errorf("%w: no commit authority", ErrCommitNotAuthorized)
	}
	if auth.execution != e {
		return fmt.Errorf("%w: authority belongs to another execution", ErrCommitNotAuthorized)
	}
	if inputVersion != auth.InputVersion {
		return fmt.Errorf("%w: input version changed from %q to %q", ErrCommitNotAuthorized, auth.InputVersion, inputVersion)
	}
	commitCtx, cancelCommit := authorityContext(ctx)
	defer cancelCommit()
	return e.queue.fencedBusinessCommit(commitCtx, e.Task.ID, auth, fn)
}

// assertAuthority reports whether a durable row still grants this invocation the
// right to commit. It is the single definition of the fence: lease ownership,
// epoch, expected status, and a lease that has not expired. A running row whose
// lease already ran out is between expiry and recovery; it keeps the same
// owner/epoch fields, so status and owner alone would wrongly authorize it.
func (q *Queue) assertAuthority(current *Task, owner string, epoch int64, expected Status) error {
	if current == nil {
		return fmt.Errorf("%w: task row not found", ErrCommitNotAuthorized)
	}
	if current.Status != expected {
		return fmt.Errorf("%w: task %s is %s, commit expects %s", ErrCommitNotAuthorized, current.ID, current.Status, expected)
	}
	if current.LeaseOwner != owner || current.LeaseEpoch != epoch {
		return fmt.Errorf("%w: task %s is owned by %s epoch %d, not %s epoch %d",
			ErrCommitNotAuthorized, current.ID, current.LeaseOwner, current.LeaseEpoch, owner, epoch)
	}
	now := q.clock.Now()
	if current.LeaseExpiresAt == nil || !current.LeaseExpiresAt.After(now) {
		return fmt.Errorf("%w: task %s lease expired at %s (now %s)",
			ErrCommitNotAuthorized, current.ID, leaseExpiryString(current.LeaseExpiresAt), now.Format(time.RFC3339Nano))
	}
	return nil
}

func leaseExpiryString(at *time.Time) string {
	if at == nil {
		return "never"
	}
	return at.Format(time.RFC3339Nano)
}

// fencedBusinessCommit is the single write path for a business commit: begin a
// transaction, re-read the row inside it, re-check the whole fence, append the
// authorization event, run the caller's business mutation, append the applied
// event, and commit. Everything above shares one outcome — either the fence held
// and the mutation is durable, or nothing was written.
func (q *Queue) fencedBusinessCommit(ctx context.Context, id string, auth *CommitAuthority, fn func(context.Context, *sql.Tx) error) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin business commit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	current, err := q.loadTask(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := q.assertAuthority(current, auth.Owner, auth.Epoch, auth.ExpectedStatus); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	if err := q.appendEvent(ctx, tx, id, auth.ExpectedStatus, "business commit authorized", commitDetail(auth, "attempted"), now); err != nil {
		return err
	}
	if fn != nil {
		if err := fn(ctx, tx); err != nil {
			return err
		}
	}
	if err := q.appendEvent(ctx, tx, id, auth.ExpectedStatus, "business commit applied", commitDetail(auth, "applied"), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit business transaction: %w", err)
	}
	slog.Info("business commit applied", "task_id", id, "operation", string(auth.Operation.Kind),
		"owner", auth.Owner, "epoch", auth.Epoch, "input_version", auth.InputVersion,
		"has_business_write", fn != nil)
	return nil
}

// commitDetail builds the audit payload. "attempted" and "applied" are recorded
// as separate events on purpose: an authorization that was granted is not the
// same durable fact as a mutation that was written.
func commitDetail(auth *CommitAuthority, stage string) []byte {
	return jsonDetail("commit", map[string]any{
		"operation":      string(auth.Operation.Kind),
		"pack_id":        packIDOf(auth.Operation.PackID),
		"operation_key":  auth.Operation.Key,
		"owner":          auth.Owner,
		"epoch":          auth.Epoch,
		"input_version":  auth.InputVersion,
		"expected_state": string(auth.ExpectedStatus),
		"stage":          stage,
	})
}

// commitAuthorityTimeout bounds the read that decides whether a commit is
// authorized.
const commitAuthorityTimeout = 5 * time.Second

// authorityContext returns a bounded context for an authority check plus its
// cancel func. A live invocation context is reused when it already carries a
// deadline; otherwise the check runs on its own context, because after a pause
// or a cancel the invocation context is dead and the check must still answer.
func authorityContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx != nil && ctx.Err() == nil {
		if _, ok := ctx.Deadline(); ok {
			return ctx, func() {}
		}
	}
	return context.WithTimeout(context.Background(), commitAuthorityTimeout)
}

// Succeed records successful completion. A successful commit makes this
// invocation the terminal owner; the runner must not write another terminal
// state for it.
func (e *Execution) Succeed(ctx context.Context, message string) error {
	err := e.queue.Succeed(ctx, e.Task.ID, e.WorkerID, e.Epoch, message)
	e.noteTerminal(terminalSuccess, err)
	return err
}

// Fail records a handler failure and applies retry policy. A committed
// failure (including a scheduled retry) makes this invocation the terminal
// owner for that attempt.
func (e *Execution) Fail(ctx context.Context, taskErr *TaskError) error {
	err := e.queue.Fail(ctx, e.Task.ID, e.WorkerID, e.Epoch, taskErr)
	if err == nil {
		e.noteTerminal(terminalFailure, nil)
	}
	return err
}

func (e *Execution) noteTerminal(kind terminalKind, err error) {
	if err != nil {
		return
	}
	e.terminalMu.Lock()
	defer e.terminalMu.Unlock()
	e.terminalSet = true
	e.terminalKind = kind
}

// terminalOutcome reports whether the handler already committed a terminal
// state for this invocation.
func (e *Execution) terminalOutcome() (terminalKind, bool) {
	e.terminalMu.Lock()
	defer e.terminalMu.Unlock()
	return e.terminalKind, e.terminalSet
}

// supervisionState describes what the queue does with handler work that
// outlived its durable turn.
type supervisionState string

const (
	// supervisionDraining: the work was asked to stop and is unwinding inside
	// its drain budget. A new attempt waits for it.
	supervisionDraining supervisionState = "draining"
	// supervisionQuarantined: the work exceeded the budget and is still
	// running. It keeps its owner and its commit fence, but no new attempt of
	// the same task may start until it exits.
	supervisionQuarantined supervisionState = "quarantined"
)

// supervisedExecution is the queue's ownership record for handler work that
// outlived its turn.
//
// Cancelling or timing out a task ends the task's durable turn — the row is
// failed, paused or canceled and the lease is released — but it does not stop a
// goroutine that ignores its context. Until that goroutine returns it still
// holds real side effects (open files, child processes, downloads). The queue
// therefore keeps: an owner (this record), a budget (the drain grace), and the
// commit fence (its epoch no longer owns the row, so every late Succeed/Fail
// is rejected). Only when it exits is the record released (B-12, R-05).
type supervisedExecution struct {
	taskID   string
	epoch    int64
	kind     Kind
	workerID string
	started  time.Time
	done     <-chan struct{}
	cancel   context.CancelFunc

	mu    sync.Mutex
	state supervisionState
}

func (s *supervisedExecution) stateOf() supervisionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *supervisedExecution) mark(state supervisionState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
}

// supervise registers leftover handler work and stays its owner until it exits.
func (q *Queue) supervise(taskID string, epoch int64, kind Kind, workerID string, cancel context.CancelFunc, done <-chan struct{}) {
	record := &supervisedExecution{
		taskID: taskID, epoch: epoch, kind: kind, workerID: workerID,
		started: q.clock.Now(), done: done, cancel: cancel, state: supervisionDraining,
	}
	q.orphanMu.Lock()
	q.orphans[taskID] = append(q.orphans[taskID], record)
	q.orphanMu.Unlock()
	slog.Warn("task handler outlived its turn; supervising leftover work",
		"task_id", taskID, "epoch", epoch, "kind", string(kind), "worker", workerID)
	go func() {
		timer := time.NewTimer(q.drainGrace)
		defer timer.Stop()
		select {
		case <-done:
			q.releaseSupervised(record)
			return
		case <-timer.C:
		}
		record.mark(supervisionQuarantined)
		slog.Error("task handler work is quarantined: it did not exit within the drain grace",
			"task_id", taskID, "epoch", epoch, "kind", string(kind),
			"worker", workerID, "grace", q.drainGrace)
		<-done
		q.releaseSupervised(record)
	}()
}

func (q *Queue) releaseSupervised(record *supervisedExecution) {
	q.orphanMu.Lock()
	remaining := q.orphans[record.taskID][:0]
	for _, item := range q.orphans[record.taskID] {
		if item != record {
			remaining = append(remaining, item)
		}
	}
	if len(remaining) == 0 {
		delete(q.orphans, record.taskID)
	} else {
		q.orphans[record.taskID] = remaining
	}
	q.orphanMu.Unlock()
	slog.Warn("supervised task handler work exited",
		"task_id", record.taskID, "epoch", record.epoch, "kind", string(record.kind),
		"worker", record.workerID, "state", record.stateOf(), "alive", q.clock.Now().Sub(record.started))
}

// SupervisedExecution describes leftover handler work for diagnostics.
type SupervisedExecution struct {
	TaskID   string
	Epoch    int64
	Kind     Kind
	WorkerID string
	State    string
	Started  time.Time
}

// SupervisedExecutions reports handler work that outlived its durable turn.
func (q *Queue) SupervisedExecutions() []SupervisedExecution {
	q.orphanMu.Lock()
	defer q.orphanMu.Unlock()
	out := make([]SupervisedExecution, 0)
	for _, records := range q.orphans {
		for _, record := range records {
			out = append(out, SupervisedExecution{
				TaskID: record.taskID, Epoch: record.epoch, Kind: record.kind,
				WorkerID: record.workerID, State: string(record.stateOf()), Started: record.started,
			})
		}
	}
	return out
}

// awaitPriorWork waits, within one drain budget, for handler work left behind by
// earlier attempts of the same task. Work that is already quarantined is
// refused without spending another budget: a previous wait has already expired.
//
// Returning ErrOrphanWorkActive changes the retry admission contract: an attempt
// is not started while the previous attempt's work is still running. Two
// executions of one business operation must never overlap.
func (q *Queue) awaitPriorWork(ctx context.Context, taskID string) error {
	q.orphanMu.Lock()
	pending := append([]*supervisedExecution(nil), q.orphans[taskID]...)
	q.orphanMu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	for _, record := range pending {
		select {
		case <-record.done:
			continue
		default:
		}
		if record.stateOf() == supervisionQuarantined {
			return fmt.Errorf("%w: task %s epoch %d", ErrOrphanWorkActive, taskID, record.epoch)
		}
	}
	timer := time.NewTimer(q.drainGrace)
	defer timer.Stop()
	for _, record := range pending {
		select {
		case <-record.done:
		case <-timer.C:
			record.mark(supervisionQuarantined)
			if record.cancel != nil {
				record.cancel()
			}
			return fmt.Errorf("%w: task %s epoch %d exceeded the %s drain grace",
				ErrOrphanWorkActive, taskID, record.epoch, q.drainGrace)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	q.orphanMu.Lock()
	if len(q.orphans[taskID]) == 0 {
		q.orphanMu.Unlock()
		return nil
	}
	pending = append([]*supervisedExecution(nil), q.orphans[taskID]...)
	q.orphanMu.Unlock()
	for _, record := range pending {
		// Completion is authoritative even when the supervision goroutine has
		// not yet removed its diagnostic record. Channel close happens after
		// handler exit; no overlap is possible once it has been observed.
		select {
		case <-record.done:
			continue
		default:
			return fmt.Errorf("%w: task %s epoch %d", ErrOrphanWorkActive, taskID, record.epoch)
		}
	}
	return nil
}

// Drain waits for supervised handler work to exit, up to one drain budget per
// process shutdown. Work still running after the budget is reported, never
// silently abandoned: the caller decides whether to log, wait or abort.
func (q *Queue) Drain(ctx context.Context) []SupervisedExecution {
	deadline := time.Now().Add(q.drainGrace)
	for {
		pending := q.SupervisedExecutions()
		if len(pending) == 0 {
			return nil
		}
		if remaining := time.Until(deadline); remaining > 0 {
			timer := time.NewTimer(remaining)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return q.SupervisedExecutions()
			}
			timer.Stop()
		}
		if left := q.SupervisedExecutions(); len(left) > 0 {
			for _, record := range left {
				slog.Error("task handler work still running at drain",
					"task_id", record.TaskID, "epoch", record.Epoch, "kind", string(record.Kind),
					"worker", record.WorkerID, "state", record.State)
			}
			return left
		}
		return nil
	}
}

// RunOnce leases and executes one task. It returns ErrNoTaskAvailable when idle.
func (q *Queue) RunOnce(ctx context.Context, workerID string) (*Task, error) {
	task, err := q.Lease(ctx, workerID)
	if err != nil {
		return nil, err
	}
	if err := q.Begin(ctx, task.ID, workerID, task.LeaseEpoch); err != nil {
		return task, err
	}
	handler, ok := q.registry.get(task.Kind)
	if !ok {
		_ = q.finish(ctx, task.ID, workerID, task.LeaseEpoch, StatusFailed, "unknown_task_kind", "no handler registered for task kind", "failed")
		return task, ErrUnknownKind
	}
	// Retry admission: the previous attempt's handler work may still own real
	// side effects. Starting another execution of the same business operation
	// would overlap them, so the attempt ends here with an explicit code
	// instead (B-12, R-05, B-14).
	if err := q.awaitPriorWork(ctx, task.ID); err != nil {
		if !errors.Is(err, ErrOrphanWorkActive) {
			return task, err
		}
		slog.Error("refusing to start an attempt while previous handler work is active",
			"task_id", task.ID, "kind", string(task.Kind), "epoch", task.LeaseEpoch, "error", err)
		return task, q.Fail(ctx, task.ID, workerID, task.LeaseEpoch, &TaskError{
			Code:      "task_orphan_work_active",
			Message:   err.Error(),
			Retryable: true,
		})
	}
	workCtx, cancel := context.WithCancel(ctx)
	q.trackRunning(task.ID, task.LeaseEpoch, cancel)
	defer func() { q.stopRunningEpoch(task.ID, task.LeaseEpoch) }()
	// The execution deadline is independent of the user-facing pause/cancel
	// channel: a handler that ignores cancellation still loses its lease here.
	execCtx, stopExec := context.WithTimeout(workCtx, q.executionTimeout)
	defer stopExec()
	execution := &Execution{queue: q, Task: task, WorkerID: workerID, Epoch: task.LeaseEpoch}
	// Lease ownership is a runner responsibility, independent of whether the
	// domain handler happens to emit progress during a long extraction/download.
	heartbeatCtx, stopHeartbeat := context.WithCancel(workCtx)
	interval := q.leaseTTL / 3
	if interval < time.Millisecond {
		interval = time.Millisecond
	}
	ticker := time.NewTicker(interval)
	heartbeatDone := make(chan error, 1)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				heartbeatDone <- nil
				return
			case <-ticker.C:
				if renewErr := q.Heartbeat(heartbeatCtx, task.ID, workerID, task.LeaseEpoch); renewErr != nil {
					if heartbeatCtx.Err() != nil {
						heartbeatDone <- nil
					} else {
						cancel()
						heartbeatDone <- renewErr
					}
					return
				}
			}
		}
	}()
	run := q.runHandler(execCtx, execution, handler)
	err, timedOut := run.err, run.timedOut
	// A handler still running after its turn ended keeps an owner and a bounded
	// unwind window; see supervise (B-12).
	if run.abandoned {
		q.supervise(task.ID, task.LeaseEpoch, task.Kind, workerID, cancel, run.finished)
	}
	stopHeartbeat()
	// Stop and join before finalizing; no background renewal may race a terminal write.
	renewErr := <-heartbeatDone
	// Single terminal owner: a handler that committed Succeed/Fail owns the
	// outcome, and a renewal that races that commit reports ErrLeaseLost for a
	// row this invocation already finished. The committed state outranks the
	// renewal error, and only an uncommitted invocation surfaces a genuine
	// lease loss (B-18).
	if _, committed := execution.terminalOutcome(); committed {
		if renewErr != nil {
			slog.Debug("lease renewal lost after the handler committed",
				"task_id", task.ID, "worker", workerID, "epoch", task.LeaseEpoch, "error", renewErr)
		}
		return task, nil
	}
	if renewErr != nil {
		return task, renewErr
	}
	if timedOut {
		return task, q.Fail(ctx, task.ID, workerID, task.LeaseEpoch, &TaskError{
			Code: "task_execution_timeout", Message: ErrExecutionTimeout.Error(), Retryable: false,
		})
	}
	if workCtx.Err() != nil {
		current, readErr := q.Get(ctx, task.ID)
		if readErr == nil && (current.Status == StatusCanceled || current.Status == StatusPaused) {
			return task, nil // Preserve the user's durable pause/cancel decision.
		}
	}
	if err == nil {
		err = q.Succeed(ctx, task.ID, workerID, task.LeaseEpoch, "succeeded")
		return task, err
	}
	var taskErr *TaskError
	if errors.As(err, &taskErr) {
		return task, q.Fail(ctx, task.ID, workerID, task.LeaseEpoch, taskErr)
	}
	if errors.Is(err, context.Canceled) || errors.Is(workCtx.Err(), context.Canceled) {
		// A concurrent user cancellation already fenced and transitioned the
		// row. Treat that cooperative exit as success from the runner's point
		// of view; the durable task state is already canceled.
		current, readErr := q.Get(ctx, task.ID)
		if readErr == nil && current.Status == StatusCanceled {
			return task, nil
		}
		// Only cancel what this invocation still owns. An old handler whose
		// context is cancelled after pause→resume must not cancel the
		// replacement execution (B-18).
		return task, q.cancelOwned(ctx, task.ID, workerID, task.LeaseEpoch)
	}
	return task, q.Fail(ctx, task.ID, workerID, task.LeaseEpoch, &TaskError{Code: "task_failed", Message: err.Error(), Retryable: true})
}

type handlerOutcomeValue struct {
	err      error
	panicked bool
	value    any
}

// handlerRun is the outcome of one handler invocation as seen by the runner.
type handlerRun struct {
	err      error
	timedOut bool
	// abandoned reports that the handler goroutine had not returned when its
	// turn ended. Ending the durable turn does not end the work, so the queue
	// takes ownership of the leftover goroutine instead of dropping it (B-12).
	abandoned bool
	finished  <-chan struct{}
}

// runHandler invokes the domain handler with a hard execution deadline and
// panic isolation.
func (q *Queue) runHandler(ctx context.Context, execution *Execution, handler Handler) handlerRun {
	done := make(chan handlerOutcomeValue, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- handlerOutcomeValue{panicked: true, value: recovered}
			}
		}()
		done <- handlerOutcomeValue{err: handler.Handle(ctx, execution)}
	}()
	// Prefer a finished handler over a cancellation that happened at the same
	// moment: the handler's own result is the more specific outcome.
	select {
	case result := <-done:
		return handlerRun{err: handlerOutcome(execution, result), finished: finished}
	default:
	}
	select {
	case result := <-done:
		return handlerRun{err: handlerOutcome(execution, result), finished: finished}
	case <-ctx.Done():
		// A handler that finished at the very moment its context was cancelled
		// still owns its own result.
		select {
		case result := <-done:
			return handlerRun{err: handlerOutcome(execution, result), finished: finished}
		default:
		}
		// Only a deadline is a timeout. A cancellation inherited from pause,
		// user cancel or shutdown belongs to the ordinary cancellation path,
		// which must be able to preserve a resumed or canceled durable state.
		return handlerRun{
			err:       ctx.Err(),
			timedOut:  errors.Is(ctx.Err(), context.DeadlineExceeded),
			abandoned: true,
			finished:  finished,
		}
	}
}

func handlerOutcome(execution *Execution, result handlerOutcomeValue) error {
	if result.panicked {
		slog.Error("task handler panicked", "task_id", execution.Task.ID,
			"kind", string(execution.Task.Kind), "panic", result.value)
		return &TaskError{
			Code:      "task_panic",
			Message:   fmt.Sprintf("task handler panicked: %v", result.value),
			Retryable: false,
		}
	}
	return result.err
}

// runningCancel binds a tracked handler context to the lease epoch that
// started it, so cancelling one invocation never stops its replacement.
type runningCancel struct {
	epoch  int64
	cancel context.CancelFunc
}

func (q *Queue) trackRunning(id string, epoch int64, cancel context.CancelFunc) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.running[id] = runningCancel{epoch: epoch, cancel: cancel}
}

// stopRunning cancels whatever execution is tracked for id. It expresses user
// or recovery intent and therefore ignores the epoch.
func (q *Queue) stopRunning(id string) {
	q.mu.Lock()
	entry := q.running[id]
	delete(q.running, id)
	q.mu.Unlock()
	if entry.cancel != nil {
		entry.cancel()
	}
}

// stopRunningEpoch cancels only the execution started under the given epoch.
func (q *Queue) stopRunningEpoch(id string, epoch int64) {
	q.mu.Lock()
	entry, ok := q.running[id]
	if ok && entry.epoch == epoch {
		delete(q.running, id)
	} else {
		entry.cancel = nil
	}
	q.mu.Unlock()
	if entry.cancel != nil {
		entry.cancel()
	}
}

func (q *Queue) finish(ctx context.Context, id, workerID string, epoch int64, status Status, code, errMessage, message string) error {
	if err := q.preflightLease(ctx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin finish: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status=?, progress=?, message=?, error_code=?, error_message=?, lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, finished_at=?, updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, status, map[bool]float64{true: 100, false: 0}[status == StatusSucceeded], message, code, errMessage, now, now, id, workerID, epoch, now)
	if err != nil {
		return fmt.Errorf("finish task: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	if err := q.appendEvent(ctx, tx, id, status, message, jsonDetail("error_code", code), now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit finish: %w", err)
	}
	if status == StatusSucceeded {
		slog.Info("task succeeded", "task_id", id, "message", message)
	} else {
		slog.Warn("task finished", "task_id", id, "status", string(status),
			"code", code, "message", message, "err", errMessage)
	}
	return nil
}

func (q *Queue) failWithRetry(ctx context.Context, id, workerID string, epoch int64, taskErr *TaskError) error {
	if err := q.preflightLease(ctx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin failure: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var attempt, maxAttempts int
	if err := tx.QueryRowContext(ctx, `SELECT attempt, max_attempts FROM tasks WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, id, workerID, epoch, now).Scan(&attempt, &maxAttempts); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return q.fencedResultTx(ctx, tx, id, workerID, epoch)
		}
		return fmt.Errorf("read failure attempt: %w", err)
	}
	retry := taskErr.Retryable && attempt < maxAttempts
	status := StatusFailed
	message := taskErr.Message
	nextTime := now
	if retry {
		status = StatusQueued
		delay := time.Second * time.Duration(1<<(attempt-1))
		if delay > maxBackoff {
			delay = maxBackoff
		}
		nextTime += delay.Milliseconds()
		message = fmt.Sprintf("retry scheduled in %s: %s", delay, taskErr.Message)
	}
	var query string
	if retry {
		query = `UPDATE tasks SET status='queued', message=?, error_code=?, error_message=?, lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`
	} else {
		query = `UPDATE tasks SET status='failed', message=?, error_code=?, error_message=?, lease_owner=NULL, lease_epoch=NULL, lease_expires_at=NULL, finished_at=?, updated_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`
	}
	var result sql.Result
	if retry {
		result, err = tx.ExecContext(ctx, query, message, taskErr.Code, taskErr.Message, nextTime, id, workerID, epoch, now)
	} else {
		result, err = tx.ExecContext(ctx, query, message, taskErr.Code, taskErr.Message, now, now, id, workerID, epoch, now)
	}
	if err != nil {
		return fmt.Errorf("write task failure: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	detail := taskErr.Detail
	if len(detail) == 0 {
		detail = []byte(`{}`)
	}
	if err := q.appendEvent(ctx, tx, id, status, message, detail, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task failure: %w", err)
	}
	if retry {
		// 失败分支必须留痕：以前任务失败只落库不落日志，排查要反查 DB。
		slog.Warn("task failed, retry scheduled", "task_id", id, "code", taskErr.Code,
			"err", taskErr.Message, "attempt", attempt, "max_attempts", maxAttempts,
			"delay_ms", nextTime-now, "retryable", true)
	} else {
		slog.Error("task failed", "task_id", id, "code", taskErr.Code,
			"err", taskErr.Message, "attempt", attempt, "max_attempts", maxAttempts,
			"retryable", taskErr.Retryable)
	}
	return nil
}

func (q *Queue) appendEvent(ctx context.Context, tx *sql.Tx, taskID string, status Status, message string, detail []byte, now int64) error {
	if !json.Valid(detail) {
		detail = []byte(`{"raw_detail":true}`)
	}
	var sequence int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM task_events WHERE task_id=?`, taskID).Scan(&sequence); err != nil {
		return fmt.Errorf("next task event sequence: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_events(id, task_id, sequence, status, message, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, q.id(), taskID, sequence, status, message, string(detail), now); err != nil {
		return fmt.Errorf("insert task event: %w", err)
	}
	return nil
}

func (q *Queue) loadTask(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (*Task, error) {
	var task Task
	var packID, payloadPath, errorCode, errorMessage, idem sql.NullString
	var leaseOwner sql.NullString
	var leaseEpoch sql.NullInt64
	var leaseExpires, started, finished sql.NullInt64
	var payload string
	var created, updated int64
	err := queryer.QueryRowContext(ctx, `SELECT id, pack_id, kind, title, status, progress, message, payload, payload_path, error_code, error_message, attempt, max_attempts, recover_count, lease_owner, lease_epoch, lease_expires_at, idempotency_key, created_at, updated_at, started_at, finished_at FROM tasks WHERE id=?`, id).Scan(&task.ID, &packID, &task.Kind, &task.Title, &task.Status, &task.Progress, &task.Message, &payload, &payloadPath, &errorCode, &errorMessage, &task.Attempt, &task.MaxAttempts, &task.RecoverCount, &leaseOwner, &leaseEpoch, &leaseExpires, &idem, &created, &updated, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read task: %w", err)
	}
	if packID.Valid {
		value := packID.String
		task.PackID = &value
	}
	task.Payload = json.RawMessage(payload)
	if payloadPath.Valid {
		task.PayloadPath = payloadPath.String
	}
	if errorCode.Valid {
		task.ErrorCode = errorCode.String
	}
	if errorMessage.Valid {
		task.ErrorMessage = errorMessage.String
	}
	if idem.Valid {
		task.IdempotencyKey = idem.String
	}
	if leaseOwner.Valid {
		task.LeaseOwner = leaseOwner.String
	}
	if leaseEpoch.Valid {
		task.LeaseEpoch = leaseEpoch.Int64
	}
	if leaseExpires.Valid {
		t := time.UnixMilli(leaseExpires.Int64)
		task.LeaseExpiresAt = &t
	}
	task.CreatedAt, task.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	if started.Valid {
		t := time.UnixMilli(started.Int64)
		task.StartedAt = &t
	}
	if finished.Valid {
		t := time.UnixMilli(finished.Int64)
		task.FinishedAt = &t
	}
	return &task, nil
}

func (q *Queue) fencedResult(ctx context.Context, id, workerID string, epoch int64) error {
	task, err := q.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrLeaseLost
	}
	if err != nil {
		return err
	}
	if task.LeaseOwner != workerID || task.LeaseEpoch != epoch {
		return ErrLeaseLost
	}
	return ErrInvalidTransition
}

// preflightLease rejects stale or foreign workers before they enter a state
// transaction. This makes a fencing failure deterministic and prevents a
// caller with an old epoch from waiting behind unrelated database work.
func (q *Queue) preflightLease(ctx context.Context, id, workerID string, epoch int64) error {
	var status Status
	var owner sql.NullString
	var currentEpoch sql.NullInt64
	var expires sql.NullInt64
	err := q.db.QueryRowContext(ctx, `SELECT status, lease_owner, lease_epoch, lease_expires_at FROM tasks WHERE id=?`, id).Scan(&status, &owner, &currentEpoch, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrLeaseLost
	}
	if err != nil {
		return fmt.Errorf("check task lease: %w", err)
	}
	if status != StatusLeased && status != StatusRunning {
		return ErrLeaseLost
	}
	if !owner.Valid || owner.String != workerID || !currentEpoch.Valid || currentEpoch.Int64 != epoch || !expires.Valid || expires.Int64 <= q.clock.Now().UnixMilli() {
		return ErrLeaseLost
	}
	return nil
}

// lockLeaseTx obtains SQLite's writer lock before consulting the injected
// clock. A caller waiting behind another writer must validate against the
// current time after it acquires the lock, never a timestamp sampled earlier.
func (q *Queue) lockLeaseTx(ctx context.Context, tx *sql.Tx, id, workerID string, epoch int64) error {
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=lease_expires_at WHERE id=? AND status IN ('leased','running') AND lease_owner=? AND lease_epoch=?`, id, workerID, epoch)
	if err != nil {
		return fmt.Errorf("lock task lease: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	return nil
}

func (q *Queue) setLeaseWindow(ctx context.Context, id, workerID string, epoch int64, window time.Duration, restore bool) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin atomic lease phase: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := q.lockLeaseTx(ctx, tx, id, workerID, epoch); err != nil {
		return err
	}
	now := q.clock.Now().UnixMilli()
	var result sql.Result
	if restore {
		result, err = tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=? WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, now+q.leaseTTL.Milliseconds(), id, workerID, epoch, now)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE tasks SET lease_expires_at=MAX(lease_expires_at, ?) WHERE id=? AND status='running' AND lease_owner=? AND lease_epoch=? AND lease_expires_at>?`, now+window.Milliseconds(), id, workerID, epoch, now)
	}
	if err != nil {
		return fmt.Errorf("update atomic lease phase: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return q.fencedResultTx(ctx, tx, id, workerID, epoch)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit atomic lease phase: %w", err)
	}
	return nil
}

func (q *Queue) fencedResultTx(ctx context.Context, tx *sql.Tx, id, workerID string, epoch int64) error {
	var status Status
	var owner sql.NullString
	var currentEpoch sql.NullInt64
	var expires sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT status, lease_owner, lease_epoch, lease_expires_at FROM tasks WHERE id=?`, id).Scan(&status, &owner, &currentEpoch, &expires); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if status != StatusLeased && status != StatusRunning {
		return ErrLeaseLost
	}
	if !owner.Valid || owner.String != workerID || !currentEpoch.Valid || currentEpoch.Int64 != epoch || !expires.Valid || expires.Int64 <= q.clock.Now().UnixMilli() {
		return ErrLeaseLost
	}
	return ErrInvalidTransition
}

func (q *Queue) taskTransitionStatus(ctx context.Context, id string) error {
	return q.taskTransitionStatusQuery(ctx, q.db, id)
}

func (q *Queue) taskTransitionStatusTx(ctx context.Context, tx *sql.Tx, id string) error {
	return q.taskTransitionStatusQuery(ctx, tx, id)
}

func (q *Queue) taskTransitionStatusQuery(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) error {
	var status Status
	if err := queryer.QueryRowContext(ctx, `SELECT status FROM tasks WHERE id=?`, id).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if status == StatusSucceeded || status == StatusFailed || status == StatusCanceled {
		return ErrInvalidTransition
	}
	return ErrInvalidTransition
}

func validateSubmit(request SubmitRequest) error {
	if !validKind(request.Kind) {
		return fmt.Errorf("invalid task kind %q", request.Kind)
	}
	if request.Title == "" {
		return errors.New("task title is empty")
	}
	if len(request.IdempotencyKey) > 256 {
		return errors.New("idempotency key exceeds 256 bytes")
	}
	if request.MaxAttempts < 0 || request.MaxAttempts > 16 {
		return errors.New("max attempts must be between 1 and 16")
	}
	if len(request.Payload) == 0 {
		request.Payload = []byte(`{}`)
	}
	if !json.Valid(request.Payload) {
		return errors.New("task payload is not valid JSON")
	}
	return nil
}

func validKind(kind Kind) bool {
	switch kind {
	case KindResolve, KindDownload, KindIndex, KindBuild, KindPublish, KindImport, KindCacheGC, KindToolInstall, KindLauncherInstall, KindLauncherLaunch, KindParseModContent, KindCatalogInit:
		return true
	}
	return false
}

func canonicalPayload(payload []byte) ([]byte, string, error) {
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		return nil, "", fmt.Errorf("decode task payload: %w", err)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, "", fmt.Errorf("canonicalize task payload: %w", err)
	}
	hash := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(hash[:]), nil
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func jsonDetail(key string, value any) []byte {
	data, err := json.Marshal(map[string]any{key: value})
	if err != nil {
		return []byte(`{}`)
	}
	return data
}
