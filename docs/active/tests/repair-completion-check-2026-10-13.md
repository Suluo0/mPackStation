# 第一批修复完成情况：主Agent独立复核

日期：2026-10-13，Asia/Hong_Kong。结论：**整体重构未完成；第一批也未通过验收，存在3组阻断。**本轮亲自读取实现、检查现有证据并执行补充回归，没有派子代理、修生产代码、修改原测试、读写真实凭据、重启/迁移共享服务或启动游戏。

## 范围与实际进度

修复记录称第一批实现R-01/B-01/B-12/B-13/B-17/B-18及R-11的PackID登记。与原审查344文件指纹相比7个既有文件变化，另有新secretbox和回归fixture；F-10/F-11/F-16/B-09的统一资源解释、F-01/F-02/F-03/F-05的布局与预算及增量/GC/安装恢复等主要重构尚未实施。52台账包含历史改善项，不能把完成比例写成7/52。

| 登记项 | 主Agent当前判断 |
|---|---|
| R-01 | 当前locked/offline依赖解析已复跑通过；原manifest/lock依赖边不一致得到改善 |
| B-01 | 已确认production composition把同一Queue注入TaskAPI/HTTPAdapter；对应暂停回归通过，整个退出/join仍未关闭 |
| B-17 | kind/pack冲突及同scope规范payload重放测试复跑通过，源码已核；完整业务副作用幂等另归B-14/B-16/B-20 |
| R-11 | 两处入队已带PackID；只是部分修复，原预启动取消、session owner/重启/stop等缺口未关闭 |
| B-12 | panic隔离及持久超时状态测试通过；新的timeout/cancel包装会让实际handler脱离owner继续运行，不能验收 |
| B-13 | AES-GCM底层和直接Repository测试存在，但真实reader/事务仓库未接SecretBox，生产功能回归，不合格 |
| B-18 | 普通handler-owned terminal和旧epoch取消测试通过；心跳失权先于terminal标记检查，仍会DB成功但runner报错，不合格 |

## 阻断1：凭据适配器没有进入生产reader及事务仓库（B-13）

真实启动路径cmd/server/main.go:108打开reader，:124传入composition.HTTP；service/api.go:885的repositoryWithReaders调用NewRepositoryWithReader。

- store/read_pool.go:55直接构造Repository只带db，不带新secrets/secretsErr。
- store/pack_repo.go:119的WithTx、store/read_pool.go:83的WithReadTx也只复制db。
- PutSecret调用nil SecretBox.Seal，GetSecret读取v2密文后调用nil SecretBox.Open，返回`secret box unavailable`。
- 因此生产SetCurseForgeKey通过上游验证后仍会在存储步骤失败；事务内读写也不可用。新测试只通过NewRepositoryWithSecrets直接注入，漏了实际构造链。

独立测试TestPrimaryReviewSecretProductionReader同时复现读/写失败；TestPrimaryReviewSecretWriteTransaction和TestPrimaryReviewSecretReadTransaction复现事务丢adapter。仅使用临时测试库和合成fixture，不访问真实用户凭据。

既有secrets.json明文双写、密钥轮换、Windows owner-only ACL及key创建竞争/持久性仍是剩余设计/验证范围，不能靠“数据库写了ciphertext”关闭完整B-13。

修复验收要求：composition持有实际SecretBox并注入所有repository构造、reader、WithTx/WithReadTx；生产及历史v1/新v2路径可用且失败关闭，避免修一个构造器漏另一条。

## 阻断2：超时标记失败，没有停止或持有实际处理器（B-12/R-05/B-14）

任务task.go:1097的runHandler另起goroutine执行handler，:1117在ctx.Done时直接返回。RunOnce随后停止续租、完成任务并清running映射，没有join、drain或保留仍活跃handler的监督owner。

独立测试TestPrimaryReviewTimedOutHandlerCannotOverlapRetry：第一次handler忽略ctx并保持活跃；到时任务被记failed；Retry后同一个worker执行epoch2，新的业务handler进入时epoch1仍活跃。测试明确失败。fixture末尾主动释放并等待旧handler，未留下测试后台工作。

这不是“超时状态可见”就完成了生命周期。运行中的导入/installer/文件操作若不及时响应ctx，可能与重试重叠；这些业务副作用又尚未全部fence，不能把队列行失权等同实际工作已停止。

修复验收要求：取消/超时之后仍有明确owner直到工作退出，限制重叠和残留；必要的外部阻塞工作须可终止/回收或受监督隔离；退出/drain与业务提交fencing一起验证。不应无界等待，也不能简单遗弃goroutine宣布完成。

## 阻断3：成功终态仍被心跳失权错误覆盖（B-18）

task.go:1045先读取heartbeatDone并在renewErr非nil时返回，:1050才检查execution.terminalOutcome。

handler提交Succeed会清lease。若心跳随后执行，会得到ErrLeaseLost并cancel workCtx；即使handler已经提交成功，RunOnce仍先返回心跳错误。

独立测试TestPrimaryReviewTerminalCommitSurvivesHeartbeat：handler先成功提交，再让一次合法心跳调度发生；DB为succeeded，但RunOnce返回`task lease lost`。原“终态owner”回归使用长lease和立即return，未覆盖这种时序。

修复验收要求：已确认的本执行终态与续租结束统一协调；成功/失败/安排retry与heartbeat竞争不产生伪失败，同时不能掩盖真正的旧epoch失权。

## 验证结果

| 本轮独立执行 | 结果 | 证据 |
|---|---|---|
| 新补充回归，Go overlay加载，原源码/测试不改 | 5测试失败，定位上述3组阻断 | independent-regressions.log、review_store_test.go、review_task_test.go、review-overlay.json |
| 第一批已有task回归 | 9项通过 | existing-task-regressions.log |
| cargo tree --locked --offline --depth 1 | exit0 | cargo-locked.log |
| Web全部Node契约，Node v24.19.0 | 191通过、0失败、0跳过 | web-contracts-current.log |
| 单独regex parity | 通过 | regex-parity.log |
| 实际HTTP边界脚本 | exit0 | http-boundary.log |
| 核查前后源码指纹 | 10关键文件未变 | review-source-before.json、review-source-after.json |

原第一批日志中的Go17包/vet、resourcefs2包、Rust130/1ignored和Web类型/构建通过仅作为该执行会话的既有记录，本轮没有重跑这些全量命令，也未验证其“临时回退后失败”的每一段历史过程。新失败证明旧全量绿灯不足以验收新架构。

旧记录中的Web190/1失败在当前Node24环境没有复现；本轮全量191通过。不能继续声称当前前端门禁失败，也不根据旧说明猜测失败与某个Node版本的因果，运行时差异需单独核对。

overlay只在Go工具看到的文件树中追加检查测试，磁盘上的生产目录和原测试没有替换或回退。所有新文件只在docs/active/tests/evidence保存。复跑命令和源指纹见summary.json。

## 完成判断与下一步

第一批存在实际接入回归及任务生命周期/终态竞争，依据测试验收标准应判不合格，不能以“待用户重启”作为唯一剩余条件。这三组问题已在单元/fixture环境复现，不需要先重启共享服务才能修正。

若执行会话继续修复，先处理这3组阻断并运行本文回归，再推进B-10/B-14与资源权威/布局等主线，最后按授权做动态验收。本轮只检查并记录，不开始修复。

状态文档仍混有repair_batch1_done与旧repair_status=deferred、current_rust_verification=failed等字段，需执行会话协调，不能把其中任一字段当作当前真实完成证据。
