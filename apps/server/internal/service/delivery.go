package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"mpackstation/internal/store"
)

type preparedDelivery struct {
	input                    BuildInput
	version                  store.PackVersionRecord
	authority                json.RawMessage
	runID, fingerprint, kind string
	files                    []normalizedBuildFile
	inputs                   []store.PackVersionInputRecord
	checks                   []store.DeliveryCheckRecord
	assemblyErr              error
}

func (a *API) prepareDelivery(ctx context.Context, in BuildInput) (preparedDelivery, error) {
	out := preparedDelivery{input: in, kind: "zip"}
	version, err := a.repo.GetPackVersion(ctx, in.PackID, in.PackVersionID)
	if IsNotFound(err) {
		return out, NotFoundError("pack_version_not_found", "pack version not found")
	}
	if err != nil {
		return out, err
	}
	out.version = version
	out.authority, err = a.repo.DeliveryAuthority(ctx, in.PackID, in.PackVersionID)
	if err != nil {
		return out, err
	}
	fromPack := len(in.Files) == 0
	if version.LockID.Valid {
		lock, err := a.repo.GetLock(ctx, in.PackID, version.LockID.String)
		if err != nil {
			return out, err
		}
		if fromPack && len(in.LockSnapshot) == 0 {
			in.LockSnapshot = json.RawMessage(lock.SnapshotJSON)
		}
		provided, err := normalizeSnapshot(in.LockSnapshot)
		if err != nil {
			return out, err
		}
		canonical, err := normalizeSnapshot(json.RawMessage(lock.SnapshotJSON))
		if err != nil {
			return out, err
		}
		providedHash := hashJSON(provided)
		if providedHash != hashJSON(canonical) && providedHash != lock.SnapshotSHA256 {
			return out, &DomainError{Status: 422, Code: "build_lock_mismatch",
				Message: "构建输入与此版本绑定的依赖锁不一致",
				Details: map[string]any{"lockId": version.LockID.String, "providedHash": providedHash}}
		}
		if fromPack {
			out.assemblyErr = a.verifyBuildLockMembers(ctx, in.PackID, lock)
		}
	}
	mode := "files"
	if fromPack {
		out.kind = "mrpack"
		mode = "pack"
		pack, err := a.repo.GetPack(ctx, in.PackID)
		if err != nil {
			return out, err
		}
		if out.assemblyErr == nil {
			in.Files, out.assemblyErr = a.assembleFromPackAuthority(ctx, pack, version)
		}
		if out.assemblyErr == nil {
			in.Files, out.assemblyErr = a.preserveImportOverrideGroups(ctx, pack.ID, in.Files)
		}
		var domain *DomainError
		if out.assemblyErr != nil && !errors.As(out.assemblyErr, &domain) {
			return out, out.assemblyErr
		}
	}
	out.input = in
	out.runID = mode + ":" + hashJSON(out.authority)
	out.files, out.fingerprint, out.inputs, out.checks, err = buildManifest(in, out.authority, out.kind, out.assemblyErr, out.runID, a.nowMillis())
	if err != nil {
		return out, err
	}
	if version.Channel == "draft" && fromPack {
		// The one-key import flow intentionally reuses its draft version, with
		// each tested input set recorded under a different fingerprint.
		for i := range out.inputs {
			out.inputs[i].SourceID += ":" + out.fingerprint
		}
	}
	out.checks, err = a.deliveryFindings(ctx, out, out.checks, a.nowMillis())
	return out, err
}

// The current pack may have changed after the version was locked. The regular
// builder ships current selected files, so stop if that set no longer matches.
func (a *API) verifyBuildLockMembers(ctx context.Context, packID string, lock store.LockRecord) error {
	var snapshot struct {
		Schema int    `json:"schemaVersion"`
		PackID string `json:"packId"`
		Mods   []Mod  `json:"mods"`
	}
	if err := json.Unmarshal([]byte(lock.SnapshotJSON), &snapshot); err != nil {
		return err
	}
	if snapshot.Schema < 2 {
		// Historic locks only identify the saved snapshot, without the current
		// selection IDs needed to compare membership.
		return nil
	}
	members, err := a.repo.ListPackMembers(ctx, packID)
	if err != nil {
		return err
	}
	pinned := make(map[string]Mod)
	for _, mod := range snapshot.Mods {
		if mod.Status != "disabled" && mod.Status != "removed" {
			pinned[mod.ID] = mod
		}
	}
	matches := snapshot.PackID == packID
	for _, member := range members {
		if member.Status == "disabled" || member.Status == "removed" {
			continue
		}
		mod, exists := pinned[member.ID]
		delete(pinned, member.ID)
		if !exists || mod.CurrentSelectionID != member.CurrentSelectionID || mod.Source != member.Source ||
			valueOrEmpty(mod.ProjectID) != member.ProjectID || valueOrEmpty(mod.VersionID) != member.VersionID ||
			valueOrEmpty(mod.SHA1) != member.SHA1 || mod.FileName != member.FileName || mod.Required != member.Required {
			matches = false
		}
	}
	if !matches || len(pinned) != 0 {
		return &DomainError{Status: 422, Code: "build_lock_mismatch",
			Message: "当前模组清单与版本绑定的依赖锁不一致", Details: map[string]any{"lockId": lock.ID}}
	}
	return nil
}

// Recheck on all three write paths. A delivery run can block this exact
// input after the first check, including while the archive is being written.
// Only a fresh delivery run may clear an existing block.
func (d preparedDelivery) verifyBuildCommit(ctx context.Context, repo *store.Repository) error {
	if err := d.verifyAuthority(ctx, repo); err != nil {
		return err
	}
	blocked, err := repo.HasBlockedDeliveryCheck(ctx, d.input.PackID, d.input.PackVersionID, d.fingerprint)
	if err != nil {
		return err
	}
	if blocked {
		return ErrDeliveryBlocked
	}
	return nil
}

func (d preparedDelivery) verifyAuthority(ctx context.Context, repo *store.Repository) error {
	current, err := repo.DeliveryAuthority(ctx, d.input.PackID, d.input.PackVersionID)
	if err != nil {
		return err
	}
	if string(current) != string(d.authority) {
		return &DomainError{Status: 409, Code: "build_inputs_changed", Message: "整合包内容已变更，请重新检查并构建"}
	}
	return nil
}

func (a *API) deliveryFindings(ctx context.Context, d preparedDelivery, checks []store.DeliveryCheckRecord, now int64) ([]store.DeliveryCheckRecord, error) {
	var state struct {
		Conflicts [][]string `json:"conflicts"`
		Content   []struct {
			Kind, Name, State string
			Payload           json.RawMessage
		} `json:"content"`
		Quest *struct {
			ID, State string
		} `json:"quest"`
		Dependencies []json.RawMessage `json:"dependencies"`
	}
	if err := json.Unmarshal(d.authority, &state); err != nil {
		return nil, err
	}
	conflictStatus, dependencyStatus := "passed", "passed"
	for _, conflict := range state.Conflicts {
		status := "warning"
		if conflict[2] == "error" {
			status = "blocked"
		}
		conflictStatus = strongerDeliveryStatus(conflictStatus, status)
		if conflict[0] == "dependency" {
			dependencyStatus = strongerDeliveryStatus(dependencyStatus, status)
		}
	}
	missingStatus := "passed"
	missingMessage := fmt.Sprintf("已核对 %d 个打包文件", len(d.files))
	if d.assemblyErr != nil {
		missingStatus = "blocked"
		missingMessage = d.assemblyErr.Error()
		if de, ok := d.assemblyErr.(*DomainError); ok {
			missingMessage = de.Message
			if de.Code == "build_lock_mismatch" {
				dependencyStatus = "blocked"
			}
		}
	}
	contentStatus := "passed"
	contentMessage := fmt.Sprintf("已校验 %d 项应用中的内容", len(state.Content))
	for _, doc := range state.Content {
		issues := validateContentSemantics(doc.Kind, doc.Payload)
		if doc.State != "applied" || isBlocking(issues) {
			contentStatus = "blocked"
			contentMessage = "应用中的内容校验失败：" + doc.Name
			break
		}
	}
	questStatus, questMessage := "passed", "当前版本没有已应用的任务书"
	if state.Quest != nil {
		issues, err := a.appliedQuestDeliveryIssues(ctx, d.input.PackID, state.Quest.ID, state.Quest.State)
		if err != nil {
			return nil, err
		}
		questMessage = "已校验应用中的任务书"
		if isBlocking(issues) {
			questStatus, questMessage = "blocked", "应用中的任务书校验失败："+issues[0].Message
		} else if len(issues) > 0 {
			questStatus, questMessage = "warning", "应用中的任务书有待检查项："+issues[0].Message
		}
	}
	findings := []DeliveryCheck{
		{Kind: "conflict", Status: conflictStatus, Detail: fmt.Sprintf("待处理冲突 %d 条", len(state.Conflicts))},
		{Kind: "content", Status: contentStatus, Detail: contentMessage},
		{Kind: "dependency", Status: dependencyStatus, Detail: fmt.Sprintf("已核对 %d 条依赖关系", len(state.Dependencies))},
		{Kind: "missing_file", Status: missingStatus, Detail: missingMessage},
		{Kind: "quest", Status: questStatus, Detail: questMessage},
		{Kind: "version", Status: "passed", Detail: "构建目标 " + d.version.Version},
	}
	byKind := make(map[string]store.DeliveryCheckRecord, len(checks))
	for _, check := range checks {
		byKind[check.Kind] = check
	}
	result := make([]store.DeliveryCheckRecord, 0, len(findings))
	for _, finding := range findings {
		if check, ok := byKind[finding.Kind]; ok && finding.Status != check.Status && strongerDeliveryStatus(finding.Status, check.Status) == check.Status {
			result = append(result, check)
			continue
		}
		detail, _ := json.Marshal(map[string]string{"message": finding.Detail})
		result = append(result, store.DeliveryCheckRecord{
			ID: newID("delivery"), PackID: d.input.PackID, PackVersionID: d.input.PackVersionID, Kind: finding.Kind,
			Status: finding.Status, Detail: string(detail), InputFingerprint: d.fingerprint, RunID: d.runID, CheckedAt: now,
		})
	}
	return result, nil
}

func (a *API) appliedQuestDeliveryIssues(ctx context.Context, packID, revisionID, state string) ([]ValidationIssue, error) {
	if state != "applied" {
		return []ValidationIssue{{Code: "quest_revision_invalid", Severity: "error", Message: "应用修订不存在或状态无效"}}, nil
	}
	book, rev, chapters, nodes, edges, err := a.repo.GetQuestRevisionByID(ctx, packID, revisionID)
	if IsNotFound(err) {
		return []ValidationIssue{{Code: "quest_revision_invalid", Severity: "error", Message: "应用修订不存在"}}, nil
	}
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		for _, serialized := range []string{node.Prerequisites, node.Rewards, node.ModRefs} {
			var list []json.RawMessage
			if json.Unmarshal([]byte(serialized), &list) != nil || list == nil {
				return []ValidationIssue{{Code: "quest_revision_invalid", Severity: "error", Message: "任务书节点字段不是列表"}}, nil
			}
		}
	}
	draft := questDTO(book, rev, chapters, nodes, edges).Revision.Draft
	return a.validateQuest(ctx, packID, draft)
}

func strongerDeliveryStatus(first, second string) string {
	if first == "blocked" || second == "blocked" {
		return "blocked"
	}
	if first == "warning" || second == "warning" {
		return "warning"
	}
	return "passed"
}

func (a *API) currentDeliveryFingerprint(ctx context.Context, packID, versionID string, rows []store.DeliveryCheckRecord) (string, string, error) {
	for _, row := range rows {
		if strings.HasPrefix(row.RunID, "pack:") {
			inputs, err := a.prepareDelivery(ctx, BuildInput{PackID: packID, PackVersionID: versionID})
			return inputs.runID, inputs.fingerprint, err
		}
	}
	state, err := a.repo.DeliveryAuthority(ctx, packID, versionID)
	return "files:" + hashJSON(state), "", err
}
