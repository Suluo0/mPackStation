# ADR 2026-10-13：业务提交授权（B-14）与任务持久化搬迁计划（B-10）

日期：2026-10-13。状态：B-14 已按 `ADR-2026-10-13-business-commit-boundary.md` 重做并收口（该 ADR 取代本文「决定 1」的实现描述；本文「决定 1」的机制说明因复核判定不合格而不再代表当前实现）；B-10 已依「决定 2 修正」移动任务持久化。Task 保留状态判断与执行策略，Store 执行 SQL。后续跨平台门禁见独立测试。

## 决定 1：业务副作用凭「提交授权」执行，不看 ctx 是否还活着（B-14）

### 问题

handler 只有在持有 lease 时才有资格写入业务副作用。此前唯一的防线是 handler 自己检查
`ctx.Err()`，但这两件事不等价：

- ctx 取消后 handler 可能还在跑（见 B-12 遗留工作），此时它已经不拥有这一轮；
- 「输入在执行中被替换」（暂存文件、快照、制品路径被换）与 ctx 完全无关；
- 取消/暂停之后 ctx 已经死了，handler 拿到的只是 `context canceled`，永远不会知道
  「你失去的是提交权限」——**ctx 取消不能替代提交权限**。

### 方案

`task.Execution` 增加两阶段授权：

```go
auth, err := ex.Authorize(ctx, task.Operation{Kind: …, PackID: …, Key: …}, task.StatusRunning, inputVersion)
// …读取并校验输入…
err = ex.Commit(ctx, auth, inputVersion)   // 提交前重新核对
```

授权把四件事绑在一起：

1. **operation 身份**：kind + pack 作用域 + 操作 key；与任务不符直接拒绝。
2. **owner/epoch**：重新读库，确认 `lease_owner`/`lease_epoch` 仍属于本次调用。
3. **预期状态**：提交时期望的持久状态（通常是 `running`），状态不符拒绝。
4. **输入版本**：`Authorize` 时指纹化实际校验过的输入，`Commit` 时必须一致。

关键点：**授权读取使用独立的有界 context**（`authorityContext`，5s），不用调用期的 ctx。
否则取消之后检查本身就先失败了，handler 仍然得不到「无权提交」这个答案——这正是本决定要消灭的情形。

每次授权通过都会在 `task_events` 留一条审计事件（operation/pack/key/owner/epoch/input_version），
所以「谁、以哪个 epoch、对哪份输入提交过」是可查的，而不是只存在于内存里。

### 生产接入

| 副作用 | 位置 | 输入版本 |
|---|---|---|
| 导入（建包 + 项目目录 + 下载落盘） | `service/import_service.go: handleImportTask` | 预览 ID + 暂存文件大小/修改时间 |
| 构建（导出目录与产物） | `service/publish_task.go: handleBuildTask` | 包 ID + 导出目录 + 三份快照长度 + 文件数 |
| 发布（远端已接受不可撤回） | `service/publish_task.go: handlePublishTask` | 包/版本 + 制品 + provider + 远端项目 |
| 启动器安装（写 MC 目录、拉 loader） | `service/launcher_task.go: HandleLauncherInstallTask` | 版本/制品/制品路径/实例目录 |
| 启动器启动（拉起游戏进程） | `service/launcher_task.go: HandleLauncherLaunchTask` | 版本/实例目录 |

### 测试

- `task/commit_authority_test.go`：授权成功并留审计事件；取消后拒绝；pause→resume 后旧 epoch 拒绝；输入被替换后拒绝；operation 不符/空输入版本拒绝；他人授权不可用。
- `service/build_commit_authority_test.go`：生产 build handler 在自己的这一轮结束后醒来，必须返回 `ErrCommitNotAuthorized` 且**不产出任何导出产物**；用户的 cancel 保留。该测试在去掉 handler 里的授权调用后失败。

## 决定 2（计划）：task 保留状态机，SQL 与事务归 store（B-10）

本轮只做设计与搬迁计划，不做半截迁移——半截迁移会让「谁在写 SQL」比现在更难回答。

### 决定 2 修正：依赖方向维持 task → store，不反向

本文初稿把端口声明放在 `task`、实现放在 `store`，即 `store → task`。这与仓库既有的、且已被基线与规范固定的依赖方向相反：

- `docs/active/architecture/backend-architecture-v7.md` §2.2：`task → store + platform + obs`；
- `docs/active/standards/development-standards.md`：依赖边 `task → store`；
- 同规范第 103 行：**「任务表 SQL 由 store 执行，任务/领域提交在 store 事务中核对执行身份」**。

即：现行规范要求的正是「SQL 归 store、task 不写 SQL」，与 B-10 的目标一致，但**方向是 task 调用 store**，不是 store 实现 task 声明的接口。反向会引入「store 认识 task 的 DTO/状态机」的耦合，并且需要先修改基线与规范——那属于独立架构决策，不能由本候选计划自动放行。

因此 B-10 的落地形态改为：

- `store` 新增 `TaskStore`（如 `store.NewTaskStore(db, reader)`），唯一持有 `tasks` / `task_events` / `task_idem_keys` 的 SQL 与事务；
- `task` 继续 import `store` 并调用它；`store` 不 import `task`，无环；
- 方法按「持久化事实」组织，返回「几行受影响 / 当前行状态」；`ErrLeaseLost` / `ErrNotFound` / `ErrInvalidTransition` 的判读、退避与重试策略、`maxAttempts` 语义仍留在 `task`；
- **fence 必须进 SQL 的 WHERE**（`lease_owner=? AND lease_epoch=? AND lease_expires_at>?` 与状态谓词同列），返回 0 行即失权；不在 Go 里先读后判。

下面的端口清单按 `store` 侧类型实现，其余约定（同事务边界、策略留 task、`LeaseNext`/`Submit` 不可拆分、`FailWithRetry` 的两次调用安全）不变。

### 现状

`internal/task/task.go` 共 48 处 `ExecContext/QueryContext/QueryRowContext/BeginTx`，
直接持有 `*sql.DB`（writer + reader）并执行 `tasks` / `task_events` / `task_idem_keys` 全部 SQL。
这三张表的 migration 在 store，SQL 却在 task：迁移与读写分属两层，是 B-10 的根。

### 目标结构

- **store 新增 `TaskStore`**：唯一持有 task 相关 SQL 与事务；方法以「持久化事实」为单位
  （影响了几行、行处于什么状态），不解释业务含义。
- **store 声明持久化事实端口与DTO**（`store.TaskStore`、任务行/事件/fence事实类型）；task通过映射自己的状态机类型调用该端口，保留：
  状态机与合法转移、lease/epoch 语义与 fencing 判读、重试与退避策略、执行预算与遗留工作监督、
  handler 注册表与提交授权。
- **依赖方向**：task → store；store不import task，不持有task状态机或领域handler。
- **装配**：`composition` 建 `store.NewTaskStore(db, reader)`，以store声明的事实端口注入
  `task.NewQueue`；`task.WithReadDatabase` 迁到 `store.NewTaskStore` 的 reader 参数。
- `NewQueue` 的 `*sql.DB` 形参改为端口，需要同步更新 `cmd/server/main.go` 与 task 包内
  8 个测试文件（新增 `newTaskStoreForTest` 夹具即可机械替换）。

### 端口方法清单（按现有 SQL 归并）

`get` `list` `events` `submit`（含幂等键/活跃合并，事务内）`lease`（含恢复选择）
`begin` `heartbeat` `progress` `finish`（成功终态 + 事件）`failWithRetry`（含退避调度）
`cancel` `cancelOwned` `pause` `resume` `retry` `recover`（过期租约重排/失败）
`setLeaseWindow`（原子窗口）`appendEvent` `loadTask`。

store 侧只返回「几行受影响 / 当前行状态」，由 task 把它判读为
`ErrLeaseLost` / `ErrNotFound` / `ErrInvalidTransition`——**策略留在 task，事实留在 store**。

### 端口签名（实施契约）

`store` 侧实现，`task` 侧调用（依赖方向 task → store，与基线和规范一致；`store` 不 import `task`）。
按「一次事务 = 一次调用」归并，签名只带持久化事实，不带业务策略：

```go
// store 提供（task 调用；下列名字保留自初稿，落地时按 store 侧类型命名）
type Store interface {
    // 读（走 reader 连接）
    GetTask(ctx context.Context, id string) (*Task, error)
    ListTasks(ctx context.Context, limit int) ([]*Task, error)
    ListEvents(ctx context.Context, id string) ([]Event, error)

    // 原子写入：每个方法内部自带事务，并把 fence 写进 WHERE
    Submit(ctx context.Context, in SubmitRow, idem *IdemKeyRow) (SubmitOutcome, error)
    LeaseNext(ctx context.Context, in LeaseRequest) (*Task, bool, error) // 选行 + 占租约同事务
    Begin(ctx context.Context, fence Fence, at int64) (bool, error)
    Heartbeat(ctx context.Context, fence Fence, ttl int64, at int64) (bool, error)
    Progress(ctx context.Context, fence Fence, progress float64, message string, ttl, at int64) (bool, error)
    Finish(ctx context.Context, fence Fence, term TerminalRow) (bool, error) // 含事件
    FinishWithRetry(ctx context.Context, fence Fence, decision RetryDecision, at int64) (bool, error)
    Cancel(ctx context.Context, id string, at int64) (bool, error)
    CancelOwned(ctx context.Context, fence Fence, at int64) (bool, error)
    Pause(ctx context.Context, fence Fence, at int64) (bool, error)
    Resume(ctx context.Context, id string, at int64) (bool, error)
    Retry(ctx context.Context, id string, at int64) (bool, error)
    ExpiredLeases(ctx context.Context, now int64) ([]ExpiredLease, error)
    FinishExpired(ctx context.Context, in ExpiredOutcome, at int64) (bool, error)
    // 完整执行fence与业务写入共用一个短事务；Repository是store事务视图。
    CommitEffect(ctx context.Context, fence Fence, auth CommitRecord, write func(*Repository) error) error
    // 只读辅助：把 attempt/max_attempts 取出来由 task 决策
    Attempt(ctx context.Context, fence Fence, at int64) (AttemptRow, bool, error)
}

type Fence struct{ TaskID, Owner string; Epoch int64 }
```

关键约定：

- **Fence 必须在 SQL 的 WHERE 里**，不在 Go 里判读后再写：`lease_owner=? AND lease_epoch=? AND lease_expires_at>?`
  与状态谓词一起进 WHERE，返回「0 行受影响」即失权；task 把 0 行判读成 `ErrLeaseLost`。
- **策略留在 task**：`retryable` 判定、退避算法（`maxBackoff`）、`maxAttempts` 语义、
  「隔离/拒绝新一次执行」都不进 store。store 只接受已算好的 `RetryDecision{RetryAt int64, Manual bool, Code, Message string}`。
- **`FailWithRetry` 拆成两次调用是安全的**：`Attempt` 只读 attempt/max_attempts，随后的
  `FinishWithRetry` 仍带完整 fence 重新校验。两次之间被 cancel/pause 抢走租约时，
  带 fence 的 UPDATE 影响 0 行 → 拒绝写入，不会把已取消的任务改回 queued。
  代价仅是退避决策可能基于略旧的 attempt——attempt 只由本 runner 推进，且 fence 保证没有第二个 runner。
- **`LeaseNext` 必须同事务**（选最老 queued 行 + 占租约 + 事件），不能拆：拆开会出现两个 worker 选中同一行。
- **`Submit` 必须同事务**（幂等键查找/写入 + 活跃任务合并 + 插任务行 + 事件）。幂等冲突的判读
  （hash/kind/pack 不一致 → `ErrIdempotencyConflict`；键已消费 → `ErrIdempotencyConsumed`）由
  store 返回 `SubmitOutcome` 枚举，task 翻译成公开错误。
- **`CommitEffect`保留本批真实业务事务语义**：取得writer后核对完整fence、预期状态和输入权限，attempted事件、业务回调、applied事件在同一个store事务中；错误整笔回滚。事务视图不暴露`database/sql`给task。不可迁回“先写审计、再单独写业务”；只需审计时可显式传nil回调。

### 装配改动

- `store.NewTaskStore(db, reader)` 取代 `task.NewQueue(*sql.DB, WithReadDatabase(...))`；
  `task.NewQueue(persistence store.TaskPersistence, options ...Option)`（候选名称，接口及DTO均归store）。
- `composition` 构造 store 并注入；`cmd/server/main.go` 同步；task 包内 8 个测试文件的
  `NewQueue(db, ...)` 改为经 `newTaskStoreForTest(db)` 夹具机械替换。
- `task/http_adapter.go` 已经只接受 `*task.Queue`，本轮不再变。

### 验收

- `internal/task/*.go` 不再 import `database/sql`（http_adapter 已经不 import）。
- 迁移前后 17 个包测试全绿；`task` 包全部既有回归（所有权、监督、授权、lease 语义）不减。
- 新增 store 层测试：事务原子性（任务行 + 幂等键 + 事件同生同死）、fencing 的 SQL 语义
  （owner/epoch 不匹配 → 0 行）、空库与旧库升级。
- `scripts/architecture/check-httpapi-boundary.ps1` 与 `git diff --check` 通过。

## 未做的事（不得据此宣称完成）

- 完整跨平台发布门禁及共享服务动态验收。
- 真实进程下 import/build/publish/launcher 的动态验收（需要共享环境重启）。
- 密钥轮换、`secrets.json` 双写策略、Windows 密钥 ACL：见另一个 ADR 的「仍未关闭」。
