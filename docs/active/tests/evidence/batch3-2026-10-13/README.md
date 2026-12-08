# 第三批证据（2026-10-13）：B-14 提交边界收口

范围：收口 `docs/active/tests/batch2-independent-review-2026-10-13.md` 判定的 B-14 不合格项（3 组问题、4 个失败回归）。
共享环境动作：无（未重启、未迁移、未开新实例/端口/数据目录、未启动游戏）。

设计与决策：`docs/active/decisions/ADR-2026-10-13-business-commit-boundary.md`。

## 1. 复核回归（阻塞项，修复前失败 / 修复后通过）

命令（cwd `apps/server`）：

```
go test -count=1 -timeout 60s \
  -overlay D:/workIn/mPackStation/docs/active/tests/evidence/batch2-independent-review-2026-10-13/authority-overlay.json \
  -run '^TestIndependent' -v ./internal/task ./internal/service
```

| 测试 | 修复前 | 修复后 |
|---|---|---|
| TestIndependentCommitRejectsExpiredLease | FAIL（过期租约仍获准并写 commit 事件） | PASS |
| TestIndependentCommitRechecksFenceInsideWriteTransaction | FAIL（授权读取后被取消仍返回 nil） | PASS |
| TestIndependentBuildVersionBindsSnapshotBytes | FAIL（等长 JSON 同版本号） | PASS |
| TestIndependentBuildVersionBindsPackVersion | FAIL（不同 PackVersionID 同版本号） | PASS |

日志：`authority-regressions-after.log`（本目录）；修复前见 `../batch2-independent-review-2026-10-13/authority-regressions.log`。

前一批 5 项复核回归仍为通过（`prior-five-regressions.log`，5/5 PASS）。

## 2. 根因与修复

| 复核问题 | 根因 | 修复 |
|---|---|---|
| 过期租约仍可获准 | `Authorize` 只看 status/owner/epoch；过期到 Recover 之间字段不变 | `assertAuthority` 把 `lease_expires_at > now` 作为 fence 第四项，`Authorize`/`Commit` 共用 |
| 核对与写入分离、Commit 不提交业务 | `Commit` 先独立读一次，再开另一个事务只写审计 | `fencedBusinessCommit`：事务内读行 + `assertAuthority` + 审计（`attempted`）+ 业务写入 + 审计（`applied`）+ commit，一笔成败 |
| 输入版本是形状不是内容 | `len()` 与字符串拼接 | `digestFields`（长度前缀 + SHA-256）绑定字节与完整身份 |
| 取消后只剩 `context canceled` | 准入读取用调用方 ctx | `task.authorityContext`、`service.admissionContext`：决策读取用独立有界 ctx；外部调用仍用调用方 ctx |

## 3. 生产接入（fence 事务内 / 事务外）

所有库写入经 `service.runCommit` 路由：同步调用方走 `repo.WithTx`（行为不变），任务 handler 用 `bindFencedCommit` 绑到该轮执行的 `CommitEffect`。

| 领域 | fence 事务内 | 事务外 |
|---|---|---|
| import | `packs`+`pack_versions`、活动/审计/outbox、`instance_dir` | 项目目录、mods/ 落盘、模组下载 |
| build | `RecordBuildInputs`、`RegisterArtifact` | 写 zip、rename |
| publish | `releases` 准入行 | provider 远端请求 |
| launcher install | `launcher_installs` | 写 MC 目录、拉 loader |
| launcher launch | 无库写入（`Commit` 即准入） | 拉起游戏进程 |

新增 `store.Repository.WithExecutor`（+ `store.TxExecutor`），让持有事务的调用方在事务内跑普通 store 写入，SQL 仍留在 store。

## 4. 仓库内新增正式回归

| 文件 | 覆盖 |
|---|---|
| `internal/task/commit_fence_regression_test.go` | 过期租约不授权；授权后取消仍在写事务内被拒；业务写入与 fence 同生共死（成功写一次、被拒不留痕、`applied` 恰好一次） |
| `internal/service/input_version_identity_test.go` | 快照字节、包版本 ID、文件字节、远端 version ID、字段分隔 |
| `internal/service/publish_commit_boundary_test.go` | **先授权 → 再取消 → 后写准入**：发布准入被拒且 `releases` 无行，用户的取消保留 |

## 5. 门禁

| 检查 | 结果 | 日志 |
|---|---|---|
| `go test -count=1 ./...`（apps/server） | exit 0，16 包 ok（`cmd/server` 无测试文件） | go-test-full.txt |
| `go vet ./...` | exit 0，无输出 | go-vet.txt |
| `gofmt -l .` | 2 个本批之前就存在的文件（`import_manifest_test.go`、`catalog_generation_legacy_adapter.go`） | gofmt.txt |
| `modules/resourcefs`：`go test ./...` + `go vet ./...` | exit 0，2 包通过 | resourcefs-test.txt |
| `launcherCore`：`cargo test --locked --all-targets` | exit 0，130 通过 / 0 失败 / 1 既有 ignored（keyring） | cargo-test-locked.txt |
| `apps/web3`：`node --test tests/*.test.mjs`（Node v24.19.0） | exit 0，191 通过 / 0 失败 | web3-contract-tests-node24.txt |
| `apps/web3`：`npm run test`（tsc --noEmit）/ `npm run build` | exit 0 / exit 0 | web3-tsc.txt、web3-build.txt |
| `scripts/architecture/check-httpapi-boundary.ps1` | passed | http-boundary.txt |
| `git diff --check` | exit 0（仅既有 CRLF 提示） | git-diff-check.txt |

`cargo test` 有 2 条 `unused import: super::*` 警告，位于 `src/loader/{fabric,quilt}.rs` 的测试模块；这两个文件的时间戳（09:05）早于本轮（23:3x），属工作区既有未提交改动，与本轮无关，`cargo test` 退出码仍为 0。

## 6. 未做

- B-20：外部副作用 unknown outcome 的判定与恢复。
- B-16：install 部分落盘的恢复与清理。
- B-10：SQL 归 store 的搬迁本身（ADR 已把依赖方向修正为 task → store，与实际基线/规范一致）。
- 真实进程下 import/build/publish/launcher 的动态验收：需共享环境动作。
- `secrets.json` 明文双写、密钥轮换、Windows 密钥 ACL（B-13 剩余治理范围）。
