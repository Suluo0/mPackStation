package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"mpackstation/internal/platform"
)

// ErrNotFound indicates that a requested resource does not exist.
var ErrNotFound = errors.New("resource not found")

// ErrConflict indicates a state or uniqueness conflict.
var ErrConflict = errors.New("resource conflict")

// ErrCatalogNotBuilt means the pack exists but no item catalog has ever been
// published for it. 它和 ErrConflict（目录已构建但过期）必须分开：
// 之前两者都返回 ErrConflict，前端只看到「catalog requires rebuild」，
// 而不是「还没构建过」，不存在的包也一样报 409（链路测试缺陷 O9）。
var ErrCatalogNotBuilt = errors.New("catalog has never been built")

// ErrInvalidArgument indicates malformed repository input.
var ErrInvalidArgument = errors.New("invalid argument")

// ErrPackHasActiveTasks keeps the "why" that a bare ErrConflict loses at the
// HTTP boundary: deleting a pack is refused while its tasks are still in flight.
// It wraps ErrConflict so every existing IsConflict caller keeps working.
var ErrPackHasActiveTasks = fmt.Errorf("%w: pack has active tasks", ErrConflict)

// ErrPackHasPendingFileOperations protects durable recovery intents on deletion.
var ErrPackHasPendingFileOperations = fmt.Errorf("%w: pack has pending file operations", ErrConflict)

// ErrBuiltinMemberProtected protects the implicit minecraft member of a live
// pack. Wrapping ErrConflict keeps the generic conflict mapping as a fallback.
var ErrBuiltinMemberProtected = fmt.Errorf("%w: minecraft is a required builtin pack member", ErrConflict)

// Repository is the only application-facing owner of business SQL.
type Repository struct {
	mounted func(context.Context, string, string, string) (*MemoryCatalog, error)
	db      dbExecutor
	// A transaction-local cache for immutable parse/projection batches. It is
	// never attached to the shared repository or reused across transactions.
	preparedWrites *catalogPreparedWrites
	// secrets seals provider credentials before they reach SQL (B-13). A nil
	// box is only valid for repositories that never touch the secrets table;
	// PutSecret fails closed instead of writing plain text.
	secrets    *platform.SecretBox
	secretsErr error
}

type dbExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// NewRepository builds a repository over a migrated database. Credentials are
// sealed with the process secret box; if no box is available the repository
// still reads and writes ordinary business rows, but PutSecret fails instead of
// downgrading to plain text.
func NewRepository(db *sql.DB) *Repository { return newRepository(db, nil) }

// NewRepositoryWithSecrets builds a repository with an explicit sealing box.
// A nil box resolves the process default installed by composition.
func NewRepositoryWithSecrets(db *sql.DB, box *platform.SecretBox) *Repository {
	return newRepository(db, box)
}

// newRepository is the single construction point. Every view of the data —
// writer, read-only reader, transaction, nested transaction — is built here, so
// a view can never lose the sealing box while another keeps it (B-13).
func newRepository(exec dbExecutor, box *platform.SecretBox) *Repository {
	repo := &Repository{db: exec}
	if box != nil {
		repo.secrets = box
		return repo
	}
	loaded, err := defaultSecretBox()
	if err != nil {
		repo.secretsErr = err
		return repo
	}
	repo.secrets = loaded
	return repo
}

// withExecutor returns another view of the same repository (a transaction or a
// savepoint) carrying this repository's sealing box. Constructing a bare
// &Repository{db: tx} is what made credentials unusable inside transactions.
func (r *Repository) withExecutor(exec dbExecutor) *Repository {
	view := &Repository{db: exec, secrets: r.secrets, secretsErr: r.secretsErr}
	if tx, ok := exec.(*sql.Tx); ok && r.preparedWrites != nil && r.preparedWrites.tx == tx {
		view.preparedWrites = r.preparedWrites
	}
	return view
}

func (r *Repository) withPreparedWrites(fn func(*Repository) error) error {
	if r.preparedWrites != nil {
		return fn(r)
	}
	if _, ok := r.db.(*sql.Tx); !ok {
		return ErrInvalidArgument
	}
	view := r.withExecutor(r.db)
	view.preparedWrites = newCatalogPreparedWrites(view)
	defer view.preparedWrites.close()
	return fn(view)
}

func (r *Repository) execPrepared(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if r.preparedWrites != nil {
		return r.preparedWrites.exec(ctx, query, args...)
	}
	return r.db.ExecContext(ctx, query, args...)
}

// TxExecutor is the statement surface a repository view needs. *sql.Tx
// satisfies it, which lets a caller that already owns a transaction — the task
// queue's fenced business commit — run ordinary store writes inside it.
type TxExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// WithExecutor returns a view of this repository bound to an existing
// transaction. SQL stays in store; the caller only supplies the transaction it
// owns, so a business mutation can share the fence check that authorized it
// (B-14) instead of opening a second, unguarded transaction.
func (r *Repository) WithExecutor(exec TxExecutor) *Repository {
	return r.withExecutor(exec)
}

// secretBoxOwner holds the process-wide sealing box. Composition installs it
// once at startup; the store never mints a key of its own, so all repository
// views agree on one box even when they are constructed in different packages.
var secretBoxOwner struct {
	mu  sync.RWMutex
	box *platform.SecretBox
	err error
	set bool
}

// SetDefaultSecretBox installs the process-wide sealing box used by every
// repository that is not given one explicitly. A non-nil err is retained so
// credential writes fail closed instead of silently degrading to plain text.
func SetDefaultSecretBox(box *platform.SecretBox, err error) {
	secretBoxOwner.mu.Lock()
	defer secretBoxOwner.mu.Unlock()
	secretBoxOwner.box, secretBoxOwner.err, secretBoxOwner.set = box, err, true
}

// ResetDefaultSecretBox clears the installed box so the next repository falls
// back to the platform key path again. Fixtures use it to restore isolation
// between tests that install their own key.
func ResetDefaultSecretBox() {
	secretBoxOwner.mu.Lock()
	defer secretBoxOwner.mu.Unlock()
	secretBoxOwner.box, secretBoxOwner.err, secretBoxOwner.set = nil, nil, false
}

// InstalledSecretBox reports the sealing box installed by composition without
// creating one. Diagnostics and fixtures use it to assert or restore the
// process-wide installation.
func InstalledSecretBox() (*platform.SecretBox, error, bool) {
	secretBoxOwner.mu.RLock()
	defer secretBoxOwner.mu.RUnlock()
	return secretBoxOwner.box, secretBoxOwner.err, secretBoxOwner.set
}

func defaultSecretBox() (*platform.SecretBox, error) {
	secretBoxOwner.mu.RLock()
	installed, box, err := secretBoxOwner.set, secretBoxOwner.box, secretBoxOwner.err
	secretBoxOwner.mu.RUnlock()
	if installed {
		return box, err
	}
	return platform.NewSecretBox(platform.DefaultSecretKeyPath())
}

// DatabaseDir returns the directory containing the main SQLite database. It is
// used only for environment probes; callers must not use it to bypass the
// repository or blobstore boundaries.
func (r *Repository) DatabaseDir(ctx context.Context) (string, error) {
	var path string
	if err := r.db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&path); err != nil {
		return "", fmt.Errorf("database path: %w", err)
	}
	if path == "" {
		return "", nil
	}
	return filepath.Dir(path), nil
}

var nestedTransactionSequence atomic.Uint64

// WithTx runs fn in a short database transaction. Nested calls use savepoints.
func (r *Repository) WithTx(ctx context.Context, fn func(*Repository) error) error {
	if _, ok := r.db.(*sql.Tx); ok {
		name := fmt.Sprintf("mpack_nested_%d", nestedTransactionSequence.Add(1))
		if _, err := r.db.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
			return err
		}
		if err := fn(r); err != nil {
			_, rollbackErr := r.db.ExecContext(ctx, "ROLLBACK TO "+name)
			_, releaseErr := r.db.ExecContext(ctx, "RELEASE "+name)
			return errors.Join(err, rollbackErr, releaseErr)
		}
		_, err := r.db.ExecContext(ctx, "RELEASE "+name)
		return err
	}
	beginner, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		beginner = r.writerDatabase()
	}
	tx, err := beginner.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(r.withExecutor(tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

type PackRecord struct {
	ID, Name, MCVersion, Loader, LoaderVersion, Description, IconPath string
	Status                                                            string
	// InstanceDir 是包 ↔ 实例目录的绑定（B4，migrations/0032）。为空表示还没绑定过，
	// run-target 退回推导链；一旦写入就以它为准。
	InstanceDir                        string
	CreatedAt, UpdatedAt, LastEditedAt int64
}

type PackVersionRecord struct {
	ID, PackID, Version, Channel, Changelog, Source string
	LockID                                          sql.NullString
	CreatedAt, UpdatedAt                            int64
}

type PackSummaryRecord struct {
	PackRecord
	Version                             string
	ModTotal, ModInstalled, ModSelected int
	ConflictsResolved, ConflictsPending int
	Recipes, Structures, Ores, Quests   int
	Crashes, Updatable                  int
}

type TaskRecord struct {
	ID, PackID, Kind, Title, Status string
	PackName                        string
	Progress                        float64
	ErrorCode, ErrorMessage         string
	CreatedAt                       int64
	StartedAt, FinishedAt           sql.NullInt64
}

type ActivityRecord struct {
	ID, PackID, TaskID, Kind, Action, Text string
	At                                     int64
}

type SystemRecord struct {
	CurseForgeKeyConfigured                bool
	ModrinthReachable, CurseForgeReachable bool
	ModrinthStatus, CurseForgeStatus       string
	CacheSizeBytes, StorageFreeBytes       int64
	StorageWritable                        bool
}

type OnboardingRecord struct {
	CurseForgeKey, FirstPack, FirstMod, LauncherReady bool
}

func (r *Repository) CreatePack(ctx context.Context, p PackRecord, version PackVersionRecord) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO packs
		(id,name,mc_version,loader,loader_version,description,icon_path,status,created_at,updated_at,last_edited_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, p.ID, p.Name, p.MCVersion, p.Loader, p.LoaderVersion, p.Description, p.IconPath,
		p.Status, p.CreatedAt, p.UpdatedAt, p.LastEditedAt)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("%w: pack name already exists", ErrConflict)
		}
		return fmt.Errorf("insert pack: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO pack_versions
		(id,pack_id,version,channel,changelog,source,lock_id,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`, version.ID, version.PackID, version.Version, version.Channel, version.Changelog,
		version.Source, nullStringArg(version.LockID), version.CreatedAt, version.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert pack version: %w", err)
	}
	if _, err = r.db.ExecContext(ctx, `INSERT INTO pack_current_version(pack_id,pack_version_id,updated_at) VALUES (?,?,?)`, p.ID, version.ID, p.UpdatedAt); err != nil {
		return fmt.Errorf("set current pack version: %w", err)
	}
	return nil
}

// EnsureMinecraftPackMod creates the required builtin instance for a pack.
// It intentionally leaves the exact selection pending until verified Mojang
// inputs are available; a missing download is never represented as a fake file.
func (r *Repository) EnsureMinecraftPackMod(ctx context.Context, packID string, at int64) error {
	var mcVersion string
	if err := r.db.QueryRowContext(ctx, `SELECT mc_version FROM packs WHERE id=?`, packID).Scan(&mcVersion); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO mods(mod_id,display_name,kind) VALUES('minecraft','Minecraft','builtin') ON CONFLICT(mod_id) DO UPDATE SET display_name='Minecraft',kind='builtin'`)
	if err != nil {
		return fmt.Errorf("ensure minecraft identity: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `INSERT OR IGNORE INTO pack_mods(id,pack_id,source,display_name,status,required,added_at,updated_at,origin,mod_id) VALUES(?,?,?,?,?,?,?,?,?,?)`, "minecraft-"+packID, packID, "local", "Minecraft", "pending", 1, at, at, "builtin", "minecraft")
	if err != nil {
		return fmt.Errorf("ensure minecraft instance for %s (%s): %w", packID, mcVersion, err)
	}
	if _, err = r.db.ExecContext(ctx, `UPDATE pack_mods SET display_name='Minecraft',origin='builtin',required=1,status=CASE WHEN status='removed' THEN 'pending' ELSE status END,updated_at=? WHERE pack_id=? AND mod_id='minecraft'`, at, packID); err != nil {
		return fmt.Errorf("refresh minecraft instance: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `UPDATE pack_mods SET status='pending',current_selection_id=NULL,sha1=NULL,file_name='' WHERE pack_id=? AND mod_id='minecraft' AND NOT EXISTS (SELECT 1 FROM pack_mod_selections s JOIN mod_versions v ON v.id=s.version_id WHERE s.pack_id=pack_mods.pack_id AND s.id=pack_mods.current_selection_id AND s.status='ready' AND v.status='ready' AND v.declared_version=?)`, packID, mcVersion)
	return err
}

func (r *Repository) InvalidatePackGeneration(ctx context.Context, packID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE packs SET config_revision=config_revision+1,current_generation_id=NULL WHERE id=?`, packID)
	return err
}

func (r *Repository) GetPackConfigRevision(ctx context.Context, packID string) (int64, error) {
	var revision int64
	err := r.db.QueryRowContext(ctx, `SELECT config_revision FROM packs WHERE id=?`, packID).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return revision, err
}

func nullStringArg(v sql.NullString) any {
	if v.Valid {
		return v.String
	}
	return nil
}

func (r *Repository) GetPack(ctx context.Context, id string) (PackRecord, error) {
	var p PackRecord
	err := r.db.QueryRowContext(ctx, `SELECT id,name,mc_version,loader,loader_version,description,icon_path,status,
		instance_dir,created_at,updated_at,last_edited_at FROM packs WHERE id=?`, id).Scan(&p.ID, &p.Name, &p.MCVersion,
		&p.Loader, &p.LoaderVersion, &p.Description, &p.IconPath, &p.Status, &p.InstanceDir,
		&p.CreatedAt, &p.UpdatedAt, &p.LastEditedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PackRecord{}, ErrNotFound
	}
	if err != nil {
		return PackRecord{}, fmt.Errorf("get pack: %w", err)
	}
	return p, nil
}

// SetPackInstanceDir records the pack ↔ instance directory binding (B4).
// Launch and install paths call it once the directory is known to exist, so the
// next session opens on the same instance instead of re-deriving one.
func (r *Repository) SetPackInstanceDir(ctx context.Context, packID, dir string) error {
	if packID == "" {
		return nil
	}
	dir = strings.TrimSpace(dir)
	return r.WithTx(ctx, func(tx *Repository) error {
		var current string
		err := tx.db.QueryRowContext(ctx, `SELECT instance_dir FROM packs WHERE id=?`, packID).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if current != dir {
			var pending int
			if err = tx.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM project_file_operations WHERE pack_id=? AND status='prepared') + (SELECT count(*) FROM project_file_renames WHERE pack_id=? AND status='prepared') + (SELECT count(*) FROM project_file_deletes WHERE pack_id=? AND status='prepared')`, packID, packID, packID).Scan(&pending); err != nil {
				return err
			}
			if pending > 0 {
				return ErrPackHasPendingFileOperations
			}
		}
		_, err = tx.db.ExecContext(ctx, `UPDATE packs SET instance_dir=? WHERE id=?`, dir, packID)
		return err
	})
}

func (r *Repository) ListPacks(ctx context.Context, includeArchived bool) ([]PackRecord, error) {
	query := `SELECT id,name,mc_version,loader,loader_version,description,icon_path,status,created_at,updated_at,last_edited_at FROM packs`
	if !includeArchived {
		query += ` WHERE status='active'`
	}
	query += ` ORDER BY last_edited_at DESC, id ASC`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list packs: %w", err)
	}
	defer rows.Close()
	var result []PackRecord
	for rows.Next() {
		var p PackRecord
		if err := rows.Scan(&p.ID, &p.Name, &p.MCVersion, &p.Loader, &p.LoaderVersion, &p.Description, &p.IconPath, &p.Status, &p.CreatedAt, &p.UpdatedAt, &p.LastEditedAt); err != nil {
			return nil, fmt.Errorf("scan pack: %w", err)
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// FindActivePackByName 按名字找活跃包（导入的找或建语义：同名活跃包复用，
// 软删行不算——它持有的名字冲突要靠调用方报错解决）。
func (r *Repository) FindActivePackByName(ctx context.Context, name string) (PackRecord, error) {
	var p PackRecord
	err := r.db.QueryRowContext(ctx, `SELECT id,name,mc_version,loader,loader_version,description,icon_path,status,created_at,updated_at,last_edited_at FROM packs WHERE name=? AND status='active' LIMIT 1`, name).
		Scan(&p.ID, &p.Name, &p.MCVersion, &p.Loader, &p.LoaderVersion, &p.Description, &p.IconPath, &p.Status, &p.CreatedAt, &p.UpdatedAt, &p.LastEditedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PackRecord{}, ErrNotFound
	}
	if err != nil {
		return PackRecord{}, fmt.Errorf("find pack by name: %w", err)
	}
	return p, nil
}

func (r *Repository) DashboardPacks(ctx context.Context) ([]PackSummaryRecord, error) {
	const query = `SELECT p.id,p.name,p.mc_version,p.loader,p.loader_version,p.description,p.icon_path,p.status,p.created_at,p.updated_at,p.last_edited_at,
		COALESCE((SELECT pv.version FROM pack_current_version pcv JOIN pack_versions pv ON pv.id=pcv.pack_version_id WHERE pcv.pack_id=p.id), '0.1.0'),
		COALESCE((SELECT COUNT(*) FROM pack_mods pm WHERE pm.pack_id=p.id AND pm.status<>'removed' AND pm.origin<>'builtin'),0),
		COALESCE((SELECT COUNT(*) FROM pack_mods pm WHERE pm.pack_id=p.id AND pm.status='installed' AND pm.origin<>'builtin'),0),
		COALESCE((SELECT COUNT(*) FROM pack_mods pm WHERE pm.pack_id=p.id AND pm.status IN ('pending','installed','disabled') AND pm.origin<>'builtin'),0),
		COALESCE((SELECT COUNT(*) FROM conflicts c WHERE c.pack_id=p.id AND c.status='resolved'),0),
		COALESCE((SELECT COUNT(*) FROM conflicts c WHERE c.pack_id=p.id AND c.status='pending'),0),
		COALESCE((SELECT COUNT(*) FROM content_documents d WHERE d.pack_id=p.id AND d.kind='recipe'),0),
		COALESCE((SELECT COUNT(*) FROM content_documents d WHERE d.pack_id=p.id AND d.kind='structure'),0),
		COALESCE((SELECT COUNT(*) FROM content_documents d WHERE d.pack_id=p.id AND d.kind='ore'),0),
		-- 任务书计数 = 活跃修订里的 章节 + 节点：只数节点的话，建了章节还没放
		-- 节点的任务书会显示 0，看起来像「任务书是空的」（2026-10-04 用户反馈）。
		COALESCE((
			SELECT (SELECT COUNT(*) FROM quest_chapters qc JOIN quest_revisions qr2 ON qr2.id=qc.revision_id JOIN quest_books qb2 ON qb2.id=qr2.quest_book_id
			        WHERE qb2.pack_id=p.id AND (qr2.id=qb2.active_revision_id OR (qb2.active_revision_id IS NULL AND qr2.state='applied')))
			     + (SELECT COUNT(*) FROM quest_nodes qn JOIN quest_revisions qr ON qr.id=qn.revision_id JOIN quest_books qb ON qb.id=qr.quest_book_id
			        WHERE qb.pack_id=p.id AND (qr.id=qb.active_revision_id OR (qb.active_revision_id IS NULL AND qr.state='applied')))
		),0),
		COALESCE((SELECT COUNT(*) FROM pack_alerts a WHERE a.pack_id=p.id AND a.kind='crash' AND a.status='open'),0),
		COALESCE((SELECT COUNT(*) FROM pack_mod_updates u WHERE u.pack_id=p.id AND u.status='pending'),0)
		FROM packs p WHERE p.status='active' ORDER BY p.last_edited_at DESC,p.id ASC`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("dashboard packs: %w", err)
	}
	defer rows.Close()
	var result []PackSummaryRecord
	for rows.Next() {
		var p PackSummaryRecord
		if err := rows.Scan(&p.ID, &p.Name, &p.MCVersion, &p.Loader, &p.LoaderVersion, &p.Description, &p.IconPath, &p.Status, &p.CreatedAt, &p.UpdatedAt, &p.LastEditedAt, &p.Version, &p.ModTotal, &p.ModInstalled, &p.ModSelected, &p.ConflictsResolved, &p.ConflictsPending, &p.Recipes, &p.Structures, &p.Ores, &p.Quests, &p.Crashes, &p.Updatable); err != nil {
			return nil, fmt.Errorf("scan dashboard pack: %w", err)
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (r *Repository) UpdatePack(ctx context.Context, p PackRecord) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		// SQLite UPDATE OF triggers also fire for assignments of unchanged values.
		// Display edits must not invalidate a catalog or interrupt its publication.
		result, err := tx.db.ExecContext(ctx, `UPDATE packs SET name=?,description=?,icon_path=?,updated_at=?,last_edited_at=? WHERE id=? AND status='active'`, p.Name, p.Description, p.IconPath, p.UpdatedAt, p.LastEditedAt, p.ID)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return fmt.Errorf("%w: pack name already exists", ErrConflict)
			}
			return fmt.Errorf("update pack: %w", err)
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		_, err = tx.db.ExecContext(ctx, `UPDATE packs SET mc_version=?,loader=?,loader_version=? WHERE id=? AND status='active' AND (mc_version<>? OR loader<>? OR loader_version<>?)`, p.MCVersion, p.Loader, p.LoaderVersion, p.ID, p.MCVersion, p.Loader, p.LoaderVersion)
		if err != nil {
			return fmt.Errorf("update pack game version: %w", err)
		}
		return nil
	})
}

func (r *Repository) SetPackStatus(ctx context.Context, id, status string, at int64) error {
	var result sql.Result
	var err error
	if status == "archived" {
		result, err = r.db.ExecContext(ctx, `UPDATE packs SET status='archived',archived_at=?,updated_at=?,last_edited_at=? WHERE id=?`, at, at, at, id)
	} else {
		result, err = r.db.ExecContext(ctx, `UPDATE packs SET status='active',archived_at=NULL,updated_at=?,last_edited_at=? WHERE id=?`, at, at, id)
	}
	if err != nil {
		return fmt.Errorf("set pack status: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// packScopedCleanup lists the generation-bookkeeping tables whose rows point at
// catalog_entries / content_definitions through RESTRICT or NO ACTION foreign
// keys, with no cascade path back to packs (see migration 0021). If they are
// left behind, the deferred FK check at COMMIT reports orphans and the whole
// pack deletion rolls back. All of them carry pack_id, so they go first.
var catalogProjectionCleanup = []string{
	"catalog_tag_member_evidence",
	"catalog_tag_members",
	"catalog_tag_issues",
	"catalog_item_block_links",
	"catalog_definition_decisions",
	"catalog_text_resolutions",
	"catalog_icon_inputs",
	"catalog_icons",
}

func (r *Repository) DeletePack(ctx context.Context, id string) error {
	var pendingFiles int
	if err := r.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM project_file_operations WHERE pack_id=? AND status='prepared') + (SELECT count(*) FROM project_file_renames WHERE pack_id=? AND status='prepared') + (SELECT count(*) FROM project_file_deletes WHERE pack_id=? AND status='prepared')`, id, id, id).Scan(&pendingFiles); err != nil {
		return err
	}
	if pendingFiles > 0 {
		return ErrPackHasPendingFileOperations
	}
	var active int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE pack_id=? AND status IN ('queued','leased','running','paused')`, id).Scan(&active); err != nil {
		return fmt.Errorf("check active tasks: %w", err)
	}
	if active > 0 {
		return fmt.Errorf("%w (%d in flight)", ErrPackHasActiveTasks, active)
	}
	// packs -> pack_versions -> pack_locks / pack_current_version form RESTRICT
	// edges whose cascade order SQLite rejects statement-by-statement; deferring
	// enforcement to COMMIT lets the cascade finish. The pragma is scoped to the
	// surrounding transaction, and DeletePack only ever runs inside WithTx.
	if _, err := r.db.ExecContext(ctx, `PRAGMA defer_foreign_keys=ON`); err != nil {
		return fmt.Errorf("defer foreign keys: %w", err)
	}
	for _, table := range catalogProjectionCleanup {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE pack_id=?`, id); err != nil {
			return fmt.Errorf("delete pack rows from %s: %w", table, err)
		}
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM pack_current_version WHERE pack_id=?`, id); err != nil {
		return fmt.Errorf("delete pack current version: %w", err)
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM packs WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("delete pack: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) AddActivity(ctx context.Context, a ActivityRecord, detail map[string]any, requestID string) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO activities(id,pack_id,task_id,kind,action,text,detail,request_id,created_at) VALUES (?,?,?,?,?,?,?,?,?)`, a.ID, nullString(a.PackID), nullString(a.TaskID), a.Kind, a.Action, a.Text, string(b), requestID, a.At)
	return err
}

func (r *Repository) AddOutbox(ctx context.Context, id, packID, aggregateType, aggregateID, eventType string, payload any, at int64) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO outbox_events(id,pack_id,aggregate_type,aggregate_id,event_type,payload,next_attempt_at,created_at) VALUES (?,?,?,?,?,?,?,?)`, id, nullString(packID), aggregateType, aggregateID, eventType, string(b), at, at)
	return err
}

func (r *Repository) AddAudit(ctx context.Context, id, packID, action, requestID string, detail any, at int64) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO audit_events(id,pack_id,principal_kind,principal_id,action,detail,request_id,created_at) VALUES (?,?, 'local','local',?,?,?,?)`, id, nullString(packID), action, string(b), requestID, at)
	return err
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (r *Repository) TodayResolvedCount(ctx context.Context, startMs int64) (int, error) {
	var conflicts, validation int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts WHERE status='resolved' AND resolved_at>=?`, startMs).Scan(&conflicts); err != nil {
		return 0, err
	}
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM content_validation_runs WHERE status='passed' AND created_at>=?`, startMs).Scan(&validation); err != nil {
		return 0, err
	}
	return conflicts + validation, nil
}

func (r *Repository) ListTasks(ctx context.Context, limit int) ([]TaskRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.id,COALESCE(t.pack_id,''),t.kind,t.title,t.status,t.progress,t.error_code,t.error_message,t.created_at,t.started_at,t.finished_at,COALESCE(p.name,'') FROM tasks t LEFT JOIN packs p ON p.id=t.pack_id WHERE t.kind IN ('index','build','import','resolve','catalog_init','tool_install','launcher_install','launcher_launch','parse_mod_content') ORDER BY t.created_at DESC,t.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskRecord
	for rows.Next() {
		var t TaskRecord
		if err := rows.Scan(&t.ID, &t.PackID, &t.Kind, &t.Title, &t.Status, &t.Progress, &t.ErrorCode, &t.ErrorMessage, &t.CreatedAt, &t.StartedAt, &t.FinishedAt, &t.PackName); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Repository) ListActivities(ctx context.Context, limit int) ([]ActivityRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,COALESCE(pack_id,''),COALESCE(task_id,''),kind,action,text,created_at FROM activities ORDER BY created_at DESC,id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActivityRecord
	for rows.Next() {
		var a ActivityRecord
		if err := rows.Scan(&a.ID, &a.PackID, &a.TaskID, &a.Kind, &a.Action, &a.Text, &a.At); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Repository) System(ctx context.Context) (SystemRecord, error) {
	var s SystemRecord
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM secrets WHERE key='curseforge_api_key' AND ciphertext<>''`).Scan(&n); err != nil {
		return s, err
	}
	s.CurseForgeKeyConfigured = n > 0
	var cf, mr string
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM settings WHERE key='provider.curseforge.reachable'),'unknown'),COALESCE((SELECT value FROM settings WHERE key='provider.modrinth.reachable'),'unknown')`).Scan(&cf, &mr); err != nil {
		return s, err
	}
	s.CurseForgeReachable = cf == "true"
	s.ModrinthReachable = mr == "true"
	// settings 里存机器值(true/false/缺省), DTO 出口翻译成契约枚举
	// unknown/ok/unavailable。
	s.CurseForgeStatus, s.ModrinthStatus = probeStatus(cf), probeStatus(mr)
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes),0) FROM remote_cache`).Scan(&s.CacheSizeBytes); err != nil {
		return s, err
	}
	return s, nil
}

func (r *Repository) Onboarding(ctx context.Context) (OnboardingRecord, error) {
	var o OnboardingRecord
	var key int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM secrets WHERE key='curseforge_api_key' AND ciphertext<>''`).Scan(&key); err != nil {
		return o, err
	}
	o.CurseForgeKey = key > 0
	var packs, mods int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM packs WHERE status='active'`).Scan(&packs); err != nil {
		return o, err
	}
	// origin<>'builtin':每个新包都自带一行内建 minecraft,算进去会让「添加第一个模组」
	// 这一步在建包的瞬间就自动完成,清单失去意义。
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pack_mods WHERE status<>'removed' AND origin<>'builtin'`).Scan(&mods); err != nil {
		return o, err
	}
	o.FirstPack = packs > 0
	o.FirstMod = mods > 0
	var steps [4]int
	rows, err := r.db.QueryContext(ctx, `SELECT step,acknowledged FROM onboarding_state`)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		var step string
		var ack int
		if err := rows.Scan(&step, &ack); err != nil {
			return o, err
		}
		switch step {
		case "curseforgeKey":
			steps[0] = ack
		case "firstPack":
			steps[1] = ack
		case "firstMod":
			steps[2] = ack
		case "launcherReady":
			steps[3] = ack
		}
	}
	o.CurseForgeKey = o.CurseForgeKey || steps[0] > 0
	o.FirstPack = o.FirstPack || steps[1] > 0
	o.FirstMod = o.FirstMod || steps[2] > 0
	o.LauncherReady = steps[3] > 0
	return o, rows.Err()
}

func (r *Repository) AcknowledgeOnboarding(ctx context.Context, step string, at int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE onboarding_state SET acknowledged=1,acknowledged_at=?,updated_at=? WHERE step=?`, at, at, step)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// probeStatus maps the stored probe value to the contract status enum.
func probeStatus(v string) string {
	switch v {
	case "true":
		return "ok"
	case "false":
		return "unavailable"
	default:
		return "unknown"
	}
}

// PutSecret stores a credential sealed with the platform secret box (B-13).
// The value never reaches the database in the clear, so a copied database file
// does not hand out provider keys. Without a usable sealing key the write is
// refused instead of silently downgrading to plain text.
func (r *Repository) PutSecret(ctx context.Context, key, value string, at int64) error {
	if r.secretsErr != nil {
		return r.secretsErr
	}
	stored, err := r.secrets.Seal(value)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO secrets(key,ciphertext,key_version,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET ciphertext=excluded.ciphertext,key_version=excluded.key_version,updated_at=excluded.updated_at`,
		key, stored, platform.SecretVersionCurrent, at)
	return err
}

// GetSecret returns the stored credential, or ("", nil) when absent. Rows
// written before at-rest encryption existed are returned verbatim.
func (r *Repository) GetSecret(ctx context.Context, key string) (string, error) {
	var stored string
	var version int
	err := r.db.QueryRowContext(ctx, `SELECT ciphertext, key_version FROM secrets WHERE key=?`, key).Scan(&stored, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return r.secrets.Open(stored, version)
}

func (r *Repository) DeleteSecret(ctx context.Context, key string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM secrets WHERE key=?`, key)
	return err
}

// SetSetting upserts a settings row (used for provider reachability probes).
func (r *Repository) SetSetting(ctx context.Context, key, value string, at int64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, value, at)
	return err
}

func (r *Repository) ExportDir(ctx context.Context) (string, error) { return "", nil }
