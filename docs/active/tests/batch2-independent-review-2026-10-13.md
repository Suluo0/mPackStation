# 第二批收口：主Agent独立复核

日期：2026-10-13。结论：**上一轮三组具体阻断的5项回归亲自复跑全部通过；B-14仍不合格，新增4项独立回归失败。**不得将这两种范围混为“第二批全部完成”。本轮只检查和记录，没有派代理、修生产代码/原测试、重启/迁移/实游戏或读写真实凭据。

## 已确认的改善

- B-13：reader、WithTx、WithReadTx已保留同一SecretBox及失败状态。Provider装配与HTTP装配前安装默认box的源码已核；三项原复核回归通过。仍有明文secrets.json、Windows保护/密钥轮换及构造默认fallback等完整治理范围，不能关闭全部B-13。
- B-12：遗留handler注册监督owner，有限drain后quarantine；同task重试未退出时不进入handler。原不重叠回归通过；拒绝发生在Lease/Begin后，经q.Fail返回nil，不能把这次RunOnce的nil当成第二次业务实际执行成功。正式测试另断言task_orphan_work_active值得保留。
- B-18：先判已提交终态、再处理heartbeat失权，原晚到心跳回归通过；普通真实失权测试的代码已核，但本轮未单独重跑全部正式测试。

这些证明的是上一轮具体路径改善，不证明整个退出join、跨task同operation准入、总资源预算及全部副作用恢复已完成。

## B-14的3组未收口问题

### 1. 租约到期但未被Recover时仍可获准提交

`apps/server/internal/task/task.go: Authorize`只查status、owner和epoch，没有查`LeaseExpiresAt > 当前时钟`。running行在租约过期到Recover之间仍保留相同字段，因而Authorise/Commit继续成功。

`TestIndependentCommitRejectsExpiredLease`用假时钟推进到过期后，实际获准并写了business commit事件，测试失败。不能依赖下一次heartbeat或Recover替代提交时的expiry门禁。

### 2. 再检查与写事务分离，而且Commit并不提交业务

`Commit`先通过独立读取调用Authorize，再另开`recordCommit`事务；事务只追加审计事件，没有重新核对状态/owner/epoch/expiry，也没有业务写入。

`TestIndependentCommitRechecksFenceInsideWriteTransaction`通过独立reader和被占用的writer连接构造确定时序：授权读取完成→等待writer→事务将task取消并清lease→释放writer→旧Commit仍返回nil并写授权记录。测试失败。

生产build/publish/import/launcher handler都在真实业务开始前调用这套方法。之后的CreatePack、RegisterArtifact、安装记录、文件落盘及远端请求没有携带该authority形成提交边界。即使把审计事务补上WHERE，也只保护审计；审计通过后才开始的业务仍有失权窗口。

现有TestBuildHandlerRefusesCommitAfterItsTurnEnded只在整个build handler开始前取消，证明入口检查存在，不能证明“检查通过后、实际提交前”竞争。审计记录还应区分获准/尝试/实际完成，不能用“business commit authorized”暗示业务已经提交。

### 3. 构建输入版本并非内容身份

`apps/server/internal/service/publish_task.go: buildInputVersion`只含PackID、ExportDirName、三份快照长度和文件数，不含PackVersionID、真实快照/文件字节摘要。

- TestIndependentBuildVersionBindsSnapshotBytes：等长JSON `{"v":1}` / `{"v":2}`产生同一版本，失败。
- TestIndependentBuildVersionBindsPackVersion：不同PackVersionID产生同一版本，失败。

import的size/mtime、launcher的路径/版本字符串也不等于固定字节证明。publishInputVersion遗漏VersionID等完整输入，需按各领域真实固定输入契约核对；本轮未把这些所有后果冒充动态复现。

## 后续架构收口要求

B-14应与B-10的持久化端口一起设计：领域业务的短事务在取得writer后核对完整执行fence、预期状态和权威输入，再原子更新业务状态/必要事件。外部文件和网络不能塞进长SQL事务，应通过持久operation/阶段、单次准入与恢复策略保护，未知结果另按B-20处理。

把Authorize/Commit从“前置检查+审计”升级为真实提交权限；调用者自由传一个字符串不能自证输入正确，持有者必须定位不可变输入并在权威边界核实。

B-10当前只有计划，源码SQL仍在task，不能标为实现。ADR提出store→task而现行开发规范写task→store，应先明确依赖调整和DTO/接口归属，核查循环及全边界，不机械搬30处SQL。是否调整规范属于架构决策，不能按候选计划自动放行。

本轮不授权或执行环境动作。上述4项已经在本地fixture复现，收口不以共享服务重启为前提。

## 验证证据

[证据摘要](evidence/batch2-independent-review-2026-10-13/summary.json)。原5项通过：[日志](evidence/batch2-independent-review-2026-10-13/prior-five-regressions.log)。新增4项失败：[日志](evidence/batch2-independent-review-2026-10-13/authority-regressions.log)。12关键源/复核fixture核查前后SHA一致。

独立测试通过Go overlay追加，磁盘上的生产代码和原测试不替换。新增fixture：authority_task_test.go、authority_service_test.go、authority-overlay.json均在同一证据目录。实际执行命令：

```text
cwd D:/workIn/mPackStation/apps/server

go test -count=1 -timeout 60s -overlay D:/workIn/mPackStation/docs/active/tests/evidence/repair-completion-check-2026-10-13/review-overlay.json -run ^TestPrimaryReview -v ./internal/store ./internal/task

go test -count=1 -timeout 60s -overlay D:/workIn/mPackStation/docs/active/tests/evidence/batch2-independent-review-2026-10-13/authority-overlay.json -run ^TestIndependent -v ./internal/task ./internal/service
```

WorkBuddy提供的全量Go/vet/resourcefs/Rust/Web日志属于其执行窗口，本轮读取并限定范围，没有重跑全部门禁。共享schema、游戏及升级没有本轮运行验证。当前整体架构重构仍未完成。
