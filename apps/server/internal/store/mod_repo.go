package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// PackModRecord is the transport-neutral representation of a selected mod.
// One row is one logical mod: Source/ProjectID/VersionID are the primary
// (user-picked) platform pin; Mirror* are the pinned counterpart on the other
// platform, resolved once at add time and never auto-updated.
type PackModRecord struct {
	ID, PackID, Source, ProjectID, VersionID, DisplayName, FileName, SHA1, Status, ModID string
	MirrorSource, MirrorProjectID, MirrorVersionID                                       string
	CurrentSelectionID                                                                   string
	Required                                                                             bool
	AddedAt, UpdatedAt                                                                   int64
	// Origin: manual = 用户手动添加; compat-fix = 兼容知识库自动加装的补丁。
	Origin   string
	Category string // 用户自定义分类（"优化"/"科技"…），空串 = 未分类（0027）
	// Description 是用户自定义的一句话描述（0030，右键「编辑描述」），
	// 空串 = 没写过，展示时回退平台元数据描述。纯展示字段。
	Description string
}
type JarIndexRecord struct {
	SHA1, SHA256, FilePath, RawMetaPath string
	SizeBytes                           int64
	ModIDs, Loaders, MCVersions         []string
	ParsedAt                            int64
}
type ModDependencyRecord struct {
	ID, PackID, LockID, FromPackModID, ToProjectID, ToVersionID, Type, Constraint, Reason string
	CreatedAt                                                                             int64
}
type ConflictRecord struct {
	ID, PackID, Fingerprint, Kind, Severity, Status, Summary, DetailPath string
	Detail                                                               map[string]any
	CreatedAt, UpdatedAt                                                 int64
	ResolvedAt                                                           sql.NullInt64
}
type LockRecord struct {
	ID, PackID                   string
	SchemaVersion                int
	SnapshotJSON, SnapshotSHA256 string
	CreatedAt                    int64
}

func (r *Repository) ListPackMods(ctx context.Context, packID string) ([]PackModRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,pack_id,source,COALESCE(project_id,''),COALESCE(version_id,''),display_name,file_name,COALESCE(sha1,''),status,required,added_at,updated_at,mirror_source,COALESCE(mirror_project_id,''),COALESCE(mirror_version_id,''),origin,COALESCE(mod_id,''),COALESCE(current_selection_id,''),COALESCE(category,''),COALESCE(description,'') FROM pack_mods WHERE pack_id=? AND status<>'removed' AND origin<>'builtin' ORDER BY COALESCE(NULLIF(category,''),'未分类') COLLATE NOCASE,display_name COLLATE NOCASE,id`, packID)
	if err != nil {
		return nil, fmt.Errorf("list pack mods: %w", err)
	}
	defer rows.Close()
	var out []PackModRecord
	for rows.Next() {
		var m PackModRecord
		var req int
		if err := rows.Scan(&m.ID, &m.PackID, &m.Source, &m.ProjectID, &m.VersionID, &m.DisplayName, &m.FileName, &m.SHA1, &m.Status, &req, &m.AddedAt, &m.UpdatedAt, &m.MirrorSource, &m.MirrorProjectID, &m.MirrorVersionID, &m.Origin, &m.ModID, &m.CurrentSelectionID, &m.Category, &m.Description); err != nil {
			return nil, err
		}
		m.Required = req != 0
		out = append(out, m)
	}
	return out, rows.Err()
}
func (r *Repository) AddPackMod(ctx context.Context, m *PackModRecord) error {
	if m.ModID != "" {
		if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO mods(mod_id,display_name,kind) VALUES(?,?,?)`, m.ModID, m.DisplayName, "normal"); err != nil {
			return fmt.Errorf("register mod identity: %w", err)
		}
	}
	// 移除过的同名模组允许再次添加：复活 removed 行并回写真实 id，保证活动/出站引用有效。
	findRemoved := `SELECT id FROM pack_mods WHERE pack_id=? AND status='removed' AND `
	var existingID string
	var findErr error
	if m.ModID != "" {
		findErr = r.db.QueryRowContext(ctx, findRemoved+`mod_id=?`, m.PackID, m.ModID).Scan(&existingID)
	}
	if existingID == "" && m.Source != "local" && m.ProjectID != "" {
		findErr = r.db.QueryRowContext(ctx, findRemoved+`source=? AND project_id=?`, m.PackID, m.Source, m.ProjectID).Scan(&existingID)
	}
	if existingID != "" {
		_, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET source=?,project_id=?,version_id=?,display_name=?,file_name=?,sha1=?,status=?,required=?,updated_at=?,mirror_source=?,mirror_project_id=?,mirror_version_id=?,origin=?,mod_id=COALESCE(NULLIF(?,''),mod_id)
			WHERE pack_id=? AND id=?`,
			m.Source, nullString(m.ProjectID), nullString(m.VersionID), m.DisplayName, m.FileName, nullString(m.SHA1), m.Status, boolInt(m.Required), m.UpdatedAt,
			m.MirrorSource, nullString(m.MirrorProjectID), nullString(m.MirrorVersionID), m.Origin, nullString(m.ModID), m.PackID, existingID)
		if err != nil {
			return fmt.Errorf("revive pack mod: %w", err)
		}
		m.ID = existingID
		return nil
	}
	_ = findErr
	_, err := r.db.ExecContext(ctx, `INSERT INTO pack_mods(id,pack_id,source,project_id,version_id,display_name,file_name,sha1,status,required,added_at,updated_at,mirror_source,mirror_project_id,mirror_version_id,origin,mod_id) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, m.ID, m.PackID, m.Source, nullString(m.ProjectID), nullString(m.VersionID), m.DisplayName, m.FileName, nullString(m.SHA1), m.Status, boolInt(m.Required), m.AddedAt, m.UpdatedAt, m.MirrorSource, nullString(m.MirrorProjectID), nullString(m.MirrorVersionID), m.Origin, nullString(m.ModID))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return fmt.Errorf("%w: mod already selected", ErrConflict)
		}
		return fmt.Errorf("add pack mod: %w", err)
	}
	return nil
}

// GetPackMod returns one pack_mod by id, or ErrNotFound.
func (r *Repository) GetPackMod(ctx context.Context, id string) (PackModRecord, error) {
	return r.getPackMod(ctx, "", id)
}

// GetPackModInPack makes the package boundary part of the SQL predicate.
func (r *Repository) GetPackModInPack(ctx context.Context, packID, id string) (PackModRecord, error) {
	return r.getPackMod(ctx, packID, id)
}

func (r *Repository) getPackMod(ctx context.Context, packID, id string) (PackModRecord, error) {
	var m PackModRecord
	var req int
	query := `SELECT id,pack_id,source,COALESCE(project_id,''),COALESCE(version_id,''),display_name,file_name,COALESCE(sha1,''),status,required,added_at,updated_at,mirror_source,COALESCE(mirror_project_id,''),COALESCE(mirror_version_id,''),origin,COALESCE(mod_id,''),COALESCE(current_selection_id,''),COALESCE(category,''),COALESCE(description,'') FROM pack_mods WHERE id=?`
	args := []any{id}
	if packID != "" {
		query = `SELECT id,pack_id,source,COALESCE(project_id,''),COALESCE(version_id,''),display_name,file_name,COALESCE(sha1,''),status,required,added_at,updated_at,mirror_source,COALESCE(mirror_project_id,''),COALESCE(mirror_version_id,''),origin,COALESCE(mod_id,''),COALESCE(current_selection_id,''),COALESCE(category,''),COALESCE(description,'') FROM pack_mods WHERE pack_id=? AND id=?`
		args = []any{packID, id}
	}
	err := r.db.QueryRowContext(ctx, query, args...).
		Scan(&m.ID, &m.PackID, &m.Source, &m.ProjectID, &m.VersionID, &m.DisplayName, &m.FileName, &m.SHA1, &m.Status, &req, &m.AddedAt, &m.UpdatedAt, &m.MirrorSource, &m.MirrorProjectID, &m.MirrorVersionID, &m.Origin, &m.ModID, &m.CurrentSelectionID, &m.Category, &m.Description)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	m.Required = req != 0
	return m, err
}

// ModIdentityRecord is one confirmed cross-platform pairing: the same mod as
// Modrinth project + CurseForge project. The user db holds pairings confirmed
// on this machine; a read-only baseline ships with the app (knowledge pack).
type ModIdentityRecord struct {
	MRProjectID, CFProjectID, DisplayName string
	ConfirmedAt                           int64
}

// UpsertModIdentity records or refreshes a confirmed pairing.
func (r *Repository) UpsertModIdentity(ctx context.Context, m ModIdentityRecord) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO mod_identity(mr_project_id,cf_project_id,display_name,confirmed_at) VALUES(?,?,?,?)
		ON CONFLICT(mr_project_id,cf_project_id) DO UPDATE SET display_name=excluded.display_name,confirmed_at=excluded.confirmed_at`, m.MRProjectID, m.CFProjectID, m.DisplayName, m.ConfirmedAt)
	return err
}

// ListModIdentities returns every pairing confirmed on this machine.
func (r *Repository) ListModIdentities(ctx context.Context) ([]ModIdentityRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT mr_project_id,cf_project_id,display_name,confirmed_at FROM mod_identity`)
	if err != nil {
		return nil, fmt.Errorf("list mod identities: %w", err)
	}
	defer rows.Close()
	var out []ModIdentityRecord
	for rows.Next() {
		var m ModIdentityRecord
		if err := rows.Scan(&m.MRProjectID, &m.CFProjectID, &m.DisplayName, &m.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *Repository) UpdatePackMod(ctx context.Context, m PackModRecord) error {
	return r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.EnsureModFolder(ctx, m.PackID, m.Category, m.UpdatedAt); err != nil {
			return err
		}
		return tx.updatePackMod(ctx, m)
	})
}

func (r *Repository) updatePackMod(ctx context.Context, m PackModRecord) error {
	res, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET version_id=?,display_name=?,file_name=?,sha1=?,status=?,required=?,updated_at=?,mirror_source=?,mirror_project_id=?,mirror_version_id=?,category=?,description=? WHERE pack_id=? AND id=? AND status<>'removed'`, nullString(m.VersionID), m.DisplayName, m.FileName, nullString(m.SHA1), m.Status, boolInt(m.Required), m.UpdatedAt, m.MirrorSource, nullString(m.MirrorProjectID), nullString(m.MirrorVersionID), m.Category, m.Description, m.PackID, m.ID)
	if err != nil {
		return fmt.Errorf("update pack mod: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// LatestInstallDirForPack 返回这个包最近一次被启动器内核装出来的实例目录。
//
// 存量修复要算文件的真实 SHA-256，而算它需要字节。重新下载 189 个模组是 1.1GB，
// 慢到不可行；但 jar 本来就躺在实例目录的 mods/ 里 —— 这条路只需要读本地文件。
// 包↔实例目录的绑定在 0022 里是「安装记录顺带记了 pack_id」，够这里用。
func (r *Repository) LatestInstallDirForPack(ctx context.Context, packID string) (string, error) {
	var dir string
	err := r.db.QueryRowContext(ctx, `SELECT minecraft_dir FROM launcher_installs WHERE pack_id=? ORDER BY installed_at DESC LIMIT 1`, packID).Scan(&dir)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("latest install dir: %w", err)
	}
	return dir, nil
}

// SetPackModPlatform 只改「这个模组从哪来」这一组字段，不动其它列。
//
// 存量修复（A1）专用：导入链路曾把 source 一律写成 local、project_id 留空，
// 189 个模组因此既没有下载地址也没有平台身份。按文件哈希反查到平台版本后，
// 用这个方法把身份补回去。刻意不复用 UpdatePackMod —— 那个方法一次改写
// 十几个字段，拿整条记录覆盖容易把并发期间别人改的东西抹掉。
func (r *Repository) SetPackModPlatform(ctx context.Context, packID, modID, source, projectID, versionID string, at int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET source=?,project_id=?,version_id=?,updated_at=? WHERE pack_id=? AND id=? AND status<>'removed'`,
		nullString(source), nullString(projectID), nullString(versionID), at, packID, modID)
	if err != nil {
		return fmt.Errorf("set pack mod platform: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) RemovePackMod(ctx context.Context, packID, modID string, at int64) error {
	// 内置 minecraft 成员由 0016 的 UPDATE 守卫兜底,但守卫抛的是 sqlite 文本,
	// 到了 HTTP 层只剩 500 internal_error。这里先认出来,给调用方一个 409 语义。
	var builtin int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pack_mods WHERE pack_id=? AND id=? AND mod_id='minecraft'`, packID, modID).Scan(&builtin); err != nil {
		return fmt.Errorf("check builtin pack member: %w", err)
	}
	if builtin > 0 {
		return ErrBuiltinMemberProtected
	}
	res, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET status='removed',updated_at=? WHERE pack_id=? AND id=? AND status<>'removed'`, at, packID, modID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (r *Repository) UpsertJarIndex(ctx context.Context, j JarIndexRecord) error {
	var oldMods, oldLoaders, oldGames string
	if err := r.db.QueryRowContext(ctx, `SELECT mod_ids,loaders,mc_versions FROM jar_index WHERE sha1=?`, j.SHA1).Scan(&oldMods, &oldLoaders, &oldGames); err == nil {
		var merge func(string, []string) []string
		merge = func(raw string, add []string) []string {
			var all []string
			_ = json.Unmarshal([]byte(raw), &all)
			seen := map[string]bool{}
			out := make([]string, 0, len(all)+len(add))
			for _, v := range all {
				if v != "" && !seen[v] {
					seen[v] = true
					out = append(out, v)
				}
			}
			for _, v := range add {
				if v != "" && !seen[v] {
					seen[v] = true
					out = append(out, v)
				}
			}
			return out
		}
		j.ModIDs = merge(oldMods, j.ModIDs)
		j.Loaders = merge(oldLoaders, j.Loaders)
		j.MCVersions = merge(oldGames, j.MCVersions)
	}
	mods, _ := json.Marshal(j.ModIDs)
	loaders, _ := json.Marshal(j.Loaders)
	games, _ := json.Marshal(j.MCVersions)
	_, err := r.db.ExecContext(ctx, `INSERT INTO jar_index(sha1,sha256,file_path,size_bytes,mod_ids,loaders,mc_versions,raw_meta_path,parsed_at) VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(sha1) DO UPDATE SET sha256=excluded.sha256,file_path=excluded.file_path,size_bytes=excluded.size_bytes,mod_ids=excluded.mod_ids,loaders=excluded.loaders,mc_versions=excluded.mc_versions,raw_meta_path=excluded.raw_meta_path,parsed_at=excluded.parsed_at`, j.SHA1, nullString(j.SHA256), j.FilePath, j.SizeBytes, string(mods), string(loaders), string(games), j.RawMetaPath, j.ParsedAt)
	return err
}

func (r *Repository) CreateLock(ctx context.Context, lock LockRecord, deps []ModDependencyRecord, conflicts []ConflictRecord, requestID string) error {
	if lock.SnapshotSHA256 == "" {
		sum := sha256.Sum256([]byte(lock.SnapshotJSON))
		lock.SnapshotSHA256 = hex.EncodeToString(sum[:])
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO pack_locks(id,pack_id,snapshot_schema_version,snapshot_json,snapshot_sha256,created_at) VALUES (?,?,?,?,?,?)`, lock.ID, lock.PackID, lock.SchemaVersion, lock.SnapshotJSON, lock.SnapshotSHA256, lock.CreatedAt); err != nil {
			return fmt.Errorf("create lock: %w", err)
		}
		if err := tx.SetCurrentLock(ctx, lock.PackID, lock.ID); err != nil {
			return err
		}
		for _, d := range deps {
			if _, err := tx.db.ExecContext(ctx, `INSERT INTO mod_dependencies(id,pack_id,lock_id,from_pack_mod_id,to_project_id,to_version_id,type,constraint_text,reason,created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`, d.ID, lock.PackID, lock.ID, d.FromPackModID, nullString(d.ToProjectID), nullString(d.ToVersionID), d.Type, d.Constraint, d.Reason, d.CreatedAt); err != nil {
				return fmt.Errorf("create dependency: %w", err)
			}
		}
		for _, c := range conflicts {
			detail, _ := json.Marshal(c.Detail)
			if c.Fingerprint == "" {
				c.Fingerprint = c.ID
			}
			_, err := tx.db.ExecContext(ctx, `INSERT INTO conflicts(id,pack_id,fingerprint,kind,severity,status,summary,detail,detail_path,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pack_id,fingerprint) WHERE fingerprint <> '' DO UPDATE SET kind=excluded.kind,severity=excluded.severity,summary=excluded.summary,detail=excluded.detail,detail_path=excluded.detail_path,updated_at=excluded.updated_at,status=CASE WHEN conflicts.status='ignored' THEN 'ignored' ELSE 'pending' END,resolved_at=NULL`, c.ID, lock.PackID, c.Fingerprint, c.Kind, c.Severity, "pending", c.Summary, string(detail), c.DetailPath, c.CreatedAt, c.UpdatedAt)
			if err != nil {
				return fmt.Errorf("upsert conflict: %w", err)
			}
		}
		// 本轮没再检出的 pending 冲突自动结案。
		//
		// 冲突表以前只 upsert 不失效：用户按提示补上 fabric-api 再 resolve，
		// "缺少依赖模组：JEI 需要 fabric-api" 那条红条永远挂在 pending，
		// 界面看不出包到底修好了没有；构建前的冲突闸门（见 assertPackBuildable）
		// 也会被这种过期记录一直拦死。判定以本轮实际检出为准。
		present := make(map[string]bool, len(conflicts))
		for _, c := range conflicts {
			present[c.Fingerprint] = true
		}
		stale, err := tx.db.QueryContext(ctx, `SELECT id,fingerprint FROM conflicts WHERE pack_id=? AND status='pending'`, lock.PackID)
		if err != nil {
			return fmt.Errorf("list conflicts to prune: %w", err)
		}
		var staleIDs []string
		for stale.Next() {
			var id, fp string
			if err := stale.Scan(&id, &fp); err != nil {
				stale.Close()
				return fmt.Errorf("scan conflicts to prune: %w", err)
			}
			if !present[fp] {
				staleIDs = append(staleIDs, id)
			}
		}
		if err := stale.Err(); err != nil {
			stale.Close()
			return fmt.Errorf("read conflicts to prune: %w", err)
		}
		stale.Close()
		for _, id := range staleIDs {
			if _, err := tx.db.ExecContext(ctx, `UPDATE conflicts SET status='resolved',resolved_at=?,updated_at=? WHERE pack_id=? AND id=?`,
				lock.CreatedAt, lock.CreatedAt, lock.PackID, id); err != nil {
				return fmt.Errorf("resolve stale conflict: %w", err)
			}
		}
		if err := tx.AddActivity(ctx, ActivityRecord{ID: lock.ID + "-activity", PackID: lock.PackID, Kind: "mod", Action: "resolve", Text: "Resolved pack dependencies", At: lock.CreatedAt}, map[string]any{"lock_id": lock.ID}, requestID); err != nil {
			return fmt.Errorf("record lock activity: %w", err)
		}
		if err := tx.AddOutbox(ctx, lock.ID+"-outbox", lock.PackID, "pack_lock", lock.ID, "pack.lock.created", map[string]any{"lock_id": lock.ID}, lock.CreatedAt); err != nil {
			return fmt.Errorf("record lock outbox: %w", err)
		}
		return nil
	})
}

// SetCurrentLock associates the immutable lock with the pack's current version.
func (r *Repository) SetCurrentLock(ctx context.Context, packID, lockID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE pack_versions SET lock_id=? WHERE pack_id=? AND id=(SELECT pack_version_id FROM pack_current_version WHERE pack_id=?)`, lockID, packID, packID)
	if err != nil {
		return fmt.Errorf("set current lock: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (r *Repository) ListLocks(ctx context.Context, packID string) ([]LockRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,pack_id,snapshot_schema_version,snapshot_json,snapshot_sha256,created_at FROM pack_locks WHERE pack_id=? ORDER BY created_at DESC,id DESC`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LockRecord
	for rows.Next() {
		var x LockRecord
		if err := rows.Scan(&x.ID, &x.PackID, &x.SchemaVersion, &x.SnapshotJSON, &x.SnapshotSHA256, &x.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (r *Repository) ListConflicts(ctx context.Context, packID string) ([]ConflictRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,pack_id,fingerprint,kind,severity,status,summary,detail,detail_path,created_at,updated_at,resolved_at FROM conflicts WHERE pack_id=? ORDER BY CASE severity WHEN 'error' THEN 0 ELSE 1 END,created_at DESC,id`, packID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ConflictRecord
	for rows.Next() {
		var x ConflictRecord
		var raw string
		if err := rows.Scan(&x.ID, &x.PackID, &x.Fingerprint, &x.Kind, &x.Severity, &x.Status, &x.Summary, &raw, &x.DetailPath, &x.CreatedAt, &x.UpdatedAt, &x.ResolvedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &x.Detail)
		out = append(out, x)
	}
	return out, rows.Err()
}
func (r *Repository) ResolveConflict(ctx context.Context, packID, id, status string, at int64) error {
	if status != "resolved" && status != "ignored" {
		return ErrConflict
	}
	res, err := r.db.ExecContext(ctx, `UPDATE conflicts SET status=?,resolved_at=?,updated_at=? WHERE pack_id=? AND id=?`, status, at, at, packID, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (r *Repository) PackHealth(ctx context.Context, packID string) (pending, warnings, mods, installed int, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts WHERE pack_id=? AND status='pending' AND severity='error'`, packID).Scan(&pending)
	if err != nil {
		return
	}
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts WHERE pack_id=? AND status='pending' AND severity='warning'`, packID).Scan(&warnings)
	if err != nil {
		return
	}
	// 计数口径必须与 ListPackMods 一致：内建的 minecraft 行是游戏本体，不是模组。
	// 之前这里把它算进去，导致概览卡「模组总数 3 / 已安装 3」而模组页只有 2 条(截图实测)。
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pack_mods WHERE pack_id=? AND status<>'removed' AND origin<>'builtin'`, packID).Scan(&mods)
	if err != nil {
		return
	}
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pack_mods WHERE pack_id=? AND status='installed' AND origin<>'builtin'`, packID).Scan(&installed)
	return
}
