package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"mpackstation/internal/task"
)

// BuildTaskPayload is the canonical durable representation for asynchronous
// builds. File bytes are base64 encoded so payloads are self-contained JSON.
type BuildTaskPayload struct {
	PackID          string          `json:"packId"`
	PackVersionID   string          `json:"packVersionId"`
	ExportDirName   string          `json:"exportDirName"`
	Files           []BuildTaskFile `json:"files"`
	LockSnapshot    json.RawMessage `json:"lockSnapshot"`
	ContentSnapshot json.RawMessage `json:"contentSnapshot"`
	QuestSnapshot   json.RawMessage `json:"questSnapshot"`
	BuildConfig     json.RawMessage `json:"buildConfig"`
	Checks          []DeliveryCheck `json:"checks"`
}

type BuildTaskFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type PublishTaskPayload struct {
	PackID        string `json:"packId"`
	PackVersionID string `json:"packVersionId"`
	Provider      string `json:"provider"`
	ArtifactID    string `json:"artifactId"`
	ProjectID     string `json:"projectId"`
	VersionID     string `json:"versionId"`
}

// SetTaskQueue injects the process queue used for asynchronous submissions.
func (s *P7Service) SetTaskQueue(q *task.Queue) {
	if s != nil {
		s.queue = q
	}
}

// RegisterTaskHandlers installs build and publish domain handlers on a queue
// registry. The task package remains unaware of domain semantics.
func (s *P7Service) RegisterTaskHandlers(reg *task.Registry) error {
	if s == nil || reg == nil {
		return errors.New("task registry is nil")
	}
	if err := reg.Register(task.KindBuild, task.HandlerFunc(s.handleBuildTask)); err != nil {
		return err
	}
	return reg.Register(task.KindPublish, task.HandlerFunc(s.handlePublishTask))
}

// RegisterTaskHandlersOnQueue is a composition-root convenience wrapper.
func (s *P7Service) RegisterTaskHandlersOnQueue(q *task.Queue) error {
	if q == nil {
		return errors.New("task queue is nil")
	}
	if err := q.RegisterHandler(task.KindBuild, task.HandlerFunc(s.handleBuildTask)); err != nil {
		return err
	}
	return q.RegisterHandler(task.KindPublish, task.HandlerFunc(s.handlePublishTask))
}

// SubmitBuildTask persists a canonical asynchronous build request.
func (s *P7Service) SubmitBuildTask(ctx context.Context, in BuildInput, idem string) (*task.Task, bool, error) {
	if s == nil || s.queue == nil {
		return nil, false, ErrUnavailable
	}
	p := BuildTaskPayload{PackID: in.PackID, PackVersionID: in.PackVersionID, ExportDirName: in.ExportDirName, LockSnapshot: in.LockSnapshot, ContentSnapshot: in.ContentSnapshot, QuestSnapshot: in.QuestSnapshot, BuildConfig: in.BuildConfig, Checks: in.Checks}
	p.Files = make([]BuildTaskFile, 0, len(in.Files))
	for _, f := range in.Files {
		p.Files = append(p.Files, BuildTaskFile{Path: f.Path, Content: base64.StdEncoding.EncodeToString(f.Content)})
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, false, err
	}
	return s.queue.Submit(ctx, task.SubmitRequest{PackID: strPtr(in.PackID), Kind: task.KindBuild, Title: "Build pack", Payload: b, IdempotencyKey: idem})
}

// SubmitPublishTask persists a canonical asynchronous publication request.
func (s *P7Service) SubmitPublishTask(ctx context.Context, in PublishInput) (*task.Task, bool, error) {
	if s == nil || s.queue == nil {
		return nil, false, ErrUnavailable
	}
	// Contract: unknown pack is a 404 pack_not_found, not an opaque task failure.
	if _, err := s.repo.GetPack(ctx, in.PackID); err != nil {
		if IsNotFound(err) {
			return nil, false, NotFoundError("pack_not_found", "pack not found")
		}
		return nil, false, err
	}
	p := PublishTaskPayload{PackID: in.PackID, PackVersionID: in.PackVersionID, Provider: in.Provider, ArtifactID: in.ArtifactID, ProjectID: in.ProjectID, VersionID: in.VersionID}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, false, err
	}
	return s.queue.Submit(ctx, task.SubmitRequest{PackID: strPtr(in.PackID), Kind: task.KindPublish, Title: "Publish pack", Payload: b, IdempotencyKey: in.IdempotencyKey, MaxAttempts: 1})
}

func (s *P7Service) handleBuildTask(ctx context.Context, ex *task.Execution) error {
	var p BuildTaskPayload
	if err := json.Unmarshal(ex.Task.Payload, &p); err != nil {
		return &task.TaskError{Code: "invalid_payload", Message: "invalid build task payload"}
	}
	if p.PackID == "" {
		p.PackID = valueOrEmpty(ex.Task.PackID)
	}
	in := BuildInput{PackID: p.PackID, PackVersionID: p.PackVersionID, ExportDirName: p.ExportDirName, LockSnapshot: p.LockSnapshot, ContentSnapshot: p.ContentSnapshot, QuestSnapshot: p.QuestSnapshot, BuildConfig: p.BuildConfig, Checks: p.Checks, TaskID: ex.Task.ID}
	in.Files = make([]BuildFile, 0, len(p.Files))
	for _, f := range p.Files {
		b, err := base64.StdEncoding.DecodeString(f.Content)
		if err != nil {
			return &task.TaskError{Code: "invalid_payload", Message: "invalid build file encoding"}
		}
		in.Files = append(in.Files, BuildFile{Path: f.Path, Content: b})
	}
	// 构建会写导出目录与产物：提交授权先证明这一轮执行仍拥有该操作，并把输入
	// 版本（包与版本身份 + 快照与文件字节）绑定进来（B-14）。真正的 fenced 事务
	// 包在 BuildPack 的两次落库写入上（构建输入登记、产物登记），外部磁盘写入
	// 留在事务之外。
	version := buildInputVersion(&p)
	auth, cerr := ex.Authorize(ctx, task.Operation{
		Kind: task.KindBuild, PackID: ex.Task.PackID, Key: p.PackVersionID,
	}, task.StatusRunning, version)
	if cerr != nil {
		return cerr
	}
	if err := ex.Progress(ctx, 5, "building"); err != nil {
		return err
	}
	api := (&API{repo: s.repo, now: s.now}).withFencedCommit(ex, auth, version)
	result, err := api.BuildPack(ctx, in)
	if err != nil {
		return err
	}
	_ = result
	return nil
}

func (s *P7Service) handlePublishTask(ctx context.Context, ex *task.Execution) error {
	var p PublishTaskPayload
	if err := json.Unmarshal(ex.Task.Payload, &p); err != nil {
		return &task.TaskError{Code: "invalid_payload", Message: "invalid publish task payload"}
	}
	if p.PackID == "" {
		p.PackID = valueOrEmpty(ex.Task.PackID)
	}
	// 发布是「远端已接受就无法撤回」的副作用：授权 + 输入版本（包版本/制品/远端
	// 项目/远端版本 ID）核对通过才提交，取消或旧 epoch 不得发布（B-14）。
	// 发布的持久化准入是 release 行：它在同一个 fenced 事务里写入，成为
	// 「这次发布已经开始了」的唯一权威记录；远端调用发生在事务之后。
	version := publishInputVersion(&p)
	auth, cerr := ex.Authorize(ctx, task.Operation{
		Kind: task.KindPublish, PackID: ex.Task.PackID, Key: p.PackVersionID,
	}, task.StatusRunning, version)
	if cerr != nil {
		return cerr
	}
	invocation := s.withFencedCommit(ex, auth, version)
	_, err := invocation.PublishPack(ctx, PublishInput{PackID: p.PackID, PackVersionID: p.PackVersionID, Provider: p.Provider, ArtifactID: p.ArtifactID, IdempotencyKey: ex.Task.IdempotencyKey, ProjectID: p.ProjectID, VersionID: p.VersionID})
	if err != nil {
		if errors.Is(err, ErrPublishFailed) {
			return &task.TaskError{Code: "publish_failed", Message: "provider publication failed", Retryable: false}
		}
		return err
	}
	return nil
}

func strPtr(v string) *string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return &v
}
func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// buildInputVersion 指纹化构建输入：包与包版本身份、导出目录、三份快照、构建配置
// 以及每个待写入文件的**字节**。长度是形状不是身份——等长的 `{"v":1}` 与 `{"v":2}`
// 会塌成同一个版本号，于是「执行中被换掉的输入」照样能以旧授权提交（B-14）。
func buildInputVersion(p *BuildTaskPayload) string {
	parts := [][]byte{
		[]byte(p.PackID), []byte(p.PackVersionID), []byte(p.ExportDirName),
		p.LockSnapshot, p.ContentSnapshot, p.QuestSnapshot, p.BuildConfig,
	}
	for _, f := range p.Files {
		parts = append(parts, []byte(f.Path), []byte(f.Content))
	}
	return digestFields(parts...)
}

// publishInputVersion 指纹化发布输入：包/版本身份、制品、远端项目与**版本 ID**。
// 发布是「远端已接受就无法撤回」的副作用，少任何一段身份都可能让一次发布顶替
// 另一次发布的目标（B-14）。
func publishInputVersion(p *PublishTaskPayload) string {
	return digestFields(
		[]byte(p.PackID), []byte(p.PackVersionID), []byte(p.Provider),
		[]byte(p.ArtifactID), []byte(p.ProjectID), []byte(p.VersionID),
	)
}

// digestFields length-prefixes each part before hashing, so no two different
// field groupings can produce the same digest by concatenation.
func digestFields(parts ...[]byte) string {
	h := sha256.New()
	var size [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		h.Write(size[:])
		h.Write(part)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}
