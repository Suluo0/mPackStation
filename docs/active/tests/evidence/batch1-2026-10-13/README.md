# 第一批修复证据 · 2026-10-13

范围：R-01、B-01、B-12、B-13、B-17、B-18，以及 R-11 的「入队漏 PackID」；顺带修一处 flaky 测试。
实施与复核：主Agent本人。未使用子代理实施或审查。

## 门禁日志

| 门禁 | 命令 | 结果 | 证据 |
|---|---|---|---|
| Rust locked 依赖解析 | `cargo tree --locked --offline`（launcherCore） | 修复前退出 101 → 修复后退出 0 | 本文「R-01 根因」 |
| Rust locked 测试 | `cargo test --locked --all-targets` | 130 passed / 0 failed / 1 ignored（keyring 真实凭据，既有） | `cargo-test-locked.txt` |
| 后端全量测试 | `go test -count=1 ./...`（apps/server） | 17 包 ok / 0 FAIL | `go-test-full.txt` |
| 后端静态检查 | `go vet ./...` | 无输出 | `go-vet.txt` |
| resourcefs 模块 | `go test -count=1 ./...`（modules/resourcefs） | 2 包 ok | 见下方「复跑命令」 |
| 前端契约测试 | `node --test --test-concurrency=1 --test-timeout=20000 $(ls tests/*.test.mjs \| sort)` | 191 项 / 190 pass / **1 fail**（既有：`catalog-regex-parity.test.mjs`） | `web3-contract-tests.txt` |
| 前端类型检查 | `npm run test`（= `tsc --noEmit`） | 退出 0 | `web3-tsc.txt` |
| 前端生产构建 | `npm run build` | 退出 0（1.17 MB chunk 警告为既有现象） | `web3-build.txt` |
| HTTP 依赖边界 | 等价 `scripts/architecture/check-httpapi-boundary.ps1` 的 grep 复现 | 无命中 | 见 ADR |
| 工作区空白检查 | `git diff --check` | 无输出 | — |

`scripts/architecture/check-httpapi-boundary.ps1` 在本机会话中因 PowerShell 执行策略（`AuthorizationManager 检查失败`）无法直接运行，改用同一规则（`internal/httpapi` 下非 `_test.go` 文件不得出现 `database/sql` 或 `internal/(provider|task|store|blobstore)`）的 grep 复现，结果无命中。

## R-01 根因

`launcherCore/Cargo.lock` 里 `windows-sys 0.61.2` 包已存在，但 `mpack-launcher` 的依赖清单缺少这条直接依赖边。`cargo update --offline` 输出 `Locking 0 packages to latest compatible versions`（即没有包升版），`git diff --numstat launcherCore/Cargo.lock` = `1 0`。

## 回归测试：修复前失败 / 修复后通过

每一条都用临时回退关键改动的方式实测过「修复前失败」，随后还原：

| 测试 | 修复前实测失败形态 |
|---|---|
| `TestSubmitRejectsIdempotencyKeyReusedAcrossKind` (B-17) | 不同 kind 未冲突，返回了原任务 |
| `TestSubmitRejectsIdempotencyKeyReusedAcrossPack` (B-17) | 跨包未冲突 |
| `TestRunOnceAcceptsHandlerOwnedTerminalState` (B-18) | 返回 `task lease lost`（DB 已 succeeded 而 worker 报错） |
| `TestRunOnceAcceptsHandlerOwnedFailure` (B-18) | 同上 |
| `TestStaleHandlerCancellationDoesNotCancelResumedTask` (B-18) | 已恢复任务被旧 handler 改成 `canceled` |
| `TestHandlerPanicBecomesDurableFailure` (B-12) | panic 逃逸，测试进程崩溃 |
| `TestExecutionDeadlineFailsHungHandler` (B-12) | 无 deadline，handler 永久挂起（25s 测试超时） |
| `TestLauncherSubmitCarriesPackScope` (R-11) | `install task pack scope = <nil>` |
| `TestPutSecretNeverStoresPlaintext` (B-13) | `credential stored in plain text` |
| `TestGetSecretReadsLegacyPlaintextRow` (B-13) | 重写后 `key_version` 仍为 1 |

## 复跑命令

```text
cd apps/server && go test -count=1 ./... && go vet ./...
cd modules/resourcefs && go test -count=1 ./...
cd launcherCore && cargo tree --locked --offline && cargo test --locked --all-targets
cd apps/web3 && node --test --test-concurrency=1 --test-timeout=20000 $(ls tests/*.test.mjs | sort)
cd apps/web3 && npm run test && npm run build
```

## 本批未做的事

- 未重启、未迁移、未另起实例或数据目录；共享库仍 schema49。
- B-10（task 包直接执行 SQL）与 B-14（业务提交权限）未改：需要与 store 的持久化端口一并设计。
- R-05 剩余、B-11、R-13 未开始。
- 所有「动态验收」项（真实服务、并发故障注入、真实游戏安装/启动、旧 key 读取）均标为待验收，需用户当轮授权后执行。
