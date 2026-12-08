package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

func packLogMod(m store.PackModRecord) PackLogMod {
	return PackLogMod{ID: m.ID, ModID: m.ModID, SelectionID: m.CurrentSelectionID, Origin: m.Origin, Description: m.Description, MirrorSource: m.MirrorSource, MirrorProjectID: m.MirrorProjectID, MirrorVersionID: m.MirrorVersionID, FileName: m.FileName, Source: m.Source, ProjectID: m.ProjectID, VersionID: m.VersionID, SHA1: m.SHA1, DisplayName: m.DisplayName, Required: m.Required, Status: m.Status, Category: m.Category}
}

type vcsManifestPlan struct {
	snapshot       PackLog
	mods           []store.PackModRecord
	selections     map[string]store.PackScopedSelection
	existing       map[string]string
	jars           []store.JarIndexRecord
	assets         []store.PackAssetRecord
	restoreAssets  bool
	folders        []store.WorkbenchFolderRecord
	restoreFolders bool
}

func (a *API) previewVCSManifest(ctx context.Context, packID string, body []byte) (VCSRestoreFile, vcsRestoreObject, error) {
	f := VCSRestoreFile{Path: packLogFile, Label: "整合包与依赖清单", Kind: "manifest", Reason: "依赖清单格式无效", Before: json.RawMessage("null"), After: json.RawMessage("null")}
	var source PackLog
	if len(body) > 1<<20 || json.Unmarshal(body, &source) != nil || (source.Format != 1 && source.Format != 2 && source.Format != 3) || source.PackID != packID || source.Mods == nil || len(source.Mods) > 1000 {
		return f, vcsRestoreObject{}, nil
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return f, vcsRestoreObject{}, err
	}
	p := pack
	p.Name, p.MCVersion, p.Loader, p.LoaderVersion = source.Name, source.MCVersion, source.Loader, source.LoaderVersion
	if validatePack(p) != nil || len(source.MCVersion) > 128 || len(source.LoaderVersion) > 128 || strings.TrimSpace(source.Name) != source.Name {
		return f, vcsRestoreObject{}, nil
	}
	known, err := a.repo.ListVCSModIdentities(ctx, packID)
	if err != nil {
		return f, vcsRestoreObject{}, err
	}
	plan := &vcsManifestPlan{snapshot: source, existing: map[string]string{}, selections: map[string]store.PackScopedSelection{}}
	if source.Folders != nil {
		if source.Format != 3 {
			f.Reason = "旧清单不支持目录字段"
			return f, vcsRestoreObject{}, nil
		}
		var valid bool
		plan.folders, valid, err = a.vcsWorkbenchFolderRecords(ctx, packID, *source.Folders)
		if err != nil {
			return f, vcsRestoreObject{}, err
		}
		if !valid {
			f.Reason = "目录清单的名称、层级或身份无效"
			return f, vcsRestoreObject{}, nil
		}
		plan.restoreFolders = true
	}
	if source.Format == 3 {
		var valid bool
		plan.assets, valid = vcsAssetRecords(packID, source.Assets)
		if !valid {
			f.Reason = "资源文件清单格式或身份无效"
			return f, vcsRestoreObject{}, nil
		}
		plan.restoreAssets = true
	} else if source.Assets != nil {
		return f, vcsRestoreObject{}, nil
	}
	ids, names, projects, identities := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, v := range source.Mods {
		if plan.restoreFolders && strings.HasPrefix(v.Category, "wdir-") {
			found := false
			for _, folder := range plan.folders {
				if folder.Area == "mods" && folder.CategoryKey == v.Category {
					found = true
					break
				}
			}
			if !found {
				f.Reason = "模组引用的目录不在清单内"
				return f, vcsRestoreObject{}, nil
			}
		}
		if (v.Source != "local" && v.Source != "modrinth" && v.Source != "curseforge") || (v.Source == "local" && (v.ProjectID != "" || v.VersionID != "")) || (v.Source != "local" && (v.ProjectID == "" || v.VersionID == "")) || len(v.ProjectID) > 256 || len(v.VersionID) > 256 || len(v.FileName) > 256 || v.FileName == "" || strings.ContainsAny(v.FileName, `/\:`) || !strings.HasSuffix(strings.ToLower(v.FileName), ".jar") || !validHash(v.SHA1, 40) || len(v.Category) > 256 || len([]rune(v.Description)) > 512 || (v.Status != "installed" && v.Status != "disabled" && v.Status != "pending") || (v.Origin != "" && v.Origin != "manual" && v.Origin != "import" && v.Origin != "compat-fix") || len(v.DisplayName) > 512 || (v.ModID != "" && (normalizeDeclaredModID(v.ModID) != v.ModID || v.ModID == "minecraft")) || (v.ID != "" && !vcsSimpleID(v.ID)) || (v.SelectionID != "" && !vcsSimpleID(v.SelectionID)) {
			return f, vcsRestoreObject{}, nil
		}
		v.SHA1 = strings.ToLower(v.SHA1)
		if v.ID == "" {
			matches := []store.PackModRecord{}
			for _, m := range known {
				if (v.Source != "local" && m.Source == v.Source && m.ProjectID == v.ProjectID) || (v.Source == "local" && m.Source == "local" && m.SHA1 == v.SHA1) {
					matches = append(matches, m)
				}
			}
			if len(matches) > 1 {
				f.Reason = "旧清单的模组身份不唯一，不能自动恢复"
				return f, vcsRestoreObject{}, nil
			}
			if len(matches) == 1 {
				v.ID = matches[0].ID
				if v.ModID == "" {
					v.ModID = matches[0].ModID
				}
			} else {
				v.ID = store.NewScopedID("mod", packID, v.Source+"\x00"+v.ProjectID+"\x00"+v.SHA1)
			}
		}
		if owner, e := a.repo.GetPackMod(ctx, v.ID); e == nil {
			if owner.PackID != packID || owner.ModID == "minecraft" || (v.ModID != "" && owner.ModID != "" && v.ModID != owner.ModID) {
				f.Reason = "清单中的模组身份已被占用"
				return f, vcsRestoreObject{}, nil
			}
			if v.ModID == "" {
				v.ModID = owner.ModID
			}
		} else if !errors.Is(e, store.ErrNotFound) {
			return f, vcsRestoreObject{}, e
		}
		project := v.Source + "\x00" + v.ProjectID
		if v.Source == "local" {
			project = v.Source + "\x00" + v.SHA1
		}
		name := strings.ToLower(v.FileName)
		if ids[v.ID] || names[name] || projects[project] || (v.ModID != "" && identities[v.ModID]) {
			f.Reason = "清单存在重复模组身份或文件名"
			return f, vcsRestoreObject{}, nil
		}
		ids[v.ID], names[name], projects[project] = true, true, true
		if v.ModID != "" {
			identities[v.ModID] = true
		}
		m := store.PackModRecord{ID: v.ID, PackID: packID, ModID: v.ModID, Source: v.Source, ProjectID: v.ProjectID, VersionID: v.VersionID, SHA1: v.SHA1, FileName: v.FileName, DisplayName: nonEmptyString(v.DisplayName, v.FileName), Status: v.Status, Required: v.Required, Category: v.Category, Description: v.Description, Origin: nonEmptyString(v.Origin, "manual"), MirrorSource: v.MirrorSource, MirrorProjectID: v.MirrorProjectID, MirrorVersionID: v.MirrorVersionID}
		if m.MirrorSource != "" && m.MirrorSource != "modrinth" && m.MirrorSource != "curseforge" {
			return f, vcsRestoreObject{}, nil
		}
		selection, err := a.repo.VCSManifestSelection(ctx, m, v.SelectionID)
		if err != nil {
			return f, vcsRestoreObject{}, err
		}
		plan.mods = append(plan.mods, m)
		plan.existing[m.ID] = selection
	}
	files, err := a.collectVCSFiles(ctx, pack)
	if err != nil {
		return f, vcsRestoreObject{}, err
	}
	f.Before = files[packLogFile]
	f.After, _ = json.Marshal(source)
	f.CurrentHash = backupCurrentHash(pack, packLogFile, files[packLogFile])
	f.Supported = true
	f.Reason = ""
	f.Changed = !jsonEqual(f.Before, f.After)
	if source.Format < 3 {
		f.Reason = "旧清单按已验证身份转换；未记录的资源文件保持当前选择"
	}
	return f, vcsRestoreObject{manifest: plan}, nil
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ax, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return bytes.Equal(ax, by)
}

// prepareVCSManifest verifies original bytes before the short write transaction.
// Known immutable input sets retain their complete pins; new pins are measured.
func (a *API) prepareVCSManifest(ctx context.Context, plan *vcsManifestPlan) error {
	if plan.restoreAssets {
		if err := a.prepareVCSAssetInputs(ctx, plan); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for i, m := range plan.mods {
		var body []byte
		var location string
		var err error
		if plan.existing[m.ID] != "" || m.Source == "local" {
			body, err = a.fetchModJarBytes(ctx, m)
		} else {
			var ad provider.Adapter
			ad, err = a.p5Adapter(m.Source)
			if err == nil {
				var dl provider.DownloadResult
				dl, err = ad.Download(ctx, provider.DownloadRequest{ProjectID: m.ProjectID, VersionID: m.VersionID})
				if err == nil {
					body, location = dl.Content, dl.DownloadURL
				}
			}
		}
		if err != nil {
			return vcsRestoreError("vcs_manifest_input_unavailable", "无法取回清单中的原始模组文件："+m.DisplayName, err)
		}
		if len(body) == 0 || len(body) > 200<<20 {
			return vcsRestoreError("vcs_manifest_input_invalid", "模组文件为空或超过大小限制："+m.DisplayName, nil)
		}
		_, sha256, sha512, err := validateMeasuredDownload(m.SHA1, "", body)
		if err != nil {
			return vcsRestoreError("vcs_manifest_input_invalid", "模组文件与历史清单哈希不一致："+m.DisplayName, err)
		}
		ext, err := ExtractModContent(bytes.NewReader(body))
		if err != nil {
			return vcsRestoreError("vcs_manifest_input_invalid", "模组文件无法解析："+m.DisplayName, err)
		}
		identity := normalizeDeclaredModID(ext.ModID)
		if identity == "" || identity == "minecraft" || (m.ModID != "" && identity != m.ModID) || seen[identity] {
			return vcsRestoreError("vcs_manifest_input_invalid", "模组声明身份与清单不匹配或重复："+m.DisplayName, nil)
		}
		seen[identity] = true
		m.ModID = identity
		m.AddedAt = a.now().UnixMilli()
		plan.mods[i] = m
		plan.jars = append(plan.jars, store.JarIndexRecord{SHA1: m.SHA1, SHA256: sha256, FilePath: "jar://" + m.SHA1, SizeBytes: int64(len(body)), ParsedAt: m.AddedAt})
		if selected := plan.existing[m.ID]; selected != "" {
			valid, err := a.repo.VerifyVCSManifestSelection(ctx, m.PackID, m.ID, selected, sha256)
			if err != nil {
				return err
			}
			if !valid {
				return vcsRestoreError("vcs_manifest_input_invalid", "模组文件与原始输入集不一致："+m.DisplayName, nil)
			}
		}
		if plan.existing[m.ID] == "" {
			if m.Source != "local" && !provider.IsDirectDownloadURL(location) {
				return vcsRestoreError("vcs_manifest_input_unavailable", "模组原版本没有可用下载地址："+m.DisplayName, nil)
			}
			plan.selections[m.ID] = verifiedPackSelection(m, ext.Version, sha256, sha512, location, int64(len(body)), m.AddedAt)
		}
	}
	return nil
}

func (a *API) applyVCSManifest(ctx context.Context, plan *vcsManifestPlan, pack store.PackRecord, requestID string) error {
	now := a.now().UnixMilli()
	s := plan.snapshot
	pack.Name, pack.MCVersion, pack.Loader, pack.LoaderVersion = s.Name, s.MCVersion, s.Loader, s.LoaderVersion
	pack.UpdatedAt, pack.LastEditedAt = now, now
	for _, j := range plan.jars {
		if err := a.repo.UpsertJarIndex(ctx, j); err != nil {
			return err
		}
	}
	if plan.restoreFolders {
		if err := a.repo.ReplaceWorkbenchFolders(ctx, pack.ID, plan.folders); err != nil {
			return err
		}
	}
	if err := a.repo.ReplaceVCSManifestMembers(ctx, pack.ID, plan.mods, now); err != nil {
		if errors.Is(err, store.ErrPackHasActiveTasks) {
			return vcsRestoreError("vcs_manifest_busy", "整合包仍有任务在执行，请结束后再恢复依赖", err)
		}
		return err
	}
	for _, m := range plan.mods {
		selection := plan.existing[m.ID]
		if selection != "" {
			fresh, err := a.repo.VCSManifestSelection(ctx, m, selection)
			if err != nil {
				return err
			}
			if fresh != selection {
				return store.ErrConflict
			}
		}
		if s, ok := plan.selections[m.ID]; ok {
			if err := a.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: m.SHA1, SHA256: s.File.SHA256, FilePath: "jar://" + m.SHA1, SizeBytes: s.File.SizeBytes, ParsedAt: now}); err != nil {
				return err
			}
			if err := a.repo.EnsurePackSelection(ctx, s); err != nil {
				return err
			}
			selection = s.SelectionID
		}
		if selection == "" {
			return store.ErrConflict
		}
		if fresh, err := a.repo.VCSManifestSelection(ctx, m, selection); err != nil {
			return err
		} else if fresh != selection {
			return store.ErrConflict
		}
		if err := a.repo.SetVCSManifestSelection(ctx, pack.ID, m.ID, selection, m.Status, now); err != nil {
			return err
		}
	}
	if err := a.repo.UpdatePack(ctx, pack); err != nil {
		return err
	}
	if plan.restoreAssets {
		if err := a.repo.ReplaceVCSAssetReferences(ctx, pack.ID, plan.assets); err != nil {
			return err
		}
	}
	if err := a.repo.EnsureMinecraftPackMod(ctx, pack.ID, now); err != nil {
		return err
	}
	return a.repo.InvalidatePackGeneration(ctx, pack.ID)
}
