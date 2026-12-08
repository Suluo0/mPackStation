# ADR 2026-10-13：业务提交边界（B-14 收口）

2026-10-14修订：独立复核发现共享服务绑定及启动器准入缺口后，由当前主Agent接手修复。源码使用每轮独享的`withFencedCommit`服务视图；schema51新增`launcher_operations`，外部动作前持久准入，启动会话与准入共事务。详细契约与剩余范围见[本轮ADR](ADR-2026-10-14-invocation-authority-and-launcher-admission.md)。旧4项通过不能等同全部B-14关闭，完整恢复及共享环境动态验收仍未完成。

日期：2026-10-13。状态：已实施（源码 + 仓库内正式回归）。取代 `ADR-2026-10-13-commit-authority-and-task-persistence-plan.md` 中「决定 1」的描述性部分；该 ADR 的「决定 2（B-10 计划）」按下文修正后继续有效。

背景：第二批独立复核判定 B-14 不合格，给出 3 组问题、4 个失败回归：

1. `Authorize` 不检查租约是否已过期；
2. `Commit` 的核对与写入分属两次调用，事务只写审计事件，业务写入完全不在这条边界上；
3. 输入版本是长度/路径拼串，不是内容身份。

本轮按这三点重做提交边界，并把复核的四条回归纳入仓库正式测试。

## 决定 1：一次提交 = 一个受 fence 保护的写事务

`Execution.CommitEffect`是携带任务权限的短业务事务入口：

```
BeginTx(q.db)
  读 tasks 行（在事务内）
  assertAuthority: status == expected ∧ owner == 本轮 ∧ epoch == 本轮 ∧ lease_expires_at > now
  追加事件 "business commit authorized" (stage=attempted)
  fn(ctx, tx)            ← 调用方的业务库写入（可选）
  追加事件 "business commit applied"   (stage=applied)
Commit
```

要点：

- **核对发生在写事务内部**。此前「先独立读一次、再开另一个事务写审计」的窗口里落下的 cancel / pause / 失权，两次调用都观察不到；现在事务内的读与写共享同一个快照，写不成立则整笔回滚。
- **租约过期本身就是失权**。`running` 行在「租约过期」到「Recover 重置」之间保持同一 owner/epoch，只查 status/owner 会放行一个队列已经放弃的执行。`assertAuthority` 因此把 `lease_expires_at > now` 作为 fence 的第四项；`Authorize` 与 `Commit` 共用这一个定义。
- **审计区分「获准」与「已应用」**。`attempted` 只表示这次授权通过，`applied` 才表示业务写入已随同一事务落库。此前 `business commit authorized` 会被读成「业务已提交」，这正是复核指出的语义问题。
- **`Commit`（3 参数）保留**，等价于`CommitEffect(..., nil)`，只能说明授权审计；不可把它当作安装/启动可恢复的业务准入。启动器使用下表的真实业务记录。

## 决定 2：外部副作用不进 SQL 事务，改用「持久准入记录」

文件、provider 调用、游戏进程都不能塞进长事务（复核明确要求）。因此每次业务提交的语义是：

| 领域 | fence 事务内的持久准入 | 事务外的不可逆动作 |
|---|---|---|
| import | `packs` + `pack_versions` 行、活动/审计/outbox、`instance_dir` 绑定 | 项目目录与 mods/ 落盘、模组下载 |
| build | `RecordBuildInputs`（构建输入来源）、`RegisterArtifact`（产物登记） | 导出目录写 zip、rename |
| publish | `releases` 行（幂等准入，也是「已发布」的唯一权威记录） | provider 远端请求 |
| launcher install | 外部动作前`launcher_operations`准入；完成后安装记录、目录绑定和完成状态另经fence事务 | 写 Minecraft 目录、拉 loader |
| launcher launch | 同一fence事务内`run_sessions(starting)`与`launcher_operations`准入 | 拉起游戏进程；运行会话观察归独立业务生命周期 |

外部动作失败或结果未知时，准入记录已经在库，任务重试可据此判断「这次发布是否已经发生过」。**未知结果的处理属 B-20**，本 ADR 只保证「准入与授权不可分离」。

## 决定 3：输入版本是内容摘要，不是形状

`buildInputVersion` / `publishInputVersion` / `launcherInputVersion` / `importInputVersion` 全部改为 `digestFields(...)`（长度前缀 + SHA-256）：

- build：包 ID、包版本 ID、导出目录、三份快照字节、buildConfig 字节、每个文件的路径与内容字节。等长不同字节的快照不再共享版本号。
- publish：包/版本身份、provider、制品 ID、远端 project 与 **version ID**。
- launcher：实际执行使用完整解析后的payload摘要，含loader/Java/JVM/内存/用户/目标等参数；制品还带经过文件校验的SHA256/大小。旧`launcherInputVersion`仅保留兼容辅助测试，不再承担生产准入。
- import：预览 ID + 暂存压缩包内容摘要（不再是 size/mtime）。

## 决定 4：决定「能不能提交」的读取不受取消影响

取消之后调用方 ctx 已死，而「我是否还拥有这次提交」恰恰是取消才需要回答的问题。因此：

- `task.authorityContext`：`Authorize` / `Commit` 的核对使用独立有界 context（5s）。
- `service.admissionContext`：publish 的准入读取（`GetPackVersion` / `GetArtifact`）与准入写入使用独立有界 context。
- 外部调用（provider、游戏进程）仍用调用方 ctx，取消照常中断。

否则拒绝会以 `context canceled` 的形式出现，复核要求的「被明确告知已失去提交权限」就退化成传输层错误。

## 实现位置

- `internal/task/task.go`：`Authorize`（含过期门禁）、`assertAuthority`、`Commit`、`CommitEffect`、`fencedBusinessCommit`、`commitDetail`。
- `internal/store/pack_repo.go`：`TxExecutor` 与 `Repository.WithExecutor`——让持有事务的调用方在事务内跑普通 store 写入，SQL 仍留在 store。
- `internal/service/api.go`：`API.commitFn`仅存在于每轮独享视图；`commitRepo` / `withFencedCommit` / `fencedCommit` / `admissionContext`；共享服务不绑定execution。`CreatePack`拆出`createPackRows`复用业务事务。
- `internal/service/publish.go`：`P7Service.commitFn` 与同一组 helper；`PublishPack` 的准入读取与 `CreateRelease` 走 admission ctx + `commitRepo`。
- `internal/service/build.go`：`RecordBuildInputs`、`RegisterArtifact` 走 `commitRepo`。
- `internal/service/import_service.go`：建包 + `SetPackInstanceDir` 在同一个 `CommitEffect` 内。
- `internal/service/launcher_task.go`：`recordLauncherInstall` 走 `commitRepo`。

## 回归

仓库内（随 `go test ./...` 运行）：

- `internal/task/commit_fence_regression_test.go`：过期租约不授权；授权后取消仍在写事务内被拒；业务写入与 fence 同生共死（成功写一次、被拒不留痕、`applied` 事件恰好一次）。
- `internal/service/input_version_identity_test.go`：快照字节、包版本 ID、文件字节、远端 version ID、字段分隔。
- `internal/service/publish_commit_boundary_test.go`：**先授权、再取消、后写准入**，发布准入被拒且 `releases` 无行。

复核方的 overlay（不改磁盘源码）：`docs/active/tests/evidence/batch2-independent-review-2026-10-13/`，修复后 4/4 通过，见 `docs/active/tests/evidence/batch3-2026-10-13/authority-regressions-after.log`。

## 未做的事（不得据此宣称完成）

- B-20：外部副作用结果未知时的判定与恢复策略。
- B-16：导入预览、确认/任务/operation身份及恢复同一对象；安装恢复另归R-08。
- B-10：SQL 归 store 的搬迁本身（见下一节的方向修正）。
- 真实进程下 import/build/publish/launcher 的动态验收（需共享环境动作）。
- `secrets.json` 明文双写、密钥轮换、Windows 密钥 ACL（B-13 剩余治理范围）。
