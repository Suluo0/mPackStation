package store

// pack_scoped_repo.go is the SQL boundary for the immutable mod identity,
// selection, input-file and parse-batch model. The older pack_mods and
// mod_content tables remain available as compatibility projections; new
// writes are mirrored into this model whenever the input declaration is
// sufficiently known.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"mpackstation/internal/catalogrecipe"
)

type PackScopedFile struct {
	// SHA512 只用于 .mrpack manifest（规范必填），来自下载字节实测；没有就不写进 expected_hashes。
	ID, SHA256, SHA1, SHA512, MediaType, Location string
	SizeBytes                                     int64
	Verified                                      bool
}

type PackScopedInput struct {
	File        PackScopedFile
	Role        string
	LogicalPath string
}

type PackScopedSelection struct {
	PackID, PackModID, ModID, SelectionID, VersionID, SourceID     string
	DeclaredVersion, ManifestSHA256, Acquisition, RequestedVersion string
	Platform, ExternalProjectID, ProjectSlug, ProjectDisplayName   string
	ExternalReleaseID, ReleaseName, ReleaseFileKey, DownloadURL    string
	File                                                           *PackScopedFile
	AdditionalFiles                                                []PackScopedInput
	LogicalPath, FileRole                                          string
	CreatedAt                                                      int64
	VersionStatus                                                  string
}

type ScopedDefinition struct {
	ID, KeyID, Kind, Registry, ResourceKey, ArchivePath string
	Payload, Diagnostics                                json.RawMessage
	ParseStatus, RuntimeStatus                          string
	InputNo                                             int
}

type ScopedParse struct {
	SegmentFiles, SegmentErrors, SegmentDynamic    int
	PackID, RunID, SourceID, TaskID, ParserVersion string
	Environment                                    json.RawMessage
	EnvironmentSHA256                              string
	DeclaredModID, DeclaredVersion, DescriptorPath string
	ConfigRevision                                 int64
	InputSHA256                                    string
	File                                           PackScopedFile
	AdditionalFiles                                []PackScopedInput
	LogicalPath, FileRole                          string
	Definitions                                    []ScopedDefinition
	CreatedAt                                      int64
}

func (r *Repository) RecordScopedParseFailure(ctx context.Context, packID, runID, taskID, parserVersion, code, message string, configRevision, at int64) error {
	diagnostics, _ := json.Marshal(map[string]string{"code": code, "message": message})
	if _, err := r.db.ExecContext(ctx, `INSERT INTO parse_runs(pack_id,id,phase,task_id,config_revision,parser_version,execution_status,completeness,diagnostics,started_at,finished_at,created_at) VALUES(?,?,'metadata',?,?,?,'failed','unresolved',?,?,?,?)`, packID, runID, taskID, configRevision, parserVersion, string(diagnostics), at, at, at); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO parse_coverage(pack_id,run_id,kind,resource_status,completeness,diagnostics) VALUES(?,?,'archive','failed','unresolved',?)`, packID, runID, string(diagnostics))
	return err
}

// ListPackMembers is the complete pack-scoped membership list, including the
// required builtin Minecraft row. ListPackMods intentionally keeps its legacy
// user-mod semantics for existing API clients.
func (r *Repository) ListPackMembers(ctx context.Context, packID string) ([]PackModRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,pack_id,source,COALESCE(project_id,''),COALESCE(version_id,''),display_name,file_name,COALESCE(sha1,''),status,required,added_at,updated_at,mirror_source,COALESCE(mirror_project_id,''),COALESCE(mirror_version_id,''),origin,COALESCE(mod_id,''),COALESCE(current_selection_id,''),COALESCE(category,''),COALESCE(description,'') FROM pack_mods WHERE pack_id=? AND status<>'removed' ORDER BY CASE WHEN mod_id='minecraft' THEN 0 ELSE 1 END, COALESCE(NULLIF(category,''),'未分类') COLLATE NOCASE, display_name COLLATE NOCASE,id`, packID)
	if err != nil {
		return nil, fmt.Errorf("list pack members: %w", err)
	}
	defer rows.Close()
	var out []PackModRecord
	for rows.Next() {
		m, err := scanPackMod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func scanPackMod(s interface{ Scan(...any) error }) (PackModRecord, error) {
	var m PackModRecord
	var req int
	if err := s.Scan(&m.ID, &m.PackID, &m.Source, &m.ProjectID, &m.VersionID, &m.DisplayName, &m.FileName, &m.SHA1, &m.Status, &req, &m.AddedAt, &m.UpdatedAt, &m.MirrorSource, &m.MirrorProjectID, &m.MirrorVersionID, &m.Origin, &m.ModID, &m.CurrentSelectionID, &m.Category, &m.Description); err != nil {
		return m, err
	}
	m.Required = req != 0
	return m, nil
}

// EnsurePackSelection registers one exact version and its verified input file,
// then points the pack member at a new immutable selection. It is idempotent
// for the supplied IDs and never mutates an existing version's manifest.
func (r *Repository) EnsurePackSelection(ctx context.Context, s PackScopedSelection) error {
	if s.PackID == "" || s.PackModID == "" || s.ModID == "" || s.VersionID == "" || s.SelectionID == "" || s.SourceID == "" {
		return ErrInvalidArgument
	}
	if s.ManifestSHA256 == "" {
		return ErrInvalidArgument
	}
	status := s.VersionStatus
	if status == "" {
		status = "pending"
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO mods(mod_id,display_name,kind) VALUES(?,COALESCE((SELECT display_name FROM pack_mods WHERE pack_id=? AND id=?),?),CASE WHEN ?='minecraft' THEN 'builtin' ELSE 'normal' END) ON CONFLICT(mod_id) DO NOTHING`, s.ModID, s.PackID, s.PackModID, s.ModID, s.ModID); err != nil {
		return fmt.Errorf("register mod identity: %w", err)
	}
	if s.File != nil {
		if err := r.registerScopedFile(ctx, *s.File, s.CreatedAt); err != nil {
			return err
		}
	}
	for _, input := range s.AdditionalFiles {
		if err := r.registerScopedFile(ctx, input.File, s.CreatedAt); err != nil {
			return err
		}
	}
	if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO mod_versions(id,mod_id,declared_version,input_manifest_sha256,created_at,status) VALUES(?,?,?,?,?,?)`, s.VersionID, s.ModID, s.DeclaredVersion, s.ManifestSHA256, s.CreatedAt, status); err != nil {
		return fmt.Errorf("register mod version: %w", err)
	}
	if s.File != nil {
		if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO version_files(version_id,role,logical_path,file_id,required) VALUES(?,?,?,?,1)`, s.VersionID, nonEmpty(s.FileRole, "primary"), nonEmpty(s.LogicalPath, s.File.ID), s.File.ID); err != nil {
			return fmt.Errorf("register version file: %w", err)
		}
	}
	for _, input := range s.AdditionalFiles {
		if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO version_files(version_id,role,logical_path,file_id,required) VALUES(?,?,?,?,1)`, s.VersionID, input.Role, input.LogicalPath, input.File.ID); err != nil {
			return fmt.Errorf("register additional version file: %w", err)
		}
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET mod_id=? WHERE pack_id=? AND id=? AND (mod_id IS NULL OR mod_id='')`, s.ModID, s.PackID, s.PackModID); err != nil {
		return fmt.Errorf("bind pack mod identity: %w", err)
	}
	if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO pack_mod_selections(pack_id,id,pack_mod_id,mod_id,version_id,acquisition,requested_version,created_at,status) VALUES(?,?,?,?,?,?,?,?,?)`, s.PackID, s.SelectionID, s.PackModID, s.ModID, s.VersionID, s.Acquisition, s.RequestedVersion, s.CreatedAt, status); err != nil {
		return fmt.Errorf("register pack selection: %w", err)
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET current_selection_id=? WHERE pack_id=? AND id=?`, s.SelectionID, s.PackID, s.PackModID); err != nil {
		return fmt.Errorf("set current pack selection: %w", err)
	}
	if status == "ready" {
		if _, err := r.db.ExecContext(ctx, `UPDATE pack_mods SET status='installed',updated_at=? WHERE pack_id=? AND id=?`, s.CreatedAt, s.PackID, s.PackModID); err != nil {
			return fmt.Errorf("mark selected pack mod installed: %w", err)
		}
	}
	if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO pack_content_sources(pack_id,id,kind,selection_id,external_revision,display_name,descriptor,created_at) VALUES(?,?,?,?,?,?,?,?)`, s.PackID, s.SourceID, "mod", s.SelectionID, s.DeclaredVersion, "", `{}`, s.CreatedAt); err != nil {
		return fmt.Errorf("register content source: %w", err)
	}
	if s.Platform != "" && s.ExternalProjectID != "" {
		projectID := NewGlobalID("project", s.Platform+"\x00"+s.ExternalProjectID)
		if _, err := r.db.ExecContext(ctx, `INSERT INTO platform_projects(id,platform,external_project_id,slug,display_name) VALUES(?,?,?,?,?) ON CONFLICT(platform,external_project_id) DO UPDATE SET slug=excluded.slug,display_name=excluded.display_name`, projectID, s.Platform, s.ExternalProjectID, s.ProjectSlug, s.ProjectDisplayName); err != nil {
			return fmt.Errorf("register platform project: %w", err)
		}
		if _, err := r.db.ExecContext(ctx, `INSERT INTO mod_project_links(mod_id,project_id,status,evidence,confirmed_at) VALUES(?,?,'confirmed','{"source":"jar_descriptor"}',?) ON CONFLICT(mod_id,project_id) DO UPDATE SET status='confirmed',confirmed_at=excluded.confirmed_at`, s.ModID, projectID, s.CreatedAt); err != nil {
			return fmt.Errorf("link platform project: %w", err)
		}
		if s.ExternalReleaseID != "" {
			releaseID := NewGlobalID("release", projectID+"\x00"+s.ExternalReleaseID)
			if _, err := r.db.ExecContext(ctx, `INSERT INTO platform_releases(id,project_id,external_version_id,version_name) VALUES(?,?,?,?) ON CONFLICT(project_id,external_version_id) DO UPDATE SET version_name=excluded.version_name`, releaseID, projectID, s.ExternalReleaseID, s.ReleaseName); err != nil {
				return fmt.Errorf("register platform release: %w", err)
			}
			if s.File != nil {
				releaseFileID := NewGlobalID("release-file", releaseID+"\x00"+nonEmpty(s.ReleaseFileKey, s.File.ID))
				hashPayload := map[string]string{"sha1": s.File.SHA1, "sha256": s.File.SHA256}
				if s.File.SHA512 != "" {
					hashPayload["sha512"] = s.File.SHA512
				}
				hashes, _ := json.Marshal(hashPayload)
				if _, err := r.db.ExecContext(ctx, `INSERT INTO platform_release_files(id,release_id,file_key,file_name,download_url,expected_size,expected_hashes,file_id,verification_status) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(release_id,file_key) DO UPDATE SET file_id=excluded.file_id,verification_status=excluded.verification_status`, releaseFileID, releaseID, nonEmpty(s.ReleaseFileKey, s.File.ID), s.LogicalPath, s.DownloadURL, s.File.SizeBytes, string(hashes), s.File.ID, "verified"); err != nil {
					return fmt.Errorf("register platform release file: %w", err)
				}
				if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO version_release_files(version_id,release_file_id,status,evidence) VALUES(?,?,'verified','{"source":"download_hash"}')`, s.VersionID, releaseFileID); err != nil {
					return fmt.Errorf("link version release file: %w", err)
				}
				if _, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO selection_platform_pins(pack_id,selection_id,role,release_file_id) VALUES(?,?,'primary',?)`, s.PackID, s.SelectionID, releaseFileID); err != nil {
					return fmt.Errorf("pin platform release file: %w", err)
				}
			}
		}
	}
	return nil
}

func (r *Repository) registerScopedFile(ctx context.Context, f PackScopedFile, at int64) error {
	if f.ID == "" || len(f.SHA256) != 64 {
		return fmt.Errorf("invalid scoped file identity")
	}
	registered, err := r.db.ExecContext(ctx, catalogWriteFileObjectPrefix+`(?,?,?,?,?,?)`+catalogWriteFileObjectConflict+`?`+catalogWriteFileObjectConflictEnd, f.ID, f.SHA256, nullString(f.SHA1), f.SizeBytes, f.MediaType, at, f.Verified)
	if err != nil {
		return fmt.Errorf("register file object: %w", err)
	}
	count, err := registered.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("register file object identity mismatch: %w", ErrConflict)
	}
	if f.Location != "" {
		availability := "missing"
		if f.Verified {
			availability = "available"
		}
		if _, err := r.db.ExecContext(ctx, catalogWriteFileLocationPrefix+`(?,?,?,?)`+catalogWriteFileLocationSuffix, f.ID, f.Location, availability, at); err != nil {
			return fmt.Errorf("register file location: %w", err)
		}
	}
	return nil
}

// RecordModFileLocation 为一个「有字节、但不一定有平台身份」的模组文件登记
// file_objects + file_locations。
//
// 与 EnsurePackSelection 走的是同一条 registerScopedFile，区别只在语义：
// selection 要求模组能被归到某个平台 project/release 下（platform_projects.platform
// 的 CHECK 只认 modrinth/curseforge），而导入链路的模组里有一类是
// 「清单只给了一条 CDN 直链」——它没有平台身份，但**有可复现的获取方式**。
//
// 这类模组以前什么都不记（AddLocalPackMod 只写 pack_mods），后果是下游
// fetchModJarBytes 拿不到任何字节来源，于是解析、构建、物化同时失效。
// 这个方法补的就是那一层：把「从哪儿能再取到这份字节」落进 file_locations。
func (r *Repository) RecordModFileLocation(ctx context.Context, f PackScopedFile, at int64) error {
	if strings.TrimSpace(f.Location) == "" {
		return nil
	}
	return r.registerScopedFile(ctx, f, at)
}

// ModFileLocations 按 sha1 找出这个模组文件已知的全部位置，可用的排在前面。
//
// 导入链路会登记两类位置：清单给出的下载直链（http/https），以及文件在实例
// 目录里的相对路径（mods/xxx.jar）。这个方法只负责把它们取出来，不去判断
// 哪一种能用 —— 那是调用方的事（它才知道能不能联网、根目录在哪）。
func (r *Repository) ModFileLocations(ctx context.Context, sha1Hex string) ([]string, error) {
	sha1Hex = strings.ToLower(strings.TrimSpace(sha1Hex))
	if sha1Hex == "" {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT fl.location FROM file_locations fl JOIN file_objects fo ON fo.id = fl.file_id WHERE lower(fo.sha1) = ? AND fl.availability <> 'corrupt' ORDER BY CASE fl.availability WHEN 'available' THEN 0 ELSE 1 END, fl.location`, sha1Hex)
	if err != nil {
		return nil, fmt.Errorf("query mod file locations: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, fmt.Errorf("scan mod file location: %w", err)
		}
		if strings.TrimSpace(loc) != "" {
			out = append(out, loc)
		}
	}
	return out, rows.Err()
}

// PersistScopedParse records the immutable run, its frozen input and all
// source definitions. Child tables are filled by PersistScopedDefinition.
func (r *Repository) PersistScopedParse(ctx context.Context, p ScopedParse) error {
	// Publish a complete evidence batch atomically. Thousands of definitions
	// must not each commit separately or expose a succeeded run with missing rows.
	return r.WithTx(ctx, func(tx *Repository) error {
		return tx.withPreparedWrites(func(view *Repository) error { return view.persistScopedParse(ctx, p) })
	})
}

// HasCurrentScopedParse reports whether the selected source has an immutable
// successful run for the required parser/environment and exact current inputs.
func (r *Repository) HasCurrentScopedParse(ctx context.Context, packID, modID, parserVersion, environmentSHA256 string) (bool, error) {
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM pack_content_sources s
 JOIN pack_mods pm ON pm.pack_id=s.pack_id AND pm.current_selection_id=s.selection_id
 JOIN parse_runs r ON r.pack_id=s.pack_id AND r.source_id=s.id
 WHERE s.pack_id=? AND pm.id=? AND r.execution_status='succeeded'
 AND EXISTS(SELECT 1 FROM source_inputs si JOIN file_objects f ON f.id=si.file_id
   WHERE si.pack_id=s.pack_id AND si.source_id=s.id AND si.input_no=0 AND (coalesce(pm.sha1,'')='' OR f.sha1=pm.sha1))
 AND r.parser_version=? AND r.environment_sha256=?
 AND NOT EXISTS(
   SELECT 1 FROM source_inputs si JOIN file_objects f ON f.id=si.file_id
   LEFT JOIN parse_run_inputs ri ON ri.pack_id=r.pack_id AND ri.run_id=r.id AND ri.source_input_no=si.input_no
   WHERE si.pack_id=s.pack_id AND si.source_id=s.id
   AND (ri.file_id IS NULL OR ri.file_id<>si.file_id OR ri.logical_path<>si.logical_path OR ri.actual_sha256<>f.sha256))
 AND NOT EXISTS(
   SELECT 1 FROM parse_run_inputs ri LEFT JOIN source_inputs si
     ON si.pack_id=r.pack_id AND si.source_id=r.source_id AND si.input_no=ri.source_input_no
   WHERE ri.pack_id=r.pack_id AND ri.run_id=r.id
   AND (ri.source_input_no IS NULL OR si.file_id IS NULL OR si.file_id<>ri.file_id))
 AND NOT EXISTS(
   SELECT 1 FROM parse_run_inputs ri WHERE ri.pack_id=r.pack_id AND ri.run_id=r.id
   GROUP BY ri.source_input_no HAVING count(*)<>1)
)`, packID, modID, parserVersion, environmentSHA256).Scan(&exists)
	return exists == 1, err
}

func (r *Repository) persistScopedParse(ctx context.Context, p ScopedParse) error {
	if p.PackID == "" || p.RunID == "" || p.SourceID == "" || p.File.ID == "" {
		return ErrInvalidArgument
	}
	environment := p.Environment
	if len(environment) == 0 {
		environment = json.RawMessage(`{}`)
	}
	if !json.Valid(environment) || p.EnvironmentSHA256 != "" && len(p.EnvironmentSHA256) != 64 {
		return ErrInvalidArgument
	}
	if p.EnvironmentSHA256 != "" {
		digest := sha256.Sum256(environment)
		if p.EnvironmentSHA256 != hex.EncodeToString(digest[:]) {
			return ErrInvalidArgument
		}
	}
	if err := r.registerScopedFile(ctx, p.File, p.CreatedAt); err != nil {
		return err
	}
	if _, err := r.execPrepared(ctx, `INSERT OR IGNORE INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance) VALUES(?,?,?,?,?,?,?)`, p.PackID, p.SourceID, 0, p.File.ID, nonEmpty(p.FileRole, "primary"), nonEmpty(p.LogicalPath, p.File.ID), `{"verified":true}`); err != nil {
		return fmt.Errorf("freeze source input: %w", err)
	}
	for index, input := range p.AdditionalFiles {
		if err := r.registerScopedFile(ctx, input.File, p.CreatedAt); err != nil {
			return err
		}
		inputNo := index + 1
		if _, err := r.execPrepared(ctx, `INSERT OR IGNORE INTO source_inputs(pack_id,source_id,input_no,file_id,role,logical_path,provenance) VALUES(?,?,?,?,?,?,?)`, p.PackID, p.SourceID, inputNo, input.File.ID, input.Role, input.LogicalPath, `{"verified":true}`); err != nil {
			return fmt.Errorf("freeze additional source input: %w", err)
		}
	}
	partialCount, dynamicCount, unsupportedCount, errorCount := 0, 0, 0, 0
	for _, definition := range p.Definitions {
		switch definition.ParseStatus {
		case "partial":
			partialCount++
		case "unsupported":
			unsupportedCount++
		case "invalid":
			errorCount++
		}
		if definition.RuntimeStatus == "dynamic" {
			dynamicCount++
		}
	}
	total := len(p.Definitions)
	if p.SegmentFiles > 0 {
		if total != 0 || p.SegmentErrors < 0 || p.SegmentDynamic < 0 || p.SegmentErrors+p.SegmentDynamic > p.SegmentFiles {
			return ErrInvalidArgument
		}
		total, errorCount, dynamicCount = p.SegmentFiles, p.SegmentErrors, p.SegmentDynamic
		partialCount = dynamicCount
	}
	completeness := "complete"
	if partialCount+dynamicCount+unsupportedCount+errorCount > 0 {
		completeness = "partial"
	}
	parsedCount := total - unsupportedCount - errorCount
	if _, err := r.execPrepared(ctx, `INSERT INTO parse_runs(pack_id,id,source_id,phase,task_id,config_revision,environment,environment_sha256,parser_version,input_sha256,execution_status,completeness,total_files,parsed_count,partial_count,dynamic_count,unsupported_count,error_count,diagnostics,started_at,finished_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,'succeeded',?,?,?,?,?,?,?, '{}',?,?,?)`, p.PackID, p.RunID, p.SourceID, "content", p.TaskID, p.ConfigRevision, string(environment), p.EnvironmentSHA256, p.ParserVersion, p.InputSHA256, completeness, total, parsedCount, partialCount, dynamicCount, unsupportedCount, errorCount, p.CreatedAt, p.CreatedAt, p.CreatedAt); err != nil {
		return fmt.Errorf("create scoped parse run: %w", err)
	}
	if _, err := r.execPrepared(ctx, `INSERT INTO parse_run_inputs(pack_id,run_id,input_no,source_input_no,logical_path,actual_sha256,file_id) VALUES(?,?,?,?,?,?,?)`, p.PackID, p.RunID, 0, 0, nonEmpty(p.LogicalPath, p.File.ID), p.File.SHA256, p.File.ID); err != nil {
		return fmt.Errorf("record parse input: %w", err)
	}
	for index, input := range p.AdditionalFiles {
		inputNo := index + 1
		if _, err := r.execPrepared(ctx, `INSERT INTO parse_run_inputs(pack_id,run_id,input_no,source_input_no,logical_path,actual_sha256,file_id) VALUES(?,?,?,?,?,?,?)`, p.PackID, p.RunID, inputNo, inputNo, input.LogicalPath, input.File.SHA256, input.File.ID); err != nil {
			return fmt.Errorf("record additional parse input: %w", err)
		}
	}
	if p.DeclaredModID != "" {
		descriptor := nonEmpty(p.DescriptorPath, "builtin:declaration")
		metadata, _ := json.Marshal(map[string]string{"source": descriptor})
		if _, err := r.execPrepared(ctx, `INSERT INTO file_mod_declarations(pack_id,run_id,input_no,descriptor_path,ordinal,declared_mod_id,declared_version,resolved_mod_id,metadata,status) VALUES(?,?,?,?,0,?,?,?,?,?)`, p.PackID, p.RunID, 0, descriptor, p.DeclaredModID, p.DeclaredVersion, p.DeclaredModID, string(metadata), "resolved"); err != nil {
			return fmt.Errorf("record mod declaration: %w", err)
		}
	}
	// Many recipes and tags reference the same vanilla materials. Within
	// this transaction an already recorded reference key needs no SQL.
	type key struct{ kind, registry, resource string }
	referenceKeys := make(map[key]string)
	ensureReferenceKey := func(ctx context.Context, packID, kind, registry, resource string) (string, error) {
		k := key{kind, registry, resource}
		if id, ok := referenceKeys[k]; ok {
			return id, nil
		}
		id, err := r.ensureContentKey(ctx, packID, kind, registry, resource)
		if err == nil {
			referenceKeys[k] = id
		}
		return id, err
	}
	for i := 0; i < len(p.Definitions); {
		end := i
		bytes := 0
		for end < len(p.Definitions) && end-i < parseWriteBatchSize {
			d := p.Definitions[end]
			if d.Kind != "item_model" && d.Kind != "block_model" && d.Kind != "texture" {
				break
			}
			bytes += len(d.Payload) + len(d.Diagnostics)
			if bytes > 2<<20 {
				break
			}
			end++
		}
		if end-i > 1 {
			if err := r.persistAssetBatch(ctx, p.PackID, p.RunID, p.Definitions[i:end]); err != nil {
				return err
			}
			i = end
			continue
		}
		if err := r.persistScopedDefinition(ctx, p.PackID, p.RunID, p.Definitions[i], ensureReferenceKey); err != nil {
			return err
		}
		i++
	}
	kinds := map[string][2]int{}
	for _, d := range p.Definitions {
		counts := kinds[d.Kind]
		counts[0]++
		if d.ParseStatus == "parsed" || d.ParseStatus == "partial" {
			counts[1]++
		}
		kinds[d.Kind] = counts
	}
	for kind, counts := range kinds {
		kindCompleteness := "complete"
		if counts[0] != counts[1] {
			kindCompleteness = "partial"
		}
		if _, err := r.execPrepared(ctx, `INSERT INTO parse_coverage(pack_id,run_id,kind,resource_status,completeness,scanned_count,parsed_count) VALUES(?,?,?,'ready',?,?,?)`, p.PackID, p.RunID, kind, kindCompleteness, counts[0], counts[1]); err != nil {
			return fmt.Errorf("record parse coverage: %w", err)
		}
	}
	if _, err := r.execPrepared(ctx, `INSERT INTO parse_coverage(pack_id,run_id,kind,resource_status,completeness,scanned_count,parsed_count,partial_count,dynamic_count,unsupported_count,invalid_count) VALUES(?,?,'archive','ready',?,?,?,?,?,?,?)`, p.PackID, p.RunID, completeness, total, parsedCount, partialCount, dynamicCount, unsupportedCount, errorCount); err != nil {
		return fmt.Errorf("record archive coverage: %w", err)
	}
	if _, err := r.execPrepared(ctx, `UPDATE pack_content_sources SET descriptor=json_set(descriptor,'$.resource_parser_version',?,'$.resource_environment_sha256',?,'$.resource_source_rules_version','source-adapter-v1','$.resource_condition_rules_version','mc-condition-evidence-v1') WHERE pack_id=? AND id=?`, p.ParserVersion, p.EnvironmentSHA256, p.PackID, p.SourceID); err != nil {
		return fmt.Errorf("record source parser expectations: %w", err)
	}
	return nil
}

func normalizedDefinition(d ScopedDefinition) (ScopedDefinition, error) {
	if d.ID == "" || d.KeyID == "" || d.ResourceKey == "" {
		return d, ErrInvalidArgument
	}
	if d.ParseStatus == "" {
		d.ParseStatus = "parsed"
	}
	if d.RuntimeStatus == "" {
		d.RuntimeStatus = "static"
	}
	if len(d.Diagnostics) == 0 {
		d.Diagnostics = json.RawMessage(`{}`)
	}
	return d, nil
}

// Only adjacent asset definitions have no term or tag reference side effects.
// Keep each table in source order and all writes in the original parse tx.
func (r *Repository) persistAssetBatch(ctx context.Context, pack, run string, batch []ScopedDefinition) error {
	keys, definitions, assets := make([]any, 0, len(batch)*5), make([]any, 0, len(batch)*10), make([]any, 0, len(batch)*4)
	for _, item := range batch {
		d, err := normalizedDefinition(item)
		if err != nil {
			return err
		}
		keys = append(keys, pack, d.KeyID, d.Kind, d.Registry, d.ResourceKey)
		definitions = append(definitions, pack, d.ID, d.KeyID, run, d.InputNo, d.ArchivePath, string(d.Payload), d.ParseStatus, d.RuntimeStatus, string(d.Diagnostics))
		assets = append(assets, pack, d.ID, d.Kind, d.ParseStatus)
	}
	if _, err := r.execPrepared(ctx, `INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES `+parseWriteValues(`(?,?,?,?,?,'')`, len(batch)), keys...); err != nil {
		return fmt.Errorf("create content keys: %w", err)
	}
	if _, err := r.execPrepared(ctx, `INSERT INTO content_definitions(pack_id,id,key_id,run_id,input_no,archive_path,fragment_key,raw_text,parse_status,runtime_status,diagnostics) VALUES `+parseWriteValues(`(?,?,?,?,?,?,'',?,?,?,?)`, len(batch)), definitions...); err != nil {
		return fmt.Errorf("create content definitions: %w", err)
	}
	if _, err := r.execPrepared(ctx, `INSERT INTO asset_definitions(pack_id,definition_id,form,support_status,reason) VALUES `+parseWriteValues(`(?,?,?,?,'')`, len(batch)), assets...); err != nil {
		return fmt.Errorf("create asset definitions: %w", err)
	}
	return nil
}

func (r *Repository) PersistScopedDefinition(ctx context.Context, packID, runID string, d ScopedDefinition) error {
	return r.persistScopedDefinition(ctx, packID, runID, d, r.ensureContentKey)
}

func (r *Repository) persistScopedDefinition(ctx context.Context, packID, runID string, d ScopedDefinition, ensureReferenceKey func(context.Context, string, string, string, string) (string, error)) error {
	d, err := normalizedDefinition(d)
	if err != nil {
		return err
	}
	if _, err := r.execPrepared(ctx, `INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,?)`, packID, d.KeyID, d.Kind, d.Registry, d.ResourceKey, ""); err != nil {
		return fmt.Errorf("create content key: %w", err)
	}
	if _, err := r.execPrepared(ctx, `INSERT INTO content_definitions(pack_id,id,key_id,run_id,input_no,archive_path,fragment_key,raw_text,parse_status,runtime_status,diagnostics) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, packID, d.ID, d.KeyID, runID, d.InputNo, d.ArchivePath, "", string(d.Payload), d.ParseStatus, d.RuntimeStatus, string(d.Diagnostics)); err != nil {
		return fmt.Errorf("create content definition: %w", err)
	}
	switch d.Kind {
	case "recipe":
		var root map[string]json.RawMessage
		_ = json.Unmarshal(d.Payload, &root)
		recipeType := "unknown"
		_ = json.Unmarshal(root["type"], &recipeType)
		_, err := r.execPrepared(ctx, `INSERT INTO recipe_definitions(pack_id,definition_id,recipe_type,layout) VALUES(?,?,?,?)`, packID, d.ID, recipeType, string(d.Payload))
		if err != nil {
			return fmt.Errorf("create recipe definition: %w", err)
		}
		if err := r.persistRecipeTerms(ctx, packID, d.ID, d.Payload, ensureReferenceKey); err != nil {
			return err
		}
	case "tag":
		var tagRoot struct {
			Replace bool              `json:"replace"`
			Values  []json.RawMessage `json:"values"`
			Remove  []json.RawMessage `json:"remove"`
		}
		_ = json.Unmarshal(d.Payload, &tagRoot)
		if _, err := r.execPrepared(ctx, `INSERT INTO tag_definitions(pack_id,definition_id,replace_existing) VALUES(?,?,?)`, packID, d.ID, boolInt(tagRoot.Replace)); err != nil {
			return fmt.Errorf("create tag definition: %w", err)
		}
		ordinal := 0
		for _, group := range []struct {
			operation string
			values    []json.RawMessage
		}{{"add", tagRoot.Values}, {"remove", tagRoot.Remove}} {
			for _, raw := range group.values {
				target, required := "", true
				if json.Unmarshal(raw, &target) != nil {
					var object struct {
						ID       string `json:"id"`
						Required *bool  `json:"required"`
					}
					if json.Unmarshal(raw, &object) != nil {
						continue
					}
					target = object.ID
					if object.Required != nil {
						required = *object.Required
					}
				}
				targetKind, keyKind := "member", "item_model"
				if len(target) > 0 && target[0] == '#' {
					targetKind, keyKind, target = "tag", "tag", target[1:]
				}
				if target == "" {
					continue
				}
				targetKeyID, err := ensureReferenceKey(ctx, packID, keyKind, d.Registry, target)
				if err != nil {
					return err
				}
				if _, err := r.execPrepared(ctx, `INSERT INTO tag_entries(pack_id,definition_id,ordinal,operation,target_kind,target_key_id,required,raw_entry) VALUES(?,?,?,?,?,?,?,?)`, packID, d.ID, ordinal, group.operation, targetKind, targetKeyID, boolInt(required), string(raw)); err != nil {
					return fmt.Errorf("create tag entry: %w", err)
				}
				ordinal++
			}
		}
	case "lang":
		if _, err := r.execPrepared(ctx, `INSERT INTO language_definitions(pack_id,definition_id,text) VALUES(?,?,?)`, packID, d.ID, string(d.Payload)); err != nil {
			return fmt.Errorf("create language definition: %w", err)
		}
		var values map[string]json.RawMessage
		if json.Unmarshal(d.Payload, &values) == nil {
			keys := make([]string, 0, len(values))
			for key := range values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for start := 0; start < len(keys); start += parseWriteBatchSize {
				batch := keys[start:min(start+parseWriteBatchSize, len(keys))]
				args := make([]any, 0, len(batch)*4)
				for offset, key := range batch {
					args = append(args, packID, d.ID, start+offset, key)
				}
				if _, err := r.execPrepared(ctx, `INSERT INTO content_text_bindings(pack_id,definition_id,role,ordinal,translation_key,evidence) VALUES `+
					parseWriteValues(`(?,?,'translation',?,?,'{"source":"language_file"}')`, len(batch)), args...); err != nil {
					return fmt.Errorf("create language bindings: %w", err)
				}
			}
		}
	case "item_model", "texture", "block_model":
		form := d.Kind
		if _, err := r.execPrepared(ctx, `INSERT INTO asset_definitions(pack_id,definition_id,form,support_status,reason) VALUES(?,?,?,?,?)`, packID, d.ID, form, d.ParseStatus, ""); err != nil {
			return fmt.Errorf("create asset definition: %w", err)
		}
	}
	return nil
}

func (r *Repository) ensureContentKey(ctx context.Context, packID, kind, registry, resourceKey string) (string, error) {
	id := NewScopedID("key", packID, kind+"\x00"+registry+"\x00"+resourceKey)
	_, err := r.execPrepared(ctx, `INSERT OR IGNORE INTO content_keys(pack_id,id,kind,registry,resource_key,qualifier) VALUES(?,?,?,?,?,'')`, packID, id, kind, registry, resourceKey)
	return id, err
}

func (r *Repository) persistRecipeTerms(ctx context.Context, packID, definitionID string, payload json.RawMessage, ensureReferenceKey func(context.Context, string, string, string, string) (string, error)) error {
	parsed, err := catalogrecipe.Parse(payload)
	if err != nil {
		return err
	}
	for _, ref := range parsed.References {
		kind := "item_model"
		if ref.Kind == "item_tag" {
			kind = "tag"
		}
		keyID, err := ensureReferenceKey(ctx, packID, kind, "item", ref.ID)
		if err != nil {
			return err
		}
		if _, err := r.execPrepared(ctx, `INSERT INTO recipe_terms(pack_id,definition_id,role,slot,alternative,ref_kind,target_key_id,count,raw_term) VALUES(?,?,?,?,?,?,?,?,?)`, packID, definitionID, ref.Role, ref.Slot, ref.Alternative, ref.Kind, keyID, ref.Count, string(ref.Raw)); err != nil {
			return fmt.Errorf("create recipe term: %w", err)
		}
	}
	return nil
}

// NewScopedID makes deterministic IDs for immutable evidence rows.
func NewScopedID(prefix, packID, value string) string {
	sum := sha256.Sum256([]byte(packID + "\x00" + value))
	return prefix + "-" + hex.EncodeToString(sum[:12])
}

// NewGlobalID makes deterministic IDs for globally shareable evidence rows.
func NewGlobalID(prefix, value string) string {
	sum := sha256.Sum256([]byte(value))
	return prefix + "-" + hex.EncodeToString(sum[:12])
}

func nonEmpty(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

var _ = sql.ErrNoRows
var _ = errors.Is
