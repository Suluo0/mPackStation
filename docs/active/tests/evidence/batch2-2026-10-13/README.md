# 第二批修复证据（2026-10-13）

范围：收口独立复核给出的 3 组阻断（B-13 / B-12 / B-18），并推进 B-14。
共享环境动作：无（未重启、未迁移、未开新实例/端口/数据目录）。

## 1. 复核回归（阻塞项，修复前失败 / 修复后通过）

命令（cwd `apps/server`）：

```
go test -count=1 -timeout 60s \
  -overlay D:/workIn/mPackStation/docs/active/tests/evidence/repair-completion-check-2026-10-13/review-overlay.json \
  -run '^TestPrimaryReview' -v ./internal/store ./internal/task
```

| 测试 | 修复前 | 修复后 |
|---|---|---|
| TestPrimaryReviewSecretProductionReader | FAIL（secret box unavailable） | PASS |
| TestPrimaryReviewSecretWriteTransaction | FAIL | PASS |
| TestPrimaryReviewSecretReadTransaction | FAIL | PASS |
| TestPrimaryReviewTimedOutHandlerCannotOverlapRetry | FAIL（重试与旧工作重叠） | PASS |
| TestPrimaryReviewTerminalCommitSurvivesHeartbeat | FAIL（DB succeeded 但 runner 报 lease lost） | PASS |

日志：[修复前的五项失败记录](../repair-completion-check-2026-10-13/independent-regressions.log)与本目录的复跑输出。

## 2. 新增正式回归

| 文件 | 覆盖 |
|---|---|
| `apps/server/internal/store/secret_production_chain_test.go` | reader 视图、显式 box 与进程默认不混淆、写/读/嵌套事务、异密钥拒绝、失败关闭逐视图、旧 v1 行经 reader 与事务可读 |
| `apps/server/internal/service/secret_production_chain_test.go` | `service.New(db, reader)` 生产构造链加密/解密/读事务 |
| `apps/server/internal/application/composition/secrets_test.go` | composition 安装密钥、装配后经生产构造器可用、密钥文件权限（Windows 因 os.FileMode 限制按平台记录） |
| `apps/server/internal/task/supervision_regression_test.go` | 超时后重试不重叠、遗留 handler 事后提交被拒、owner 记录存续、隔离即拒（不再消耗预算）、配合收尾不阻塞下一次、drain 报告、终态顶住晚到心跳、真实失权仍上报 |
| `apps/server/internal/task/commit_authority_test.go` | 授权成功并留审计、取消后拒绝、旧 epoch 拒绝、输入被替换拒绝、operation 不符/空版本拒绝、他人授权不可用 |
| `apps/server/internal/service/build_commit_authority_test.go` | 生产 build handler 在自己的轮次结束后醒来必须拒绝提交且不产生产物（去掉授权调用后失败） |

「修复前失败」验证：对 `task.go` 分别回退终态优先判定、遗留监督与重试准入后重跑，
5 项新测试失败（重叠、owner 记录、隔离即拒、drain 报告、终态/心跳）；
对 `publish_task.go` 去掉授权调用后生产层测试失败。

## 3. 门禁

| 检查 | 结果 | 日志 |
|---|---|---|
| `go test -count=1 ./...`（apps/server） | exit 0，16 包 ok（+`cmd/server` 无测试文件） | go-test-full.txt |
| `go vet ./...` | exit 0，无输出 | go-vet.txt |
| `gofmt -l .` | 2 个本批之前就存在的文件（`import_manifest_test.go`、`catalog_generation_legacy_adapter.go`），未改他人文件 | — |
| `modules/resourcefs: go test ./...` | exit 0，2 包通过 | resourcefs-test.txt |
| `launcherCore: cargo test --locked --all-targets` | exit 0，130 通过 / 0 失败 / 1 既有 ignored（keyring） | cargo-test-locked.txt |
| `apps/web3: npm run test`（tsc） | exit 0 | web3-tsc.txt |
| `apps/web3: npm run build` | exit 0 | web3-build.txt |
| Node 契约测试 **Node v24.19.0** | exit 0，191 通过 / 0 失败 | web3-contract-tests-node24.txt |
| Node 契约测试 **Node v22.22.2**（本会话 PATH 解析到的托管版本） | 190 通过 / 1 失败：`backend regex oracle ...`（重复命名捕获组 `(?<a>a)|(?<a>b)` 的引擎语义差异） | web3-contract-tests.txt |
| 复核回归复跑（overlay） | exit 0，5/5 通过 | review-overlay-rerun.txt |
| HTTP 依赖边界 | 无命中（脚本被本机 PowerShell 执行策略拦截：`AuthorizationManager 检查失败`，用同规则 grep 复现） | — |
| `git diff --check` | exit 0（仅有既有 CRLF 提示，非空白错误） | — |

前端契约的权威结果是 **Node v24.19.0 的 191/191**；v22.22.2 的 190/1 只说明本机 PATH 上的
托管 Node 版本比项目契约测试所依赖的引擎旧，不是当前代码回归。`npm run test` 只是 `tsc --noEmit`，
不能当作契约测试已运行。

## 3.1 门禁过程中发现并修掉的真实缺陷（信封完整性）

`go test ./...` 暴露出 `internal/platform` 的 `TestSecretBoxRejectsTamperedCiphertext` 失败
（`tampered ciphertext opened successfully`）。定位后是两个独立问题：

1. **原断言不可靠**：它在 base64 *文本* 上翻位。翻到最后一个数据字符的低位时，该位落在
   载体的尾随 padding 位上，标准分组映射下「不是值变化」；Go 的非严格解码器更进一步，
   会把这种文本**静默重解释成另一串字节**，于是密文照旧解不开但错误被报成
   `cipher: message authentication failed`——把「信封损坏」误诊成「密文被改」。
   用 `|=` 而非 `^=` 时更是直接空操作（`'c'` 的低位本来就是 1）。原断言因此在
   「翻位是否命中真实数据位」上碰运气。
2. **真实加固**：`SecretBox.Open` 改用 `base64.StdEncoding.Strict()`，非规范编码直接报
   `decode sealed secret: illegal base64 data`，不再静默重解释。

新测试对三种形状分别断言（tag 内、密文体内、文本层），并把 `payload%3==2` 的
尾随 padding 位情形**专门要求报「信封损坏」而不是 tag 失败**。
回退 `Strict()` 后该断言失败（`was not reported as a damaged envelope:
open sealed secret: cipher: message authentication failed`），恢复后通过，
`go test -count=10 -run SecretBox ./internal/platform/` 稳定通过。

## 4. 未做

- B-10（SQL 归 store）：本轮交付设计与搬迁计划，见 ADR-2026-10-13-commit-authority-and-task-persistence-plan.md。
- 所有需要重启共享服务或真实游戏的动态验收：旧凭据行升级、真实并发 pause/cancel、schema 加载、安装/启动能力。
