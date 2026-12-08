# ADR-2026-10-13：执行所有权、终态归属与凭据信封

日期：2026-10-13。状态：已实施（第一批）。影响面：`apps/server/internal/task`、`internal/service`、`internal/application/composition`、`internal/store`、`internal/platform`。

## 背景

[架构缺陷台账](../issues/architecture-defects-2026-10-13.md)登记的所有者分叉问题不是文件摆放问题，而是「谁有权对一次执行和一份业务写入做出终态决定」没有唯一答案：

- B-01：HTTP 任务控制经 `service.NewTaskAPI(db)` 自行 `task.NewQueue`，与 worker 队列不是同一实例，取消/暂停无法到达正在执行的 handler。
- B-18：handler 可以自行 `ex.Succeed()`，runner 随后再写一次终态，被 fencing 拒绝后以 `ErrLeaseLost` 返回 —— 数据库状态正确而 worker 报错。取消路径使用无 epoch 的 `Cancel`，旧 handler 的迟到取消可以取消已恢复的新执行。
- B-12：handler 只在租约到期恢复时才被判定超时；正常续租的挂起 handler 没有执行 deadline，panic 也没有隔离。
- B-17：幂等键只比较 payload 哈希，同一键换 kind 或换包仍会返回别的业务任务。
- B-13：Provider 凭据以原文写入 `secrets.ciphertext`，`key_version` 恒为 1。

## 决定

### 1. 队列由 composition 唯一持有（B-01）

`task.NewHTTPAdapter` 不再接受 `*sql.DB`，只能接受已由 `application/composition` 装配的 `*task.Queue`。传输层因此**在类型上不可能**再造第二个队列。用户控制（pause/resume/cancel/retry）与 worker 执行共享 `running` 映射，暂停能立刻取消正在运行的 handler 上下文。

### 2. 一次执行只有一个终态所有者（B-18）

`Execution` 记录本次调用是否已提交终态。`Execution.Succeed/Fail` 成功提交后即成为所有者，runner 不再补写。取消改为 `cancelOwned`（带 owner+epoch 的 UPDATE）：只取消本次调用仍然拥有的行，暂停后恢复、被他人接管或用户已裁决的行一律不动。`running` 映射按 epoch 记账，`stopRunningEpoch` 只停止同代执行。

### 3. 执行 deadline 与 panic 隔离（B-12）

每次 handler 调用在 `executionTimeout` 内运行（默认等于恢复用的 task deadline，可用 `WithExecutionTimeout` 覆盖）。只有 `context.DeadlineExceeded` 算超时；暂停/取消继承下来的是 `context.Canceled`，必须走保留持久状态的取消路径。panic 在 runner 内被 recover，落成不可重试的 `task_panic` 失败。

### 4. 幂等身份含业务操作（B-17）

幂等键的业务身份 = 键 + endpoint + kind + 包作用域 + 规范 payload。命中既有键时先比 `kind` 列，再载入原任务比 kind 与 pack。冲突返回 `ErrIdempotencyConflict`，不缩减原有「同 payload 可重放」的保证。不新增迁移：作用域判定复用已有行，避免因 schema 变更推迟修复。

### 5. 凭据信封（B-13）

`platform` 成为密钥保护的唯一所有者：机器本地 32 字节密钥文件（用户配置目录 `mPackStation/secretbox.key`，tmp+rename 落盘、0600），AES-256-GCM 封装，`key_version = 2`。`store.Repository` 在写入前封装、读取时解封；`key_version = 1` 的历史行按原文返回，下次写入升级。无法取得密钥时 `PutSecret` **失败关闭**，不降级为明文。

## 替代方案与取舍

- **给 HTTPAdapter 保留 db 构造但传入同一队列**：无法在类型上阻止再次分叉，否决。
- **用 `Cancel` 的调用方判断代替 fenced 取消**：调用方拿不到权威 epoch，且竞态窗口内状态可能已变，否决。
- **把执行 deadline 租约语义改为 SQL 层定时扫描**：仍然不能停止 goroutine，且扫描本身是轮询，否决。
- **给幂等表加 `pack_id` 列（新迁移）**：能更直接表达作用域，但需要 0051 迁移并重启共享服务才能动态验收；当前改法零迁移即可获得同等覆盖，迁移留待需要更强查询能力时再评估。
- **凭据信封放进 `config`**：`config` 只管文件与路径，密钥保护按规范属于 `platform`，否决。

## 影响

- `service.NewTaskAPI` 签名从 `(*sql.DB, ...*sql.DB)` 变为 `(*task.Queue)`；调用方（composition 与 httpapi 测试夹具）已同步。
- `store.NewRepository` 行为不变；新增 `NewRepositoryWithSecrets` 供测试使用临时密钥。
- 新增稳定错误码：`task_panic`、`task_execution_timeout`（均不可重试）。
- `task.Queue` 新增 `WithExecutionTimeout` 选项。

## 未决

- `config.SecretsPath()` 那份跨重启 `secrets.json` 仍是明文，本次未改；它是 B-13 的剩余暴露面，留待下一批与「密钥轮换」一并处理。
- B-10（task 包直接执行 SQL）尚未改：需要与 store 的持久化端口一并设计，避免为了提前变绿而做半截迁移。
