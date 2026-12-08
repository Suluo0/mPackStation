# ADR 2026-10-13：遗留处理器工作的监督、终态归属与凭据密钥归属

日期：2026-10-13。状态：已实施（源码 + 自动回归），动态验收待授权。
范围：B-12、B-18、B-13（第一批复核阻断），关联 R-05、B-14。

## 背景

第一批修复后独立复核给出 3 组阻断，它们都指向同一类错误：**把「一轮任务结束」当成了「实际工作结束」或「能力已贯通」。**

- B-12：`runHandler` 另起 goroutine，ctx 一到就返回；任务被记失败、running 映射被清，但导入/installer/解析这类实际工作仍在跑。重试会与旧工作重叠。
- B-18：handler 提交 Succeed 会清空 lease，随后一次合法心跳必然返回 `ErrLeaseLost`；runner 先读心跳错误再检查终态，于是 DB 为 succeeded 而 runner 报错。
- B-13：加密适配器只进了 `NewRepositoryWithSecrets`，生产真正使用的 `NewRepositoryWithReader`、`WithTx`、`WithReadTx` 各自新建 `&Repository{db: ...}`，丢掉密钥 → 真实启用 reader 后凭据读写失败关闭。

## 决定 1：任务这一轮结束 ≠ 实际工作结束（B-12/R-05）

取消、暂停、超时结束的是**行的这一轮**：状态被写入、lease 被释放。goroutine 是否退出不受此控制。队列因此必须为遗留工作保留三件事，直到它退出或进入隔离态：

1. **owner**：`supervisedExecution` 记录（task、epoch、kind、worker、起始时间、状态），队列持有直到 goroutine 返回；可观测面为 `Queue.SupervisedExecutions()`。
2. **预算**：`drainGrace`（默认 5s，可用 `WithDrainGrace` 调整）。等待是有界的——无限等待会让一个挂死的 handler 卡住队列，直接丢弃则是无声泄漏。
3. **提交限制**：遗留工作的 epoch 已不再拥有该行，它之后任何 `Succeed/Fail` 都被 fencing 拒绝（`ErrLeaseLost`）。这一点有独立回归证明，不依赖 goroutine 是否守规矩。

状态机：`draining`（预算内等待）→ 超预算 → `quarantined`（仍被监督，但新尝试立即拒绝，不再耗一个预算）→ 退出 → 释放记录并留日志。

### 契约变更（明确的 ADR 级变更）

**重试准入：上一轮工作的实际 goroutine 仍在运行时，拒绝启动同一任务的新一次执行**（`ErrOrphanWorkActive`，错误码 `task_orphan_work_active`，可重试）。

理由：导入、安装、解析都触碰同一批文件与目录；两个执行重叠造成的破坏远大于一次被拒绝的尝试。替代方案（无限等待 / 直接丢弃 goroutine / 只靠 DB 行失权）都被否决：无限等待可被挂死 handler 卡死；丢弃等于假装工作已停；行失权不能证明文件与子进程已停。

等价或更强的测试证明（均在修复前失败、修复后通过）：

- `TestTimedOutHandlerWorkCannotOverlapRetry`：重试不得进入业务 handler，且拒绝有显式错误码。
- `TestAbandonedHandlerCannotCommitAfterItsTurn`：遗留 handler 事后提交被拒，行不变。
- `TestSupervisedWorkHasOwnerUntilItExits` / `TestDrainWaitsAndReportsLeftoverWork`：owner 记录在退出前存在、退出后消失；退出 drain 会报告残留。
- `TestQuarantinedWorkRefusesWithoutAnotherGraceWait`：隔离后不再重复消耗等待预算。
- `TestCooperativeUnwindDoesNotBlockNextAttempt`：反向护栏——配合取消、在预算内退出的 handler 不会永久挡住下一次尝试。

进程退出：`cmd/server/main.go` 在 `ListenAndServe` 返回后调用 `queue.Drain`，仍在跑的工作会被记录而不是无声丢弃。

## 决定 2：已提交的终态优先于续租错误（B-18）

一次调用只有一个终态 owner。runner 在 join 心跳后**先**看本执行是否已提交终态：已提交则心跳的 `ErrLeaseLost` 是「提交清空了 lease」的必然结果，只记 debug 不报错；未提交时的 `ErrLeaseLost` 仍然上报。

不是「吞掉所有 ErrLeaseLost」：`TestGenuineLeaseLossStillSurfaces` 用假时钟让 lease 在 handler 未提交任何东西的情况下过期，runner 必须返回 `ErrLeaseLost`。

## 决定 3：密钥由 composition 独占，store 不自行造钥匙（B-13）

- `composition.installSecretBox()` 在装配服务前加载/创建平台密钥，并通过 `store.SetDefaultSecretBox` 安装为进程默认。
- store 只有**一个**构造点 `newRepository`，writer、只读 reader、`WithTx`、`WithReadTx`、嵌套事务全部经它并继承同一个 box（`withExecutor`）。任何一个视图都不可能再「自己造一把钥匙」。
- 装配失败（无用户配置目录等）保留为 `secretsErr`：凭据写入失败关闭，不降级为明文。
- 兼容：v1 明文行仍可读，下次写入升级为 v2（AES-256-GCM）。

## 仍未关闭（不得据此宣称凭据治理完成）

- `secrets.json` 明文双写仍在（跨重启权威的既有设计），本轮不改动。
- Windows 上密钥文件的 owner-only ACL 需要显式 ACL 变更，`os.FileMode` 无法表达；platform 测试明确跳过并记为平台限制。
- 密钥轮换（多版本并存、旧版本下线）尚未实现，`key_version` 目前只有 1/2 两个语义。
- 真实进程启动后的端到端读取需重启共享服务，属于待验收项。

## 影响面

- `apps/server/internal/task/task.go`：`handlerRun`、`supervise`、`awaitPriorWork`、`Drain`、`SupervisedExecutions`、`WithDrainGrace`、`defaultDrainGrace`。
- `apps/server/internal/store/pack_repo.go`、`read_pool.go`：唯一构造点、box 传播、`SetDefaultSecretBox`/`InstalledSecretBox`/`ResetDefaultSecretBox`。
- `apps/server/internal/application/composition/secrets.go`（新）、`composition.go`、`providers.go`：安装密钥。
- `apps/server/cmd/server/main.go`：退出 drain。
