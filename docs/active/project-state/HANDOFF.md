# WK3 挂载目录 · 2026-12-19

当前入口见[决策](../decisions/ADR-2026-12-19-mounted-catalog.md)、[验收记录](../tests/mounted-catalog-2026-12-19.md)和[周清单](weekly-2026-12-07.md)。每个 JAR 只建紧凑事实与位置索引，SQLite 保留输入回执。旧库读兼容，避免重建或清空已有环境。下文保留早期验收时的现场和未决项。

# WK3 续验 · 2026-12-19

当前分支 `Suluo0/DEV_2612-WK3` 已更新到包含 WK2 的主分支 `93aadec` 并接续开发。先看 [WK3 记录](../tests/wk3-integration-2026-12-19.md)和[周清单](weekly-2026-12-07.md)。共享库、其他工作树和已占用的开发端口不动。本轮不启动游戏，跳过 Modrinth 上传相关测试。优先核对完整语义构建的剩余写放大、跨任务资源峰值及未登记文件的引用归属。

# 本机工作台验收 · 2026-12-13

当前分支为 `DEV_2612-WK2`。先读[本周清单](weekly-2026-12-07.md)和[验收记录](../tests/workbench-local-2026-12-12.md)。按仓库 `AGENTS.md`，仅在当前工作树调试，本机服务使用 `.tmp/dev-local/`。不访问共享库，不启动游戏。启动和恢复用模拟进程回归，配方和资源用离线样例与已有日志对照。

仍需区分完整目录冷建与按需查配方。完整目录未达到 60 秒，排查可从已有的检查点采样及[写放大记录](../../backup/decisions/ADR-2026-10-14-parse-and-publication-write-amplification.md)开始。平台发布只验收到本机 HTTP 端点和浏览器夹具。下文保留十月各阶段记录。

# 原包定位索引已接入正式流程 · 2026-10-27

用户已明确授权将 Demo 方案换入正式代码。`internal/mountedindex` 成为服务端与原 CLI 共用组件；正式 archive 目录/字节/预览/索引/搜索端点与 web3“浏览原文件”入口已落地。目录和原始字节无需等待索引，搜索不再触发旧解析入库链；原包不修改。

195 JAR、496021 个原文件独立计数一致；最终首建9.461秒、重开3.451秒、首次目录19.228ms、重开目录15.509ms；196次正式HTTP原字节对照通过，旧语义解析记录新增0，重开索引新增字节0。Go全量/vet、195项前端契约与构建、桌面/手机浏览器fixture交互通过。运行中的18872/5271已只读确认加载新接口，真实包目录返回成功；本会话没有起停或迁移服务。

完整配方/标签/动态图标领域语义、持久编辑、压缩GC/严格总内存预算仍未迁移或验收，不能关闭全部F-02/F-05/B-09/F-07。代码留在DEV_2610-WK2工作区，未提交/推送。详情：[正式接入报告](../tests/archive-index-production-2026-10-27.md)、[接口](../api/archive-index.md)。下方旧“仅Demo/等待授权接入”等文字是历史窗口，已由本次用户授权和实施覆盖。

# Demo工作台功能推进与亲自烟测通过 · 2026-10-15T11:33:41+08:00

用户限定继续在Demo推进并亲自烟测，当前已完成：索引前目录/正文访问、单文件/单模组优先与去重、统一main.midx分段存储、部分搜索、编辑缓冲/预览/撤销、取消/替换检测与提交中断恢复。195 JAR/360529定位，首读89.822ms，基础全局搜索6.764秒，新进程复用2.776秒；1文件196段（195主段+1优先文件段），单文件段未重建/复制。后台期间607次原JAR前台读取，最大1.708ms；查询最大1.007ms。原型CLI交互10条命令、最终13项测试和真实全扫描对照通过。

Go全量两次复现未修改task锁等待测试SQLITE_BUSY；中间一次17包通过、单项连续5次通过，但最终16包通过/task失败，**全仓门禁未通过**，失败保留且不声称修复。Demo实包/交互烟测与13项测试通过；vet、tsc/build、边界/diff通过。生产、共享服务/数据库、原JAR未改，未提交推送。**当前等待用户验收Demo，不能自动接入生产。** 完整领域语义、图形界面、持久编辑/全依赖失效、生产级索引GC/内存预算仍不在已完成范围。

详见[Demo烟测报告](../tests/demo-workspace-smoke-2026-10-15.md)、[证据](../tests/evidence/demo-workspace-2026-10-15/README.md)、[架构方案](../../backup/architecture/mounted-index-workspace-design-2026-10-15.md)。下方旧时间窗口保留。

# 轻量索引挂载Demo已实测 · 2026-10-14T13:29:58+08:00

用户要求直接写Demo验证。主Agent亲自实现独立工具；194模组+Minecraft共195 JAR、360529资源定位，**首建/保存/挂载5.341秒；新进程核对全部字节并挂载1.931秒**，索引约169MB。中文/英文/拼音/ID/类型/来源搜索及9项真实全量扫描对照一致；正文按需从原JAR读，替换输入拒绝旧索引。三项fixture+实包对照、Go17包/vet、前端tsc/build/diff通过。

这是轻量搜索原型，尚未接入生产；未做完整配方R/U、标签覆盖、动态注册或全部API语义，生产661.628秒及60秒未达结论仍在。共享服务/库/原实例未修改，未提交推送。详见[Demo报告](../tests/index-mount-demo-2026-10-14.md)与[源码](../../../apps/server/tools/index-mount-demo/main.go)。后续以已验证的索引共享/正文按需读取路线进行生产设计，不能再仅凭现有旧流程不支持而停止验证。

# 主Agent实包性能排查与局部修复 · 2026-10-14T10:11:23+08:00

完整194模组生产解析→目录发布在空的临时fixture中为**661.628秒（约11分钟）**，60秒未达。拆解：解析入库155.378秒、图标/落盘53.823秒、发布436.216秒；发布包含368.6万逻辑操作、23.54万SQL、3257批写事务，名称排序单独141.298秒/123.6万操作。此前480秒是中止下界，不能当完整基线；9.22秒提取不是整包完成。

主Agent已修真实模板漂移（100物品400→8 SQL、1事务、100条可读）及事务内SQL复用（同75模组CPU采样69.339→47.010秒）。正文双写已量化：75模组各175.3MB正文存两份、库约860MB。F-02/F-05/B-09仍开放，下一结构主线是单份来源事实与共享/增量投影，不继续靠小参数微调宣称60秒。

Go16包/vet、前端tsc/build、HTTP边界、diff、原5项overlay及原子性/批写预算回归全部PASS。未新增migration、未动共享服务/库/原实例、未运行真实游戏、未提交或推送。详见[排查报告](../tests/catalog-performance-investigation-2026-10-14.md)、[证据](../tests/evidence/catalog-performance-investigation-2026-10-14/README.md)、[写放大ADR](../../backup/decisions/ADR-2026-10-14-parse-and-publication-write-amplification.md)。下方记录保留各自历史窗口。

# 主Agent接手修复与当前性能结论 · 2026-10-14T01:10:56+08:00

用户明确授权“你直接修”，当前主Agent亲自完成本轮调用级权限隔离、启动器持久准入及B-10候选契约修正，没有交给WorkBuddy/子代理。正式回归、原9项overlay、Go16包/vet、前端tsc/build、HTTP边界、schema49/50→51 fixture通过。源码51，共享只读确认仍49，未起停或迁移服务，未运行真实游戏，未提交或推送。

**用户重点的一分钟目标当前未达标**：194模组1.17GB单纯读取/校验/提取9.220秒；生产解析/持久化/目录发布在空的临时fixture库中跑到480.036秒仍未完成，8分钟预算耗尽。75模组解析+入库已63.770秒；包级图标约52.774秒，items发布77.692秒、blocks63.955秒。不能用9秒提取冒充完整目录可用，不能把历史555秒当成当前完整结束秒数。

详见[本轮修复与性能报告](../tests/primary-repair-and-performance-2026-10-14.md)、[证据](../tests/evidence/primary-repair-2026-10-14/README.md)及[准入ADR](../decisions/ADR-2026-10-14-invocation-authority-and-launcher-admission.md)。完整B-14/R-08/R-11/B-10及性能架构仍未完成，未知operation当前拒绝同task重放而不是自动修复。下一重点是F-02/F-05的数据布局/重复持久化/增量投影，不能承诺尚未验证的60秒。

下方“只审查不修复”和第三批失败是历史窗口；本段用户授权与实际修复更新其范围，原失败fixture及审查证据保留。

# 第三批主Agent独立复核：原回归通过，B-14仍未整体验收 · 2026-10-14T00:38:17+08:00

当前主Agent亲自复核WorkBuddy第三批实现：原B-14的4项独立回归及B-13/B-12/B-18的5项全部PASS。原有Go全量16包、vet、diff检查通过。新增隔离overlay对照PASS，3条共享权限回归FAIL：包B同步发布借用包A任务权限；取消A后无关B被拒；交错结束残留A绑定。

**当前不能关闭B-14。** 执行权限被放进共享API/P7Service.commitFn，违反调用归属；启动器空Commit与真实业务准入/恢复身份仍未闭环。B-10尚未实施，其ADR虽新增正确方向，目标结构仍写store→task，提交端口仍只描述审计。详见[第三批独立复核](../tests/batch3-independent-review-2026-10-14.md)及[证据](../tests/evidence/batch3-independent-review-2026-10-14/README.md)。

本轮仅审查、保存fixture及文档；后端394个Go文件前后摘要一致。未修生产代码/原测试/依赖，未重启/迁移/另起实例，未运行真实游戏，未提交或推送。下方23:55等“B-14已收口”是实施会话声明，只能按其已通过的具体回归认定改善，不代表本次整体验收。

下一实施会话先收口调用级权限和启动器持久准入，再统一B-10实施契约；保留原9项通过回归。B-16/B-20/B-11/R-05剩余/R-13及凭据剩余治理、共享环境动态验收仍未完成。

# B-14 提交边界已收口 · 2026-10-13T23:55:00+08:00

复核判定的 B-14 三组问题已按根因重做并经复核回归验证。实施与复核均由主Agent本人完成。

- 状态：**第二轮独立复核给出的 4 项失败回归 4/4 FAIL→PASS**；上一轮的 5 项复核回归仍 5/5 通过。动态验收仍 pending（需用户当轮授权）。整体架构重构**仍未完成**，B-10 仍未实施。

- 修了（B-14）：**（1）租约过期即失权** —— `assertAuthority` 把 `lease_expires_at > now` 作为 fence 第四项，`Authorize`/`Commit` 共用（此前 `running` 行在过期到 Recover 之间字段不变，仍被放行）。**（2）提交 = 一个受 fence 保护的写事务** —— `fencedBusinessCommit` 在事务内读行、核对、写 `attempted` 审计、执行调用方业务库写入（新 `Execution.CommitEffect(ctx, auth, version, fn)`）、写 `applied` 审计、提交；写不成立整笔回滚。`Commit`（3 参数）= `CommitEffect(..., nil)`。**（3）输入版本改为内容身份** —— `digestFields`（长度前缀 + SHA-256）绑定快照字节、文件字节、包版本 ID、远端 version ID、制品路径与实例目录；import 从 size/mtime 改为暂存包内容摘要。**（4）准入读取不再被取消掩盖** —— `task.authorityContext`、`service.admissionContext` 让「还能不能提交」在取消后仍可回答，得到 `ErrCommitNotAuthorized` 而不是 `context canceled`。

- 生产接入：所有库写入经 `service.runCommit` 路由（同步调用方走 `repo.WithTx`，行为不变；任务 handler 用 `bindFencedCommit` 绑到该轮 `CommitEffect`）。fence 事务内：import 建包 + 实例目录、build 构建输入登记 + 产物登记、publish release 准入行、launcher install 安装记录；事务外：项目目录/mods 落盘、zip 写入与 rename、provider 远端请求、游戏进程。新增 `store.Repository.WithExecutor`（+ `store.TxExecutor`）让持有事务的调用方在事务内跑普通 store 写入，SQL 仍留在 store。

- 验证：`go test -count=1 ./...` exit 0（16 包 ok）、`go vet` exit 0；`modules/resourcefs` 2 包通过 + vet 干净；`cargo test --locked --all-targets` 130 通过 / 0 失败 / 1 既有 ignored；前端 **Node v24.19.0 下契约 191/191**、tsc 与 build exit 0；HTTP 依赖边界 `passed`；`git diff --check` exit 0。新增仓库内回归 3 个文件：`task/commit_fence_regression_test.go`、`service/input_version_identity_test.go`、`service/publish_commit_boundary_test.go`（先授权→再取消→后写准入，release 无行）。

- 修正：上一份 B-10 计划 ADR 曾把端口声明放 `task`、实现放 `store`（即 `store → task`），与基线 §2.2 和开发规范的 `task → store` 相反；已更正为维持 `task → store`，由 `store.TaskStore` 持有 SQL，不反向。

- 未做：**B-10** 仍只有设计与计划（未动源码）；**B-16/B-20**、**B-11**、**R-05 剩余**、**R-13** 未开始；`secrets.json` 明文双写、密钥轮换、Windows 密钥 ACL 仍属 B-13 剩余治理范围。仍**未**重启/迁移/另起实例或数据目录，未提交或推送。

- 相关产物：`internal/task/task.go`、`internal/store/pack_repo.go`、`internal/service/{api.go,publish.go,publish_task.go,build.go,import_service.go,launcher_task.go}`、`internal/task/commit_fence_regression_test.go`、`internal/service/{input_version_identity_test.go,publish_commit_boundary_test.go}`

- 相关文档：[B-14 提交边界 ADR](../decisions/ADR-2026-10-13-business-commit-boundary.md)、[B-10 计划 ADR（已修正依赖方向）](../decisions/ADR-2026-10-13-commit-authority-and-task-persistence-plan.md)、[缺陷台账](../issues/architecture-defects-2026-10-13.md)、[证据索引](../tests/evidence/batch3-2026-10-13/README.md)

- 下一步：按修正后的 ADR 实施 B-10（`store.TaskStore` 持有 tasks/task_events/task_idem_keys 的 SQL 与事务，fence 进 WHERE，task 保留状态机与策略）；随后 B-16（导入重试恢复同一对象）与 B-20（发布 unknown outcome）；动态验收（真实 import/build/publish/launcher、并发 pause/cancel、schema 加载）需先取得共享环境授权。

# 第二批独立复核：旧3组改善，B-14仍阻断 · 2026-10-13T22:32:26+08:00

主Agent亲自复跑原5项回归全部通过；新增4项B-14独立回归失败，详见[复核报告](../tests/batch2-independent-review-2026-10-13.md)。Authorize未核expiry，recordCommit缺事务内fence，且业务在记录之后另行执行；buildInputVersion只有长度/数量、遗漏包版本。B-10尚未实现。不能把WorkBuddy的第二批完成声明当作完整验收。

本轮只核查、追加overlay fixture及文档，未改生产代码/原测试，未起停/迁移/真实游戏。下方第一批不合格及后续实施说明均为历史时点，以各复核范围和证据为准。

# 当前第二批阻断已收口 · 2026-10-13T22:21:10+08:00

用户指示先收口独立复核的 3 组阻断、再推进 B-10/B-14，并明确暂不授权重启/迁移。实施与复核均由主Agent本人完成。

- 状态：3 组阻断**已收口并经复核回归验证**，B-14 已进入生产调用链；B-10 仅完成设计与搬迁计划（未动源码）。动态验收仍 pending（需用户当轮授权）。

- 修了：**B-13**（密钥 box 归属收口到 composition，store 只有 `newRepository` 一个构造点，reader/事务/嵌套事务一律继承同一 box，装配失败保留 `secretsErr` 失败关闭；复核三项回归转 PASS）、**B-12**（`runHandler` 返回 `handlerRun{abandoned}`，遗留 goroutine 由 `supervise` 接管，持有 owner 记录 + 有界收尾预算 + 旧 epoch 提交 fence；重试准入改为「上一轮未退出即拒绝」（`ErrOrphanWorkActive`，已写 ADR）；`main.go` 退出前 `queue.Drain` 并日志残留）、**B-18**（join 心跳后先看本执行是否已提交终态：已提交则失权只记 debug，未提交的真实失权仍上报）、**B-14**（新增 `Execution.Authorize`/`Commit`，绑定 operation 身份 + owner/epoch + 预期状态 + 输入版本；授权读取走独立有界 context，取消后仍给出「无权提交」而非 `context canceled`；已接入 import/build/publish/启动器安装/启动器启动，并在 `task_events` 留审计）。门禁过程中另发现并修掉 `SecretBox.Open` 非严格 base64 静默重解释（改 `Strict()`，新回归钉住诊断）。

- 验证：复核 5 项回归全部 FAIL→PASS（`review-overlay-rerun.txt`）；`go test -count=1 ./...` exit 0（16 包 ok）、`go vet` exit 0；`modules/resourcefs` 2 包通过；`cargo test --locked --all-targets` 130 通过/0 失败/1 既有 ignored；前端 **Node v24.19.0 下契约 191/191**、tsc 与 build exit 0（Node v22.22.2 的 190/1 是引擎差异，见台账）；HTTP 依赖边界无命中；`git diff --check` exit 0。新增回归中 5 项经「回退关键改动」实测修复前失败。

- 未做：**B-10**（SQL 归 store）只交付设计+计划，不做半截迁移；**B-16/B-20**、**R-05 剩余**、**B-11**、**R-13** 未开始。仍**未**重启/迁移/另起实例或数据目录，共享库仍 schema49。

- 相关产物：`internal/application/composition/{secrets.go,secrets_test.go}`、`internal/store/{pack_repo.go,read_pool.go,secret_production_chain_test.go}`、`internal/platform/{secretbox.go,secretbox_test.go}`、`internal/task/{task.go,supervision_regression_test.go,commit_authority_test.go}`、`internal/service/{import_service.go,publish_task.go,launcher_task.go,secret_production_chain_test.go,build_commit_authority_test.go}`、`cmd/server/main.go`

- 相关文档：[第二批 ADR](../decisions/ADR-2026-10-13-commit-authority-and-task-persistence-plan.md)、[缺陷台账](../issues/architecture-defects-2026-10-13.md)、[证据索引](../tests/evidence/batch2-2026-10-13/README.md)

- 下一步：按 ADR 的端口设计实施 B-10（task 保留状态机与执行语义，SQL/事务归 store，store 实现 task 声明的端口）；随后 B-16（导入重试恢复同一对象）与 B-20（发布 unknown outcome）；动态验收（旧凭据行升级、真实并发 pause/cancel、schema50 加载、真实安装/启动）需先取得共享环境授权。

# 第一批独立验收不通过（已被上一节覆盖） · 2026-10-13T20:33:14+08:00

用户要求检查完成情况。主Agent独立复核发现3组阻断并以5个补充测试复现：[复核报告](../tests/repair-completion-check-2026-10-13.md)。B-13生产及事务仓库丢加密adapter、B-12超时工作与重试重叠、B-18成功终态仍因心跳失权报错。已有9项task回归通过；当前locked解析与HTTP边界通过，Node24下191契约全部通过。整体架构重构仍未完成，第一批不能验收。

本轮只检查、写文档和保存fixture证据，未修生产代码、未重启/迁移/实游戏。下方“第一批完成”是此前执行会话的声明，被此次独立验收结论限定；执行会话继续实施前应先处理上述阻断。

# 当前第一批修复 · 2026-10-13T14:49:22+08:00

用户已授权开始修复（覆盖上一轮「仅审查、暂不修复」）；共享环境保护规则仍然有效：未重启、未迁移、未另起实例或数据目录，未提交或推送。实施与复核均由主Agent本人完成。

- 状态：第一批完成（源码实现 + 生产接入 + 自动测试），动态验收 pending（需用户当轮授权）

- 进展：修 **R-01**（`Cargo.lock` 缺 `windows-sys` 直接依赖边，locked 解析由退出101转0）、**B-01**（`task.NewHTTPAdapter` 只接受 composition 装配的 Queue，传输侧不能再建第二个队列）、**B-12**（每次 handler 调用带执行 deadline；panic 在 runner 内 recover 成不可重试 `task_panic`）、**B-13**（`platform` 成为密钥 owner，AES-256-GCM 信封 `key_version=2`，旧行可读、无密钥失败关闭）、**B-17**（幂等键纳入 kind 与包作用域）、**B-18**（一次执行只有一个终态 owner；取消改为带 owner+epoch 的 `cancelOwned`；`running` 按 epoch 记账）、**R-11 的一部分**（启动器安装/启动入队补 `PackID`，删包活动任务守卫重新可见）。顺带修 `service/launcher` 的 flaky 测试（PID 标记文件非原子发布 → tmp+rename + 父进程容忍空读）。

- 验证：`go test -count=1 ./...` 17 包全绿、`go vet` 干净、`modules/resourcefs` 2 包通过、`cargo test --locked --all-targets` 130 通过/0 失败/1 既有 ignored、`node --test` 契约 191 项中 **190 通过 / 1 项既有失败**（`catalog-regex-parity.test.mjs` 重复命名捕获组，与 Node 22 的 V8 语义变化有关，本批未改 web3）、`npm run test`（tsc）与 `npm run build` 退出 0、HTTP 依赖边界检查无命中、`git diff --check` 干净。10 条新回归测试全部实测「修复前失败、修复后通过」。

- 未做：**B-10**（task 包直接执行 SQL）与 **B-14**（业务提交权限）未改 —— 需要与 store 的持久化端口一并设计，不做半截迁移；**R-05 剩余、B-11、R-13** 未开始。`gofmt -l` 报的 2 个文件是本批之前就存在的文档注释重排差异，未改他人文件。

- 相关产物：`apps/server/internal/task/{task.go,http_adapter.go,ownership_regression_test.go}`、`internal/service/{task_api.go,launcher_task.go,launcher_task_pack_scope_test.go}`、`internal/application/composition/composition.go`、`internal/store/{pack_repo.go,pack_repo_secret_test.go}`、`internal/platform/{secretbox.go,secretbox_test.go}`、`internal/service/launcher/{launcher_test.go,process_windows_test.go}`、`launcherCore/Cargo.lock`

- 相关文档：[第一批 ADR](../decisions/ADR-2026-10-13-execution-ownership-and-secret-envelope.md)、[缺陷台账（逐条记五列）](../issues/architecture-defects-2026-10-13.md)、[证据索引](../tests/evidence/batch1-2026-10-13/README.md)

- 下一步：申请授权重启共享服务以完成动态验收（旧凭据行读取、真实队列 pause/cancel、schema50 加载）；随后继续 B-10/B-14，再按批次推进 F-10/F-11/F-16/B-09 与 F-01/F-02/F-03/F-05。

- 下方「当前审查已交付」及更早的记录为历史时点，其中「修复暂不进行 / deferred」已被本节覆盖。

# 当前审查已交付 · 2026-10-13T13:44:22+08:00

主Agent亲自完成三个模块架构、系统性bug与健壮性审查，本轮到此结束。[最终审查](../architecture/architecture-root-audit-2026-10-13.md) / [当前台账](../issues/architecture-defects-2026-10-13.md) / [交付记录](history/2026-10-13-primary-architecture-audit.md)。台账52稳定登记ID含已有源码改善的历史项，不能当成52个复现bug。

修复暂不进行，三个Luna均停止；没有新的用户指令不得派工、修源码/测试/依赖、改lock或重启/迁移。已有改动保留。审查文档/指纹验证通过不代表功能已验收；当前Rust manifest与lock不一致，locked/offline检查失败；源码50未加载共享schema49。

以下交接正文是历次历史记录，其中“审查继续/已授权/正在修复”均受本段最新范围覆盖。

当前范围覆盖此前实施安排 · 2026-10-13T09:30:49+08:00

用户最新指示：三模块架构、系统性bug及健壮性审查必须由主Agent亲自完成，不交Luna。审查报告交付后结束本轮，修复暂不进行。全部代理工作已停止、源码冻结、已有改动保留。当前40项只是初轮台账，不能宣布审查完成；继续读[主Agent审查](../architecture/architecture-root-audit-2026-10-13.md)。后文所有“已授权/下一批修复”仅为历史时点，未经新用户指示不得恢复。

当前架构重构 · 2026-10-13T08:51:17+08:00

第一依赖批次冻结源码已通过主AgentGo全仓tests/vet、Rust127通过/1既有ignored、web3 build和189契约。当前三个GPT-6 Luna模块代理已进入审阅后的第二批：统一资源投影/唯一发布与legacy读迁移、blobstore暂存预算与真实流式导入、launcher监督磁盘工作/安装恢复/Java要求。40项完整缺陷仍未关闭；共享服务只读核对仍PID35380/schema49，源码50未加载。详见[工作包](../architecture/architecture-implementation-workpackages-2026-10-13.md)、[首批验证](../tests/evidence/architecture-review-2026-10-13/integration/README.md)。下方未验证或未派工说法为历史时点。

当前架构重构 · 2026-10-13T02:28:13+08:00

三个GPT-6 Luna模块代理已按40项缺陷和D1-D5契约进入第一依赖批次；主Agent负责架构与验收。资源身份/发布门禁正在接入，启动器与后端已有局部实现报告，完整模块尚未验收。源码migration50约束经复核，共享服务仍为schema49旧代码，未重启/迁移；详见[模块工作包](../architecture/architecture-implementation-workpackages-2026-10-13.md)与[本批报告](history/2026-10-13-architecture-repair-first-batch.md)。下方未派工等说法为此前历史时点。

2026-10-13T02:08:50+08:00

第二轮补记：当前40项。已补齐兼容读取消费者、输入/解析复用与提交门禁的源码核对，并形成[五组架构判定](../architecture/architecture-judgments-2026-10-13.md)。具体缓存格式、完整查询替换和数值预算尚未验收；根问题的行为契约不再交给修复代理自行猜测。

[D1-D5](../architecture/architecture-judgments-2026-10-13.md) / [defects](../issues/architecture-defects-2026-10-13.md)

当前架构审查（2026-10-13T01:57:13+08:00）：用户明确先做架构判断和缺陷登记，再按模块派GPT-6 Luna并行修复。第一轮36项缺陷已记录，根问题与派工依赖尚需继续形成；未开始修复代理、未改运行代码或共享服务。真实只读基线显示分页约2ms、中文约260ms、拼音约959ms；37,523条ID/中文名Go实验构建约0.44s/保留堆约33MB，仅为局部可行性证据。优先阅读[架构缺陷台账](../issues/architecture-defects-2026-10-13.md)与[架构审查](../architecture/architecture-review-2026-10-13.md)。下方保留历史阶段。

当前索引性能处理（2026-10-13 01:31:19）：第二批真实完整索引555.479秒（9分15.479秒），输出对照通过，五分钟目标未达成。第三批依赖分组写入与首次插入完整元数据已通过Go测试/vet，未加载到共享服务，未做实包计时。文件与资源管理模块整体仍未完成。 [现状记录](history/2026-10-13-resourcefs-current-state.md)。

当前运行与能力复核（2026-10-12 21:43:54）：共享库49升级和完整检查已完成，前后端就绪；保留3个原包及bak。启动完整检查14m7.336s，性能仍未收敛。Luna新增文本编辑/保存及冲突/幂等处理，源码检查通过，尚待主Agent实际页面回归。自动资源发布/外部变化维护/Git构建等功能仍未完成。



正在加载（2026-10-12 21:26:16）：标准脚本已开始schema49升级/完整检查；server.exe PID28940（go父进程34396），启动2026-10-12 21:22:34.553，最近实测仍活跃；前端5271已就绪，后端尚未监听。脚本90秒观察退出1不表示后端终止，不再次起实例。



当前发布与执行隔离（2026-10-12 21:21:51）：发布写入改为数量/字节/时间分批；精确输出及输入不变时复用当前版本；连接替换保留配置。发现并修复同一worker重跑租约编号复用，schema49持久序号保护文件解析接受。源码检查通过，真实加载待标准脚本完成；完整FS-00至FS-07未完成。 [报告](history/2026-10-12-resourcefs-publisher-lease.md)。后面的48/待回归等描述为对应历史时点。



当前实际回归进展（2026-10-12 20:29:40）：共享库45→48升级、13次真实文件接口、改后整包构建及竹门图标/R/U页面回归通过；反向关系接口约109–110ms。全量构建17m23.787s，最近启动完整检查12m44.542s，性能与完整FS-00至FS-07仍未完成。 [报告](history/2026-10-12-resourcefs-runtime.md)。



当前索引维护进展（2026-10-12 15:27:12）：移动后保留旧路径事件为历史，并原子生成新路径观察/新序列，稳定文件ID不变；旧路径/删除后的排队任务安全退出。新路径资源ID重解析已验证。原生项目定义缺少发布投影已复现，完整文件/资源闭环仍未完成。 后端13包/vet、前端184项及构建通过。详见[阶段记录](history/2026-10-12-resourcefs-move-index.md)。下方保留历史时点记录。



当前目录接入进展（2026-10-12 14:39:46）：已有文件/目录可按需登记，稳定身份与观察事件原子提交；schema48保留旧序列/解析。项目目录界面每页20项，选中后登记/预览，目录右键新建子目录落地。自动检查和隔离浏览器通过；真实包、资源发布与Git/构建闭环仍未验收。 后端13包/vet、模块2包/vet、前端184项及构建通过。详见[阶段记录](history/2026-10-12-resourcefs-registration.md)。下方旧段落仅代表各自记录时点。



当前项目文件接入进展（2026-10-12 10:34:12）：统一项目文件客户端已覆盖八条现有端点，真实后端路由夹具与八项定向客户端测试落地；链路已按需读取，Provider常规全目录调用已移除。目录界面、既有文件登记、索引发布与文件/Git/构建闭环、真实包性能及新包验收尚未完成。 后端13包/vet、前端181项及构建通过；共享环境未起停/迁移，真实包未验收。详见[阶段记录](history/2026-10-12-resourcefs-file-client.md)。下方历史段落只代表各自记录时点。



当前详情接入进展（2026-10-12 10:01:35）：顶部多语言名/标签固定版本分页，进度物品名字/图标改用有限批次。后端13包、vet、模块2包、前端165项及构建通过；链路/Provider仍全量、进度来源加载与文件闭环仍未完成，真实包性能/完整模块未验收。详见[阶段记录](history/2026-10-12-resourcefs-item-details.md)。下方保留此前时点记录。



当前物品魔改进展（2026-10-12 09:44:07）：入口已按需分页/单条读取完整原生定义，无选中源定义的发布配方有真实持久正文身份。后端13包、vet、模块2包、前端162项及构建通过。界面时序、顶部详情/链路/Provider、正文GC及文件应用闭环未完成，真实包性能/完整模块未验收。详见[阶段记录](history/2026-10-12-resourcefs-item-edit.md)。下方保留此前时点记录。



当前侧栏接入进展（2026-10-12 09:13:44）：物品/配方侧栏每页20条，主列表/RU/侧栏共用窗口；产物完整搜索和右键单资源名称已接入。后端13包、vet、模块2包、前端159项及构建通过。链路/魔改/详情等和Provider仍依赖全量，性能/完整模块未验收。详见[阶段记录](history/2026-10-12-resourcefs-sidebar-reads.md)。下方保留此前时点记录。



当前配方接入进展（2026-10-12 08:52:12）：速览与R/U主页面已接固定版本分页，每页20条；配方展示数据、独立parser状态、提及及未支持配方查询已落地。13后端包、vet、模块/示例2包、前端157项与构建通过。H05远处旧链接定位、浏览器验证及H06仍待收敛；Provider仍读全目录，真实性能和完整文件模块未验收。详见[阶段记录](history/2026-10-12-resourcefs-recipe-reads.md)。下方为此前时点记录。



当前分页接入进展（2026-10-11 23:26:15）：网格/表格及筛选统计已接固定版本有界读取，最多保留 600 项；修正 item_model 契约错误并用真实后端路由回归。13 后端包、vet、前端 150 项及构建通过。H05/H06 未完成，Provider 仍读全目录；真实性能与完整模块未验收。详见 [阶段记录](history/2026-10-11-resourcefs-catalog-window.md)。下方保留此前时点记录。



## 当前接手进展 · 2026-10-11 22:45:52



目标已由用户恢复为 active。两项已复现缺陷修复并验证；快捷搜索与物品输入已接新查询。下一步 H04 网格/表格窗口与 H05/H06 迁移，完整目标尚未完成。详见[接手报告](history/2026-10-11-resourcefs-takeover.md)。以下独立复核的 paused、零调用者结论为历史时点记录。



# Project Handoff



## 独立进度复核 · 2026-10-11 22:23:25



[复核报告](history/2026-10-11-resourcefs-independent-review.md)：H01/H02/H03底座及H07文件HTTP有实质进展，实际页面仍下载全量。2396+233源码指纹与上轮一致；既有HTTP10项/缓存16项重跑通过，新增外部修改回归2子用例失败，另复现缓存字符数低估字节预算。未改运行代码，未启动/迁移共享栈，无真实性能/新包结论；当前两端口未监听，旧服务运行描述不代表现场。系统目标实测paused，机器记录据实校正，任务仍in_progress/partial/pending。下一步先修两缺陷，再优先实际按需页面接入；完整范围保留。



## 当前实施会话 · 2026-10-11 14:35:19



**先读[`capability-status.md`](capability-status.md)**：那份已整合成**唯一需要先读的交接文档**（能力清单／三个卡点／本轮收尾状态／**缺陷与未收口清单D1—D10**／下一步三个选项与各自需要什么授权／纪律／索引），本会话这一段以及下面各段是逐段的实施细节。**按用户指示以最小力度收口，本轮的机器可读状态收尾脚本`h07g7d-close.mjs`已写好但从未执行**，因此`state.json`落后一轮、没有本轮checkpoint（缺陷D1）；本轮的文档链与两道门禁（文档锚点81条0红、台账汇编56条0红35行）都是绿的。



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒；这个时刻是写这份文档链之前读的一次钟，各文档与各门禁产物的真实mtime由收尾脚本按盘登记。H07第七段·下之三做的是**契约「实现本契约所需的改动」第6条**——`apps/server/internal/httpapi`把八条项目文件端点接到service已有的八个方法上；第7条一个字没动，`apps/web3`一行未改。文件面：2个新增Go（`routes_project_files.go` 277行、`routes_project_files_test.go` 589行）＋`httpapi.go`**恰好一行**（`:120`的`registerProjectFileRoutes(mux, app)`，文件因此624行）＋文档若干；**没有新增migration**，`CurrentSchemaVersion`仍是44（`store.go:41`），实测0001—0044连续无缺号（44个文件、本轮新增0条）。**上一段（11:25:05）那三句话从本段起作废**：「`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`都不在树上」、「`mux.HandleFunc`共137条而路径含`project-files`的0条」、「`httpapi`生产`.go`里`project-files`字面量0个文件」——实测现在是**145条注册、其中8条指向项目文件**，`project-files`字面量落在httpapi生产`.go`的**1个文件**，`routes_project_files.go`在树上。**仍然成立的是另一半**：`apps/web3/src/api/projectFiles.ts`照旧不在树上，八条端点**没有任何前端调用者**。410`project_file_gone`的可达性因此第三次改写：「存储侧已到、传输层未到」（下之一）→「service侧已到、传输层未到」（下之二）→**对外可达**（本段，经`writeHTTPError`的第一分支，`:250-251`的`errors.As`在`:260`那个大switch之前）。



**handler不做任何需要磁盘或日志才能做的判断。**契约已经把「412/409/422各由什么事实决定」全判给service，所以这个文件只做三件事：把header、query、body读成契约点名的形状，交给那八个方法，把回来的东西经`writeError`翻出去；它对`writeHTTPError`那张switch的改动是**0个case**（`ErrProjectFile`开头的case 0条、handler里`project_file_gone`字面量0处）。handler自己只回答**结构性**拒绝：缺`If-Match`、`If-Match`不是带引号的64位小写十六进制、base64解不开，三种一律`service.ErrInvalidArgument`（`httpapi.go:320-321`→400`invalid_argument`，**不带`details`**——契约把每个码的`details`键表的唯一来源钉在service的构造器上，handler再填一份就是第二个真相源）。八条地址：`GET …/project-files`（`:25`，有界单层列表，`queryLimit(r,"limit",0)`在`:28`把「没传」当0交给service的默认20、把越界当-1交给service的400）、`GET …/changes`（`:38`）、`GET …/{entryId}`（`:50`，答案自己的`Revision`就是它回的ETag）、`GET …/{entryId}/content`（`:62`，只出字节：`application/octet-stream`＋`X-Content-Type-Options: nosniff`，`:82-85`的`If-None-Match`命中回空304）、`POST …/project-files`（`:94`，文件或目录都从这一条进）、`PUT …/{entryId}`（`:128`）、`POST …/{entryId}/move`（`:155`）、`DELETE …/{entryId}`（`:179`，204空体）。传输语义四条各有「另一种写法为什么不行」：指纹解析器另起`parseIfMatchFingerprint:215`而**不加宽**整数版`parseIfMatch`（`httpapi.go:182`原样保留）——同一个header名在内容与任务草稿那边寻址整数修订号，一个同时接受两种的解析器不报错、只会在下一次写入给出一个谁也想不到的412；`etagToken:231`只认引号对，裸值与`*`因此是400而不是一条调用方没要求过的precondition；`Cache-Control: private, no-store`由`projectFileNoStore:201-202`一处发出（字面量1次、调用7次）；写入回体一律是`projectFileWriteResponse{service.ProjectFileEntry; Reused bool}:196`（3处），把store算出的`reused`嵌进去而不另造形状，于是同一个条目在列表、元信息、写入三种答案里不可能有两套键名。DELETE的204没地方挂`reused`，`:184`把service仍然返回的那个bool丢掉——契约把这件事记为**定夺**而不是疏漏。



**这一段的中心主张被从两个方向证伪，第二道才是判据。**只证明「删掉整个文件会红」不够：那份红可能只是包编译不过，而包编译不过时十条传输测试一条也没跑过。所以另起一道——在第二份仓库临时拷贝里**只删`httpapi.go:120`那一行注册**，包照常编译，结果是**9 FAIL／1 PASS**（唯一还过的是纯解析器测试`TestProjectFileFingerprintIfMatchParser`，它不发请求）并发出**9个`"code":"not_found"`信封**（`h07g7d-unregistered-copy.txt`）。它同时抓出一个真疏失：覆盖面测试的负例分支原先断言一个**全树根本不存在的错误码`route_not_found`**——`fallbackEnvelopeMiddleware`（`httpapi.go:594-607`）只发`not_found`与`method_not_allowed`，那条断言在一棵实现正确的树上永远不会红，而一个永远不会红的断言等于没有断言；已改成`not_found`。第一道红是编译红：删掉整个`routes_project_files.go`得到`exit=1`、`[build failed]`、2行`undefined:`，首条正是`httpapi.go:120:2: undefined: registerProjectFileRoutes`（`h07g7d-routes-red.txt`）。两份临时拷贝都已删除，**仓库本身未被改动**。三处疏失按事实登记：上面那个发明出来的`route_not_found`；留在盘上的原始红（13:43:16，`h07g7d-httpapi-red.txt`）引用的是`routes_project_files_test.go:167`而当前文件里同一处是`:173`（差值是之后补的1行import与5行夹具），处理是按同一判据在临时拷贝里重演一遍（14:02）并原样保留原件；电池第一次是在**没有`MPACK_SHARED_DATA_DIR`**的情况下启动的，那份「只`stat`共享库」的快照会印成`present=no`，进程被中止（`TaskStop`报killed而子进程终止报错）、确认没有残留`go.exe`、删掉孤立的临时拷贝与Temp里的tee文件与误名的`h07g7d-service-red.txt`、把拷贝门禁的日志改名为`h07g7d-routes-red.txt`、把`tempCopy`的入参从门禁名改成不含空格的slug，重跑`exit=0`。**本轮的文档代价是一处插入推了行号**：`httpapi.go`多了`:120`那一行，其后每个锚点+1（`DomainError`从`:249-250`到`:250-251`、大switch从`:259`到`:260`、幂等422从`:273-274`到`:274`、cancel 408从`:286-287`到`:287`、整数版`parseIfMatch`从`:181-191`到`:182-192`），`h07g7d-doc-citation-repair.mjs`按6个键一次性改掉**15处**活文档引用（契约、接力手册、进度记录、HANDOFF各若干，任一键命中0次或整行命中数不为1即拒绝写盘）。**本文件「错误码收敛」那一条里引`httpapi.go:258/262`的两个兜底映射按事实没动**（不按行号引自己：本段插在文件顶部，那一行的行号已被本轮推过两次）：机械+1会把它落到一个`}`上，而实测HEAD版本里258是`switch {`、262是`case errors.Is(err, service.ErrImportUnsafeArchive):`，两边都不是「兜底映射」，所以那条引用在本轮之前就已经陈旧——纠正它是一次独立动作，不趁这次顺手改成另一个同样验证不了的样子。



回归10条**全部PASS／0 FAIL**（`ok mpackstation/internal/httpapi 2.061s`）：解析器`:149`、列表`:189`、元信息`:254`、正文与条件`:283`、创建与重放`:321`、保存`:381`、移动`:431`、删除后410`:482`（`:499`与`:504`各断言一次HTTP 410、`:501`断言`details.path`）、变更序列`:509`、覆盖面`:551`；整包无缓存`httpapi 25.518s`、`store 38.469s`、`service 67.228s`；后端全量`go test -count=1 -p 1 ./...`**13个包ok、FAIL 0**（httpapi 27.932s／store 38.056s／service 67.311s）；`go build ./...`与`go vet ./...`空输出；`gofmt -l`对本轮3个Go文件空输出；独立模块`GOWORK=off`测试2包ok＋vet空；两个Go模块`go mod verify`皆`all modules verified`；vendored原生匹配器4包ok＋1个no test files＋vet空；`apps/web3`契约测试**130/130**、`tsc --noEmit`与`tsc -b`空输出、`vite build` 3687 modules/6.90s（本段一行前端代码未动，这四道是全量纪律）。**没有跑`-race`**（本机cgo缺gcc，已登记），本段不声称竞态证据。命令门禁由电池脚本`h07g7d-gates.mjs`一次跑完（窗口14:29:56→14:35:19），电池的console（`h07g7d-battery-console.txt`）索引**23道spawned门禁＝20行带日志的命令（18道`exit=0`＋2道按形状验收的证伪红）＋3行快照**、`unexpected_failures=0`；文档门禁按设计不在电池里。**汇编出来的台账（`h07g7d-gates-summary.txt`）是35行、不是23行**——23是电池自己的口径，台账还收进了电池之外的四份日志（文档门禁最终那道绿、13:43那次红之后的绿、引用改号脚本、以及文档门禁的前两遍），按种类是2行索引＋21行gate＋4行快照＋5行保留的失败原件＋1行保留的中间绿＋2行按已落盘记录求值的断言；汇编脚本自己**56条断言0红**，其中两条是本轮新加的纪律：盘上34份`h07g7d-*.txt`无一无人认领（33份被台账持有、4份点名排除，含它自己那份输出），以及活文档里引用的每个数字（10条回归、9FAIL／1PASS、130/130、13个包ok、81条0红、44个文件、常量44、共享库size与mtime、后端2396、前端233、引用改号15处、HEAD、staged0）都先从对应日志里读回来再与文档比对，一处不符就红。源码指纹后端**2396**个文件：相对上一段`h07g7c`（2394）新增2＋改动1＝**恰好本轮声明的3个文件**，`not_declared_by_this_round`与`declared_not_in_delta`皆空；相对`h07g7b`（2391）新增5＋改动3（多出来的正是下之二那5个文件）；相对长程基线`h02d-icon-bytes`（2367）新增29＋改动10、其余**2357**逐字节未变，解释不了的**36条逐条归属到具名轮次**（认领的那一轮必须自己的记录里真持有该路径的哈希）、**归属不了0条**；前端**233**个文件相对两份基线改动／新增／移除全为0。工作树纪律：staged 0、HEAD`e683b07db64bce838964451e31f8267a0db4f3db`与分支未变、`git status --porcelain -uall`在快照是**3288**行。共享运行库仍只`stat`不打开：`mpackstation.db` size 9453961216／mtime 2026-10-08T11:08:05.468Z、wal 486460792／2026-10-08T18:15:09.794Z，那边仍是schema版本**39**，0040—0044五条迁移未在那里应用；本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由httpapi回归＋文档门禁证明，**不由任何运行时行为证明**——八条端点没有一次真实请求打过它们。登记扫描照旧不存在：07:14之前登记的行`entry_id`仍是`NULL`、既有目录在`project_file_directories`里仍没有行，真实包里的既有文件与既有目录仍然只能列出、不能按ID保存/移动/删除，因此**今天能被这八条地址服务的只有写入链路新登记的内容**。`If-None-Match`／304只在本段自己的测试里被证明，Linux/macOS无证据。无提交或推送、未编辑任何已应用迁移（0035—0044一字未动）、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。上一段那个把锚点钉在`httpapi.go:249-250`的文档门禁（`h07g7c-doc-anchors.mjs`）按它捕获时刻的意思保留不动，本段门禁反向断言「它现在必然落空」，因为那个插入确实把行号推了。**H07第七段·下之三不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成。**下一步顺序：第7条（`apps/web3/src/api/projectFiles.ts`的zod schema、夹具与一条`*-contract.test.mjs`契约测试）→登记扫描须先于真实包验收完成→起停共享栈做八条端点的运行时验收（需用户当轮明示）；再往后是目录递归（先定规模预算与中断恢复）、目录级批次意图、暂存残留与孤立blob回收、`outbox_events`的归宿（FS-07）、认识移动/删除的再索引队列、恢复判定的可重复收敛，以及把`../api/errors.md`里`idempotency_conflict`那行从409纠正到422。H04需用户当轮明示才开工。



**文档门禁三遍才绿，第一遍三条红里两条是门禁自己写错、一条是树上真缺陷。**首跑76条3红（原件`h07g7d-doc-anchors-first-attempt.txt`）。一条把「生产`httpapi`里只有一个文件出现`ProjectFile`符号」当判据，而本轮`httpapi.go`多的那一行正是`registerProjectFileRoutes(mux, app)`——它当然含这个符号，判据改成「恰好两个文件，且`httpapi.go`里唯一那次出现就在`:120`」。一条要求`route_not_found`在源码里一次都不出现，可它还在`routes_project_files_test.go:570`那句记录它不存在的注释里（`exists nowhere in the tree`），判据于是改成文档门禁一直在用的同一条规则：被推翻的说法只许出现在同一处推翻它的地方——出现恰好1次、在那个测试文件、那一行是注释；同一条检查还把`walk()`写在一个遍历顶层条目的循环体内，于是同一棵树被扫了N遍、一个文件报成`files=5`，而且它数的是文件、断言写的是出现次数。第三条是真缺陷，且不是本轮造成的：本文件「2026-10-08那一段的验证条目」链向`../tests/evidence/workbench-2026-10-08/go-vet-vcs-assets.txt`，该文件在`docs/`下任何位置都不存在，而同一行引用的另外三个（`go-test-`、`frontend-build-`、`frontend-contracts-vcs-assets.txt`）都在盘上；**本轮不改这条继承来的引用**（与「错误码收敛」那一条同一处理），改成按名字把缺陷钉住：死链恰好1条、恰好是那一条、三个同胞活着、`docs/`下同名文件0个。第二遍栽在自己造的`SyntaxError: Identifier 'unrefuted' has already been declared`上（新检查与后文交接窗口那条重名），那份console被同名重跑覆盖，按疏失登记；改名后第三遍77条0红，那份绿留在`h07g7d-doc-anchors-second-attempt.txt`；它与第二遍崩溃的console**同名**，所以被覆盖掉的是那份`SyntaxError`原件而不是绿的，按疏失登记。第三遍之后又量出一处同类缺陷：三份文档（进度记录2处、playbook 1处、本文件引自己2处）都按**绝对行号**引`HANDOFF.md`，而每一轮都在这个文件顶部插新会话段，这种引用必然被写它的那一轮自己推走——`:524`此刻实测已是`:538`、`:730`已是`:732`。五处全部改成内容定位符（「错误码收敛」那一条、「2026-10-08那一段的验证条目」），并把规则本身钉进门禁：1条禁令（活文档里`HANDOFF.md`或`本文件`后面不许跟`:数字`）＋3条断言（替代它的定位符在盘上真的存在）。**最终盘上那份`h07g7d-doc-anchors.txt`是81条0红**（比首跑多5条：死链检查拆成两条、HANDOFF行号禁令4条）。**另有一处门禁量不到、是逐行读才发现的**：进度记录本节最后那段「未验收与保留」原是上一段（下之二）那段的拷贝，只在前半插了一句反驳，尾部仍写着「下一步顺序：第6条→第7条」与「H07第七段·下之二不等于FS-02完成」，两处都已重写。一条门禁量不到的陈旧主张比一条量到的更值得记下来。



## 当前实施会话 · 2026-10-11 11:25:05



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒；这个时刻是写这份文档链之前读的一次钟，各文档的真实mtime由收尾脚本按盘登记。H07第七段·下之二做的是**契约「实现本契约所需的改动」第5条**——service的八个方法，以及那句「把`resourcefs`与store的哨兵翻译成`*service.DomainError{Status,Code,Message,Details}`，用`DomainError`而不是往`writeHTTPError`的大switch里加八个case」。第6、7条一个字没动。文件面：3个新增Go（`apps/server/internal/service/project_file_service.go` 1018行、`project_file_service_test.go` 795行、`apps/server/internal/store/project_file_service_ports_test.go` 197行）＋2处编辑（`project_file_journal.go` 415行、`project_file_identity.go` 375行）＋文档若干；**没有新增migration**，`CurrentSchemaVersion`仍是44（`store.go:41`），实测0001—0044连续无缺号（44个文件、本轮新增0条）。



八个方法按契约顺序落在`project_file_service.go`：`ListProjectFiles` `:194`、`GetProjectFile` `:258`、`ReadProjectFileContent` `:273`、`CreateProjectFile` `:309`、`SaveProjectFile` `:434`、`MoveProjectFile` `:481`、`DeleteProjectFile` `:569`、`ListProjectFileChanges` `:620`；四个写入方法各多回一个`reused bool`留给handler注进响应体。磁盘只经`projectBinding`（`:116`）→`boundProjectFiles`（`:149`，`:154`是`openBoundProject`那一句）→`Close`（`:144`）；`GetProjectFile`与`ListProjectFileChanges`不开句柄，因为它们不摸磁盘——这条对第5条措辞的说明已回写契约。**判据的次序是这一段的全部设计**：404还是410由`projectFileEntry`（`:170`）按顺序回答，先读活条目（`:174`）、读不到才读tombstone（`:181`），反了就把一个还活着的条目报成已消失；410的`DomainError`构造在`:988`。翻译表`projectFileFailure`（`:836`）只翻不需要额外事实的哨兵，`ErrPath`与`ErrConflict`两族必须由宿主查清后回答，靠`parentState`（`:722`，先`Root.ListDirectory`再`Root.Revision`，把`requireDirectory`那一个哨兵的三种磁盘形状分开）、`occupation`（`:708`）、`pendingOn`（`:697`）、`replayWrite`（`:671`）、`writeFailure`（`:748`）、`moveFailure`（`:792`）六个助手。目录创建（`createProjectDirectory` `:348`）用`ProjectFileDirectoryByOrigin`（`:350`）读回幂等凭证、用`RegisterProjectFileDirectory`（`:370`）落行。



service要的这些事实store当时没有，所以本轮给store补了四个字段与两个端口：`ProjectFileEntryRecord.Size`、`ProjectFileChangeRecord.CreatedAt`（序列读取`:382`的SELECT因此多了`c.created_at`）、导出的`ProjectFileJournal.UnfinishedPathsOn`（`:131`，`:143`那条current读取是它的内部依赖）、`Repository.ProjectFileDirectoryByOrigin`（`:209`）。**这两处插入把行号推了，于是本轮付了「引用钉原文」的代价**：`project_file_identity.go`的`:237→:249`、`:304→:316`、`:314→:326`，`project_file_journal.go`的`:232/:236→:251`、`:253→:268`、`:354-358→:369`、`:362/:363→:378/:379`、`:382-391`与`:390-399→:398-415`（注释`:398`、函数`:406`、查询`:411`）。`h07g7c-doc-citation-repair.mjs`按12个键一次性改掉**29处**引用（每处整行替换或`split/join`交换，任一键命中0次或任一行命中数不为1就拒绝写盘），日志`h07g7c-doc-citation-repair.txt`点名三个文件（契约、接力手册、进度记录）；`h07g7c-doc-claim-repair.mjs`再改契约里**5处**已经变成假话的主张（`RegisterProjectFileDirectory`的「零调用者所以目录表是空的」、`ListProjectFileChanges`的「已实现但今天零调用者」、410的「对外这一档仍到不了」、已知缺口第1条与第8条各自的「仍然成立的一半」）。



**「端口零调用者」这句话从本段起作废。**上一段（下之一，08:58:30）写的是「这个新端口在生产里零调用者」，那是当时的真话；现在`ProjectFileEntryByID`、`ProjectFileGoneByEntryID`、`RegisterProjectFileDirectory`、`ProjectFileDirectoryByOrigin`、`ProjectFileIdentitiesByPaths`各有唯一一个生产调用者，就是`project_file_service.go`，门禁因此把断言**反过来钉**（除定义文件与服务文件之外命中0个文件），并把`INSERT INTO project_file_directories`钉回1处（仍是注册端口内部那一条）。410的可达性也跟着改写：service侧已构造，**对外仍到不了**——本轮实测`apps/server/internal/httpapi`下的生产`.go`里`project-files`字面量0个文件、`ProjectFile`符号0个文件、`mux.HandleFunc`共137条而路径含`project-files`的0条、`writeHTTPError`里`ErrProjectFile`0行，`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`都不在树上（`DomainError`仍是大switch之前的第一分支，`:249-250`，所以本轮确实没有新增case）。登记扫描照旧不存在：07:14之前登记的行`entry_id`仍是`NULL`，既有目录在`project_file_directories`里仍没有行，所以真实包里的既有文件与既有目录仍然只能列出、不能按ID保存/移动/删除。



测试先行的红留在盘上且可复现：`h07g7c-service-red.txt`是在仓库的一份临时拷贝里把`project_file_service.go`删掉后跑出来的（`exit=1`、`[build failed]`、10行含`undefined`其中4行是`undefined:`形态，头一条是`project_file_service_test.go:90:86: undefined: ProjectFileEntry`），**仓库本身未被改动**，临时目录已删。落盘次序按五个文件的mtime实测：`project_file_journal.go` 09:48:49、`project_file_service_ports_test.go` 09:50:53、`project_file_identity.go` 09:51:03、`project_file_service_test.go` 10:21:53、`project_file_service.go` 10:22:28。**测试先行只在service那一半立得住**：那边测试早于实现35秒，且有上面那份可复现的红；store那一半是混的——`UnfinishedPathsOn`与`ProjectFileChangeRecord.CreatedAt`在journal里早于它自己的测试104秒，`ProjectFileEntryRecord.Size`与`ProjectFileDirectoryByOrigin`在identity里晚于测试10秒，而本轮**没有store侧的红日志**，那两个端口与两个字段只有定向绿证明。实现后：store定向5条`--- PASS`／0 FAIL／0 SKIP（`h07g7c-store-focus.txt`），service定向`-run ProjectFile`**14条`--- PASS`／0 FAIL／0 SKIP**（新8＋既有同族6，这个14由门禁从文件里数出来：`project_file_service_test.go`声明8条、service包内名字含`ProjectFile`的测试声明共14条），包行`ok mpackstation/internal/service 2.575s`；整包无缓存`store 33.455s`、`service 60.758s`、`httpapi 17.794s`；后端全量`go test -count=1 -p 1 ./...`**13个包ok、FAIL 0**；`go build ./...`与`go vet ./...`空输出；`gofmt -l`对本轮5个Go文件空输出；独立模块`GOWORK=off`测试2包ok＋vet空；两个Go模块`go mod verify`皆`all modules verified`；vendored原生匹配器4包ok＋vet空；`apps/web3`契约测试**130/130**、`tsc --noEmit`与`tsc -b`空输出、`vite build` 3687 modules/5.68s（本段一行前端代码未动，这三道是全量纪律）。**没有跑`-race`**（本机cgo缺gcc，已登记），本段不声称竞态证据。



命令门禁这一轮**改成一份电池脚本`h07g7c-gates.mjs`一次跑完**——前几轮那句「不是一份电池一次跑完」到本段不再成立，写在这里是为了不让旧说法被当成新的。区别只在启动方式：电池内部把每道门禁当作独立进程spawn，各写自己那份以 lone `exit=N` 结尾的日志，所以台账仍由`h07g7c-gates-summary.mjs`逐份日志重读汇编，每行`detail`是解析出来的而不是手抄的。电池那23行（**19道pass/fail门禁全部`exit=0`**＋3行快照＋1行预期的红）`unexpected_failures=0`，其中22行落盘时刻实测`10:39:19→10:43:51`，第23行是迁移连续性快照——它那份解析器在10:44:37被留在盘上、修好后10:45:25重跑覆盖了同一个文件。文档门禁按设计不在电池里（电池跑的时候文档链还没写完），它的绿与它自己那两遍红另成三份工作。台账是**30行＝27行带日志的命令（20道`exit=0`的pass/fail＝电池的19道＋文档门禁那道绿；3行快照；4行保留的失败原件）＋3行按已落盘记录求值的断言**，并且汇编脚本自己核对盘上`h07g7c-*.txt`是否全被记账（`unaccounted=0`，被点名排除的是5份工具console＋7份脚本自己落盘的输出）。这条自检第一版**把自己写死了**：它没把台账自己那份`.txt`算进排除表，所以第二次跑就把自己的输出报成无人认领并以`exit=1`拒绝——那份失败原件`h07g7c-gates-summary-selfcheck-caught-own-output.txt`留在盘上。这是本轮第6处脚本自身的毛病（前5处：电池首跑`ReferenceError`、把自己的崩溃记成预期的红、Windows的`.cmd`垫片不能spawn、迁移快照首版解析器、文档门禁首版钉错的行），改的都是记账规则而不是「不许有无人认领的日志」这条纪律。四行保留的失败：test-first那道红；迁移连续性快照的**第一版解析器**——它`exit=0`却报出`constant_decl_line=38 const=`（把文档注释行当成了常量声明行，`replace(/\D/g,'')`给出空串），改成只认`^const CurrentSchemaVersion = \d+$`且找不到就抛，红原件`h07g7c-migration-continuity-defective-first-parser.txt`；文档门禁的第一遍（78条里5条败，其中**一条是门禁自己钉错了行**——把`CountPending`的SELECT钉在`:406`而那里是函数签名，实测在`:411`，改的是检查；另外四条是文档还没同步）；第二遍79条里4条败，全是文档没同步，改的是文档。电池自己的三处脚本毛病按疏失登记：`h07g7c-gates.mjs`第一跑`ReferenceError: spawnSync is not defined`（`node --check`只测语法，测不出未定义标识符——这条教训值得留着：**语法检查不是可运行性的证明**）；同一跑把脚本自己的崩溃（`exit=-1`、`undefined-symbols=0`）记成「预期的红」，于是红的判据收紧成必须同时满足`[build failed]`＋`undefined`≥1＋日志不含harness/spawn错误，否则算意外失败；Windows上`npx`/`npm`的`.cmd`垫片不能被spawn（CVE限制后的EINVAL），web3三道因此改成直接`node node_modules/typescript/bin/tsc`与`node node_modules/vite/bin/vite.js build`，并在台账里写明这是同一`build`脚本的两个程序而不是npm包装器。`%TEMP%\mpack-data`的路径在node里不是`/tmp`，共享库那道只读`MPACK_SHARED_DATA_DIR`环境变量、猜不出来就拒绝。**这两跑崩溃的第一份console没有被单独留在盘上（它随后被重跑覆盖），只按事实登记这一条疏失。**



**收尾自己两遍才绿，两遍的红全是它自己的毛病，按本轮第7、8处登记。**第一遍40条断言里6条红。三条错在键空间：`h07g7b`、`h07g7c`、`h02d`三份指纹记录各自的`key_style`字段就写着「path.relative against the repository root (backslashes on this machine)」，脚本却拿正斜杠路径去查，于是delta报成「新增5、改动0」、`go.mod`/`go.sum`报成「无人持有」、本轮那3个新Go被当成需要归属给别人的遗留——一个键空间的错能让三条独立断言一起说谎，这是本轮最值得留着的一条教训。**最要紧的那条不是检查写错，是主张写错**：它把「test-first那道红的时刻早于本轮最新代码文件」写成断言，而实现`10:22:28`落盘、红`10:39:19`是从仓库临时拷贝里删掉实现复现出来的，那句话在写下它的时刻就是假话；它若通过就会被抄进`state.json`，于是这段文档此刻写的是一句被脚本自己拒掉的假主张。一条错在把文档里「用引号点名旧说法并在同一句里推翻它」当成违规——本段必须能点名那句被推翻的话，判据改成那句话必须在同一句里带着推翻它的词。一条把`added===52`钉死，钉住的却是收尾脚本自己每跑一遍就会改写的文件数，于是改成钉登记的3196行与差集算术本身。第二遍41条只剩1条红：它以为`modules/resourcefs`带一份`go.sum`，实测两个独立模块的`go.sum`都不在树上（require全走本地`replace`路径），最终按树上真实存在的4个manifest逐字节比对，并另外断言那2份`go.sum`既不在树上也不在指纹记录里。第一遍那份拒写的JSON被第二遍覆盖了，只有它的console`h07g7c-close-first-attempt-refused.txt`留在盘上，按疏失登记而不是补一份看着像原件的东西。最终一遍**44条断言、0条红**，`state.json`的checkpoint写成`cp-2026-10-11-h07-service-project-file-methods`，载体任务的证据70→74条、`related_files`201→211，文档门禁在收尾里重跑一遍79/79/0（`h07g7c-doc-anchors-inside-close.txt`）。收尾对代码树只读：不构建、不测试、不开库、不stage。**这一段没有把任何任务的验收状态改成通过**，载体任务仍是`partial`。



**收尾之后还有一份补记（`h07g7c-post-close-addendum.mjs`），它自己三遍才绿；第9、10、11处就是这三遍里量出来的，前两遍同样是拒写而不是错账。**先说它抓到收尾的一处读数：收尾那条工作树断言的detail里印着`distinct_now=undefined`——同一行的条件问Set取`size`（判据没有错），detail却问同一个Set取`length`，于是记录里那一格不携带任何信息。补记不引用那一格，改成自己重算「无重复」这条算术（此刻`git status --porcelain -uall`的3257行去重后仍是3257、`state.json`登记的3253条也无重复、3253＋补记这一系新增的4条＝3257），这是第9处，登记的是一格读数而不是任何标准。第10处是补记自己第一遍拒写：文档门禁那条断言从它的日志里读出三个数（total、pass、fail）却去问第四个下标，`gateCounts[3]`永远是`undefined`，于是79/79全绿的门禁被它读成不合格——改成同时断言「读出的确实是三个数、pass等于total、fail为0」。第11处是第二遍拒写：那条重新定位锚点的断言把九个方法名塞进一条alternation，再交给只回第一处命中的`lineOf`，于是`projectFileEntry`所在的`:170`把其余八个都遮掉，报出8条「锚点未命中」——它量的是自己那条检查而不是树；改成一条锚点一条正则，并且双向断言（12条正则所在的行必须都在记录里，记录里的12行也必须各有正则命中）。两遍的`h07g7c-post-close-addendum-refused.json`与它的console都写在同一个名字上、后一遍覆盖前一遍，盘上只留得下第二遍那份原件，第一遍那条只能按名字与读数留在这里。最终一遍**20条断言、0条红**：两份指纹记录里2394＋233个路径逐个重新打开求哈希（漂移0）且按记录自己的选取规则当场重算仍相等；`state.json`逐字节往返一致、checkpoint未变、载体任务证据74→75、`related_files`211不变、验收状态仍`partial`；**收尾那句主张里的9个工作树数字被逐个从它自己那份记录的字段读回来对上，连「登记的那3196行」也是从主张文本里读出来的而不是这里手抄的**——这条「一份记录与它自己的主张不许各说各话」的检查是本段新加的；台账在这里重跑一遍仍是30行＝20道`exit=0`＋3行快照＋4行保留的失败原件＋3行断言、盘上`.txt`无一无人认领；文档门禁在最后一笔文档改动之后重跑79/79/0且此刻没有一份活文档晚于那一次读取；12条锚点双向命中；第6、7条前置仍不在树上（137条`mux.HandleFunc`里含`project-files`的0条）；共享库仍只`stat`（size 9453961216、mtime 2026-10-08T11:08:05.468Z与收尾记录一致）。补记对代码树只读：不构建、不测试、不开库、不stage，写出的只有`state.json`里那一条证据、`read_first`的一处追加与它自己那份记录。它之后文档链又改了（就是把这三处登记进来），所以门禁还有一次更晚的重跑，那份日志单独叫`h07g7c-doc-anchors-after-addendum.txt`、不去覆盖补记读过的那一份。**给下一段留一份点名清单**：`state.json`登记的3257行清单是补记那一刻写的（它先测工作树、之后才写自己的记录，所以记录本身不在清单里），此刻清单之外落盘的只有两份——`h07g7c-post-close-addendum.json`与`h07g7c-doc-anchors-after-addendum.txt`（补记自己的`.mjs`、console、`-refused.json`与收尾那份记录都已在清单里，消失0条），下一段的收尾要按名字放过这两份而不是靠`h07g7c`前缀概括——上一段就是这样被五份「登记之后写的」文件绊过一次。



源码指纹后端**2394**个文件：相对上一段`h07g7b`（2391）新增3＋改动2＝**恰好本轮声明的5个文件**，`not_declared_by_this_round`与`declared_not_in_delta`皆空；相对`h07g7a`（2389）新增5＋改动4（含下之一那3处编辑与2个新增）；相对长程基线`h02d-icon-bytes`（2367）新增27＋改动9、其余2358逐字节未变，解释不了的**31条逐条归属到具名轮次**（认领的那一轮必须自己的记录里真持有该路径的哈希，报告里点名是哪几轮；10条被两轮以上同时认领，都成立），**归属不了0条**；前端**233**个文件相对两份基线改动／新增／移除全为0。工作树纪律：staged 0、HEAD`e683b07db64bce838964451e31f8267a0db4f3db`与分支未变，`git status --porcelain -uall`在10:43:51那次快照是**3226**行；收尾在写下它自己那几份文件之前另取一次，与`state.json`登记的那份清单按固定宽度切掉状态列后逐条比：**消失0条**，新增的每一条都点名成三类——本段自己的（3个新Go、本轮报告、`h07g7c`前缀的证据文件）、上一段收尾在自己登记工作树之后又落盘的那几份、以及外人（实测0）。这三个数是收尾脚本按盘算出来的，先写进它自己那份记录与`state.json`、之后才抄回这里（写下这段之前文档里并没有它们）：`state.json`登记的清单是**3196**行，收尾在12:41:03取到的`git status --porcelain -uall`是**3253**行，新增**57**条里**52**条属于本段、**5**条是上一段收尾在自己登记之后落盘的写、外人**0**条、消失**0**条、无重复路径；相对电池10:43:51那次3226行的快照净增**27**行。钉住这三个数本身没有意义——收尾脚本每跑一遍就会改写它们，所以它钉的是登记的3196行与差集的算术。共享运行库仍只`stat`不打开：`mpackstation.db` size 9453961216／mtime 2026-10-08T11:08:05.468Z、wal 486460792／2026-10-08T18:15:09.794Z，那边仍是schema版本**39**，0040—0044五条迁移未在那里应用；本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储与服务回归＋文档门禁证明，不由任何运行时行为证明；Linux/macOS同样没有证据，`directory.go`的递归与保留名、链接位置语义仍只有Windows/NTFS背景。无提交或推送、未编辑任何已应用迁移（0035—0044一字未动）、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。上一段那句「410在存储侧已到、传输层未到」被本段推进为「**service侧已到、传输层未到**」；`h07g7b-doc-anchors.mjs`里钉在`:304`/`:314`/`:236`的三条锚点按它捕获时刻的意思保留不动（本段门禁反向断言那三条现在**必然落空**，因为文件确实移动了——留着一个会红的旧脚本比改出一个不自证的脚本更诚实）。**H07第七段·下之二不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成。**下一步顺序：第6条（`routes_project_files.go`＋带引号64位小写指纹的`If-Match`/`ETag`＋`Cache-Control: private, no-store`＋把`reused`注进响应体）→第7条（`apps/web3/src/api/projectFiles.ts`的zod与契约测试）→登记扫描须先于真实包验收完成；再往后是目录递归（先定规模预算与中断恢复）、目录级批次意图、暂存残留与孤立blob回收、`outbox_events`的归宿（FS-07）、认识移动/删除的再索引队列、恢复判定的可重复收敛，以及把`../api/errors.md`里`idempotency_conflict`那行从409纠正到422。H04需用户当轮明示才开工。



## 当前实施会话 · 2026-10-11 08:58:30



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第七段·下之一做的是**上一段明文禁止拖到实现段再临场决定的那件事**：契约「已知缺口」第8条——删除把携带ID的条目行一起删掉，于是契约承诺的410`project_file_gone`到不了。本轮选定**保留410**，唯一理由是那个状态码已经写进契约错误表并被前端契约引用，把它并进404等于拿一个已发布的语义去迁就实现缺口。落法不给删除新建第二张表，而是给它本来就留下的那条记录补身份（`0041:7`写着删除意图表「doubles as the tombstone record」）：新migration`apps/server/internal/store/migrations/0044_project_file_delete_entry_identity.sql`只做三件事——可空`entry_id`（`:7`，named CHECK 1—128，形状照`0043:48`）、一条**故意不唯一**的查找索引`(pack_id,root_id,entry_id,created_at,id)`（`:12`）、写一次不可改的触发器（`:15-17`，与`0043:53-55`同一条只放行「`NULL`→值」的例外）。`CurrentSchemaVersion`由43推到44（`store.go:41`），当前代码schema 44、实测0001—0044连续无缺号（44个文件、本轮新增1条）。本轮文件面：1份migration＋1份新测试＋3处编辑（`store.go`、`project_file_delete.go`、`project_file_identity.go`），文档5份（契约、接力手册、进度记录、本接力入口各改，另新增1份阶段报告）；**八个端点、service方法、前端调用者仍然一条都没有**，这个新端口在生产里零调用者，所以对外也仍到不了410。



索引不唯一不是妥协，是本轮把ID规则的后果第一次测清楚的结果：`projectFileEntryID`掺的是路径与**首次登记那一刻**的内容版本，同一路径删掉再用**逐字节相同**的内容重建，两个输入都没变，同一个ID因此合法地第二次出现，两次合法删除必须各留一行——`TestIdenticalRecreationAfterDeleteReturnsTheSameEntryID`钉住这件事并断言查找报最新那条。**由此410的判据必须是有序的**：service先查活条目，查不到才查tombstone；顺序反了就把一个还活着的条目报成已消失。这句判据写进了契约的错误表与DELETE段落，因为它是接口语义而不是实现细节。写入点在`FinishDelete`：条目行删掉（`store/project_file_delete.go:147`）之后、同一事务里把`:128`从`entryAt`读到的ID以`entry_id=COALESCE(entry_id,?)`写上（`:161`），`nilIfEmpty`保证登记于铸造落地之前的行不会在被删除那一刻凭空获得一个身份；读端口`Repository.ProjectFileGoneByEntryID`（`store/project_file_identity.go:314`，记录类型`:304`）只认`status='complete'`、`ORDER BY created_at DESC,id DESC LIMIT 1`。保留策略沿用0041自己写明的两条：未决意图不许擦掉（`0041:45-47`），已完成的tombstone随根目录级联退出——根都没了就没有ID空间可回答410，本轮不新增任何清理任务。



测试先行的红留在盘上且可复现：`project_file_delete_identity_test.go`四条先败在`f.repo.ProjectFileGoneByEntryID undefined`（`h07g7b-store-red.txt`、exit=1），实现后4/4`--- PASS`／0 FAIL／0 SKIP，`internal/store`全量44.046s ok。命令门禁一道一道分开跑、台账由`h07g7b-gates-summary.mjs`从盘上重读汇编，所以每行`detail`是解析出来的而不是手抄的：**16道pass/fail门禁全部`exit=0`**（store定向、store全量、`go build`、`go vet ./...`、后端无缓存`go test -count=1 -p 1 ./...`13个包ok、`gofmt -l`对4个改动Go文件无输出、独立模块`GOWORK=off`测试与vet、两个Go模块`go mod verify`皆「all modules verified」、vendored matcher测试与vet、`apps/web3`契约测试130/130与`tsc --noEmit`与生产构建7.35s——本段一行前端代码未动，这三道是全量纪律）、2行快照（工作树、迁移连续性：44个文件、无缺号、常量44、本轮新增1条）、4行保留的失败原件（test-first那道红，加文档门禁的三遍红——四处**过宽**的断言，改的都是检查本身：一，把「生产Go里出现`project_file_gone`字样」当违规来数、实测命中的全是引用契约的注释（生产Go 1处：`project_file_delete.go:158`；连本测试文件头共2处），于是改成禁止被引号包住的Go字面量，「状态码还没有发射点」这个要求一个字没变，这条红留在`h07g7b-doc-anchors-red-docs-not-synced.txt`，那一遍里其余五条红（四份活文档还没同步＋本轮阶段报告当时还不存在）是门禁说对了话、改的是文档；二，把「文档别把43说成当前值」做成整文档扫数字会报出合法的历史句子，于是改成按文档点名引用本轮的migration＋只对**生活接力段**开窗，抓到它的那一遍日志被后一遍覆盖、盘上只剩改后的形状；三，接力段窗口从文件头数30行，因而继承了上一段那句当时为真的「仍是43」，于是改成在两份「## 当前实施会话」标题之间取，红原件留在`h07g7b-doc-anchors-red-fixed-line-window.txt`；四，同一条接力段检查是第三处的镜像：窗口收紧之后，本段要在接力段里引用那句被推翻的话来记录这次纠正，却被「这类字样一律不许出现」打死，于是改成按出现处判定——每一处提及必须在同一处文字里被推翻标记覆盖，裸一句「常量是43」照样打红（绿的那一遍在现状上实测mentions=1／unrefuted=0，一个永远不会红的断言不值得写进门禁），红原件留在`h07g7b-doc-anchors-red-quoted-refutation.txt`）；台账由此是**25行＝22行带日志的命令（16 pass/fail全部`exit=0`＋2快照＋4保留失败）＋3行按已落盘记录求值的断言**，那22份日志的落盘时刻由台账逐行登记（起点实测08:40:59，最后落盘的是文档门禁自己那份绿日志），盘上没有更早起始时刻的产物所以本段不宣称更早的窗口。源码指纹后端**2391**个文件：相对上一段`h07g7a`（2389）新增2＋改动3＝**恰好本轮声明的5个文件**，`not_declared_by_this_round`与`declared_not_in_delta`皆空；相对长程基线`h02d-icon-bytes`（2367）新增24＋改动9、其余2358逐字节未变，解释不了的28条（改动8＋新增20）逐条归属到**具名**的更早一轮，认领那一轮自己的记录必须真持有该路径的哈希、**归属不了0条**；前端**233**个文件相对两份基线改动／新增／移除全为0。收尾脚本自己红了五遍才写下去，五遍红的都是它自己的测量：把长程基线遗留的归属依据手抄成两轮记录（28 条里 20 条无人认领，改成除本轮之外的全部后端指纹记录，并要求认领的那一轮自己持有该路径的哈希、报告里点名是哪一轮）、取退出码时读到日志里被某条断言引用的那句 `exit=0`（改成只认独占一行且取最后一处的 `exit=N` 标记）、把两个代码文件各自的落盘分钟记串了位（按盘实测改正，08:41:55 是 `project_file_delete.go`、08:42:12 是 `project_file_identity.go`，而 08:42:31 属于它的测试，四个分钟因此变成五个）、要求五份文档都晚于那个时钟读数（API 契约 08:51:42 写在读数之前，改按两种时刻分别衡量：四份接力文档晚于读数，契约晚于它描述的那批代码而早于读数）、以及用 `\w+` 去切 porcelain 的状态列（切不掉未跟踪条目的 `??`，本段自己的迁移、测试与报告被说成外人；改成按固定宽度切列，两边同一个函数）。每一次拒绝都发生在写 `state.json` 之前，状态文件没有被半写过。按疏失登记：五份失败记录同名、后一遍覆盖前一遍，盘上只剩最后一遍的完整断言表，控制台日志同样被覆盖了五次。最终那一遍 41 条断言 0 败（`h07g7b-close-console.txt`、exit=0）。



未验收与保留：登记扫描仍不存在（07:14之前登记的行`entry_id`仍是`NULL`、`project_file_directories`仍是空表且登记端口零调用者），真实包里的既有文件与既有目录照旧只能列出、不能按ID保存/移动/删除；契约前置第5—7条（service八个方法、`routes_project_files.go`＋十六进制版`parseIfMatch`、web3的zod与契约测试）未动，137条已注册路由里指向项目文件的仍为0条，`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`都不在树上，`apps/server/internal/httpapi`下的`.go`里把`project-files`字面量写出来的为0个文件（本轮实测，不是继承）。上一段那句「契约承诺的410今天不可达」被本段取代为「存储侧已到、传输层未到」；`h07g7a-doc-anchors.mjs`里那条把常量钉在43的锚点按它捕获时刻的意思保留不动（改它会让脚本与自己留下的日志不一致），本段的门禁是新写的`h07g7b-doc-anchors.mjs`。工作树纪律：staged 0、HEAD`e683b07db64bce838964451e31f8267a0db4f3db`与分支未变，`git status --porcelain -uall`在电池快照是**3176**行（相对上一段登记的3156行多20条，其中一部分是上一段收尾自己写下的产物，本段自己产生的每条路径在收尾记录里逐条点名归属）。`-race`本机不可用（cgo需gcc），本段不声称竞态证据；共享运行库仍是schema版本**39**，0040—0044五条迁移都未在那里应用，本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），因此这一段由存储回归与文档门禁证明，不由任何运行时行为证明；Linux/macOS同样没有证据。无提交或推送、未编辑任何已应用迁移（0035—0043一字未动）、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。**H07第七段·下之一不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成。**下一步顺序不变：service八个方法→`routes_project_files.go`＋十六进制`parseIfMatch`→web3的zod与契约测试；登记扫描须先于真实包验收完成；再往后是目录递归（先定规模预算与中断恢复）、目录级批次意图、暂存残留与孤立blob回收、`outbox_events`的归宿（FS-07）、认识移动/删除的再索引队列、恢复判定的可重复收敛，以及把`../api/errors.md`里`idempotency_conflict`那行从409纠正到422。H04需用户当轮明示才开工。



## 当前实施会话 · 2026-10-11 07:33:50



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第七段·上落地的是**契约前置第1条剩下的那一半**——「首次登记时按本文规则铸造」——外加寻址与登记端口，不是端点：本轮新增2个Go文件（`apps/server/internal/store/project_file_identity.go`、`project_file_identity_test.go`）、改2个Go文件（`project_file_journal.go`、`project_file_rename.go`）、改3份文档（契约、接力手册、进度记录），**没有新增migration**（0043的形状本来就够，缺的是把ID真写进去的人），`CurrentSchemaVersion`仍是43，八个端点、service方法与前端调用者一条都没多。产出实测：12道定向store用例逐个`--- PASS`、0FAIL、0SKIP，身份端口五个＋两个ID生成器落地，四条生产写入点里两处（journal的upsert、rename的重插）现在带`entry_id`列。



铸造点在写入完成那句upsert里（`project_file_journal.go:236`），冲突分支写`entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`：同一句同时做到「改写只换内容版本不换身份」、「不违反0043:54那条`WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`」（它只放行「空值填一次」这一步），以及一条扫描还没触及的`NULL`行会在它下次被写入时自愈。移动那句（`project_file_rename.go:210`）**不**铸造，只把`:58`读到的原行ID带到新路径，原行没有ID就仍写`NULL`（`nilIfEmpty`）——一次移动顺手造身份，等于让「未登记」这个事实悄悄变成「已登记」。ID规则就此定稿并写回契约：文件侧`pfile`掺入**首次登记那一刻**的`revision`（`project_file_identity.go:56`），理由只有一个——同位置删掉再用不同字节重建必须拿到新ID，不该让客户端握着一个指向已消失字节的旧ID；目录侧`pdir`只掺`root+path`（`:62`，导出为`NewProjectFileDirectoryID`），目录没有字节也就没有版本可掺，同时让`POST`与将来的登记扫描共用一个函数而不留两套口径。端口五个：`ProjectFileEntryByID`（`:87`）、`ProjectFileDirectoryByID`（`:116`）、`ProjectFileDirectoryByPath`（`:127`，按折叠过的`path_key`命中并报回存储时的拼写）、`RegisterProjectFileDirectory`（`:140`，同键同载荷重放返回原行、同键异载荷冲突、一键指两行按歧义拒绝、路径被文件占位映射成`ErrProjectFileDirectoryConflict`而不是把驱动消息透出去）、`ProjectFileIdentitiesByPaths`（`:237`，一页两条查询、上限500条路径、按请求拼写作键）。



本段测出四条事实，都留了痕。一，`indexed`不能用手工插入的解析行证明：0036的`project_file_parse_input_guard`会连`parse_run_inputs`与那条`succeeded`的`parse_runs`一起查，手造的假权威直接被拒（红是`constraint failed: project parse input mismatch (1811)`），测试因此改用真实发布器`newProjectParseFixture`＋`PublishFile`——教训是**不要在身份测试里造第二套解析台账**。二，移动只把`status='pending'`的变更行改到新路径（`project_file_rename.go:200`），所以`operationId`的准确含义是「本路径最新那条变更行背后的意图」，早已作废的行不会冒充新位置上的写入意图；这条是在给`ProjectFileEntryRecord.OperationID`写注释时读代码读出来的，注释与契约都按实测改过。三，`project_file_directories`在生产里唯一的INSERT就是`RegisterProjectFileDirectory`内部那一条（`:183`），而这方法**零调用者**，表仍是0行——登记端口不等于登记已发生。四，删除会把携带ID的条目行一起删掉（`project_file_delete.go:147`），而0041的删除意图按`path`/`path_key`记账、不认ID，于是契约承诺的410`project_file_gone`今天**不可达**；这一条作为契约「已知缺口」第8条登记，并写明必须在写service之前定夺（补一份ID备忘，或把410并进404），不许在实现段用「按路径查tombstone」硬凑，因为service手里只有ID。顺带更正两处文档欠账：`outbox_events`在本领域的写入点是**四处**不是三处（漏了`project_file_parse.go:129`那条`project_file_parsed`；`store`包生产Go里`AddOutbox`共6行＝本领域4处＋`mod_repo.go:355`的pack_lock＋`pack_repo.go:444`方法定义），以及`ProjectFileDirectoryByPath`原本自加的128字符上限被去掉——0043对目录路径只要求`length(path)>0`，登记得了却查不回是一个假约束，测试里补了一条154字符深路径。



门禁**不是一份电池一次跑完**，而是一道一道命令分开执行、日志由`h07g7a-gates-summary.mjs`从盘上重读再汇编，因此台账每行的`detail`是解析出来的而不是手抄的：25行＝22行命令（**16道pass/fail门禁全部`exit=0`**、2行快照、4行保留下来的脚本自身失败）＋3行按已落盘记录求值的断言；命令日志的采集时刻实测`07:35:34→08:26:09`（`07:46:06`之前是第一批命令，`08:11:40`与`08:12:01`是文档门禁在收尾重测里的一红一绿，`08:26:09`是收尾脚本第一次崩溃的console被归档的时刻，每一行按自己的落盘时刻登记），盘上没有更早起始时刻的产物，所以本段不再宣称任何更早的窗口。五道门禁第一次采集没带退出标记，在07:42—07:45重跑了一遍补上标记；重跑期间代码树逐字节不变的证据是记录器随后又跑了一遍、2389＋233个源码哈希与第一份记录**差异0**。定向与全量：store身份12条、`gofmt -l`对4个改动文件无输出、`go build`与`go vet ./...`无输出、无缓存`go test -count=1 -p 1 ./...`13个包ok（`internal/store`38.212s、`internal/service`67.104s、`internal/httpapi`20.490s）、独立模块`GOWORK=off`测试＋vet全绿、vendored matcher `go vet ./...`与`go test ./...`（留盘日志用的是这两条裸命令，不是第六段那种`-count=1 -p 1 -parallel 1`形态）、两个Go模块`go mod verify`皆`all modules verified`、`apps/web3`契约测试130/130且`tsc --noEmit`与生产构建通过（第一次7.38s、带标记的重跑7.06s，留盘的是后一份）、迁移连续性（43个文件、0001—0043无缺号、`store.go:41`常量43、本轮新增0条）。源码指纹后端**2389**个文件：相对上一段`h07f-storage`（2387）改动2（`project_file_journal.go`/`project_file_rename.go`）＋新增2（`project_file_identity.go`与它的测试）＋移除0＝**恰好本轮声明的那4个文件**，`not_declared_by_this_round`与`declared_not_in_delta`皆空；相对长程基线`h02d-icon-bytes`（2367）改动9＋新增22、其余2358逐字节未变，其中属本轮的是2改动（journal/rename按基线口径分别落进changed与added）＋2新增，剩下27个文件逐一按`this_round_files`回落进H07第一至六段自己声明的清单，**归属实测27/27命中、归属不了0条**；前端**233**个文件相对两份基线的改动／新增／移除全为0。



这一轮还抓出并更正了**本段自己写下的一处不实**：契约与playbook里那句落地时刻「2026-10-11 07:21」既不是任何文件的mtime也不是任何一道门禁的时刻。按mtime实测，铸造落进`project_file_journal.go`是07:14:21、`project_file_rename.go`是07:14:42，`project_file_identity.go`最后定稿07:29:49（那次改动是一处注释更正），进度条目戳07:33:50——所有引用已改成本来就存在的07:14，而这处更正本身就是新写的文档门禁跑六遍里的第二红的成因：那道门禁把裸串`07:21`整体禁止，可契约有权在记录「07:21是个错宣称」时留下这个串，于是把断言改成只禁止完整日期形态`2026-10-11 07:21`（红原件留在`h07g7a-doc-anchors-red-timestamp-assertion.txt`）。第一红是同一个门禁把`AddOutbox`按整个store包数却要求4（实测6行，见上），改脚本后绿，**那一遍的日志被后一遍覆盖了、没能留下**，按疏失登记。第三红只有收尾重测才抓得到：只禁止完整日期形态仍然过宽，因为记录这次更正本身的句子必须把被推翻的那个串写出来，断言于是从「这个串不许出现」收紧成「每一处出现都必须在那一行里被推翻」，检查的文件从3份增到5份（红原件`h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt`，收紧后43条锚点43/43/0）。`gofmt`那道沿用第六段那个把仓库相对路径拼进`cd apps/server`之后子目录的老bug，第一次报回4条`GetFileAttributesEx … cannot find the path`（`h07g7a-gofmt-broken-first-attempt.txt`、exit=2），修的仍是脚本不是断言。第四份留存的失败不在门禁而在本段收尾脚本自己：它把`state.json`里那栏**字符串**状态`task.verification`当成数组来`push`，在两处HANDOFF措辞纠正落盘之后、写`state.json`之前抛异常而死（trace留在`h07g7a-close-first-attempt-crashed.txt`、exit=1），崩的那一遍没碰`state.json`、没碰两份源码指纹记录、也没碰台账——只有那两句纠正落了盘，于是它们按原锚点手工还原、push删掉（每段的验收结论本来就走`task.evidence`四条）、再补一条「载体任务仍是`partial`，收尾不提升任何验收状态」的断言，第二次跑通才留下本段记录。四处共同点：门禁脚本自身也是会被测出毛病的东西，而留证要留失败的那一份——三遍红里两遍的时刻盘上可指认（07:53:57、08:11:40），第一遍只留下「被覆盖过」这个事实。



未验收与保留：登记扫描仍不存在，`project_file_entries`里07:14之前登记的行`entry_id`仍是`NULL`、`project_file_directories`仍是空表且登记端口零调用者，因此已导入包里的既有文件与既有目录照旧**只能列出、不能按ID保存/移动/删除**；契约前置第5—7条（service八个方法、`routes_project_files.go`＋十六进制版`parseIfMatch`、web3的zod与契约测试）未动，137条已注册路由里指向项目文件的仍为0条，`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`都不在树上，`apps/server/internal/httpapi`下的`.go`里把`project-files`字面量写出来的文件为0个（这两条是本段此刻重测，不是继承）。本轮两处插入推了行号：`project_file_journal.go`自`:232`起+4、`project_file_rename.go`自`:208`起+2，契约与playbook的引用已按现状重新核对为`:236`/`:253`/`:354-358`/`:362-380`/`:390-399`与`:210`/`:221`，并由`h07g7a-doc-anchors.mjs`把43条锚点原文断言全部命中（43/43/0，含`0035:63`是无条件的`project_file_intent_immutable`、`0043:48-49`/`:54`的列与部分唯一索引与「铸过不许改」例外）。`-race`本机不可用（cgo需gcc），本段不声称竞态证据。共享运行库仍是schema版本**39**，0040／0041／0042／0043都没有在那里应用；本段未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储回归与文档门禁证明，而不是由任何运行时行为证明；`directory.go`的递归、`CON`一类保留名与链接位置的跨平台语义仍只有Windows/NTFS背景。工作树纪律：staged **0**、HEAD`e683b07db64bce838964451e31f8267a0db4f3db`与分支未变，`git status --porcelain -uall`在07:35那次快照是**3123**行（相对上一段登记的3121行多出的两行逐一点名就是本轮新增的两个Go文件），收尾在写下任何新文件之前实测为**3156**行（相对登记的3121行新增35条，逐条点名都在`h07g7a-post-checkpoint-verification.json`的`worktree.added_list`里并全部归属本段：两个新Go文件、本段阶段报告、契约/playbook/进度记录/HANDOFF的改动、以及带`h07g7a`前缀的证据文件），解释不了的0条、消失0条；本次收尾的console日志在这个数字里（shell在node启动前就创建了它），而这份记录本身不在它自己登记的这个数字里，两处HANDOFF措辞纠正不新增任何路径。收尾落定的事实：checkpoint是`cp-2026-10-11-h07-entry-identity-ports`（2026-10-11 08:33:20），`h07g7a-close.mjs`自己**37条断言0条失败**并逐项重测而不是继承台账，载体任务`task-9e6b402b`的`evidence`61→65、`related_files`184→195、`verification`仍是字符串`partial`（本段不提升任何验收状态），`repository.structure`那句schema描述已改口为「0043为上一段新增…H07第七段·上未新增任何migration」；这一段收尾**不可重复执行**，两处措辞纠正的一次性锚点与那句改口都会在第二遍把断言打红——这一点用打桩的`fs.writeFileSync`实测过，第二遍拒绝写`state.json`且`state.json`与`HANDOFF.md`逐字节未变。。下一步顺序：先定夺契约第8条缺口（410还是404）→service八个方法→`routes_project_files.go`＋十六进制`parseIfMatch`→web3的zod与契约测试，登记扫描须先于真实包验收完成；再往后是目录递归（先定规模预算与中断恢复）、目录级批次意图、暂存残留与孤立blob回收、`outbox_events`这张只写不读表的归宿（FS-07，含它两种并存的命名风格）、认识移动/删除的再索引队列、恢复判定的可重复收敛，以及把`../api/errors.md`里`idempotency_conflict`那一行从409纠正到422。H07第七段·上不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前五段各自验收仍pending，H04需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。证据见`../tests/evidence/resourcefs-2026-10-11/`下的`h07g7a-backend-verification.json`、`h07g7a-frontend-verification.json`、`h07g7a-gates-summary.txt`／`.json`、25份`h07g7a-*.txt`（16 道通过的命令门禁日志、2 份快照、4 份保留下来的门禁失败原件、1 份台账、1 份源码指纹记录器自己的 console 输出、1 份本收尾脚本的 console 输出）、4份`.mjs`（源码指纹记录器、文档门禁、台账汇编、本收尾脚本，前三份都可从仓库重跑）、3份`.json`（两份源码指纹记录、台账汇总）与收尾验证 `h07g7a-post-checkpoint-verification.json` 本身；阶段报告见`history/2026-10-11-h07-entry-identity-ports-session-summary.md`。



## 当前实施会话 · 2026-10-11 06:20:53



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第六段落地的是**存储前置**，不是端点：`docs/active/api/project-files.md`那七条「实现本契约所需的改动」里，第1、2、4条这一轮变成了schema与代码，第5—7条一条没动。产出是1份新migration（`apps/server/internal/store/migrations/0043_project_file_directory_identity.sql`，55行）＋6个Go文件（`store.go`把`CurrentSchemaVersion`从42推到43、`project_file_journal.go`加`CountPendingProjectFileChanges`、`modules/resourcefs/directory.go`与`directory_test.go`加`DirectoryPage.Total`、两份新store测试）＋4份文档。八个端点仍然不存在：137条已注册路由里指向项目文件的**0**条，service与httpapi对这三个新端口零调用者，`routes_project_files.go`与`apps/web3/src/api/projectFiles.ts`都不在树上，`apps/web3`一行未动。



0043做的是契约要求而今天还缺的两样身份事实。目录侧新表`project_file_directories`八列（`pack_id`/`root_id`/`id`/`path`/`path_key`/可空`origin_key`/可空`payload_sha256`/`created_at`，`:7-21`）：主键`(pack_id,root_id,id)`、`UNIQUE(pack_id,root_id,path_key)`、外键指向`project_roots`并`ON DELETE CASCADE`；路径互斥写成**双向四个触发器**（`:26-37`，目录插入与目录改路径各撞一次文件条目，文件插入与文件改路径各撞一次目录表），`UPDATE OF path,path_key`必须一起纳入因为移动就是一次路径变更，只挡INSERT等于给移动留了一条绕过同一条规则的缝；目录身份不可变只冻`id`/`root_id`/`pack_id`（`:40-41`）而`path`可改，这是「ID稳定、路径可变」的存储表达；还有一条`BEFORE DELETE`（`:44-46`）在`status='prepared'`意图在场时不许删掉对应目录行。文件侧是`ALTER TABLE project_file_entries ADD COLUMN entry_id TEXT`＋部分唯一索引＋不可变触发器（`:48-49`、`:53-55`）。**两处有意偏离契约措辞，都先写回契约再落地**：`0035:63`那条参照触发器是无条件的，实现加了`WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`——SQLite在迁移里算不出sha256，既有行只能带`NULL`升级，照抄无条件形态会让未来那次「把`NULL`填成正式ID」的登记扫描被这条约束自己拒绝；表级`UNIQUE(pack_id,root_id,entry_id)`改成了可空列＋`WHERE entry_id IS NOT NULL`的部分唯一索引，因为`ALTER TABLE`加不了表级唯一约束，而`0015:14`已是同一先例。对外语义一个字没变：铸过的ID永不改写。



`Total`与pending计数各守一个不同的问题，而这一轮把后者的措辞按实测改过一遍。`DirectoryPage.Total`取同一次扫描的整层长度（`directory.go:166`），所以分页窗口与整层数量不可能对「这一层有多少条」给出两个答案，被隐藏的`.resourcefs-…deleted`暂存名在两者里都不是条目；它没让大目录变便宜，「有界的是响应而不是扫描」原样对外。`CountPendingProjectFileChanges`（`project_file_journal.go:382-391`）只数`status='pending'`、按包作用域、无游标，空packID按既有约定回`ErrInvalidArgument`而不是新增哨兵。给它写测试时测出一件必须写下来的事：**生产代码里没有任何一处把`project_file_changes.status`写成`indexed`**（`'indexed'`在非测试Go里出现0次），改判`superseded`只有删除与新旧交替两处（`project_file_delete.go:139`、`project_file_parse.go:184`），而`project_file_parse.go:133`会把`parse_run_id`挂在一条仍是`pending`的行上——所以`pending`的准确含义是「这条变更还没被同路径的更新版本取代」，不是「还没被解析」，`total`在契约里的说法、代码注释与测试头部都按这个含义重写而没有夸大。夹具另外教了两条：`RegisterProjectRoot`（`project_file_journal.go:38`）拒绝任何不等于该包已绑定`instance_dir`的目录、`project_roots`带`UNIQUE(pack_id,directory)`，因此「一个包多个可写根」今天在store API上写不出来，测试里的第二个根只能直接`INSERT INTO project_roots`；`mode`有`CHECK(mode BETWEEN 0 AND 511)`，POSIX权限得存`420`（0o644）而不是十进制644。测试先行仍是可复现的红：`no such table: project_file_directories`与`first.Total undefined`。



33道门禁全部`exit=0`（窗口2026-10-11 06:17:45 → 06:20:53，单次顺序执行、汇总最后一次性落盘）：其中**13行是各自带日志的执行命令、20行是电池内按已落盘数据与树本身求值的断言**（断言行没有自己的日志，它的`detail`就是实测值）。定向证据是store 12项PASS／0FAIL／**0SKIP**（0043的11条含`CurrentSchemaVersion`与`MAX(version)`/`COUNT(*)`双断言的升级保行测试，加pending计数1条）与模块`TestListDirectory*`6项；全量回归是后端无缓存`go test -count=1 -p 1 ./...`（13个包ok）、`go build`/`go vet`、独立模块`GOWORK=off`测试＋vet、固定原生匹配器测试/vet、`go mod verify`（all modules verified）、这轮6个Go文件的`gofmt`（日志为空）、前端130/130与生产构建、迁移连续性（43个文件、无缺号、常量43）、0043形状17条原文断言全部命中、契约与playbook与`contract.md`的「说的必须是现在的真话」门禁（stale 0／missing 0）、`docs/active`相对链接、工作树纪律（staged 0、porcelain `-uall` 3116行、HEAD`e683b07`与分支未变）、共享库只`stat`不打开。



电池自己的两个毛病照实留着：`gofmt`那道把仓库相对路径拼进了`cd apps/server`之后的子目录，第一次报回的是11条`GetFileAttributesEx … cannot find the path`而不是任何真实格式问题——失败原件保留为`h07f-storage-gofmt-broken-first-attempt.txt`，**修的是脚本不是断言**，整份电池随后重跑一遍（同一次自审里`go mod verify`与web3通过数两条断言补实、`encoding`那处无意义三元式改掉）；共享开发库的文件名也测出来是`mpackstation.db`而不是`mpack.db`（size 9453961216、mtime 2026-10-08T11:08:05Z、WAL 486460792／2026-10-08T18:15:09Z，没有打开、没有迁移、没有写）。「未编辑任何已应用迁移」在共享脏树里**不能靠git读出来**——0035—0042本来就是未跟踪状态，`git status`对它们永远只有`??`——本轮改成两件事：这八份文件的mtime必须都早于0043的写入时刻，且逐文件SHA-256记进账本供后续比对。`directory.go`因新增字段整体下移6行，本轮把契约与playbook里全部`directory.go:`引用按原文重新对齐，并声明第五段那份把旧行号钉成字面量的继承门禁`h07e-contract-contract-facts.mjs`**作废**——这是「文档门禁钉原文」这一设计的代价：它防住漂移，也要求在合法改动时由改动的那一轮把话说清楚。



源码指纹后端**2387**个文件：相对上一段`h07e-contract`（2384）改动4（`store.go`/`project_file_journal.go`/`directory.go`/`directory_test.go`）＋新增3（0043与两份新测试）＋移除0＝**恰好本轮声明的那7个文件**，`this_round_files_not_in_prior_delta`与`added_since_prior_round_by_others`皆空；相对长程基线H02第四段`h02d-icon-bytes`（2367）改动9＋新增20、其余2358逐字节未变，其中属本轮的是2改动＋5新增（`directory.go`与`directory_test.go`相对该基线仍是新增），剩下7改动＋15新增逐一回落进H07第一至四段自己声明的`this_round_files`，因此`changed_by_others`与`added_by_others`皆空、`others_untouched`为真。两套基线的字段口径写在记录的`field_semantics`里，指纹记录本身在电池之后重算过一次（记录时刻06:28:38，`gates_replayed_for_this_record: false`，引用的门禁窗口与台账数字仍是电池那一次）。前端**233**个文件相对两份基线的改动／新增／移除全为0。本轮证据落在**新目录**`../tests/evidence/resourcefs-2026-10-11/`（按轮次日期命名，前五段在`../tests/evidence/resourcefs-2026-10-10/`；`.txt`／`.mjs`／`.json`分别16／3／5份（`.mjs`是电池、源码指纹记录器与收尾脚本，`.json`是两份指纹记录、门禁汇总、成功的收尾验证与保留下来的第一次失败收尾验证）。那16份`.txt`里13份是命令日志、1份是门禁汇总、1份是保留的第一次`gofmt`红、1份是源码指纹记录器自己的console输出）。



收尾核验在06:47:19由`h07f-storage-close.mjs`做完，它对代码树只读、把这一段说过的一切**重测**而不是继承电池结论：两份指纹记录里2387＋233个源码路径逐个重新打开求哈希（一个不缺、零不一致）、台账33行重新分类仍是13命令行／20断言行且逐条`exit=0`、13份命令日志逐条在盘且无无人认领者、定向计数从日志本身重数（store顶层12项／`--- PASS`12行／0 FAIL／0 SKIP，模块6项，web3 `pass 130`／`fail 0`）、因为电池之后还改了文档链所以读契约与playbook的断言在这里重跑（契约陈旧0／缺失0且SHA-256与电池一致，playbook四条字面量与`contract.md`指针全在，本轮写下的未解析链接0条，唯一那条`HANDOFF.md`→`../tests/evidence/workbench-2026-10-08/`属继承）、八份已应用迁移的SHA-256与mtime相对电池零漂移且没有一条不早于0043（0043 `2026-10-10T21:34:17.607Z`，已应用里最新是0042 `2026-10-10T18:14:40.375Z`）、本轮声明的7个代码文件在第一道门禁（06:17:45）之后零改动、`apps/server/internal/httpapi`下的`.go`里把`project-files`字面量写出来的为0个文件（这条是此刻重测，不是继承「137条路由／指向项目文件0条」）、共享库此刻size与mtime与电池一致（仍然只`stat`）、八处时间戳对齐全为真、`state.json`回写后从磁盘重读仍逐字节格式往返一致且三条新证据在册。工作树：staged **0**、porcelain `-uall` **3121**行（电池3116，多的5行按创建时刻逐一点名：本轮阶段报告、记录器console日志、第一次失败的收尾记录、收尾脚本本身、这次成功的记录），相对上一段state登记的3093行新增28条而**本轮解释不了的0条**、消失0条。收尾脚本自己也被抓到两处毛病，都改脚本而不放松断言：一是把工作树指纹写成`'sha256:'`＋**大写**hex并多切了7个字符，而`state.json`存的形态是小写hex——「先验再写」的bail就在写文件之前，所以状态文件没被写坏，本轮是从写入前的副本还原后一次重跑成功的；二是「0043是最新的migration写入」这条用`Math.max`去比一串ISO字符串，JS给出`NaN`，任何与Invalid Date的比较都是false，于是一棵本来合格的树被判FAIL，改成按epoch数字比较（电池一直是这么比的，它自己没写错）。第一次失败的记录保留为`h07f-storage-post-checkpoint-verification-broken-first-attempt.json`而没有删掉。轮次戳仍是电池窗口末的**06:20:53**（它标识这一段验收对应的是哪一次电池），收尾产物带自己更晚的06:47:19，两者不是同一件事；`state.json`的证据条目从58增至61（后端、前端、收尾各一条）、`related_files`增至184、checkpoint换成`cp-2026-10-11-h07-directory-identity-storage`、`repository.structure`的schema改为43并写下「两处文档留下33与39两个陈旧数字」这一冲突而没有擅自挑一个数。



收尾脚本因此是一次性的，再跑不会把已改过的句子改第二遍（本轮实测：第二次运行的六处文档锚点全部命中0次并拒绝写入，`state.json`逐字节未变，记录器与收尾记录都没有被重写）。



同一条更正在06:59:43也落进了`state.json`：收尾脚本写入的`checkpoint.note`带着那句已被推翻的推定，本轮以一条格式保持的写入把它改掉（写前先断言整文件逐字节往返一致与工作树指纹能从在册的porcelain清单复现、写后从磁盘重读再断言一次，`note`由5059字符构成、证据61条与`related_files`184条不变、未新增或删除任何路径，porcelain仍是3121）。`h07f-storage-close.mjs`里那句原话**按原样留着没有改**——它是06:47:19那份`state.json`的产出物，改它会让脚本与它实际写下的内容不再一致；这份记录的代价就是读脚本的人要看到这里的更正才作数，脚本自身仍是跑第二次会在锚点上拒绝写入的一次性产物。



未验收与保留：`project_file_directories`今天是一张**空表**、既有`project_file_entries`行的`entry_id`全是`NULL`，表和列已经在但还没被填，所以既有文件与既有目录仍然**没有可用ID**——今天**新建的文件同样拿到`NULL`**——`apps/server/internal/store`与`modules/resourcefs`的非测试Go里`entry_id`命中0处，条目行只有两个写入点（`project_file_journal.go:232`的upsert与`project_file_rename.go:208`的重插）且列清单里都没有这一列——所以既有与新建的文件此刻都只能列出、不能按ID保存/移动/删除（06:56的更正：这里原本写「新建的文件会在创建路径上拿到ID」，那是没核对创建路径实际写哪些列的推定，ID不会自己出现，要么在写入路径上显式铸造要么靠那次登记扫描补齐），登记扫描因此是契约覆盖真实包的必经下一步，而契约不接受「改成按路径写」这种把路径塞进路由的绕法。契约第5—7条（service八个方法、`routes_project_files.go`＋十六进制版`parseIfMatch`、web3的zod与契约测试）未动。`-race`本机不可用（cgo需gcc），本轮不声称竞态证据。共享运行库仍是schema版本**39**，0040／0041／0042／0043四条迁移都没有在那里应用；本轮未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储回归与文档门禁证明，而不是由任何运行时行为证明；`directory.go`的递归、`CON`一类保留名与链接位置的跨平台语义仍只有Windows/NTFS背景。下一步顺序：service八个方法→`routes_project_files.go`＋十六进制`parseIfMatch`→web3的zod与契约测试，登记扫描须先于真实包验收完成；再往后是目录递归（先定规模预算与中断恢复）、目录级批次意图、暂存残留与孤立blob回收、`outbox_events`那17处无读者写入的归宿（FS-07）、认识移动/删除的再索引队列、恢复判定的可重复收敛，以及把`../api/errors.md`里`idempotency_conflict`那一行从409纠正到422。H07第六段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前五段各自验收仍pending，H04需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移（0035—0042逐文件SHA-256已入账）、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。证据见`../tests/evidence/resourcefs-2026-10-11/h07f-storage-backend-verification.json`、`h07f-storage-frontend-verification.json`、`h07f-storage-gates-summary.txt`／`.json`、16份`h07f-storage-*.txt`、`h07f-storage-gates.mjs`＋`h07f-storage-source-fingerprint.mjs`＋`h07f-storage-close.mjs`，与`h07f-storage-post-checkpoint-verification.json`（另有保留的第一次失败版`h07f-storage-post-checkpoint-verification-broken-first-attempt.json`）；阶段报告见`history/2026-10-11-h07-directory-identity-storage-session-summary.md`。



## 当前实施会话 · 2026-10-11 04:57:21



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第五段（FS-02的**正式HTTP契约**）已落地，而且**只落在文档这一层**：`docs/active/api/project-files.md`把完整方案第327—332行与第336行里属于项目文件的候选路径定成八条端点——一条有界单层列表、一条元信息、一条取字节、一条创建（文件或目录）、一条保存、一条移动、一条删除、一条变更序列轮询——并在`docs/active/api/contract.md`顶部指针段落登记（standards §8.1）。本轮**没有**migration、`CurrentSchemaVersion`仍是42、**没有**service方法、**没有**HTTP端点、`apps/web3`一行未动：按`contract-absent`那道门禁的实测，httpapi现有137条已注册路由里指向项目文件的**0条**，`routes_project_files.go`与`src/api/projectFiles.ts`都不存在。契约写下名字之前不给目录原语补任何调用者，这是本项目既有纪律，也是前三段遗留下来的那个「主机侧零调用者」的唯一正解。



寻址规则建立在「今天做不到」这个事实上，而不是便利上：`project_file_entries`的主键是`PRIMARY KEY(pack_id,root_id,path)`、表里没有任何ID列，而`file_id`是`NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT`——每条条目行都必须指向一份真实字节，目录没有字节可指。于是契约定为`entryId=NewScopedID("pfile",…)`**只在首次登记时铸造一次、存进行里、此后永不重算**（移动改`path`不改ID，删除后重建得到新ID、旧ID永不复用），目录另立新表而不是放开那个非空约束，因为它撑着blob回收与完整性判定。草案第327行的`rootId=`入参被取消：一个包只有一个已绑定的根、`openBoundProject`每次都用当前实例目录重新登记绑定，多收一个参数只是给调用方一个指向别处的机会。尚未登记的条目**返回`null`而不是省略键**，其后果写得很直白：既有文件今天能列出、不能按ID写，补齐需要一次登记扫描，本文不接受「改成按路径写」这个更容易的错答案。



`revision`的传输形式全部从事实来：项目文件没有整数修订号（`file_objects`只有长度64的`sha256`，意图侧把它钉成64位小写，模块把`expected`当不透明串比较），所以`ETag`/`If-Match`的值定为**带引号的64位小写十六进制内容指纹**，并在此声明它与standards §3.5示例`If-Match: "3"`的差异，不留给实现临时决定；整数版`parseIfMatch`不改宽，另加十六进制版，两套语义都留着。幂等键不新建通用表：`Idempotency-Key`就是意图行主键，§3.4要的「同键同载荷重放返回原结果」正是`Save`/`Rename`/`Delete`已经写好的逐字段比对；目录创建刻意不写恢复意图，重放凭证因此落在目录表自己的`origin_key`+`payload_sha256`。`reused`由宿主在进模块之前读意图记录得出，模块不回传也不该回传这个标志。



四种磁盘形状的分工是契约里唯一必须由「调用位置」判断的地方：模块把「名字不合语法」「父目录不存在」「那是个文件」「路径上有链接」压成同一个`ErrPath`，而standards §5.1要400与422分开。取法是service在进模块之前用**同一个**导出的`resourcefs.ValidatePath`自判一次——它报错的走400，它通过而模块仍`ErrPath`的走422并以`details`说明是哪一种；这不是两套规则，是同一条规则的两个调用时刻。412（登记修订不符）与409 `project_file_external_conflict`（登记值相符但磁盘已变）各成一码，恢复闸门的两个哨兵也各成一码，其中`project_file_recovery_required`今天对调用方是死路（`RecoverProjectFiles`只有进程启动一个调用点），这一点写进契约而不是让调用方当普通重试。



`outbox_events`从开放问题被核成**残留**并把数字写进文档：本领域三个写入点全经`Repository.AddOutbox`落表，生产代码里没有任何一处SELECT/UPDATE/DELETE它（`FROM outbox_events`在Go中7次且全在5份测试文件里，`delivered_at`在Go中**0次**，只存在于列定义与那条索引中，因此从未被写过也从未被读过）。契约既不删掉分布在9个生产文件里的17处写入，也不补投递器——那同时牵动这张表、5份测试的7条读取与一份仍在描述理想dispatcher的架构文档，登记为FS-07收尾项；对外的「谁需要知道」因此只由`GET …/changes`的`sequence`游标承载，不承诺推送也不承诺投递次数。契约同时列出自己不能成立的7条前置改动与7条已知缺口，包括`errors.md`把`idempotency_conflict`放在409而standards与既有实现都是422这一处矛盾（本文按422定契约，那一行记为待纠正文本，不擅改别人的文档结论）。



25道门禁全部`exit=0`，单次顺序执行、汇总最后一次性落盘（窗口2026-10-11 04:53:49 → 04:57:21，Asia/Hong_Kong）：本轮自写的四道文档门禁是这段真正的验收——`contract-citations`把138条`path:line`引用逐条落到树上（48个不同文件、573个行号全在范围内、越界0，除白名单那6个本文自声明的前向引用外无未解析项，并单独验那两份真实文件仍在册不存在）、`contract-facts`断言156条承重主张（每条都是文档对树说过的一句话，含outbox结论赖以成立的那些计数）、`contract-absent`把前向声明单独打出（8条声明、0条注册、137条既有路由、两份文件不存在、主机侧目录原语调用者0、无迁移定义`project_file_directories`或`entry_id`、schema仍42）、`contract-links`走完`docs/active`全部153个markdown的646条相对链接并要求本轮所触三文件未解析数为**0**。其余21道是**未改动代码的全量回归**，跑的理由是一条纪律：一份禁止实现的契约必须证明自己确实没实现——独立模块`GOWORK=off`测试/vet、目录15／`Rename`14／`Recover`13项（前三段回归未被改掉、0 SKIP）、固定原生匹配器测试/vet、46个Go文件的`gofmt`（日志为空即零未格式化）、后端无缓存完整`go test -count=1 -p 1 ./...`（13个包ok，service 69.9s／store 35.9s／httpapi 21.6s）、`go vet ./...`、store移动8／删除10／恢复4／项目文件日志34（日志内`--- PASS`36含子测试）／升级13、service恢复5／项目文件11（日志内18）、`go mod verify`（all modules verified）、两个契约测试文件14/14、前端26个测试文件130/130、生产构建（3687个模块转换成功、含类型检查）。源码指纹才是「零改动」的证据：后端**2384**个文件相对上一段`h07d-directory`快照改动0／新增0／移除0、2384个逐字节相同，相对H02第四段基线2367仍显示改动9＋新增17，那26个文件全部按前几段自己记录的`this_round_files`归入prior-round，`changed_by_others`与`added_by_others`皆空、本轮`this_round_files`为空数组；前端**233**个文件相对两份基线全为0。四份文档门禁脚本被逐字节复制进证据目录并记哈希，那四份日志因此可以从仓库自身重跑。`-race`本机不可用（cgo需gcc），无并发竞态证据。



本轮有三处该照实写下来的手误与一次自我拦截：只验「行号在文件范围内」的门禁放过了**5条错但仍在范围内的引用**（`0035:11-21`应为11-23、`project.go:209-216`应为208-216、`directory.go:139-144`应为141-145、`pack_repo.go:444-449`应为444-451、`routes_catalog.go:65-85`应为65-84），facts门禁因此改成对承重主张**钉住那一行原文**并加两条契约自校验（不得出现被推翻的旧引用、必须出现改正后的引用）——它同时拦下一次自我伤害：本轮把正确的`httpapi.go:286-287`在「修正」中改成了286-287，门禁据原文判FAIL，文档回滚。facts脚本初版的12处期望本身有误（裸字面量的200 MiB、写散的11个被拒前缀行号、`pdir-`长度写成30而实为29、`Idempotency-Key`读取点条数、那条「八个方法不存在」的断言指错查询对象），全部按实测改正而非放松断言。`contract.md`里一条指向`implementation-audit-2026-08-30.md`的死链接第一次补成`../backup/...`短了一层、被links门禁拒绝后改成`../../backup/api/...`才成立；其余**22条继承自更早文档的未解析链接**本轮只登记不顺手改。门禁脚本还因一个写进单引号字符串的撇号整体语法失败、25道一道没跑，改为先`node --check`再执行。



未验收与保留：本段**没有运行时证据**——八个端点还不存在，没有任何请求打过它们，验收因此是文档与事实核对本身。契约里凡依赖跨平台语义的条款（大小写折叠、`CON`一类保留名、链接位置）此刻只有Windows/NTFS侧实测背景，Linux/macOS仍标待验收。实现段必须按契约给的依赖顺序走：新迁移（目录表＋`entry_id`与不可变触发器）→模块给`DirectoryPage`带出整层计数→store的pending计数→service八个方法→`routes_project_files.go`与十六进制版`parseIfMatch`→web3的zod schema、夹具与契约测试；迁移编号实施时读目录再定，本文不预占。仍欠的：既有文件与既有目录的ID登记扫描、递归（须先有规模预算与中断恢复）、超过8 MiB的正文、恢复判定的可重复收敛、再索引队列、非空目录删除与目录级批次意图、`outbox_events`那17处无读者写入的清理（FS-07）。H07第五段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01、H02四段、H03与H07前四段各自的验收仍pending，H04需用户当轮明示才开工。共享运行库仍是schema版本39、0040/0041/0042未应用；本轮未起停`scripts/dev.ps1`/`dev-stop.ps1`、未触碰`%TEMP%\mpack-data`。无提交或推送、未编辑任何已应用迁移、未新增依赖、未reset/clean或广泛stage他人既有改动，`pack-44a01868d84cd1248352802b`与原导入备份保留。证据见`../tests/evidence/resourcefs-2026-10-10/h07e-contract-backend-verification.json`、`h07e-contract-frontend-verification.json`、`h07e-contract-gates-summary.txt`、25份`h07e-contract-*.txt`日志、4份`h07e-contract-contract-*.mjs`门禁脚本与`h07e-contract-post-checkpoint-verification.json`；阶段报告见`history/2026-10-11-h07-project-files-http-contract-session-summary.md`。



## 当前实施会话 · 2026-10-11 03:26:17



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第四段（FS-02的目录原语）已落地，并且**只落在`modules/resourcefs`这一层**：项目现在能在它的授权根内建出一个真实目录，也能按页读出某一层，而这两件事在之前都没有可命名的入口。新增`modules/resourcefs/directory.go`给出`CreateDirectory`（一次一级）与`ListDirectory`/`DirectoryPage`（有界分页读单层），`Project`上各有一个转发方法。本轮**没有**migration、`CurrentSchemaVersion`仍是42、**没有**service方法、**没有**HTTP端点、`apps/web3`一行未动——目录在主机侧一个调用者都没有，因为FS-02的对外契约还没定名字，而「端点名字先定正式契约再写调用者」是本项目既有纪律，所以这一段不带来任何对外行为变化。



建目录的拒绝次序按「谁的事实更属于调用方」排，不按实现方便：`ValidatePath`先答路径本身可不可寻址；写策略（`Writable`与`WriteAllowed`）排在父目录缺失**之前**，因为「你不许在这里建」是调用方带来的事实，而父目录不存在是一条可重试的路径状态；随后要求父目录是一个已存在的真目录（`requireDirectory`），再对整条名字逐段复验链接（`check`，此前只观察过直接父目录）；已占用按`ErrConflict`、命中链接按`ErrPath`——要目录而那里有内容，是调用方要做的决定，不是一次可以白送的「已经完成」；最后恰好一次`Mkdir`，其`fs.ErrExist`也归成`ErrConflict`，因为只有外部写者能在这中间造出那条路径，那是同一个拒绝而不是另一种结局。**不递归**：`top/deeper/deeperstill`在`deeper`不存在时被拒且不留下半成品，与`Save`的父目录规则同源。**它不写journal、也不暂存字节**：空目录没有可恢复的内容，也没有内容版本号可供期望，落一条意图只会声称这次调用已经完成它——这是继移动之后第二次按事实而非措辞偏离手册「每类操作都要…持久意图、可恢复字节」。



收敛到一处权威是本轮改动既有文件的全部理由：`Root.Mkdir`变成`CreateDirectory`的包装（此前它自己判一遍策略、自己调一次`Mkdir`，同一个动作于是有两套拒绝次序；现在只剩一处，代价是它的错误面从errno变成`ErrPath`/`ErrConflict`），`List`与`ListDirectory`共用同一段`listLevel`（「跳过`.resourcefs-…deleted`暂存名」这条规则不能被写两遍），`Entry`的构造抽成`entryOf`供读取与创建共用，`parentOf`进了`path.go`。**`requireDirectory`没有去替换`rename.go`的`renameTargetParent`**——这是本轮差点做错的一处：`ApplyRename`（`rename.go:197-201`）需要原始的`os.ErrNotExist`才能把「目标父目录消失」判成`ErrConflict`，换成返回`ErrPath`的谓词会让`TestRenameRecoveryRefusesADestinationDirectoryThatVanished`的`ErrRecoveryConflict`断言落空；两个谓词形状相似而结论不同，就分开存在并在`directory.go`写清为什么。



分页的限界说实话：**有界的是响应而不是扫描**。`os.Root`没有可seek的目录游标，一页仍要把这一层读一遍，买到的保证是「调用方永不一次拿到整层」，不是「宽目录变便宜」。默认200、上限500，越界页大小按`ErrPath`拒——与`Project.Query`（`project.go:391`）既有约定一致，因此本轮**刻意没有**新增`ErrInvalidArgument`：多一个错名会让「参数越界」在同一包里有两个答案。游标只能是本层的一个条目名（含`/`或未过`ValidatePath`一律拒），页窗口被复制出来以免整层的后备数组被留住；暂存内部名继续既不出现在页里、也不能当游标或目录名被寻址。



测试先行这次做成一条**可复现的门禁**而不是口头声明：脚本把`modules/resourcefs`整份复制进`mktemp -d`、在副本里删掉`directory.go`、对副本跑`GOWORK=off go test ./...`，失败恰好停在`files.go:327:14: r.CreateDirectory undefined`，而**仓库本身没有被改动**。第一次复现报的其实是`undefined: entryOf`与`undefined: parentOf`，说明辅助函数放错了地方：把它们分别移到`files.go`与`path.go`之后，本轮的新增面才只剩`directory.go`一个文件。13个新用例钉住：建出的目录是`Entry{Directory:true,Path:"assets/new"}`且随后能在其中`Save`（journal仍然只有那一次写入，`prepared==1`）；两级缺失被拒且不造中间层；已占用（文件/目录）按冲突、父是文件按`ErrPath`且字节未动；14个不可用名字（含`CON`、尾随空格与点、含`.resourcefs-`的片段）全拒且磁盘无新增；只读根与被`WriteAllowed`排除的名字在「父目录不存在」之前就被拒且那个名字从未被建出；关闭后的根与Project各回`ErrClosed`；链接父目录对`CreateDirectory`与`ListDirectory`都回`ErrPath`且无字节逃出根；`Mkdir`与`CreateDirectory`对同一形状给出同一个错；分页与`List(".")`逐条相等、无空洞无重复，游标越过末尾给出完整空页；越界限制与越界游标各自被拒；父目录不存在或不是目录被拒。链接用例的第一版是`os.Symlink`加跳过，实测`A required privilege is not held by the client`——**被跳过的安全断言不等于断言过**，因此改用包内既有的`makeDirectoryLink`（普通符号链接失败时退到junction）并以`t.Fatal`收尾，本轮因此0 SKIP；代价也写清：Windows上验的是junction，Linux/macOS的`os.Symlink`分支仍未运行。



22道门禁全部`exit=0`，单次顺序执行、汇总最后一次性落盘（窗口2026-10-11 03:22:45 → 03:26:17，Asia/Hong_Kong）：上述测试先行、独立模块`GOWORK=off`测试/vet、目录定向15项（本轮13＋两只同名既有约束`TestDeleteOfADirectoryIsRefused`与`TestRenameRecoveryRefusesADestinationDirectoryThatVanished`）、`Rename`定向14项、`Recover`定向13项（前两段回归未被改掉）、固定原生匹配器测试/vet、本轮与既有读取链路共46个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`（13个包ok，service 69s／store 36s／httpapi 22s）、`go vet ./...`、store移动8/删除10/恢复4/项目文件日志34/升级13项、service恢复5/项目文件11项（本段所有定向门禁的「项」按顶层测试函数计：`-run ProjectFile`那道另有2只子测试、`-run ProjectFiles|ProjectIndex`那道另有7只，两份日志里的`--- PASS`行数相应为36与18）、`go mod verify`、两个契约测试文件14项、前端26个测试文件130项、生产构建（`tsc -b && vite build`含类型检查）。源码指纹后端2384：相对H02第四段基线2367改动9＋新增17、移除0、其余2358逐字节未变，`changed_by_others`与`added_by_others`为空（前几轮认领过的增量按`this_round_files`归入`changed_by_prior_round`/`added_by_prior_round`）；相对上一段快照2382改动3（`files.go`/`path.go`/`rename.go`）＋新增2（`directory.go`/`directory_test.go`）＝恰好本轮声明的5个文件，`this_round_files_not_actual`与`this_round_files_not_in_prior_delta`皆空，2379个文件逐字节未变。前端233个文件相对两份基线改动/新增/移除全为0。两份记录在初次落账之后用`node h07d-gates.mjs --reemit`重出过一次，原因只是一个缺失字段：初次落账的两份JSON里根本没有`changed_by_others`这个键（随后按字段核对的记账脚本因此报`Cannot read properties of undefined`），读者无法只凭文件本身确认「本轮声明之外、也没被前三段认领过」这一类改动确实为空；重出把19＋3道门禁的退出码/参数/时间戳从同一次已经跑完的台账里重读、每份日志重新验在、源码指纹重新计算，**没有任何门禁被重新运行**，两份JSON现在`changed_by_others`与`added_by_others`都是空数组、`gates_replayed_for_this_record=false`，各自留着`record_reemit_note`与`gate_run_window`（2026-10-11 03:22:45→03:26:17）。台账里测试先行那一道的参数是一段多行shell脚本，重出的解析器把续行折回该道的`arguments`而不是丢弃，并以「记录条数＝门禁数、每份日志在册、顺序一致」三项自检通过为准。本轮前端一行未动，三道前端门禁只证明「模块多了两个方法之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」。`-race`在本机不可用（cgo需要gcc，未安装），因此没有并发竞态证据。



本轮自己也有一处该照实写下来的手误：往进度文档`## 验证记录`插条时，我用「上一段整条bullet的开头」当锚点做替换，吃掉了H07第三段那条的开头一句，并把新条插在了它之前。修法是重读该段而不是相信diff：新条被移到末位，上一段那条按长度核对逐字节复原（1107 = 52字开头＋1055字残留，全文只剩一处该开头，bullet次序00:47→01:46→02:44→03:26），并重新测过`docs/active`全部文件仍为CRLF。这次修正没有改动任何门禁结论，也没有借「重排」之名删掉别人的内容，但它是本轮真实发生且值得留下的一次自伤。



已知缺口按事实保留，第一条是本轮自己的验收边界：**本段只有Windows证据**——分页与冲突都跑在NTFS上，链接父目录验的是junction，手册验收条「Windows/Linux/macOS语义分别有证据」在目录这一项同样标**待验收**，不得由「测试通过」外推。第二条是这一段还没有主机侧：没有`DirectoryJournal`半部、没有migration、没有service方法、没有HTTP端点，`backend-project-filesystem.md`第329行的`POST /api/packs/{packId}/project-files`与第332行的`DELETE /api/packs/{packId}/project-files/{entryId}`仍是草图，因此**下一段在H07内的顺序应当是先定FS-02的正式契约、再写任何调用者**；若要支持「删除一个非空目录」这类可恢复操作，还需要先设计目录级批次意图。其余未做：`Save`仍不创建父目录、没有递归（递归要先定规模预算与中断恢复）、`List`与`ListDirectory`都仍是一次整层扫描、暂存副本与孤立blob的持续清理（FS-07）、已`indexed`文件移动或删除后的再索引队列、`outbox_events`仍无消费者，以及启动恢复的再入保护（它今天只有进程启动这一个调用点）。本轮未起停两端dev服务、未触碰`%TEMP%mpack-data`——**共享库仍是schema版本39，0040/0041/0042都尚未在那里应用，运行中的服务也还是旧binary**；重启、迁移或目录重建须取得用户当轮明示。H04仍需用户当轮明示才能起共享栈。本轮未另起实例、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，未编辑任何已应用迁移（0035—0042原样），未新增依赖，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean或广泛stage他人既有改动。工作树为共享状态，本段交接写下时实测`git status --porcelain -uall`为3056条、staged为0；随后的state.json刷新与收尾验证各自再写文件，其`status_porcelain_live_entries`以那份文件自己记录的数为准并会大于这个数。证据：`../tests/evidence/resourcefs-2026-10-10/h07d-directory-backend-verification.json`、`h07d-directory-frontend-verification.json`、`h07d-directory-gates-summary.txt`与22份门禁日志、`h07d-directory-post-checkpoint-verification.json`。阶段报告见[2026-10-11 H07 目录原语（单层有界列目录与一次一级的目录创建）](history/2026-10-11-h07-project-directory-session-summary.md)。目标仍active：H07第四段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01/H02四段/H03/H07前三段的验收都还是pending。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-11 02:44:10



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第三段（FS-02的启动恢复与宿主生命周期入口）已落地：前两段留下的那段「意图已落盘但没人负责结算」的窗口现在有了 owner，而且**没有**新增任何对外接口、**没有**为FS-02定任何端点名字、`apps/web3`一行未动。主机侧`apps/server/internal/store/project_file_recovery.go`把每个项目根的生命周期判定持久化成新表`project_file_recovery`（migration`0042_project_file_recovery.sql`，`CurrentSchemaVersion`41→42）：一行一个根（`PRIMARY KEY(pack_id,root_id)`，判定被替换而不是堆叠），`reconciling`/`clear`/`blocked`三态、blocked必须带`external_conflict`或`infrastructure_error`与一段不超过512 runes的detail、三类意图非负计数、`applied`不得超过本次找到的意图数且在reconciling期间恒为0、FK到`project_roots`级联删除，外加两条触发器——blocked判定在任一张意图表仍有`prepared`行时不可被删，作用域`(pack_id,root_id)`不可被改写。`service.API.RecoverProjectFiles`是手册要求的那个明确生命周期入口，`apps/server/cmd/server/main.go`在`queue.Recover`（第175行）之后、`task.NewWorker`（第194行）与`http.Server{`（第220行）之前于第182行调用它：先落判定、再重放、再落最终判定，重放用的是与普通调用者同一条`openBoundProject`路径。



判定为什么是数据库里的一行而不是进程里的一个布尔：`httpapi.NewRouterWithProviders`自己调`service.New(db, readers...)`，内存标志换一个API实例就绕开了，而意图本来就写在这座库里。**「没有该行即放行」是刻意的**——版本41的库升到42时这张表是空的，若把缺失当可疑，每个既有包都会在第一次启动后被停在一次从未运行过的恢复之后；`TestProjectFileRecoveryUpgradeFrom41LeavesSavesAdmissible`钉住升级不写判定行、完整性通过、随后一次全新`Save`仍能落地。门只装在三处：`Prepare`/`PrepareRename`/`PrepareDelete`，位置在`authorize`之后、`unfinishedPaths`之前，于是「这个根能否接新工作」先于「这条路径能否接新工作」被回答；`reconciling`回`store.ErrProjectFileRecoveryRequired`、`blocked`回`resourcefs.ErrRecoveryConflict`。读路径、`Complete`/`CompleteRename`/`CompleteDelete`与`Project.Recover`一律不查门——门若挡住重放，被blocked的根就永远修不好，这是守卫装错位置会造成的一类死锁。`TestProjectFileRecoveryStatusGatesEveryPrepareKind`把这条不对称整条钉住。一处真实缺陷由DDL自己逼出来：三个计数的非负最初写成一条表级CHECK且排在`applied`列之后，而SQLite按列顺序求值列级约束，于是负数报错报的是`applied`那条名字；现拆成`project_file_recovery_writes`/`_renames`/`_deletes`三条列级CHECK并由`TestProjectFileRecoveryTableRejectsImpossibleStates`逐名断言——**不是放宽约束，是把已有约束挪到能报告它的位置**。



入口的枚举范围是「仍持有未确认意图的根」∪「上一次判定仍未结算的根」，两批都必须扫：判定可以活得比它的意图久（最后那次判定写失败、或运维在文件系统之外把冲突修好），只按意图枚举就会留下一行blocked再没人回访，而它一直拒着这个目录的新写入。合并时以意图枚举的实测计数为准，旧判定带的是零值——这条也不是想象出来的：先前版本让旧判定的零盖掉实测计数，报告于是对上没有可重放之物的根宣称重放过东西，被`TestRecoverProjectFilesRevisitsRootsStillUnderAVerdict`对报告计数的断言抓出。每个根先落`reconciling`再碰磁盘，一次在途中提交的`Save`因此撞上恢复原因，而不是与它即将失去的那次重放赛跑；`applied`用「找到的减去结算后仍剩的」实测而不是假设；**只有一轮失败的重放才会把根判成blocked**（`resourcefs.IsConflict`判`external_conflict`，否则`infrastructure_error`），`p.Close()`的失败与测量失败被刻意排除在判定之外，否则一次健康的根会因一个非失败被停住。一个打不开的目录是状态不是错误，本轮继续扫下一个根；只有枚举或落判定失败才是错误，而报告在被拒绝持久化时会被改写成实际存下来的那个状态——一个连自己判定都存不下的存储比一个没上报的恢复更糟，`main.go`因此对这类失败`log.Fatalf`，对blocked只`log.Printf`。



测试先行在两层各见过一次真实失败再实现（失败日志留在`/tmp/h07c-store-testfirst.txt`与`/tmp/h07c-service-testfirst.txt`，都先是build失败：store层`undefined: ErrProjectFileRecoveryRequired`/`ProjectFileRecoveryRecord`、`has no field or method SetProjectFileRecovery`/`UnfinishedProjectFileRoots`；service层`a.RecoverProjectFiles undefined`/`ProjectFileRecoveryReport undefined`/`undefined: projectRootID`/`a.openBoundProject undefined`）。store新增6个用例（4个`TestProjectFileRecovery*`＋2个扫范围）钉住CHECK/触发器矩阵、门对三种Prepare与两种状态各自的错、blocked判定无法在意图未确认时消失而结算后可随根回收、每根一行与逐类计数、未结算判定列表排除clear历史、版本41升级不写判定行且仍可保存。service新增5个用例钉住：一次崩溃的写＋移动＋移除被同一趟重放（clear、1/1/1、applied 3、盘的形状、判定留着、之后`Save`放行）；外来文件造成blocked/external_conflict/detail有界/applied 0且外来字节未动、意图仍`prepared`、新写入按冲突被拒，移走外来文件后重跑得clear/applied 1且放行；只有旧判定的两个根被回访结算为clear/applied 0之后可写；静默根一个判定行都不写；目录已被移除的根报`infrastructure_error`而隔壁根同一趟仍clear。模块`-run Recover`定向13项、store`ProjectFile`定向34项、service`ProjectFiles|ProjectIndex`定向11项全绿，前两段的移动/删除语义没被这一改动改掉。



18道门禁全部`exit=0`，单次顺序执行、汇总最后一次性落盘（窗口2026-10-11 02:29:49 → 2026-10-11 02:33:09，Asia/Hong_Kong）：独立模块`GOWORK=off`测试/vet与`Recover`定向、固定原生匹配器测试/vet、本轮与既有读取链路共42个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`（13个包ok，service 71s/store 34s/httpapi 20s）、`go vet ./...`、store恢复定向4项与扫范围2项、store项目文件日志定向34项、schema升级与迁移定向、service恢复定向5项与项目文件定向11项、`go mod verify`、两个契约测试文件14项、前端26个测试文件130项、生产构建（`tsc -b && vite build`，3687模块7.71s）。源码指纹后端2382：相对H02第四段基线2367改动7（本轮4＋H07前两段的`pack_repo.go`/`project_file_parse_test.go`/`modules/resourcefs/project.go`）、新增15（本轮7＋前两段的8个rename/delete文件与两份migration）、移除0、其余2360逐字节未变；相对上一段快照2377改动6＋新增5＝恰好本轮声明的11个文件。**归属在第一次落账时报错了**：前两段留下的那三个文件被算进`changed_by_others`，读起来像别人动过这棵树。修正走的是归类而不是证据——脚本现在去读h07a/h07b自己记录的`this_round_files`，把那一轮已认领的增量归到`changed_by_prior_round`/`added_by_prior_round`，剩下的才是真外因，两份记录里`changed_by_others`与`added_by_others`现均为空；重出用`node h07c-gates.mjs --reemit`完成，18道退出码/参数/时间戳从那一次已经跑完的汇总里重读、每份日志重新验在、指纹重新计算，**没有任何门禁被重新运行**，JSON里`gates_replayed_for_this_record=false`并留`record_reemit_note`。前端233个文件相对两份基线改动/新增/移除全为0，本轮前端一行未动，三道前端门禁只证明「后端加了一张判定表、把门装进三个Prepare、又在启动顺序里插了一段之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」。`-race`在本机不可用（cgo需要gcc，未安装），因此没有并发竞态证据。



已知缺口按事实保留，第一条是本轮自己的验收边界：**本段只有Windows证据**——用例跑在NTFS上，Linux/macOS（区分大小写）未运行，手册验收条要求的分平台证据仍标**待验收**，不得由「测试通过」外推。第二条是入口的调用范围：恢复只在进程启动时跑一次，判定行是唯一的排序依据，与在途写入并发重跑同一根会交错判定的写入，本轮没有再加锁，把它做成可反复调用的收敛过程是后续工作；判定目前只拒新意图，不阻止已经打开的`Project`在恢复期间继续被读。第三：`outbox_events`今天没有任何消费者，这些趟次emit的事件继续只是与Save对称的残留；`Save`仍不创建父目录、没有递归删除、没有暂存残留与孤立blob的回收（FS-07）、没有认识移动/删除的再索引队列。本轮未起停两端dev服务、未触碰`%TEMP%mpack-data`——**共享库仍是schema版本39，0040/0041/0042都尚未在那里应用，运行中的服务也还是旧binary**，因此这个生命周期入口由套件与`main.go`的调用点证明，而不是由一次真实重启证明；重启、迁移或目录重建须取得用户当轮明示。



下一步仍在H07内且不依赖起服务：目录创建与递归（先定规模预算与中断恢复）→暂存残留与孤立blob的回收→已移动/已删除文件的再索引队列，以及把恢复从「启动跑一次」做成可重复收敛；FS-02要对外服务时先写正式契约再写调用者（架构文档第332行的`DELETE /api/packs/{packId}/project-files/{entryId}`带期望revision仍未定案）。H04仍需用户当轮明示才能起共享栈。本轮未重启或迁移共享服务、未另起实例、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，未编辑任何已应用迁移（0035—0041原样），未新增依赖，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean或广泛stage他人既有改动。工作树为共享状态，本段交接写下时实测`git status --porcelain -uall`为3027条、staged为0；随后的state.json刷新与收尾验证各自再写文件，其`status_porcelain_live_entries`以那份文件自己记录的数为准并会大于这个数。证据：`../tests/evidence/resourcefs-2026-10-10/h07c-recovery-backend-verification.json`、`h07c-recovery-frontend-verification.json`、`h07c-recovery-gates-summary.txt`与18份门禁日志、`h07c-recovery-post-checkpoint-verification.json`。阶段报告见[2026-10-11 H07 启动恢复与宿主生命周期入口](history/2026-10-11-h07-project-file-recovery-session-summary.md)。目标仍active：H07第三段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01/H02四段/H03/H07前三段的验收都还是pending。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-11 01:46:58



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第二段（FS-02的删除与索引tombstone）已落地：一个已被日志记录的项目文件可以被删除，删除本身可恢复、可证明，并且真的取消了该文件对已发布目录的贡献，同时不新增任何对外接口。模块侧`modules/resourcefs/delete.go`新增**可选**的`DeleteJournal`契约（`Delete/PrepareDelete/CompleteDelete/PendingDeletes`）与`DeleteOperation{ID,Path,Revision,Size,Recovery}`；宿主没有这半部时`Project.Delete`返回`ErrUnsupported`而绝不碰磁盘。`Project.Recover`的次序改为「先结算暂存写入、再重放未确认移动、最后重放未确认移除」。主机侧`apps/server/internal/store/project_file_delete.go`把意图写进新表`project_file_deletes`（migration`0041_project_file_deletes.sql`，`CurrentSchemaVersion`40→41），这张表**既是意图也是tombstone**：完成时在一个事务里把该路径仍为`pending`的`project_file_changes`改为`superseded`、删掉`project_file_entries`（已接受解析随外键级联退出）、`config_revision+1`并写一条`project.file.deleted`；`pack_repo.go`两处pending计数与跨意图守卫`unfinishedPaths`都改为同时数三张表。本轮**没有**新增HTTP端点，也**没有**为FS-02定任何端点名字——`backend-project-filesystem.md`第332行画的`DELETE /api/packs/{packId}/project-files/{entryId}`仍是待定的正式契约；`apps/web3`一行未动。



与第一段的取舍相反，删除**确实带着可恢复字节**，这正面满足了手册「不能只 remove 磁盘」那一句，因此值得单独说清判定。**破坏性动作恰好一次原子rename**：内容被挪进同目录内的内部名`.<base>.resourcefs-<32hex>.deleted`，该名字对`ValidatePath`永远不可寻址（含`.resourcefs-`的片段一律被拒）、`List`也跳过它，于是被删内容退出项目视野但仍是这条意图可核验的副本；`FinishDelete`只在journal ack**之后**收集它，收集失败不把已提交的删除说成失败。**暂存用rename而不是copy**（这是本轮唯一被实测否掉的设计分支）：copy会让「journal已ack、副本未删」这个崩溃窗口里两个路径都占着内容，而那正是本包无法判定该保留哪一份的形状；rename之后一个已prepare的意图只剩两种形状、两种都能定论。`PrepareDelete`完全不动磁盘——只观察、核对期望`Revision`、分配暂存名，并在该名字已被占用时先拒（撞名的删除无法被证明）。`ApplyDelete`仍把四种磁盘形状各写成一枝（两端都在→冲突且两份都不动；两端都不在→冲突，恢复不得凭空造完成；只在暂存名→已完成并核对`Revision`/`Size`；只在源→执行那一次rename且事后仍要求源已消失、暂存内容相符），前两种本包自己的时序造不出来、只有外部改盘能造出来。**tombstone为什么是「删entry而不是加一行删除标记」**：`catalog_generation_repo.go:406-408`准入一个来源的条件是`resource_indexed=1`**且**该路径在本包当前`instance_dir`的根里有活`project_file_entries`行，所以entry本身就是准入事实，删掉它即取消贡献，而`project_file_deletes`的complete行留下「什么内容版本在何时不在此路径」。**为什么`source_inputs`/`pack_content_sources`/`file_objects`/`file_locations`一概保留**：删input会让按`NewScopedID("project-source", packID, rootID+"\x00"+name)`确定性生成的来源行失去归属，之后同一内容再保存会撞主键而不是回到同一个权威；内容版本本身也没有消失，消失的只是它此刻所在的位置。**为什么是新表**：`project_file_changes.operation_id`的外键指向`project_file_operations`，删除意图在那里没有归属；0035的CHECK把`intent.$.Path`钉成`path`，change行也引用不到删除；更根本的是那条序列是索引工作，调度器读`status='pending'`去打开文件，为一个已不存在的文件开租约是错的。



守卫收紧成一处及其副作用：`unfinishedPaths`现在同时数`project_file_operations`/`project_file_renames`/`project_file_deletes`，并且写入Prepare、移动Prepare、删除Prepare三个入口都调它，于是「一个路径能否接新工作」不再取决于哪个调用方先到。副作用是实测出来的，不是推测的：本binary的`Save`在没有0040/0041的库上会失败（它要查一张尚未迁移的表），因此两个既有升级用例`TestProjectFileRenameUpgradeFrom39PreservesJournalAndEnablesMoves`与`TestProjectParseUpgradeFrom35PreservesPendingEvents`改用新的`seedLegacyProjectFile`以裸SQL播下旧二进制真正留下的行，而**没有**削弱守卫、也**没有**加「表不存在就放过」的容错——这与上一轮为`SetPackInstanceDir`记录的修正是同一条纪律。



测试先行体现在两层且各层先见过失败再实现（失败日志留在`/tmp/h07b-module-testfirst.txt`与`/tmp/h07b-host-testfirst.txt`）。模块15个`Delete`用例钉住：删除后路径消失且ack只生效一次、ack失败仍保住恢复字节、无`DeleteJournal`时`ErrUnsupported`、必须给出观察到的`Revision`、文件不存在返回操作系统的原事实、目录一律拒绝而不是变成无界递归删除、同请求重试只应用一次且改路径被拒、意图先落盘后重开由`Recover`完成、盘已被外部删除时恢复一次完成而不再第二次移除、内容在两个路径都消失时报`ErrRecoveryConflict`而不凭空判完成、两端被占时同样冲突且两份都不动、伪造意图在`ValidateDeleteOperation`即拒、只读根在写意图之前就拒、关闭的Project与畸形参数被拒、prepare应答丢失仍可恢复。主机11个用例（10个`TestProjectFileDelete*`加1个跨意图守卫）钉住：一次真实删除让entry消失、pending索引工作被retire而内容/来源/input保留；注入`reject_delete_event`触发器使提交失败后entry仍在、意图仍`prepared`、盘上恰好只有一份暂存副本且内容相符，重开并去掉触发器后`Recover`两次得到一次完成、tombstone一行、事件两行；prepared意图无需调用者即可重放；陈旧revision、未入日志的文件、大小写别名、size不符、越界路径、外部scope与不合适的暂存名全部拒绝；只读根拒绝写意图；pending删除阻止删包/删根/重绑且意图不可改、完成后不可重开；删除后再保存同一内容重绑到同一个source而不是造出第二个权威；被删文件晚到的索引工作失败而不是重新出现；从版本40升级保住既有日志与移动能力并立即可用删除。



19道门禁全部`exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块`GOWORK=off`测试/vet加`Delete`定向15项与`Rename`定向14项、固定原生匹配器测试/vet、本轮与既有读取链路共36个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`（13个包ok，108s）、`go vet ./...`、store删除定向10项、跨意图守卫定向1项、store移动定向8项、store项目文件日志定向、schema升级与迁移定向12项（比上一轮多的那一项正是版本40→41的升级用例）、删包保护定向5项、`go mod verify`、两个契约测试文件14项、前端26个测试文件130项、生产构建（`tsc -b && vite build`含类型检查，5.49s）。源码指纹后端2377：相对H02第四段基线2367改动恰为5个、新增恰为10个（其中5个是上一段的0040/rename文件）、移除0，其余2362逐字节未变；相对上一段快照2372改动7＋新增5＝恰好本轮声明的12个文件，`this_round_files_not_actual`与`changed_by_others`两侧皆空、`removed_since_prior_round`为空。前端233个文件相对两份基线的改动/新增/移除全为0，本轮前端一行未动，三道前端门禁只证明「后端又加了一张表、一半日志实现和一处守卫收紧之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」。`-race`在本机不可用（cgo需要gcc，未安装），因此没有并发竞态证据，只有无竞态检测的运行。



已知缺口按事实保留，第一条是本轮自己的验收边界：**本段只有Windows证据**。用例跑在NTFS上，`a.json`→`A.json`这类大小写别名按冲突被拒；在区分大小写的平台上它是另一种真实形状，那两个平台尚未运行，手册验收条「Windows/Linux/macOS语义分别有证据」因此标**待验收**，不得由「测试通过」外推。`outbox_events`今天没有任何消费者（`delivered_at`从未被写入），`project.file.deleted`只是与Save/Move对称的残留而不是驱动。删除一个被别的文件引用的资源时，引用方的已接受解析要到它们各自下次重解析才会改口——本轮没有为它造队列（认识移动/删除的重解析队列是后续切片）。只有单个文件被处理：`Save`仍不创建父目录、没有递归删除、启动恢复没有宿主生命周期入口，所以`Project.Recover`（现在会重放移除）在生产里还没有调用者；暂存副本与孤立blob的持续清理（FS-07）也未做。本轮未起停两端dev服务、未触碰`%TEMP%\mpack-data`——**共享库仍是schema版本39，0040与0041都尚未在那里应用，运行中的服务也还是旧binary**，本轮的删除实现只在临时目录里的真实SQLite库上被验证过；重启、迁移或目录重建须取得用户当轮明示。



下一步仍在H07内且不依赖起服务：按手册顺序补目录创建与递归（先定规模预算与中断恢复）→启动恢复的宿主生命周期入口（打开项目不自动扫描、恢复完成后才放行相关写入、外部冲突提供状态而非无限retry、保留未确认操作阻止删根/重绑的既有保护）→暂存残留与孤立blob的回收，以及已移动/已删除文件的再索引队列；FS-02要对外服务时先写正式契约再写调用者。H04仍需用户当轮明示才能起共享栈。本轮未重启或迁移共享服务、未另起实例、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，未编辑任何已应用迁移（0035—0040原样），未新增依赖，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean或广泛stage他人既有改动。工作树为共享状态，本轮结束时`git status --porcelain -uall`实测3000条、staged为0（收尾验证据自己再往证据目录多写一条，其`status_porcelain_live_entries`记为3001，这条差额由该文件自己写明而不是悄悄改状态记录）。证据：`../tests/evidence/resourcefs-2026-10-10/h07b-delete-backend-verification.json`、`h07b-delete-frontend-verification.json`、`h07b-delete-gates-summary.txt`与19份门禁日志、`h07b-delete-post-checkpoint-verification.json`。阶段报告见[2026-10-11 H07 文件删除与索引tombstone](history/2026-10-11-h07-project-file-delete-session-summary.md)。目标仍active：H07第二段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01/H02四段/H03的验收都还是pending。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-11 00:47:10



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H07第一段（FS-02的移动/重命名）已落地：一个已被日志记录的项目文件可以在其授权根内改名而不丢耐久性，且不新增migration之外的任何对外接口。模块侧`modules/resourcefs/rename.go`新增**可选**的`RenameJournal`契约（`Rename/PrepareRename/CompleteRename/PendingRenames`），意图在任何磁盘改动之前落盘，`Project.Recover`先结算暂存写入、再按创建顺序重放未确认移动，宿主没有这半部时`Project.Rename`返回`ErrUnsupported`而绝不碰磁盘。主机侧`apps/server/internal/store/project_file_rename.go`把意图写进新表`project_file_renames`（migration `0040_project_file_renames.sql`，`CurrentSchemaVersion` 39→40），完成时在一个事务里重键`project_file_entries`、改指`source_inputs.logical_path`、让仍为`pending`的`project_file_changes.path`跟着走、`config_revision+1`并写一条`project.file.moved` outbox事件。本轮**没有**新增HTTP端点，也**没有**为FS-02定任何端点名字——契约须先于调用者；`apps/web3`一行未动。



五个判定按事实而非便利。**移动不携带字节**：`RenameOperation`记`ID/From/To/Revision/Size`，恢复比对内容版本号而不是搬运副本，这一条有意偏离手册「每类操作都要…可恢复字节」的措辞——移动从不修改内容，staging副本只会造出第二个可能各自演化的事实。**四种磁盘状态各自定论**：两端都在→冲突且两份都不动（选其一等于销毁意图从未命名的内容）；两端都不在→冲突，恢复不得凭空造内容；只在目标→已完成，核对revision与size后直接确认（所以丢了应答可以安全重试）；只在源→执行移动，移动后仍要求源已消失、目标内容相符。目标父目录缺失或不是目录在写意图之前即拒（`renameTargetParent`），否则每次恢复都会重放一个永不能完成的操作。**大小写别名分两层**：模块拒绝把文件移向任何已存在的条目（不区分大小写的文件系统上那是同一个文件、什么都没移动，记录的移动无法被验证为一次），主机拒绝把不同拼写的源写成意图（`project_file_entries UNIQUE(pack_id,root_id,path_key)`一个路径只允许一种拼写），而纯改拼写（`from_key==to_key`且条目`path==op.From`）两层都放行——那正是区分大小写平台上的真实移动形状。**旧位置的已接受解析随外键级联退出而不是被改写**：`project_file_parses`描述的是「从别处读到的文件」，且0036的`project_file_parse_immutable`禁止原地UPDATE，`parse_runs`/`parse_run_inputs`作为历史保留、不动。**为什么是新表**：0035要求每条日志意图只说一个`$.Path`，而移动说两个路径，`project_file_changes`也引用不到移动意图（同一CHECK使然），所以既不能复用`project_file_operations`也不能给移动编一条change行。



测试先行体现在两层且各层先见过失败再实现（失败日志留在`/tmp/h07a-store-testfirst.txt`，先是`PrepareRename/PendingRenames/Rename undefined`的编译失败，模块层先是`resourcefs.RenameRecord/RenameOperation undefined`与`p.Rename undefined`）。模块14个`Rename`用例钉住：移动保住内容版本与`Revision`不变、同请求重试只应用一次、陈旧期望版本与缺失源被拒、目标冲突与自我移动被拒、目标目录消失时恢复报`ErrRecoveryConflict`而源保留、意图先落盘后重开由`Recover`完成、盘已被外部改名时恢复一次完成而不再第二次移动、目标被外部占用时拒绝覆盖、prepare应答丢失仍留意图、commit失败保住已移动的盘可恢复、只读根与写策略两端都查、无`RenameJournal`时`ErrUnsupported`、关闭的Project与畸形参数被拒、伪造意图在`ValidateRenameOperation`即拒。主机8个`TestProjectFileRename*`用例钉住：一次真实移动重键entry、`source_inputs`与解析缓存并让新的解析租约能在新路径发布；注入SQL失败后事务回滚、意图保留、盘已移动，重开`Recover`两次得到一次完成且事件计数对上；prepared意图无需调用者即可重放；陈旧revision、未入日志的源、被占的目标、`A.JSON`别名、size不符、越界路径、外部scope、自我移动、未入日志的完成、以及暂存写入的两端，全部拒绝；只读根拒绝写意图；pending索引工作跟着走；pending意图阻止删包/删根/重绑且意图不可改；从版本39升级保住既有日志并立刻可用移动。



门禁16道全部`exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块`GOWORK=off`测试/vet/`Rename`定向14项、固定原生匹配器测试/vet、本轮与既有读取链路共31个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`（13个包ok）、`go vet ./...`、store移动定向8项、store项目文件日志定向、schema升级/迁移定向11项、删包保护定向3项、`go mod verify`、两个契约测试文件14项、前端26个测试文件130项、生产构建（`tsc -b && vite build`含类型检查，5.70s）。源码指纹后端2372相对H02第四段基线2367改动恰为4个（`modules/resourcefs/project.go`、`store/pack_repo.go`、`store/store.go`、`store/project_file_parse_test.go`）、新增恰为5个（`rename.go`、`rename_test.go`、`0040_project_file_renames.sql`、`project_file_rename.go`、`project_file_rename_test.go`）、移除0，本轮声明的9个文件与实际改动4＋新增5完全一致（`this_round_files_not_actual`为空），`changed_by_others`为空；前端233个文件改动/新增/移除全为0，本轮前端一行未动，三道前端门禁只证明「后端加了一张表和一半日志实现之后，未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」。一处回归由完整套件抓到而非人眼：`TestProjectParseUpgradeFrom35PreservesPendingEvents`在全新schema上失败于`no such table: project_file_renames`，因为该用例故意在版本35的库上模拟旧二进制调用`SetPackInstanceDir`（本轮给它的pending计数加了第二张表）；修法是让测试写旧binary真正执行的那条语句，而不是让新binary去读一张尚未升级的表——生产`Open()`总是先迁移再构造Repository，不存在这条路径。



已知缺口按事实保留，且第一条是本轮自己的验收边界：**本段只有Windows证据**。用例跑在区分大小写敏感表述之外的NTFS上，`a.json`→`A.json`按别名被拒；在Linux/macOS上同一请求是一次真移动，`path_key`相同而`path`不同，那要靠`project_file_entries`的主键与本轮放行的纯改拼写分支才能成立，尚未在这两个平台跑过，手册验收条因此把这两平台标**待验收**。**已经`indexed`的文件被移动后不会触发重解析**：`project_file_changes`无法引用移动意图，需要一张认识移动的重解析队列（新migration加调度器改造）才算补齐手册第3条「更新来源/事件与正文一致」；`outbox_events`今天没有任何消费者（`delivered_at`从未被写入），`project.file.moved`只是与Save对称的残留而不是驱动。删除与tombstone、目录创建与递归、启动恢复的宿主生命周期入口（当前只有`Project.Recover`，没有宿主在开包时调用它）、孤立blob的GC（FS-07）均属H07后续切片。本轮未起停两端dev服务、未触碰`%TEMP%\mpack-data`——**共享库仍是schema版本39，0040尚未在那里应用，运行中的服务也还是旧binary**，本轮所有移动实现只在临时目录的真实SQLite库上被验证过；重启、迁移或目录重建须取得用户当轮明示。



下一步仍在H07内且不依赖起服务：按手册顺序补删除（含恢复所需字节与索引tombstone，不能只remove磁盘）→目录创建/递归（先定规模预算与中断恢复）→启动恢复的宿主入口（打开项目不自动扫描，恢复完成后才放行相关写入，外部冲突提供状态而非无限retry），以及已移动文件的再索引队列；FS-02要对外服务时先写正式契约再写调用者。H04仍需用户当轮明示才能起共享栈。本轮未重启或迁移共享服务、未另起实例、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，未编辑任何已应用迁移（0035—0039原样），`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean或广泛stage他人既有改动。工作树为共享状态，本轮结束时`git status --porcelain -uall`实测2972条、staged为0（比门禁收尾时多出的那一条就是这份收尾验证据自己，状态记录把它算进去了而不是悄悄留一条差额）。证据：`../tests/evidence/resourcefs-2026-10-10/h07a-rename-backend-verification.json`、`h07a-rename-frontend-verification.json`、`h07a-rename-gates-summary.txt`与16份门禁日志、`h07a-rename-post-checkpoint-verification.json`（收尾验证重算两份证据记录的2372＋233个源码哈希，0处不一致、0个缺失；把16道门禁的退出码与日志文件名逐条对上汇总台账；确认没有任何门禁日志比它声称覆盖的源码更旧；状态检查全真，其中包含「`Recover`先结算写操作再重放移动」「`unfinishedPaths`同时数`project_file_operations`与`project_file_renames`两张表」「HTTP层除既有的`RenameWorkbenchFolder`（改的是工作台目录行，不是磁盘移动）之外没有任何rename/move」「除模块与宿主日志实现之外没有任何调用者」这四条本轮新增的事实性断言；本轮四份文档无新增断链。该脚本第一版有三条断言自身写错：调`git grep`的辅助函数在非零退出时抛错，而「没有调用者」正是无匹配＝退出1；引用了一个并不存在的`routes_project_files.go`；又按`PendingWrites`这个名字去找写的pending方法，而模块里那半部叫`Journal.Pending`。三处都改的是检查本身，没有改动任何源码、日志或文档）。阶段报告见[2026-10-11 H07 文件移动/重命名](history/2026-10-11-h07-project-file-rename-session-summary.md)。目标仍active：H07第一段不等于FS-02完成，更不等于FS-00至FS-07或WK2-P01完成；H01/H02四段/H03的验收都还是pending。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-10 23:51:48



分支`DEV_2610-WK2`，本机时间Asia/Hong_Kong精确到秒。H02第四段已落地：固定generation的图标字节现在真的可取。发布链路三段式——`service/catalog_icon_bytes.go`的`recordIconBlobs`在`rebuildItemCatalog`**发布之前**把每个渲染结果写进`<dataDir>/blobs/<sha1[:2]>/<sha1>`并把地址回填`store.CatalogIcon.SHA1/Location`；发布器经既有`registerScopedFile`落成`file_objects.sha1`与一条`availability='available'`的`file_locations`（`apps/server/internal/store/catalog_generation_repo.go:215`）；读取侧`store/catalog_query_icon_file.go:ReadCatalogIconFile`只报**本代自己登记的**blob事实，`service.ReadCatalogIconBytes`打开该地址、出图前把长度与SHA-256逐字节比对。无需新migration（`file_objects.sha1`与`file_locations`在0015已存在，本轮只是填真值）。新端点`GET /api/packs/{packId}/catalog/resources/{keyId}/icon`只出字节：`Content-Type`取本代记录的mime、`X-Content-Type-Options: nosniff`、`ETag`即状态读取里已有的`inputSha256`，带`generation`时`Cache-Control: private, max-age=31536000, immutable`、省略时`private, no-store`；本轮**不实现**`If-None-Match`/304。契约见[固定版本的资源摘要、批量名称、图标状态与图标字节契约](../api/catalog-resource-detail.md)，缺口清单第1项（图标字节）已闭合并把原分析保留在文档里。



四处判定按事实而非便利。**先写字节后发布**：中断只留下不被任何行引用的孤立blob（可回收，GC属FS-07/H07），反向会留下指向空气的行即不可服务状态。**落点形式由`blobstore.Store.Location(digest)`单独提供**：`Put/Open/Remove`此前各自`filepath.Join`拼路径且只校验长度40，现四处共用同一形状且校验改为`^[0-9a-f]{40}$`（小写十六进制），库里读出的带分隔符或大写坏值不再有越界机会。**四种「没有字节」互不等价**：404`catalog_key_not_found`（本代没发布这个key）/404`icon_not_recorded`（无`catalog_icons`行）/404`icon_failed`（有非`ready`行、带渲染器原因）/404`icon_bytes_unrecorded`（`ready`行但本代未登记落点——正是本轮之前每一代的真实形状），另有409`icon_blob_unavailable`（登记了落点而文件已不在）与409`icon_blob_corrupt`（文件在但指纹或长度不符、或落点非法）；把前四种合并成「没有图标」会让客户端替它没查过的东西说谎。**`file_locations.availability`有意不作判定**：读取每次都按本代SHA-256重算，被标`missing`或`corrupt`的行既不会拒好字节也不会放坏字节。单图超1 MiB不登记落点、只在任务`warnings`说明并继续发布。失败与无字节都**不回填旧generation**，要拿字节须重建一代。



测试先行落在四层且各层先见过失败：blobstore的`TestLocationRecordsThePathPutWrites`钉住「登记地址就是`Put`写过、`Open`读回的那个」并逐个拒绝空串/大写/非十六进制/`..`开头/带分隔符；store的`TestCatalogIconFileReadReportsTheBlobItsOwnGenerationRecorded`用两次真实发布证明被钉住的旧代仍报自己那代`sha256`、非`ready`行不声称有blob、未尝试key返回空状态、未发布key返回`ErrCatalogKeyNotFound`，`TestCatalogIconFileReadDistinguishesNoBytesFromNoIcon`钉住「无行」与「有非ready行」不互换；service四个用例证明写入先于发布、字节落在被登记路径、超限只警告、四种404与两种409各自独立；httpapi的`TestCatalogIconBytesEndpoint`从live响应断言头与字节、逐条错误码，删掉blob后拿到409`icon_blob_unavailable`而不是空图——keyId全部由`/catalog/names`真实响应取得，测试没有自己重算作用域ID。



门禁16道全部`exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块`GOWORK=off`测试/vet、固定原生匹配器测试/vet、本轮与既有链路23个Go文件`gofmt`、后端无缓存完整`go test -count=1 -p 1 ./...`（13包ok）、`go vet ./...`、blobstore地址定向5项、store图标定向4项、service图标定向12项、httpapi图标定向2项、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、契约14项、前端26文件130项、生产构建（`tsc -b && vite build`含类型检查）。源码指纹后端2367相对第三段基线2362改动恰为6个、新增恰为5个、移除0、`changed_by_others`空；前端233个文件改动/新增/移除全为0——本轮前端一行未动，前端三道门禁只证明「后端加了二进制端点后未改动的apps/web3仍全部通过、夹具仍逐字段比对live响应、生产构建仍成功」。`MPACK_RECORD_WEB3_FIXTURES`本轮未设置，两个HTTP夹具只比对未重写，因此新端点确实没改任何JSON响应形状。



已知缺口按事实保留：**没有任何调用者**，工作台仍用`GET /api/packs/{packId}/catalog/icon?itemId=`（旧兼容表BLOB，按`(pack_id,item_id)`取、不带generation），换成新端点并按四种「没有字节」分别出话术属H04；`editor/ModeIndex.tsx`、`ItemGrid`、`RecipeCard`仍走旧Provider全目录，页面级与浏览器级证据仍缺；旧generation一律读作`icon_bytes_unrecorded`；孤立blob回收未做；`If-None-Match`/304未实现；H02剩余为深层嵌套标签逐成员证据、`mention`与确定输入/输出分开查询、成员反向分页。H02第四段不等于H02验收，更不等于FS-00至FS-07或WK2-P01完成。证据：`../tests/evidence/resourcefs-2026-10-10/h02d-icon-bytes-backend-verification.json`、`h02d-icon-bytes-frontend-verification.json`、`h02d-icon-bytes-gates-summary.txt`与16份门禁日志、`h02d-icon-bytes-post-checkpoint-verification.json`（收尾验证重算两份证据记录的2367＋233个源码哈希全部一致、逐条比对16道退出码与日志时间、确认没有门禁日志比它声称覆盖的源码更旧、状态检查全真、本轮文档无新增断链；该脚本第一版把前端指纹的`apps/web3`相对键按仓库根解析，233个文件因此全读成缺失，修的是检查自身的基准目录，没有改动任何源码、日志、文档或状态字段）；阶段报告见[2026-10-10 H02 图标字节](history/2026-10-10-h02-icon-bytes-session-summary.md)。



下一步仍是H04，而H04需要用户当轮明示才做得动：页面接线与回归必须起`scripts/dev.ps1`并可能触碰`%TEMP%\mpack-data`，共享数据目录的重启/迁移/重建按约定须取得当轮明示，因此本轮及上一轮都停在「无调用者」这一侧。可先于授权完成的H04前置工作是把`CatalogState.ts/CatalogContext.tsx`分出控制状态（包、语言、generation、刷新/错误）与资源页数据，把物品列表与搜索的读取键做成含generation与完整筛选parts的纯函数，接入按新契约已定名字的三个端点（不另造接口名，配方视图不重新引入全量`itemById/tagById` Maps）。H02剩余里不依赖服务起停的是深层嵌套标签逐成员证据与`mention`分开展示。本轮未重启或迁移共享服务、未另起实例、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean或广泛stage他人既有改动。工作树为共享状态，本轮结束时`git status --porcelain -uall`实测2945条（含他人在途改动与本轮新增证据文件；两个源码指纹目录`changed_by_others`皆空）、staged为0；收尾验证自身再往该目录多写一条，其`status_porcelain_live_entries`记为2946，这条差额由验证文件自己写明而不是悄悄改状态记录。目标仍active，当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-10 23:01:38



分支DEV_2610-WK2，本机时间Asia/Hong_Kong精确到秒。H02第三段已落地：逐key的图标失败原因现在是generation自己的事实。发布器对渲染失败的key多落一行`catalog_icons(status='missing', reason=渲染器当时的原因, source_kind='model', renderer_version=尝试版本)`，文件、宽高、mime与`input_sha256`一律NULL，也不写`catalog_icon_inputs`（`apps/server/internal/store/catalog_generation_repo.go:229-241`）；成功行仍在`:206-228`，两侧渲染器版本取自新常量`catalogIconRendererVersion`（`:282`），「哪个渲染器尝试过」只在一处拼写。无需新migration——`reason`列在0015已带`NOT NULL DEFAULT ''`。两个读取端口各在既有`catalog_icons` LEFT JOIN上多取`COALESCE(ic.reason,'')`（`catalog_query_detail.go:145`、`catalog_query_tag_members.go:131`），service DTO追加`reason`，web3的`catalogIconStatusSchema`由`ready|none`扩为`ready|missing|none`并按状态约束负载（ready带齐宽高/mime/64位SHA/版本且不带原因，missing带原因与尝试版本且不得声称有字节，none不带任何事实），未知状态仍让整个读取在客户端边界失败而不是猜邻近值。本轮**没有**新增页面调用者，未起停两端服务，未迁移或重启共享数据。



两处判定按事实而非便利。落行条件是`IconStatus=='missing' && IconReason!=""`：没有原因的missing只可能来自手工夹具而不是渲染器，写成行等于把「未记录」伪装成「记录了一个没有原因的失败」；从未尝试渲染的key（没有item模型）继续不落行，所以`none`仍然只由「本代没有图标行」推导，读取端口不会替未尝试的key编造原因。第二处是历史不对称：失败行只由新发布的generation写出，**不回填旧generation**，此前版本对失败key仍读`none`；这与「同一版本的图标字节只能在该版本发布时确定」是同一件事，已作为独立小节「图标状态的历史不对称」写进契约文档而不是藏进缺口清单。`reason`有意保持开放字符串而不是枚举，取值来自渲染器（今天`missing_texture`/`requires_tint`/`unsupported_rotation`/`unsupported_model`，`internal/service/item_icon_render.go:87,96,140,233`、`item_model_resources.go:412,427,430`），渲染器多一种判定不需改契约。



测试先行体现在两处新增：store的`TestCatalogGenerationRecordsIconFailureReasons`用一次真实发布（成功key、两种失败原因各一个、一个从未尝试的key）断言行形状、外键检查为空、`catalog_icon_inputs`零行、同一key在`ResolveCatalogNames`与`ReadCatalogTagMembers`逐字段一致，并在第二次发布修复其中一个key后证明被钉住的旧generation仍保留自己那代的失败事实；service的`TestCatalogIconStatusReportsOnlyPublishedFacts`锁定DTO键顺序与ready/missing/none/未知状态四分支负载，并用`reflect.DeepEqual`要求两个读取端口的图标映射不得各自演化。



门禁14道全部`exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块`GOWORK=off`测试/vet、固定原生匹配器测试/vet、本轮与既有读取链路共14个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`、`go vet ./...`、store图标定向2个顶层测试、service图标定向1个、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、两个契约测试文件14项、前端26个测试文件130项、生产构建（`tsc -b && vite build`含类型检查）。源码指纹后端2362相对H03基线改动恰为本轮10个、新增0、移除0，其余2352逐字节未变；前端233改动恰为本轮5个、新增0、移除0；`changed_by_others`两侧皆空，说明这轮在共享脏树里只写了它声明碰过的文件。第一次运行门禁全绿但前端指纹采集把键写成仓库根相对路径，与基线的`apps/web3`相对口径不符（表现为全部文件被判新增），修正口径后14道整体重跑而不是只改证据JSON。两个HTTP夹具由`recordWeb3Fixture`在`MPACK_RECORD_WEB3_FIXTURES=1`下从live响应重录，之后的普通运行逐字段比对通过，因此夹具既不能手工编造也不会因代际漂移失真。收尾验证`h02c-icon-post-checkpoint-verification.json`重算两份证据记录的2362+233个源码哈希全部一致、20项状态检查全真、无门禁日志比它声称覆盖的源码更旧、本轮文档无新增断链；该校验脚本第一版有两条断言自身写错（把SQL的`?`当字面量写进正则、假定每条`evidence[].source`都必须是文件路径而历史约定里60个任务用文字定位），改断言后重跑，没有为了让检查通过而改动源码、日志、文档或状态文件。



已知缺口按事实保留：固定generation的图标字节仍拿不到（`registerScopedFile`从不登记`file_locations`，`catalog_icons.file_id`指向无字节对象，按key出图仍须改发布链路），且读取端口还要能区分「这个版本没记录字节」与「这个key没有图标」；旧`/catalog/icon`兼容调用未改，含generation的图标缓存键属H03调用者侧；深层嵌套标签的逐成员证据、`mention`与确定输入/输出的分开展示、成员反向分页未完成。页面级与浏览器级证据仍缺，`getWorkbenchSnapshot`未从新链路移除（H06）。H02第三段不等于H02验收，更不等于FS-00至FS-07完成。



下一步是H04：`CatalogState.ts/CatalogContext.tsx`分出控制状态（包、语言、generation、刷新/错误）与资源页数据，物品列表与搜索改用`CatalogRequestStore.read`按含generation与完整筛选parts的键读取，切包/换语言/改筛选调`bumpScope`、订阅走`observe`、退订即释放，控制信息与首页版本不一致用`readGroup`固定到同一版本；图标显示要按新三态出话术（`missing`给原因、`none`不给失败暗示），不得把`none`渲染成「不支持」。三个新端点的调用者按[固定版本的资源摘要、批量名称与图标状态契约](../api/catalog-resource-detail.md)与[固定版本的标签成员分页与匹配证据契约](../api/catalog-tag-members.md)已定名字接入，不另造接口名，配方视图不得重新引入全量`itemById/tagById` Maps。H04起停与页面回归须先用`scripts/dev.ps1`/`dev-stop.ps1`并取得当轮对`%TEMP%\mpack-data`的授权。证据：`../tests/evidence/resourcefs-2026-10-10/h02c-icon-backend-verification.json`、`h02c-icon-frontend-verification.json`、`h02c-icon-gates-summary.txt`、`h02c-icon-post-checkpoint-verification.json`；阶段报告见[2026-10-10 H02 图标失败原因](history/2026-10-10-h02-icon-reasons-session-summary.md)。



完整目标active、FS-00至FS-07与WK2-P01仍未完成、H01/H02三段与H03存储层验收均pending；实现in_progress、验证partial、文档complete、交付working_tree。本轮未重启或迁移共享服务、未另起实例、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean或广泛stage他人既有改动。工作树为共享状态，本轮结束时`git status --porcelain -uall`实测2917条（含他人在途改动与本轮新增的证据文件；两个源码指纹目录里`changed_by_others`皆空，即本轮没有改写他人文件）、staged为0。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-10 22:05:48



分支DEV_2610-WK2，本机时间Asia/Hong_Kong精确到秒。H03存储层已落地：新增`apps/web3/src/app/catalogRequestStore.ts`（不依赖框架的目录请求存储）与`apps/web3/tests/catalog-request-store.test.mjs`（16个用例，经esbuild在运行时加载生产模块本体）。缓存键为pack、generation、locale、view与该读取的完整分页/筛选parts，逐段长度前缀拼接且parts按键排序，因此用户可改的包名无法拼出分隔符去借用别的包、别的版本或别的视图的答案。行为按手册第1—5条实现：同键并发读合并为一次请求；每个调用者有独立取消/释放语义，最后一个等待者离开才真正取消底层请求；`bumpScope`只推进序号并在投递时拒绝晚响应（`CatalogStaleError`），不牵连同键其它订阅者；条目/字节/过期三预算同时约束、按最近使用淘汰；`readGroup`把多键固定到同一generation，不一致就整体钉住重读一次，第二次仍不一致抛`CatalogGenerationConflict`而不是拼成一屏；`observe`把pending、值、错误分开投递，0结果走值通道。默认预算240条/8MiB/10分钟并记录了依据（每页≤200行、批量名称≤200个ID，故字节预算实际生效、条目数只是扇出护栏，generation固定的条目永不变化所以TTL只是内存释放界）。本轮不改任何Go代码、不新增migration、不加依赖，`CatalogState.ts`/`CatalogContext.tsx`/`api/catalogQuery.ts`/`api/http.ts`一行未动，**没有任何组件调用它**，接入与浏览器回归属H04/H05。



两处取舍按事实而非便利，其中第一处回退了自己先前的写法：最初的`bumpScope`顺手取消了该scope下在飞的请求，写「一个调用者取消不能拿走别人的答案」与「superseded scope拒绝晚响应」两条用例时暴露出它与手册同一份要求冲突——同一个键可能还有不关心这个scope的订阅者，取消会让它一起丢结果；改为序号只用于投递时拒绝，物理取消落在最后一个等待者离开这一刻。第二处是被取消的请求其迟到响应一律不入缓存：传输层已被告知停止，晚到的正文可能截断（图标字节读取正是流式），用例以「gate在两个等待者都离开后才resolve」钉住并断言`entries=0`。首轮`node --test`整文件挂死是测试自造死锁（`evict`夹具让首个读取等的gate到测试后段才resolve），默认无超时的运行只是卡住不报错，改为冷键直接resolve并加`--test-timeout`；这是测试编写失误，不是被测模块缺陷。



门禁14道全部`exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块`GOWORK=off`测试/vet、固定原生匹配器测试/vet、H02两段已落地13个Go文件的`gofmt`收窄检查、后端无缓存完整测试/`go vet ./...`、store标签成员5个顶层测试、service标签成员3个DTO契约测试、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、本轮16个定向用例、前端26个测试文件130项、生产构建。源码指纹后端侧2362（`apps/server`+`modules/resourcefs`+`third_party/regexp2`）相对H02第二段基线新增0、改动0、移除0，即本轮确实没有碰后端任何文件；前端233新增恰为2个本轮文件、改动0、移除0。第一次跑门禁时前端整集因多套一层`bash -c`而把`$(ls ...)`转义坏了、退出2，修正后14道全部重跑而不是只替换那一行日志。



已知缺口按事实保留：没有页面调用者，故「快速输入A→B晚A不覆盖B」「切包语言后不显示旧数据」目前只在存储层成立，页面级与浏览器级证据待H04/H05；`getWorkbenchSnapshot`未从新读取链路去掉（属H06）；按key出图与逐key失败原因仍属H02剩余（需发布器写内容寻址字节与`file_locations`、写非`ready`行）；深层嵌套标签的逐成员证据、`mention`与确定输入/输出的分开展示、真实包性能与内存曲线均未完成。H03存储层不等于H03验收，更不等于FS-00至FS-07完成。



下一步是H04：`CatalogState.ts/CatalogContext.tsx`分出控制状态（包、语言、generation、刷新/错误）与资源页数据，物品列表与搜索改用`CatalogRequestStore.read`按含generation与完整筛选parts的键读取，切包/换语言/改筛选调`bumpScope`、订阅走`observe`、退订即释放，控制信息与首页版本不一致用`readGroup`固定到同一版本。三个新端点的调用者按[固定版本的资源摘要、批量名称与图标状态契约](../api/catalog-resource-detail.md)与[固定版本的标签成员分页与匹配证据契约](../api/catalog-tag-members.md)已定名字接入，不另造接口名，配方视图不得重新引入全量`itemById/tagById` Maps。证据：`../tests/evidence/resourcefs-2026-10-10/h03-request-store-backend-verification.json`、`h03-request-store-frontend-verification.json`、`h03-gates-summary.txt`、`h03-post-checkpoint-verification.json`；阶段报告见[2026-10-10 H03 存储层](history/2026-10-10-h03-request-store-session-summary.md)。



## 当前实施会话 · 2026-10-10 21:19:12



分支DEV_2610-WK2，本机时间Asia/Hong_Kong精确到秒。H02第二段已落地：`GET /api/packs/{packId}/catalog/tag-members`提供固定generation内单个标签成员的有界分页与逐成员匹配证据，完成`httpapi→service→store`链路与正式契约，前端补`src/api/catalogTagMembers.ts`的zod边界与真实HTTP夹具`src/api/fixtures/catalog-tag-members.json`。成员先按完整集合计数（仅`total=1`时）再按`sort_key,key_id`做keyset翻页，不用`OFFSET`、不把标签全部成员装进Go内存；证据只为本页成员读取，每成员≤4条、整页≤1000行，超预算整次413且不返回部分结果。每个响应在一个WAL读事务内解析generation，`generation/stale/completeness`、显示名、图标状态与证据同快照。本轮不新增migration、不改`query_version`取值、不加依赖、不扩展`modules/resourcefs`公开契约；实际页面仍走旧Provider全目录，本轮**没有**新增调用者，接入属H04/H05。



防漂移沿用第一段的同一投影并复用它：成员页的列与JOIN即`catalogQueryDisplayColumns/From`再加`catalog_tag_members`与`catalog_icons`两处本读取自己的连接，扫描仍走`catalogDisplayScanTargets`，于是同一个key在列表页、详情与成员页给出逐字段相同的显示值，三层测试各自锁住（store逐字段比对`ReadCatalogResourceDetail`、service用反射固定成员DTO的JSON键集合等于页面summary、httpapi比对live成员行与live页面行/详情行）。成员响应有意**不带`relations`**：本读取从不加载关系，返回恒空数组的同名字段会被读成「这个成员没有关系」而非「本次没有问」；前端schema直接展开页面summary的`.shape`去掉`relations`并由测试断言键集相等，不存在第二份成员显示模型。证据按事实而非便利表达：`entryOrdinal/nestedPath`原样转发发布器写入值（当前恒为`0`与`'[]'`），不伪造深层路径、不声称支持嵌套标签；`evidence: []`是「该版本记录了成员但没有定义证据」的已发布事实（典型来源是发布器为成员补建的引用条目），不是失败也不是未加载；证据行的定义身份经`content_definitions→parse_runs→pack_content_sources`链以LEFT JOIN读取，store层用真实解析链路（`PublishFile`写`Kind:'tag'`定义→`winners`→证据行）读回验证而非手工插行。`certainty`按行转发且不提供过滤参数——只能返回空页或全页的开关不是能力。



一处真实语义缺口由测试暴露并修正：游标此前只在显式传`generation`时校验版本，调用方省略该参数时旧游标被静默接受并在新目录上继续翻页，等于把两个版本的行为拼成一页；store层改为解析版本后一律比对游标内generation，并在store与httpapi两层各补一条断言（省略`generation`的旧游标判409`catalog_cursor_conflict`）。另按实测校正两处预期：游标范围指纹含packId，故别的包的游标是400坏输入而非404；空标签是200空数组加`total:0`而不是缺key。



门禁13道全部`exit=0`，仍为单次顺序执行、汇总最后一次性落盘：独立模块`GOWORK=off`测试/vet、固定原生匹配器测试/vet、本轮6个Go文件`gofmt`收窄检查、后端无缓存完整测试/`go vet ./...`、store标签成员5个顶层测试逐条PASS、service标签成员3个DTO契约测试逐条PASS（本轮把service DTO键集合单列为一道门禁，因为它锁的是响应形状而非行为）、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、前端25个Node测试文件114项、生产构建。源码指纹后端2362、前端231，相对H02第一段基线（2357/226）新增5与3、改动1与0、`removed=0`，改动集合恰是本轮文件；前端另有`index.html`与`public/paper-noise.svg`两项是因本轮把采集口径统一为「`apps/web3`下全部文件」而纳入的既有文件，已在证据JSON里注明非本轮改动。真实HTTP响应与已提交夹具逐字段一致（夹具由Go测试从live响应录制、漂移即失败），且没有任何门禁日志晚于被测源码文件的修改时间，证明门禁记录对应的就是当前这棵树。



已知缺口按事实保留：固定generation的图标字节拿不到（发布器登记`file_objects`元数据却从不写字节，`catalog_icons.file_id`指向无`file_locations`行的对象，字节只在无generation概念的旧兼容表BLOB里）、逐key失败/不支持原因需发布器写非`ready`行、深层嵌套标签的逐成员证据需解析器与发布器一并补、成员计数与成员集合分属两个端点且口径已写明（`/catalog/tag-suggestions`的`members`只算`confirmed`，本端点`total`算该标签全部成员行，今天发布器只写`confirmed`故两数必然相等但语义不同）、「某成员属于哪些标签」的反向分页未与本端点共用游标格式、`mention`与确定输入/输出未分开查询、含generation的缓存键属H03。H02第二段不等于H02验收，更不等于FS-00至FS-07完成。



下一步：H02剩余两项都要改发布链路（图标字节入内容寻址存储并登记`file_locations`、逐key失败/不支持原因写非`ready`行），可与H03并行（统一前端请求/取消/有限缓存，键至少含pack、generation、locale、keyId或完整ID集合）；随后H04/H05迁移物品列表与R/U、H06切断旧全目录主链路。新端点的调用者按[固定版本的标签成员分页与匹配证据契约](../api/catalog-tag-members.md)已定名字接入，不另造接口名，配方视图不得重新引入全量`itemById/tagById` Maps。证据：`../tests/evidence/resourcefs-2026-10-10/h02b-tag-members-verification.json`、`h02b-tag-members-frontend-verification.json`、`h02b-gates-summary.txt`、`h02b-post-checkpoint-verification.json`。



完整目标active、FS-00至FS-07与WK2-P01仍未完成、H01与H02两段验收均pending；实现in_progress、验证partial、文档complete、交付working_tree。本轮未重启或迁移共享服务、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean他人既有改动。工作树为共享状态，本轮结束时`git status --porcelain -uall`实测2877条（含他人在途改动；该数在写收尾证据之前测得，state.json本已在列表内、随后刷新只改内容，收尾证据JSON是唯一新增条目，故收尾后为2878条）、staged为0。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-10 20:26:16



分支DEV_2610-WK2，本机时间Asia/Hong_Kong精确到秒。H02第一段已落地：`GET /api/packs/{packId}/catalog/resources/{keyId}`（固定generation的单资源摘要＋完整关系）与`GET /api/packs/{packId}/catalog/names`（去重后≤200条的批量显示名与图标状态）完成`httpapi→service→store`链路与正式契约，前端补`src/api/catalogDetail.ts`的zod边界与真实HTTP夹具。数据源仍是已发布查询投影加`catalog_entries.availability`与`catalog_icons`，每个端点在一个WAL读事务内解析generation并读完全部行，`generation/stale/completeness`与名称、关系、图标状态同快照。本轮不新增migration、不改`query_version`取值、不加依赖、不扩展`modules/resourcefs`公开契约；实际页面仍走旧Provider全目录，本轮**没有**新增调用者，接入属H04/H05。



防漂移是三处单一来源：SQL列/JOIN/扫描绑定由`catalogQueryDisplayColumns/From/catalogDisplayScanTargets`一处提供，列表页、详情、批量名称共用；名称回退链（请求语言→`en_us`→ID）是同一段COALESCE；服务层`catalogResourceSummary`同时喂页面与详情，前端详情schema复用页面summary的`.shape`且键集相等由测试锁定。两处真实缺陷由测试暴露并修正：扫描辅助函数返回结构体副本导致整行读回零值；`queryRecipeRelations`向切片追加，详情必须读回追加后的首元素。版本固定按事实执行——`keyId`与资源ID分开，指定generation缺key判404`catalog_key_not_found`，不回退别的版本也不改查最新目录（由第二次真实发布证明：旧版本保留旧名且`stale=true`，新版本显示新名，后发布key在旧版本404、在当前版本可读）。图标只报`ready`（有`catalog_icons`行）与`none`（无行）并原样转发`mime/宽高/rendererVersion/inputSha256`，不返回字节、不把「没有行」说成「不支持/失败」；发布器只写成功行，所以逐key失败原因不属于任何generation的不可变事实。批量读取不设行数阈值而是由schema论证上界：`content_keys`的`UNIQUE(pack_id,kind,registry,resource_key,qualifier)`＋发布器恒写空qualifier＋投影主键`(pack_id,generation_id,key_id)`，每请求ID至多一行，扫描规模由请求长度决定；语句仍按`sort_key,key_id`取首行以保持将来可复现。



门禁12道全部`exit=0`，且改为单次顺序执行、汇总在全部完成后一次性落盘（此前两个脚本并发写同一summary造成过交错行，已重跑取证）：独立模块`GOWORK=off`测试/vet、固定原生匹配器测试/vet、本轮8个Go文件`gofmt`收窄检查、后端无缓存完整测试（13包`ok`）/vet/`go mod verify`、store目录读取18个顶层测试逐条PASS、`go test -run Catalog ./internal/httpapi/`、前端24个Node测试文件107项、生产构建。源码指纹后端2357、前端226，相对H01基线（2353/223）新增4与3、改动4与1、`removed=0`，改动集合恰是本轮文件；真实HTTP响应与已提交夹具`catalog-resource-detail.json`逐字节一致。zod边界做变异检查：`status`枚举放宽或空事实分支放行都会让契约测试失败，恢复后7项复绿且文件逐字节复原；此前一条变异无暴露，已补「无事实的`status:'failed'`也必须被拒」的断言，并删掉两处无断言占位。修掉的风险：`gofmt -l .`在全仓列出5个HEAD即未格式化的文件（`git status`对它们为空，非本轮改动），故门禁按本轮文件收窄并如实记录，未顺手格式化他人已提交代码。



已知缺口按事实保留：固定generation的图标字节拿不到（发布器登记`file_objects`元数据但从不写字节，`catalog_icons.file_id`指向无`file_locations`行的对象，字节只在无generation概念的旧兼容表BLOB里）、逐key失败/不支持原因需发布器写非`ready`行、`viaTag`匹配证据与标签替代成员有界分页未做、`mention`与确定输入/输出未分开查询、`/catalog/icon`旧兼容调用未改且含generation的缓存键属H03。H02第一段不等于H02验收，更不等于FS-00至FS-07完成。



下一步：补完H02剩余或并行推进H03（统一前端请求/取消/有限缓存，键至少含pack/generation/locale/keyId或完整ID集合），随后H04/H05迁移物品列表与R/U、H06切断旧全目录主链路。两个新端点的调用者按[固定版本的资源摘要、批量名称与图标状态契约](../api/catalog-resource-detail.md)已定名字接入，不另造接口名，配方视图不得重新引入全量`itemById/tagById` Maps。证据：`../tests/evidence/resourcefs-2026-10-10/h02-detail-verification.json`、`h02-detail-frontend-verification.json`、`h02-gates-summary.txt`。



完整目标active、FS-00至FS-07与WK2-P01仍未完成、H01与H02第一段验收pending；实现in_progress、验证partial、文档complete、交付working_tree。本轮未重启或迁移共享服务、未加载新schema、未导入新包、无浏览器与真实包性能回归、无游戏/GPU压力/分析器/强制GC、无提交或推送，`pack-44a01868d84cd1248352802b`与原导入备份保留，未reset/clean他人既有改动。工作树为共享状态，本轮结束时`git status --porcelain -uall`实测2850条（含他人在途改动，不含随后写入的收尾证据文件本身）、staged为0。当前聊天可见上下文partial。



## 当前实施会话 · 2026-10-10 19:37:00



分支DEV_2610-WK2，本机时间Asia/Hong_Kong精确到秒。H01已落地：`/catalog/stats`、`/catalog/namespaces`、`/catalog/tag-suggestions`、`/catalog/filter-counts`四个只读端点完成`httpapi→service→store`链路与正式契约，前端zod边界`src/api/catalogMetadata.ts`和跨语言oracle同步交付；计数全部来自已发布查询投影，在一个WAL读事务内解析generation，数字与`generation/stale/completeness`同快照。本轮不新增migration、不改`query_version`取值、不加依赖，旧已发布generation无需重建目录；实际页面仍走旧Provider全目录，调用者切换属H03—H06，仍未完成。



口径与错误语义按证据固定并写明差异：`craftableItems`按输出关系`role='output' AND ref_kind='item'`的去重目标ID计，不按certainty过滤、不含标签与提及，可合成集合含未出现在物品列表里的直接输出（oracle 13物品对5可合成），与`items`不可互校；标签成员只计已确认，同一标签ID在两个registry是两个内容键，块成员数不移动物品数字；命名空间改为`count`降序、`ns`升序的可复现排序（旧实现随旧快照出现顺序而变，属已记录行为改变），`ns=""`仅出现在非MC资源类型，`prefix`是不区分大小写子串、对无冒号资源按完整ID匹配；辅助端点拒绝`sourceId`/`locale`。0与不可用严格区分：未就绪409`catalog_query_not_built`、无目录409`catalog_not_built`、游标或版本冲突409`catalog_cursor_conflict`、正则超预算422且整次作废，计数失败不返回部分结果、不退回全目录。



门禁九道全部`exit=0`：独立模块测试/vet（`GOWORK=off`）、固定原生匹配器测试/vet、后端无缓存完整测试/vet/`go mod verify`、前端23个Node测试文件100项、生产构建。源码指纹后端侧2353、前端侧223，相对sort基线（2348/219）新增5与4、`removed=0`，改动集合恰是本轮H01文件。跨语言oracle由生产函数生成（13/6/5、18筛选例、6标签例、5命名空间），改坏`craftable`、单个条件数或单个标签成员数会同时让Node parity与Go store oracle失败；真实HTTP响应与已提交夹具`catalog-metadata-helpers.json`逐字节一致（`-count=2`复验）。修掉一处生产UI缺陷：`FilterBuilder`仍写`t.members.length`，在标签建议改为数字后渲染`undefined 物品`，已改为`${t.members}`并由parity测试与构建锁定。证据：`../tests/evidence/resourcefs-2026-10-10/h01-metadata-verification.json`、`h01-metadata-frontend-verification.json`、`h01-gates-summary.txt`；契约：[统计与搜索辅助契约](../api/catalog-metadata.md)。



下一步：按手册执行H02（按需详情、图标、标签与解析状态），再进H03统一前端请求/取消/有限缓存，然后H04/H05迁移物品列表与R/U、H06切断旧全目录主链路。四个辅助端点的真实调用者要在H03—H05按已定契约接入，不要另造名字。共享服务本轮实测未监听且未擅自用`scripts/dev.ps1`/`dev-stop.ps1`起停；影响界面的两处改动只由Node parity与`tsc && vite build`覆盖，尚无浏览器与真实包性能结论，接手者若要做浏览器回归或新包导入，须先取得当轮授权。



完整目标active、FS-00至FS-07与WK2-P01仍未完成、H01验收pending（本文交付不等于验收通过）；验证partial、用户验收pending。未重启或迁移共享数据库、未加载新schema、未导入新包、无游戏/GPU压力/分析器/强制GC、无提交或推送，`pack-44a01868d84cd1248352802b`与原导入bak保留，未reset/clean他人既有改动。



## 当前接力文档会话 · 2026-10-10 12:35:24



已完成代码驱动的接力执行手册，列出模块边界、现有链路、H01—H11实施步骤与验收、完整FS审计及可复制任务提示；本轮未修改运行代码。系统实施目标实测为paused，校正旧当前摘要active；完整模块仍未完成。



接手入口：[文件与资源模块执行手册](../architecture/resourcefs-agent-playbook.md)。恢复实施后先读第0—6节，执行H01，再按H02—H11推进；H编号不替换原FS-00至FS-07。全局统计与提示端口目前未实现，手册标明候选设计。实现in_progress、验证partial、用户验收pending、文档complete、Git为working_tree；无提交或推送。



本轮仅文档核对：2348个模块/后端/兼容组件及219个前端源码指纹仍匹配sort阶段通过基线；本地链接与11项任务验收已核对。没有新功能测试、实际页面、真实包性能或新包回归结论。证据：[文档核对](../tests/evidence/resourcefs-2026-10-10/playbook-document-verification.json)。保留原问题与bak。未重启/迁移共享服务，当前无本轮启动的运行中进程handle。



此前当前摘要写active；本次get_goal只读实测为paused，已校正当前机器记录，以下历史阶段保留当时表述。当前上下文partial，不能声称已取得全部旧聊天。



## 当前实施会话 · 2026-10-10 12:20:57



分支DEV_2610-WK2，本机时间精确到秒。独立文件与资源库已接持久保存恢复、候选解析及固定版本索引查询；宿主已补中文/拼音/组合筛选/有界正则，并实现发布时生成排序键、四种升降序、双向/末尾seek及可选完整结果总数。名称语言回退与稳定同名顺序受生产前端对照保护。实际前端按需页面、全局可合成/配方统计与跨命名空间提示、完整来源/监听/增量发布、移动删除恢复、修改/Git/固定构建和新包性能回归仍未完成。



独立resourcefs、固定兼容组件及后端无缓存完整测试/vet、go mod verify均通过；2348个模块/后端/完整组件快照、SQL、夹具、许可及依赖文件指纹稳定。前端22文件92项Node回归及生产构建通过，219个源码/测试/夹具/配置指纹稳定。57名称8种完整排序/双向跨页/直接末尾与实际生产排序对照、完整计数与正则/语言回退、历史版本/相关性/游标绑定、12种实际索引seek计划、38升级/重开/作用域/级联/发布预算失败保留旧版本、HTTP与非MC库端口验证通过。实际页面与真实包性能仍未验收。证据：`../tests/evidence/resourcefs-2026-10-10/sort-final-verification.json`、`sort-frontend-verification.json`；规则：[排序ADR](../decisions/ADR-2026-10-10-catalog-ordering.md)。



下一步：先补全局物品/可合成/配方统计与跨命名空间提示，再把实际CatalogState、物品列表、R/U、详情和搜索接到固定版本按需查询；实现生命周期、取消、有限缓存与Home/End双向导航，停止常规全目录下载。保留现有中文/拼音/标签/组合筛选/正则及排序语义；名称真实集合仍需扩大对照，固定CLDR表不宣称全部浏览器Unicode排序等价。继续来源启用/优先级、外部变化/环境失效、增量generation、移动删除恢复及真实修改/Git/固定构建和新包回归。共享服务迁移仍遵守当轮授权。



完整目标active、用户验收pending。新增schema39未加载共享库，没有重启/共享迁移、新包、游戏/GPU压力、分析器/强制GC、提交推送或bak清理。



## 当前实施会话 · 2026-10-10 08:16:21



分支DEV_2610-WK2，本机时间精确到秒。独立文件与资源库已接持久保存恢复、候选解析和固定版本查询；宿主已补中文/拼音、标签/命名空间/AND-OR筛选和有界正则。正则在已发布索引词上执行，支持现有断言与反向引用，匹配原始名称；超限整页失败并释放会话。实际前端分页、排序/计数/末尾导航、完整来源/监听/增量发布、移动删除恢复、修改/Git/固定构建及新包性能回归仍未完成。



独立resourcefs、固定兼容组件和后端无缓存完整测试/vet及go mod verify通过；2342个模块/后端/完整组件快照、SQL、夹具、许可及依赖文件指纹稳定。前端21文件91项Node回归与生产构建通过，217个源码/测试/夹具/配置指纹稳定。125表达式31250次词匹配和387组查询对照生产前端；241结果完整分页、原始名称、历史版本/游标、FTS计划、取消/预算/并发隔离和HTTP路径通过。实际页面、整包性能和新包尚未验收。证据：`../tests/evidence/resourcefs-2026-10-10/regex-final-verification.json`、`regex-frontend-verification.json`、`regex-upstream-verification.json`；规则与依赖：[正则ADR](../decisions/ADR-2026-10-10-catalog-regex-query.md)。



下一步：补齐服务端排序、列表总数/末尾导航和跨命名空间提示，再把实际物品列表、R/U、详情及搜索切到固定版本按需查询，停止常规全目录下载。保留默认目录顺序、中文名称/ID/type排序与升降序、全局可合成/配方数和Home/End交互；不以当前页排序或计数冒充完整索引。继续更多别名、来源启用/优先级、外部变化/环境失效、增量generation、移动删除恢复以及真实修改/Git/固定构建和新包回归。已通过的中文/拼音/标签/组合筛选及正则不重复迁移；共享服务迁移继续遵守当轮授权。



完整目标active、用户验收pending；1.7GB和R/U实际性能尚未验收。复用schema38，未重启/迁移共享服务、导入新包、运行游戏/GPU压力、分析器/强制GC、提交推送或删除bak。



## 当前实施会话 · 2026-10-10 07:44:55



分支DEV_2610-WK2，本机时间精确到秒。独立文件与资源库已接持久保存恢复、候选解析和固定版本查询；宿主索引查询新增标签概念、原始标签、命名空间前缀及AND/OR组合条件，保留已验证的中文与拼音。MC概念由service解释，通用模块接受宿主字段，SQL查询完整索引后分页。实际前端按需加载、完整来源/监听/增量发布、移动删除恢复、修改/Git/固定构建及新包性能回归仍未完成。



独立模块/后端无缓存完整测试、vet及go mod verify通过，328个模块/后端源码、SQL、夹具、许可和依赖指纹稳定；前端20个文件90项Node回归与生产构建通过，215个源码/测试/夹具/配置指纹稳定。14物品1296组筛选和13个标签排序查询对照生产前端谓词；241成员跨页完整/去重、组合拼音、历史/当前成员隔离、游标绑定/预算/跨registry/SQL范围计划及真实HTTP回归通过。实际页面、整包性能和新包未验收。证据：`../tests/evidence/resourcefs-2026-10-10/filter-final-verification.json`、`filter-frontend-verification.json`。契约与决定：`../api/catalog-resources.md`、`../decisions/ADR-2026-10-10-catalog-query-filters.md`。



下一步：继续迁移正则/更多别名并验证语义和查询预算，补齐服务端排序及分页列表的总数/末尾导航，再把实际物品列表、R/U、详情和搜索接入按需查询，停止常规全目录下载。并继续来源启用/顺序、外部变化/环境失效与增量generation、移动删除恢复、真实文件修改/Git/固定构建及新包回归。已通过的拼音/标签/命名空间/组合筛选保留；不以显式不支持正则作为完成，也不隐式全目录回退。共享服务迁移仍遵守当轮授权，当前继续代码与临时测试夹具。



完整目标active、用户验收pending；并未解决实际页面1.7GB与R/U性能验收。没有新schema或依赖，schema38只在测试库验证；未重启/迁移共享服务、导入新包、运行游戏/GPU压力或分析器/强制GC、提交推送或删除bak。



## 当前实施会话 · 2026-10-10 07:24:35



分支DEV_2610-WK2，本机时间精确到秒。已发布资源查询增加全拼、首字母和中缀混合音节索引；转换只在宿主发布阶段做，查询不重新转换全目录。固定纯Go组件与前端生产谓词对照，241条结果分页完整、原文优先、禁止跳字与历史改名隔离通过。独立库改为与现有仓库对应的正式Go模块路径，同仓replace与无业务依赖边界保持。标签/来源/正则/组合筛选与更多别名、实际前端分页接入、来源/失效/增量generation、文件修改/Git/构建及真实包回归仍未完成。



最终独立模块/后端无缓存完整测试及vet、go mod verify全部通过；322个模块/后端源码、SQL、夹具、许可和依赖文件指纹稳定。前端19个Node文件的89项回归及生产构建通过，213个源码/测试/夹具/配置指纹稳定。41名称转换、883逐名称查询和311查询对全名称集合的跨语言生产谓词对照通过；37升级/FTS/作用域/级联/查询计划/HTTP拼音覆盖。真实页面、整包性能与新包回归未验收。证据：`../tests/evidence/resourcefs-2026-10-10/pinyin-final-verification.json`、`pinyin-frontend-verification.json`。依赖与规则：`../decisions/ADR-2026-10-10-catalog-pinyin-index.md`。



下一步：继续把现有 #标签概念、@命名空间/来源、正则、组合筛选及更多别名规则迁到完整后端索引，明确兼容和预算；保留当前已经通过的拼音规则。继续来源启用/顺序、外部变化/环境失效及增量generation，随后实际物品列表/RU/详情按需读取、真实文件修改/Git/固定构建与新包回归。已有页面暂不直接替换为语义不完整的新接口；不隐式全目录回退或扫描。共享迁移仍遵守当轮授权，继续代码与测试夹具。



完整目标active、用户验收pending。新schema38仅在测试库验证；未重启或迁移共享服务、导入新包、运行游戏/GPU压力、分析器/强制GC、提交推送或删除bak。单转换器普通进程内存观察不是实际应用或前端性能验收。



## 当前实施会话 · 2026-10-10 02:10:15



分支 DEV_2610-WK2，本机时间精确到秒。独立库新增无需文件根/Journal/解析器的只读 View；宿主已实现已发布目录的 SQL 分页、中文短词/多语言 ID 名称索引搜索、固定版本游标、R/U 反向关系与单条赢家原文读取，并接入 HTTP 和前端 zod/API 适配。实际前端页面尚未切换，拼音/别名、来源规则/增量 generation、文件监听与完整修改/Git/固定构建及真实包回归仍未完成。



独立模块与后端无缓存全量测试/vet通过；313 个模块/后端源码、SQL及依赖文件指纹稳定。18个前端Node测试文件的88项回归和生产构建通过，211个前端源文件、夹具、测试及配置指纹稳定。真实SQLite验证36升级/重复打开、旧资源标识保留、FTS一致性/级联清理、实际SQL查询计划、中文短词/完整分页/版本隔离与直接/标签关系；HTTP recorder实测夹具经前端zod验证。未验证真实包性能或实际页面接入。证据：`../tests/evidence/resourcefs-2026-10-10/query-index-verification.json`、`query-frontend-verification.json`。契约：`../api/catalog-resources.md`。



下一步：补齐后端拼音/首字母/混合拼音和别名搜索，保留现有搜索语义；继续来源启用/优先级、外部变化/环境失效和增量 generation。将实际物品列表、R/U和详情逐步接入新分页/单条读取，再完成真实文件修改、Git与固定构建及新包回归。查询不隐式构建或全目录回退；共享运行迁移仍遵守当轮授权，先继续代码和临时测试夹具。



完整目标 active，用户验收 pending。没有重启或迁移共享运行环境，没有新包导入、真实性能验证、游戏/GPU压力、提交推送或bak清理。



## 当前实施会话 · 2026-10-10 01:34:53



分支 DEV_2610-WK2。本机时间精确到秒。独立库已接持久文件 Journal 和受现有任务租约保护的单文件候选解析：有界事件派发、输入核对、解析批次/缓存/outbox 原子登记、旧事件淘汰、流式指纹和解析器预算。完整来源规则、监听/环境失效、增量 generation、SQL 分页/R/U、前端按需加载、Git/固定构建和真实包回归仍未完成。



独立模块与后端无缓存全量测试/vet、前端生产构建通过；305 个模块/后端源码与 SQL/依赖指纹稳定，前端源码指纹稳定。新增真实队列、数据库重开、租约/配置/文件 fencing、原子回滚、当前输入集合与未知来源隔离、35升级/完整性回归。共享服务/迁移、新包与性能未验收。证据：`../tests/evidence/resourcefs-2026-10-10/native-index-verification.json`、`native-frontend-build.json`。契约：`../architecture/resourcefs-indexing.md`。



下一步：继续来源启用/优先级和外部变化/环境失效处理，完成增量 generation；接入 SQL 分页、完整搜索、R/U 和单条定义查询，前端常规路径停止全目录下载。未判定物理来源保持 unknown，不以文件解析成功冒充目录/游戏就绪。共享运行迁移仍需当轮明确授权，先继续代码与临时夹具验证。



目标仍 active，用户验收 pending。未重启服务、迁移共享库、导入新包、运行游戏/GPU压力、提交推送或清理 bak。



## 当前实施会话 · 2026-10-10 00:54:09



分支 DEV_2610-WK2。本机时间精确到秒。独立模块已接入真实 SQLite 文件 Journal：持久意图、保存确认、新文件/来源与待索引事件原子登记、重开恢复、幂等与冲突保护；索引适配器、监听、查询、构建及真实包回归仍未完成。



最终独立模块测试/vet、后端完整 go test -p 1 ./... 与 go vet ./...、前端 npm run build 均通过，证据含源码 SHA-256 且执行前后稳定。新增 11 个测试函数，包含真实 SQLite 重开、失败回滚与恢复、原始来源复用和 Unicode 路径别名子用例。



尚无自动恢复/索引事件消费者或新增 HTTP/前端入口。仅记录 pending 文件变化，不声称资源已更新。FS-01 来源/分页/缓存、FS-02 移动/删除/清理、FS-03 增量索引/监听、FS-04 服务端查询、FS-05 修改/Git/固定构建、FS-06 其他资源及 FS-07 真实包回归继续推进。



下一步：接入现有 task 的文件变更消费者与单文件解析发布。先扩展 catalogGenerationInputs（当前只纳入已选模组）以接纳项目 document 来源，并校验解析输入指纹；保持既有目录权威，随后完成分页/R/U/单条定义查询和前端按需读取。共享迁移遵守 AGENTS 当轮授权，先继续代码与临时夹具验证。



源码 schema35，仅临时单元夹具升级；共享运行 schema本轮未重新查验，不能声明已加载35。无服务重启、共享迁移、新包导入、游戏/图形压力、提交推送或 bak 清理。旧 WK2、导出377文件遗漏、Git历史恢复、S01及 bak 保留事项仍有效。



方案：`../architecture/backend-project-filesystem.md`；持久契约：`../architecture/resourcefs-persistence.md`；进度：`../issues/backend-project-filesystem-progress.md`；证据：`../tests/evidence/resourcefs-2026-10-10/`。关联 `task-9e6b402b`。本轮目标 active，用户验收 pending。





## 当前实施会话 · 2026-10-09 18:36:46



分支DEV_2610-WK2，本机时间精确到秒。



进度页由元数据表改为名称与图标目录、上级关系/分支、真实达成条件及奖励详情。仅读取选中来源，逐页200条完整取回，目录每页固定60条；搜索末项及关系跳转会定位对应页。语言使用真实原版和当前来源资源，中文优先于英文回退；条件保持“组间同时满足、组内任选”的语义，目录上级不被误当成达成前提。



最终前端构建与76项回归通过（新增9项进度语义/分页/取消/语言层级测试）。只读真实包1399条：122条游戏进度、1276条配方解锁、1条隐藏条件；122条游戏标题全部解析。“来硬的”原位置为第1399条，旧表格limit1000确实遗漏，现在能显示铁锭条件与四级关系；实际图标32像素加载成功。12项浏览器夹具覆盖翻译、条件、分类、缺失上级、循环、错误条件、读取失败保留/恢复及切换项目取消旧请求；最终固定分页追加5项验证，60/60/15条、末项检索及上级定位通过。真实1280宽页面无横向溢出；390×844夹具无页面溢出，导航/详情独立滚动。后端未改，源码摘要匹配复用目录UI阶段完整Go/vet。



A01部分完成、用户验收待进行：当前关系仅限所选来源，跨模组上级明确显示缺失；模组自定义触发器及未知条件字段保留原标识/值，尚无通用业务解释；没有标题的配方解锁仍使用标识末段辅助命名，尚未解析配方名称；这是只读游戏进度浏览器，未实现进度编辑，也不替代FTB任务书。当前来源定义仍完整加载，未实现服务端搜索或按条读取。P01长时使用与进程总内存下降、新R/U时序，以及其它WK2、旧377文件导出遗漏、Git历史恢复、S01和bak保留事项均未完成；schema34仍未获当前明确加载答复，未重启迁移。



继续第二周问题：优先补P01长时使用、进程总内存及新R/U时序证据，利用同一用户页轻量验证，不做游戏/GPU压力/分析器/强制GC。A01已落只读浏览器和1399条完整读取，不重复从Key表格起步；跨来源上级、自定义条件、无标题配方命名及编辑仍待处理。接续R01/E01真实物品驱动配方编辑链路；schema34待已有当前明确答复，不重复询问、不擅自重启迁移。377导出文件遗漏/Git恢复/S01/bak保留。



证据：`current-validation-advancements.json`与真实数据/页面、12项夹具及最终分页5项追加记录。实际用户页留在“来硬的”，临时夹具关闭。没有重启、迁移、项目数据写入、游戏、压力、分析器、强制GC、提交推送或bak清理。应用旧目标仍active，工具不能替换未完成目标；项目本轮目标、分支与报告已更新。



## 当前实施会话 · 2026-10-09 09:46:55



分支DEV_2610-WK2，本机时间精确到秒。



原始配方定义改为字节保存、首次读取才还原；后台完成契约校验和提及索引之后，转移完整定义及偏移缓冲区，不复制全部原始对象。每份快照共享读取/写入函数，位置弱持有配方；首次读取后在原对象上保留普通属性，深层修改、显式赋值及身份不因缓存淘汰丢失。



前端构建和67项回归通过。缓存真实响应38235物品、43216配方、4262标签、132549引用及全部定义/目录序列化摘要一致；43216条定义初始未还原，读取一条后剩43215条。实际小夹具验证1×2槽位、失败保留/重试、挂起释放及项目切换，6个线程全部退出。最终真实读取27082214字节，定义10966205字节及172868字节偏移，交付原始payload对象为0，目录/索引关联成立且线程退出；后台至交付891.4毫秒，含线程启动/交付、排除此前网络，不能作点击耗时或改进对照。本阶段确认方向点击，未获得新的R/U精确时序；前批时序保留原阶段标注。后端源码匹配复用完整Go/vet。



最终阶段40个可选JS堆样本约123.5～151.0MiB；此前独立访问函数实验另存before-shared-accessors证据，不能混用为最终源码。短测未配对、未证明进程总内存下降或1.7GB问题已解决。此方案仍下载整份目录、保留全部定义字节；已读定义保留至配方释放，遍历/序列化及链路解释会还原大量定义，未实现服务端分页/逐条定义请求。较长使用、初次偶发超时、其它WK2及旧导出377文件遗漏/S01/bak保持未完成。schema34未获当前明确加载答复，未重启迁移。



继续P01真实使用与常驻内存证据：已完成后台读取和定义字节按需还原，不能重复把全部payload克隆说成现状。共享访问函数与对象身份/深层修改保持；完整序列化及链路解释仍可大量还原定义，未实现逐条服务端读取。当前无进程总内存下降结论；新R/U时序未验收，旧阶段数值不能绑定最终源码。采用同一用户页轻量验证，不做游戏/GPU压力/分析器/强制GC；有意义时接续A01/R01/E01独立任务。schema34仍待已有当前明确回答，不重复问、不擅自重启迁移。旧377文件导出遗漏/S01/bak保持。



证据：`current-validation-catalog-definitions.json`及全量比对/最终浏览器记录。前一份独立访问函数实验另存，不用于最终源码验收。用户页恢复竹门用途，临时夹具/诊断已退出。没有共享服务重启/迁移、项目数据写入、游戏、压力、分析器、强制GC、提交、推送或bak清理。整体目标active。



## 当前实施会话 · 2026-10-09 09:14:49



分支DEV_2610-WK2，本机时间精确到秒。



目录读取已改为一次性后台线程：转移响应缓冲区，在后台执行解码、现有校验、格式转换及索引构建，再一次发布目录和关联索引；完成、错误、取消及8秒期限都会退出线程。索引同一配方/检索键去重，原始refs、payload不改。平台无Worker时保留相同内联校验。



小夹具验证实际缓冲区脱离、对象关联、无效目录保留现有内容、只读重试、挂起释放及项目切换终止旧线程；最终6个线程全部退出。真实包27082214字节转移，38235物品/43216配方/4262标签交付、索引对象关联成立且线程退出。单次后台处理至交付920.2毫秒（含线程启动/交付，不含此前网络读取）；竹门R/U内容更新92.7/87.0毫秒，下一帧100.0/97.2毫秒，非精确绘制。前端构建60项回归通过；后端源码匹配复用完整Go/vet。



本轮40个可选JS堆样本覆盖约3分15秒，约121～149MiB；旧阶段短测约93～125MiB，阶段及环境未配对，不能据此定量推断改进，当前没有内存下降证据。统计不含全部线程/图像/GPU及进程总内存；结果交付仍有结构化克隆成本，未实现分页或按焦点读取。较长实际使用、1.7GB总占用与初次读取偶发超时原因仍未验收。目录管理读取提示属于未加载schema34的既有C01问题。



继续P01常驻数据量和读取链路：后台解码/校验/索引已通过真实Worker与60项门禁，27MB缓冲区转移并退出线程；不能再把JSON解码/索引主线程工作作为现状。JS堆新阶段121～149MiB，没有内存下降证据；继续检查常驻原始配方、按需读取/分页及交付克隆成本，勿把后台线程当作全部内存修复。真实R/U87～93毫秒为当前单次内容更新，非长期或精确绘制验收。目录schema34仍待已有当前明确回答，未获答复不重启迁移或重复提问；独立A01/R01/E01和旧导出377文件遗漏/S01/bak要求保持。



证据：`current-validation-catalog-background.json`及两份浏览器记录。CPU密集解码、现有Zod和索引移至一次性Worker，HTTP解码期限含后台阶段；真实对象引用一致、原始refs/payload夹具及拒绝/取消/超时回归通过。索引去重仅删重复登记，不删原始槽位。标准前端构建包含94.33KB线程产物，原有包体积/混合导入警告保留。用户页恢复竹门用途；目录管理提示是schema34未加载的既有C01，不据此判定新读取失败。未重启、迁移、写项目、启动游戏、压力、分析器、强制GC、提交、推送或清理bak。整体目标active。



## 当前实施会话 · 2026-10-09 08:41:47



分支DEV_2610-WK2，本机时间精确到秒。



搜索变化与网格键盘定位的时序已处理：修复前同轮清空搜索并End仍选旧列表末项；现在等当前URL补丁提交后，在最新已提交列表及列数上执行连续按键。动作排队只按提交信号唤醒，不持续轮询动画帧；关闭网格、空结果及项目切换撤销旧动作。移动前将键盘焦点放回网格，避免所聚焦格子被虚拟滚动卸载后丢失后续方向键。



200物品小夹具验证展开/缩小后End、连续方向键与Enter、空结果、卸载取消；手工控制导航提交验证等待及新项目不继承旧定位。真实38235物品包清空检索后只按一次End即到zerocore:debugtool，99个挂载格子；继续向左到yungscavebiomes:travertine，焦点保持网格；输入竹门后立即End定位竹门。前端最终构建与52项回归通过，后端未改，源码摘要匹配并复用完整Go/vet。



这次证明键盘定位时序与焦点保持，不等于整体性能验收。未测量新的按键到绘制耗时、长期使用、缓存释放收益或浏览器进程总内存；初次目录读取偶发超时根因未定位。目录schema34仍待已有当前加载确认；其它WK2及旧导出377文件遗漏/S01/bak要求继续保留。



继续P01剩余性能与初次读取超时根因：URL连续补丁及搜索待提交时End/方向键按旧列表问题均已修复，52项回归及真实包一次End已通过，不重复做该项。采用轻量、同一用户页和有界读取证据，不能从短期JS堆推定1.7GB总内存已解决；不使用游戏/GPU压力、性能分析器或强制GC。保留A01/R01/E01等独立领域未完成。目录schema34加载仍待已有当前明确回答，不重复提问、不擅自重启迁移；获答复后标准入口加载唯一服务，等待同一启动句柄，真实验证目录及Git恢复。旧导出377文件遗漏/S01/bak要求保留。



证据：`current-validation-grid-keyboard.json`及四份浏览器记录。最终夹具包含可手工提交的Memory数据路由，已覆盖等待中的订阅取消及项目作用域切换；纯键盘回归包含38235末项、连续方向、部分行边界、空结果/无效Enter、未知键及打开后不重放，URL readiness回归包含中间及最终确认/POP。当前后端源码摘要仍匹配完整Go/vet阶段。运行模块确认新hook，真实页恢复竹门用途，临时夹具已关闭。未重启、迁移、写项目、启动游戏、压力测试、分析器、强制GC、提交、推送或清理bak。整体目标active。



## 当前实施会话 · 2026-10-09 08:31:41



分支DEV_2610-WK2，本机时间精确到秒。



连续URL补丁状态丢失已复现并修正：清空检索与选物品、连续输入与展开运行栏分别从不同组件操作，修复前新条件被旧快照覆盖。现在每个路由共享待提交的最新检索状态，保留无关筛选及push/replace，历史或外部导航接管后清除旧补丁。三种路由浏览器夹具的连续操作、前进后退及外部导航通过；前端构建和46项回归通过。



真实包两次从已显示竹门的检索状态清空后立即End，查询保持为空，未再回退。检索尚未渲染完成时，首个End可能按上一份已渲染列表定位；检索稳定后再次End可到zerocore:debugtool，99个挂载格子，全部38235物品保留。一次新查询尚未进入DOM就执行清空的自动化序列未满足清空前提，单独保留且不计验收。没有测量本轮进程总内存或按键延迟，P01仍部分完成。



继续P01：独立处理搜索尚未渲染完成时End/方向键按旧列表定位的时序，连续URL补丁回退已经三种路由夹具验证并修复，勿重做该修复。保留整体性能未验收：进程总内存、较长使用和初次读取超时根因待验证；也可推进不依赖迁移的A01/R01/E01。目录schema34加载仍待已有当前明确回答，不重复提问、不擅自重启迁移；获答复后标准入口加载唯一服务并等待同一启动句柄，真实验证目录持久化及Git恢复。旧导出377文件遗漏、S01及bak保持。



证据：`current-validation-url-patch.json`及修复前后浏览器记录。原生产useSearchParams函数回调从渲染快照复制，无法合并同轮不同组件操作；已改为同路由Provider共享补丁队列。所有8个既有浏览器夹具及搜索组件静态渲染测试接入同一Provider，没有弱化原断言。首轮静态渲染测试因缺Provider失败，补齐入口后46项通过。构建原有体积及mods混合导入警告仍在。真实包查询保持空、末项可达；即时End时序单独保留。未重启/迁移/项目写入/游戏启动/分析器/强制GC/提交/推送/清理bak。临时夹具关闭，用户页恢复竹门用途，整体目标active。



## 当前实施会话 · 2026-10-09 03:53:39



分支DEV_2610-WK2，当前时间精确到秒。



搜索缓存生命周期已调整：拼音缓存随物品对象弱持有，旧目录释放后不再被全局名字缓存持续保留；名字及翻译变化可重新计算，标签概念词缓存限制256项。全拼、首字母、混合拼音、名字/翻译变化、同ID不同项目及大量概念查询语义回归通过；真实包zhumen、zmen及中文均能找到竹门。前端构建与39项回归通过。未量化该改动释放旧目录的浏览器内存效果。



在搜索缓存改动之前、读取恢复改动之后，同一真实工作台的40个JS堆样本覆盖约3分15秒，约93～125MiB，存在自然回落；不含图像、显卡及进程总占用，不能据此判定用户的1.7GB问题已经解决。三个首尾往返每次只挂载108/99个格子且38235物品末项可达；竹门R/U内容更新67.1/51.4毫秒、下一帧71.7/57.7毫秒，非精确绘制耗时。



先处理P01连续URL补丁独立回归：本轮快速清空查询后立即End观察到查询回退，分步等待成功；核实是否路由待提交状态被旧闭包覆盖，修复需真实/MemoryRouter兼容及浏览器验证。内存仅有缓存修改前短期JS堆93～125MiB，不能宣称1.7GB总占用解决；39项门禁及真实拼音搜索已通过，可并行推进A01/R01/E01等不依赖目录迁移的领域。目录schema34加载问题仍待已有当前明确回答，不重复提问，不擅自重启迁移；获答复后标准入口加载唯一服务并等待同一启动句柄，真实验证目录持久化及Git恢复。旧导出377文件遗漏/S01/bak保持。



证据：`current-validation-search-lifetime.json`、`browser-heap-phase-one.json`、`browser-pinyin-lifetime.json`。堆样本在缓存改动前，读取恢复改动后；没有强制GC或分析器。最终缓存改动只有语义/Node计算验证和39项门禁，未量化浏览器释放收益。运行搜索模块已确认新版。快速连续自动化URL补丁现象需独立定位，不能照搬之前未复现的滚动断言。真实页恢复竹门用途，临时诊断同页退出。未重启、迁移、写项目、提交、推送或清理bak，整体目标未完成。



## 当前实施会话 · 2026-10-09 03:28:17



分支DEV_2610-WK2，本机时间精确到秒。



读取失败新增只读重试：初次失败可重新读取，刷新失败保留已有网格、表格及配方；确认目录过期、未构建或构建失败时才另提供明确重建按钮。8秒读取期限现在显示可读超时原因，范围取消语义保持；自动化覆盖响应头及响应体取消，不回退或触发重建。9项闭合浏览器夹具均通过，所有重试仅GET；前端构建与35项回归通过。



新增只读恢复之前，同一真实AppFrame/StrictMode页面的6次R/U短测：竹门1条合成/5条用途，铁锭77条合成/696条用途；按键到内容更新55.3～99.4毫秒，下一动画帧61.4～105.2毫秒。测量入口只在开发夹具中；不是精确绘制耗时、长期使用或浏览器内存验收，新恢复代码之后没有重测这6个时序值。



目录迁移34当前加载问题仍未获答复，勿重复询问或擅自重启；有当前明确答复后仅按标准入口加载唯一服务，等待同一启动句柄并真实验证目录持久化及Git恢复。无答复继续P01及其它独立工作：只读重试/保留内容已验证，6次真实R/U短测55～99毫秒为恢复改动之前的数据；最终源码内存、长期使用及初次读取超时根因仍待验收。检查Windows提供模块是否与源码一致，勿因一次超时反复重启。保留377文件导出遗漏、S01、其它WK2项和bak。



证据：`current-validation-catalog-recovery.json`、`browser-catalog-recovery.json`、`browser-key-timing.json`。后端源码与前次完整Go/vet相同；前端最终构建和35项测试重新通过。恢复夹具已关闭，真实页恢复竹门用途。WindowsVite一度提供旧Context，原生同字节写入后服务模块检查及恢复夹具通过，不能把构建代替运行验收。未重启或迁移共享服务，未写项目、提交、推送或清理bak。



## 当前实施会话 · 2026-10-09 02:56:46



分支DEV_2610-WK2，本机时间精确到秒。



悬停物品原先通过快捷键hook订阅触发AppFrame及编辑区重绘，已改为按键时读取最新悬停目标。生产hook浏览器夹具连续5次悬停变更，修复前根/编辑区各1→6次，修复后均保持1次；R/U最新目标、焦点回退、旧目标清理及输入保护通过。真实包竹门R为1条合成、U为5条已解析用途，前端构建及34项回归通过。该计数证据不等于浏览器内存或精确输入到绘制延迟达标，P01仍部分完成。



先检查已有目录迁移34加载确认是否得到当前明确答复；未获答复不重启、不迁移，继续P01独立工作，不重复提问。悬停根重绘修复夹具计数已通过，真实竹门R/U正常；下一步检查剩余前端计算与可控交互，浏览器内存、长期使用和精确延迟仍待验收。若确认加载，仅使用标准脚本重启唯一服务并等待同一启动句柄，真实验证目录持久化、模组归类和历史恢复。旧377文件导出遗漏/S01/bak仍保留。



验证绑定：`current-validation-hover-hotkeys.json`；包含修复前后计数、实际R/U及本次源码摘要，后端与前次目录测试源码完全一致，复用其Go测试/vet结果；前端重新构建和34项测试。此前页面取消错误一次重载后恢复，原因未确定；未伪造性能/内存测量。临时夹具关闭，唯一用户页保留竹门用途。未重启、迁移、项目写入、游戏启动、提交、推送或清理bak。



## 当前实施会话 · 2026-10-09 02:33:36



分支DEV_2610-WK2，本机时间精确到秒。



WK2-C01：目录树和右键菜单已接入：项目根及八个分组可创建目录，每个子目录可继续新建、重命名和删除空目录；模组可按完整目录名称移入，稳定成员键保持。浏览器夹具验证嵌套、重新读取、重命名保留成员、非空删除保护、空目录删除、创建失败保留输入、移入失败重试不重复建目录、标题栏动作保留及项目切换拒绝旧读取。旧Git分类恢复同事务补齐目录记录，完整Go测试/go vet/前端构建及34项回归通过。共享服务未重启且迁移34未加载，真实包目录及Git历史恢复仍待验收；其它分组尚未实现对应内容对象的移动归属。



WK2-C01目录树/菜单已接入，先取得新增迁移34的当轮加载确认，再通过标准脚本重启唯一共享服务；不得重新开实例或重置数据。核实已有任务状态及进程，等待同一启动句柄完成，90秒超时不能当作进程终止。实际验证空目录/子目录重读、稳定成员键与真实Git历史恢复。P01内存、长期滚动/R/U及其它WK2需求继续；旧构建遗漏377文件、S01、bak保留。



证据：`docs/active/tests/evidence/workbench-2026-10-08-wk2/current-validation-folder-ui.json`及`browser-folder-tree.json`。夹具已关闭，生产数据未写。共享服务尚未加载schema34，新接口不能当作已上线；需引用AGENTS.md当前明示规则再做加载。完整后端/前端门禁与本次源码摘要绑定。整体目标active、未提交或推送。下方保留历史记录。



## 当前实施会话 · 2026-10-09 02:10:27



分支DEV_2610-WK2，8项独立报告使用本机时间精确到秒。



WK2-C01：独立目录后端基础已实现：schema34保存空目录及父子关系，旧分类保留；目录重命名保持模组归属，非空目录拒绝删除。HTTP接口、前端契约及Git目录清单恢复已补齐；隔离测试验证重开持久化、范围/层级校验、事务失败回滚及目录整理不触发解析版本变化。完整Go测试、go vet、前端构建及34项回归通过。左侧目录树与右键界面尚未接入，共享运行服务仍为上次观测的schema33，未加载迁移34；不能宣称新建目录已可用。



接入WK2-C01 NavTree分组和SourcesPanel子目录树、创建/重命名/空目录删除及稳定键归类。完成源码和界面夹具后，再按AGENTS及已有会话授权判断标准共享服务迁移加载；不得宣称未加载接口可用。P01内存、长期滚动和R/U延迟继续验收，其余WK2需求及旧构建遗漏377文件、Git历史恢复、S01、bak保留继续跟踪。



证据：`docs/active/tests/evidence/workbench-2026-10-08-wk2/current-validation-folder-foundation.json`。测试为隔离DB/httptest及契约夹具，没有另开应用实例。运行服务没有重启；前后端源码门禁与源码摘要绑定，不能当作运行服务已加载证据。整体目标仍active，未提交或推送。下方保留历史记录。



## 当前实施会话 · 2026-10-09 01:23:47



分支DEV_2610-WK2，8项独立报告持续更新，本机时间精确到秒。



WK2-P01：左侧标签搜索的全量渲染路径已修复：真实#c命中26759物品，预览只创建30行；查看全部仍展示26759结果并使用已有网格。普通搜索保留真实总数与同一完整结果入口。38235标签命中夹具验证30行、全部入口及末行可达；前端构建与32项回归通过。未重启服务或写项目数据。内存与长期交互仍未完成验收。



WK2-C01：目录创建缺口已定位：模组管理是逻辑分组，现有分类只存在于模组category字段；空分类由前端pendingCats暂存，刷新不具备独立持久记录。没有目录创建API。需要补齐可持久化空目录与子目录的领域模型，再接右键新建目录，不能仅把新建分类按钮当成已完成目录能力。



继续WK2-P01内存与长期滚动/R/U验收；推进WK2-C01独立持久空目录/子目录模型及右键创建，不能沿用前端暂存分类代替。其余WK2需求与上一轮构建遗漏377文件、Git历史恢复、S01、bak保留继续跟踪。



证据：`docs/active/tests/evidence/workbench-2026-10-08-wk2/current-validation-search-preview.json`。后端源码指纹与上一批Go/vet门禁相同；未重复运行后端测试、重启或触碰数据。整体目标仍active，未提交/推送。下方保留历史记录。



## 当前实施会话 · 2026-10-09 00:56:53



本轮分支`DEV_2610-WK2`，8项报告见`docs/active/issues/workbench-iteration-2026-10-08-wk2.md`，原有改动保留。



WK2-P01：第二批索引读取与无损紧凑传输已加载。真实目录响应150224646→53682440→27082214字节，一次本机暖请求1.301716秒；全部38235物品、4262物品标签、43216配方及完整定义/引用逐条摘要一致。完整Go测试、go vet、前端构建及29项回归通过；真实重载、竹门R/U和有界渲染通过。浏览器内存、长期滚动和精确交互延迟仍待验收，未实现服务端分页或按焦点加载配方。



WK2-G01：左栏合并为一个版本管理入口并复用原Git图形；改动、历史、包版本在同一面板，旧包版本链接仍可进入。夹具确认图形、勾选表单及三个视图；真实包确认379改动与包版本0.1.0。未执行提交、初始化或恢复，历史恢复完整链路继续保留待验收。



WK2-R02：常用关系页改为相关配方·暂无预览及简短说明，其他配方保持折叠与60条分页；初次加载不再误显示没有配方。真实竹门6条相关配方可见，无旧结构化/输入输出边冗长文案。19334条未支持配方仍保留，解析能力没有被宣称完成。



继续WK2-P01的真实滚动、内存与R/U体验验收；若仍不达标，拆分索引与按焦点配方加载。随后处理WK2-C01目录创建、A01进度、R01/E01物品驱动配方编辑及W01可读内容；旧构建遗漏377文件、Git历史恢复、S01及bak保留事项继续跟踪。



标准服务后端39588/18872、前端36620/5271均ready，source=built333849且stale=false。应用目标仍是未完成旧目标，未虚假标完成；项目队列为WK2。启动本次约22分钟仍需处理；没有提交/推送或清理bak。下方保留历史快照。



## 当前实施会话 · 2026-10-08 23:56:19



第二轮8项已录入 `docs/active/issues/workbench-iteration-2026-10-08-wk2.md`，分支 `DEV_2610-WK2`，原有未提交改动保留。当前优先性能，未将第一轮遗留项抹去或标为完成。



WK2-P01：首批修复已加载：可视范围物品网格、折叠区按需创建及60条分页、速览每方向20条、配方视图缓存256条、工作台投影与过期请求取消、单物品语言详情按需读取。真实新包保留38235物品和43216配方，响应由150224646降至53682440字节。完整Go测试、go vet、前端构建及27项回归通过；真实末行99个格子、竹门R查询、铁锭40行速览与用途方向、折叠卸载与60条分页通过。初始响应两次仍约11秒，超过前端8秒超时；浏览器内存和交互延迟未定量验收，性能项未完成。



继续WK2-P01：拆分首屏目录与配方详情、缩小初始请求，处理两次约11秒响应与8秒前端超时的冲突；用真实新包验证重载、滚动及R/U延迟后再处理其余7项。上一轮377文件构建遗漏、Git历史恢复及bak保留事项继续跟踪。



标准服务后端PID17840/18872、前端PID33776/5271 ready；目录source=built333849且stale=false。应用目标替换被未完成旧目标拒绝，最新旧目标状态active；项目处理队列已切换到第二轮。下方为历史快照。



## 当前实施会话 · 2026-10-08 19:30:15



真实新包导入与首次解析通过：195个下载文件、377个随包文件均与原始输入逐字节/哈希一致；194新解析/0跳过/0失败，目录38235物品/29621方块/6812标签/43216配方、source=built333849且stale=false，3任务recover_count均0。原版铁锭中文名/ID/32px图标、Mekanism简介与资源分类现场通过。完整新功能验收未通过：真实初始Git清单因origin=import被拒绝；构建产物保留195输入但遗漏全部377配置/项目文件。列表跨盘定位/导入后刷新和纯改名作废目录已修复并现场验证；import来源恢复已修复且完整Go门禁通过，运行服务尚未加载这一处修复。bak含独有数据继续保留。



先补齐导入→登记→构建的377个配置/项目文件保留链路（不能扫描并打包整个实例）；完善有界、路径安全、精确输入与当前编辑语义，并补导入/导出往返回归。再串行加载Git导入来源修复、验证真实历史恢复；全部新包验收通过后安全保存bak独有存档/资源再处理清理。



当前标准服务PID30740 ready，Git导入来源的最后一处源码修复尚未加载。下方为历史快照。



## 当前目标



mPackStation —— Minecraft 整合包工作台:模板开局 → 模组/依赖锁定 → 内容/任务书 → 构建 .mrpack → **自研 mPackLauncher 安装并离线启动 Minecraft**（不要求正版；Prism 仅协议/CLI 兜底）。**流水线终局必须通向启动一个 Minecraft**。



> **进度定位（2026-10-03）**：这条终局链路已**真机跑通过一次**（`scripts/verify-terminal-chain.sh --launch`，43 断言全绿，Minecraft 1.21.1 + Fabric 起窗；脚本可重跑复现，但当时的证据日志被 `.gitignore:6` 的 `*.log` 排除、没有入库），所以项目不缺"能跑"，缺的是**覆盖面与工程性缺口**——唯一成体系的功能缺口是 overrides 未落盘（只有本机 jar 的模组/任务书进不了 `.mrpack`），其余是图标渲染器 R4-R6、73 个 `iconStatus=missing` 物品、16 个无名 banner 方块、以及 `resolver_version` 不参与 stale 判定这类收口项。端口/schema 等易变事实**不要只信本文，读 `AGENTS.md` + `store.go:41`**。



## 历史状态 · 2026-10-03



分支 `DEV_2610-WK1`,远端 `origin = github.com/Suluo0/mPackStation`,HEAD `65cf1e5`。**本分支已推送**（2026-10-03 首推，upstream = `origin/DEV_2610-WK1`，远端 tip 实测 `65cf1e5`）：`6c0aa5d` = 10-02/10-03 两轮改造一次性入库（**190 个路径 = 117 新增 + 73 修改，19742 插入 / 940 删除**，含 `apps/web3/` 整目录、迁移 0021-0027、`launcherCore` Rust 改动、本轮修好的红夹具），`65cf1e5` = README 口径同步，checkpoint 文档在 `d738ec9`（`cp-2026-10-03-zcode-session` 三件套，本行的哈希由其后一条回填提交写下）。点击级 UI 回归 **33/33 PASS**(2026-09-18,本轮未重跑)。



**本轮(10-03)验证快照**（绑定工作区指纹 `sha256:a795433e…b7ef53`，提交前 HEAD `fe7c4ea`）：`go vet ./...` 干净；红项修复后 `go test ./... -count=1` = **10 包全绿**；`npm --prefix apps/web3 run build` 通过（883 kB chunk 警告为既有现象）。详录 `docs/backup/project-state/history/2026-10-03-session-summary.md`。



### 2026-10-03 · 图标渲染器第一批 + 搜索/分类闭环 + 共享环境清空事故（Z Code 会话收尾）



- **事故先看**：`/tmp/mpack-data`(18871/18872) 与 `/tmp/mpack-chain` 的 `packs`/`pack_mods`/`mod_content` 三表全 0 行，13:20 发现。链路库 = `chain-test-run.sh` **设计内重置**（脚本每次运行重置隔离环境），不算事故；日常库是**真实数据丢失**（readd-test 的任务书/目录/魔改记录），**成因未定**——本会话动作可证无关（0025/0026 只动目录四表），但无日志不能指认并行会话。恢复已穷尽：`.recover` 只捞出 9 月旧孤儿数据、APFS 快照不覆盖 /tmp、唯一幸存副本 = 仓库 `data/mpackstation.db` 的 **09-19 快照**（schema 16，3 个旧链路测试包，未回灌）。全文 `docs/active/tests/incident-2026-10-03-shared-env-wipe.md`。

- **口径定稿（用户 13:36 钦定，已写进 `AGENTS.md` 顶部「服务与环境铁律」）**：唯一后端 `127.0.0.1:18872 -data /tmp/mpack-data`、唯一前端 `5271`(apps/web3)；5173/5273/5274/5275/5276/18871/18880 一律作废；`scripts/dev.sh`/`dev-stop.sh` 按新标准重写为唯一起停方式（Windows 版退役）；动共享数据目录须用户当轮明示；迁移编号先 `ls apps/server/internal/store/migrations/` 再取号。

- **图标渲染器 R1+R2+R0**（计划 `docs/active/design/item-icon-renderer-plan-2026-10-03.md`）：loader 不再一票否决（`item_layers`/`separate_transforms`/`composite` 各有通路），composite 子模型 `#` 变量就地解引用、按 key 字典序合并；`icon_reason` 落库（migration **0026**）+ 全链透传前端，无图标物品悬停可见原因（如 `runtime_generated_model`）；渲染器 v2→v3。两个合成夹具测试绿（金色 90 像素 / 铁 352 像素证实变量解引用与层叠）。**R4 OBJ、R5 tint、R6 化学桶未做**；R3 `builtin/entity` 按计划「不做，只说清」。

- **模组搜索修复**（用户 10-02 原始痛点「搜 ae2/精致存储 出不到正主」）：别名表 + 复合排序（slug 精确 100 > 别名命中 95 > 编辑距离≤1 容错 85 > 分词前缀 80）+ slug 直取 + 前端防抖。会话内真机三案例 `aer`/`精致存储`/`ae2` 首命中正主；单测 `TestExpandModSearchAlias`、`TestModSearchScoreOrdering` 本轮 `-count=1` 复跑 PASS。

- **包内模组自定义分类**（用户旧需求「优化/科技」类目）：migration **0027** + PATCH 透传（`service/mods.go:818`）+ 来源树分组 UI。真缺陷修在**读取侧**：前端走 `includeBuiltin=true` → `ListPackMembers` 是另一条 SELECT，没查 `category` 列（共用 `scanPackMod` 同步补列），修后浏览器验收见「Minecraft 原版」+「📁 优化 1」分组（JEI）。

- **catalog-v4 在清空后复跑闭环**：重建测试包得 1754 → **1330** 条真实物品、无名 0、`evidence` 全 `lang`、图标路径保留；18 个疑似残渣核对为真·纹饰锻造模板官方物品，非残渣。

- **本轮新暴露缺陷**：① `apps/server/internal/store/category_test.go:23` 夹具自己违反 `pack_mods` 建表 CHECK（`source='modrinth'` 却 `project_id=NULL`），确定性可复现 → **checkpoint 会话已改一行修绿**（`project_id` 给真值 `'proj-jei'`），`go test ./... -count=1` = 10 包全绿，随 `6c0aa5d` 入库；② README 口径双过期（`:22` 写 schema 26 而 `store.go:41` = 27；`:70-72` 仍写前端 5273 / 后端 18871，与铁律冲突）——**未修，仍是待办**（见「下一步」）。

- **未开工**：链路引擎 P0（`docs/active/design/craft-chain-engine-plan-2026-10-03.md`，纯前端 5 新文件 + 3 处挂载 ≈350 行，规格齐全、后端零改动）——实测 `apps/web3/src/` 下无 `chain/` 目录、`grep -ri chain apps/web3/src` 零命中；会话在 14:55 宣布进入该项后被打断。



### 2026-10-02 · 物品目录条目资格收口（catalog-v4）



- 用户报的 junk 全部定位并修掉：目录曾把「模型文件清单」当物品（v2 1754），改语言键后又漏进「官方语言表比版本超前的键」（v3 1493）。v4 判据 = **有名字键 ∧（有 `models/item` 资产 ∨ 被配方/标签引用）**，方块物品形态另需 blockstate，air/structure_void/light 进人工排除表。

- 实测基线（1.21.1 原版全量重解析，走 `POST /catalog/rebuild` 真接口）：物品 **1330** / 方块 1062 / 图标 1257 / 配方 1290 / 标签 331；含点 ID、非 `minecraft:` 命名空间、`model_path` 空、无名物品、图标孤儿、标签悬挂成员 **均为 0**；`catalog_generations` 里 v3 记录转 `superseded`。判据与逐条核查见 `docs/active/design/web3-ide-shell-v3.md` §「条目资格判据定稿」。

- 关键事实（反直觉、已 sha1 核对）：Mojang 的 `zh_cn.json` 比客户端 jar 超前且从不删键——1.21.1 的 zh_cn 有 803 个 `item.minecraft.*` 键、jar 内置 en_us 只有 645 个，en ⊂ zh。所以语言键单独不能作为物品证据。

- 未提交代码位：`internal/service/item_catalog.go`（`referenced` 集合 + finish 过滤 + `catalogResolverVersion = "catalog-v4"` + `langKeyToID` 拒绝含点路径 + 图标落库存在性守卫 + 方块名 `item.` 兜底）、`item_catalog_test.go`（fixture 增加遗留键与 `modifiers.*` 反例）。验证：`go build ./...`、`go vet`、`go test ./...` 全绿，`MPACKSTATION_TEST_VANILLA_JAR=... go test -run TestFullVanillaCatalogCoverage` 通过。

- 待办（本轮明确未做）：① 73 个真实物品 `iconStatus=missing`——渲染器不支持 `builtin/entity`（旗帜/床/潜影盒/头颅/饰纹陶罐/conduit）与 `requires_tint`（树叶/草方块）；② 16 个 `*_wall_banner` 方块在 Mojang 任何语言文件里都没有键，只能显示裸 ID；③ `resolver_version` 目前**不参与** stale 判定，规则升级后旧包不会自动重建（本次靠显式 POST rebuild）；④ 前端遗留问题（默认 `tool:'focus'` 空侧栏、目录 2.6MB 全量下发、locale 不入 URL、parse interval 泄漏）本轮按用户要求未动。

- 环境：`/tmp/mpack-chain` 4 个测试包已按用户指示经 API 删除（库仍 410MB，未 VACUUM）；验证用的探针实例仍在跑（127.0.0.1:18873，数据 `/tmp/mpack-rebuild-test`，包 `RebuildProbe`）。





### 2026-09-30 · 终局链路打通（构建 → 启动器）



- 全链路复测:`scripts/chain-test.py` + `scripts/chain-test-run.sh`,隔离环境(后端 18872 / 前端 5273 / `-data /tmp/mpack-chain`),**173 例 PASS 172 / FAIL 0 / SKIP 1**,证据 `docs/active/tests/evidence/chain-run15-2026-09-30.log`,报告 `docs/active/tests/chain-test-2026-09-30.md`,缺陷逐条台账 `docs/active/tests/defects-2026-09-30.md`

- **D1 已修**:构建改为服务端按权威链自行装配真实 `.mrpack`(隔离环境产物 539 字节,manifest 含 JEI 真实 Modrinth URL + sha1/sha512)。装配只读 SQLite + 写 zip,**不需要网络**,因此 Electron 化时同一份 Go 代码在主进程内直调即可

- 修掉一个静默数据丢失:`assembly_repo.go` 的 `JOIN pack_mod_selections` 会让「只有本机 jar、无平台选中项」的本地模组从装配结果里凭空消失(构建却报成功)→ 改 LEFT JOIN + `COALESCE`,单测 `build_input_codes_test.go:TestBuildDoesNotSilentlyDropModWithoutSelection` 锁住

- 错误码收敛:`build_lock_mismatch`(422,带 lockId 与取回路径)、`build_input_conflict`(409)、`catalog_not_built`(读未构建包目录)、`quest_book_not_found`/`quest_revision_not_found`、`launcher_not_installed`(409)。`httpapi.go:258/262` 的两个兜底映射保留但不再被这些路径依赖

- **D5 已修**:launcher 二进制走 `MPACK_LAUNCHER_BIN`;安装记录落 `launcher_installs`(migration 0022),版本 ID 契约 `fabric-loader-<loader>-<mc>` 对齐内核 `loader/fabric.rs:43-45`,`GET /api/launcher/installs?packId=&minecraftDir=` 可查并按已装 ID 启动

- 假数据残余清理:无真实数据源的块改为空态或移除,死 CSS 一并删;ASM 包任务书页曾疑似跨包串数据,经 DB(仅 1 行 `quest_books`)与 `useEditors.ts:33-45 defaultQuestDraft` 核查为前端空草稿,**非缺陷**

- ~~验证边界:`launcherCore` 本机无 cargo/rustc 从未编译,launcher 全链只用协议桩验证~~ **这条是误判**(见下方「2026-09-30 · 终局跑通」);`.mrpack` 的 sha512 现由 provider 解析带上真值;「已安装版本」UI 块经代码+API 核验,截图未取得(应用内浏览器无可见表面,且需原生目录选择器)

- ~~终局剩余一处:O14 —— `launcherCore` 无 `.mrpack` 读取能力,需用户决策~~ **已实现并真机验证,不是决策项**:内核 `launcherCore/src/mrpack.rs` 读 `.mrpack`,Go 侧 `install --mrpack` 走同一条任务链路



### 2026-09-30 · 流水线终局真的跑通了一次



- `bash scripts/verify-terminal-chain.sh --launch`(后端 18874 / 数据 `/tmp/mpack-terminal` / `MPACK_LAUNCHER_BIN` 指向 cargo 产物):**43 条断言 PASS 43 / FAIL 0**,证据 `docs/active/tests/evidence/terminal-run-2026-09-30.log`。链路是纯 HTTP 驱动:建包 → 面向包搜索 → 添加模组(真下 jar) → `/resolve` → 建版本 → `/build` 装配 `.mrpack` → `/api/launcher/install`(真内核) → 磁盘 sha1 复核 → `/api/launcher/launch` → **Minecraft 1.21.1 + Fabric 0.16.14 起窗**(进程存活、日志有 Fabric 横幅与 `Setting user`、无 `Mod resolution failed`)

- **"本机无 cargo/rustc"是误判**:工具链一直装着(brew rustup,`~/.rustup/toolchains/stable-aarch64-apple-darwin/bin`),只是不在默认 PATH。`verify-terminal-chain.sh` 里有探路兜底;`CARGO_TARGET_DIR` 固定在本地盘 `/tmp/mpack-launcher-target`(Evo 是 SMB 挂载,target 放上面会慢到不可用)

- 真机跑通之后一次性暴露并修掉 12 个缺陷:`O14`(内核读 `.mrpack`)、`O15`(导出目录换名重登记 500)、`O16`(加载器 url-only 库漏装 → `ClassNotFoundException: KnotClient`)、`O17`(macOS runtime 布局探测)、`O18`(下载 runtime 缺执行位)、`O19`(竞速下载残留 partial)、`O20`(致命冲突不拦构建 → 装上就崩)、`O21`(过期冲突不结案)、`O22`(原样回传锁快照仍被判不一致)、`O23`(`known_issue` 撞 CHECK)、`O24`(依赖类型不分)、`O25`(平台不可用被写成 error 级冲突)。逐条出处见 `docs/active/tests/defects-2026-09-30.md` §1

- 教训一条并写进记忆口径:**文档里出现"本机做不到/从未编译"这类结论,必须先跑一次工具探针**(`which cargo`、`rustup which cargo`)。这次误判把已经能做的事挂成了"等用户拍板",白白绕了一圈

- O5 已量化未改:删除空包同步耗时实测 9.61/9.79/9.82 s(257MB 库上疑缺 FK 覆盖索引),属 UX 决策项(改入队异步+任务进度 or 建索引), chain-test `[29]` 已把耗时写进 note



### 2026-09-29 端到端能力基线(`scripts/e2e-baseline.sh` + `docs/active/tests/e2e-baseline-2026-09-29.md`):**PASS=27 FAIL=3**

  - 真实可用:建包 → 面向包搜索 → `/mod-versions` 兼容版本 → 添加模组(真实 jar 名) → 锁依赖/冲突 → 包内容目录(zh_cn,物品/标签/图标) → 模组内容解析(83 条,终态 success) → 任务书 draft/validate/apply/preview/history → 导出目录注册

  - **终局断两处**(→ 均已修，见上方 2026-09-30 条目):①构建不装配包——`build.go:405` 要求调用方自带 `files[]`,产物实测 283 字节 zip 只含 1 个占位 `modrinth.index.json`,无 jar、非 .mrpack,全仓 Go 无 `mrpack`/`manifestVersion`;②启动内核当时在 macOS 不可用——`launcher.go:38` 硬编码 `mpack-launcher.exe` 且把 `-data` 根目录当 workbenchRoot,无 LookPath 兜底。~~本机 `launcherCore` 从未编译~~ 这句后半是误判(本机 cargo 一直可用,见上方「终局跑通」)

  - 其余缺陷:版本号冲突裸 500(应为 409,且建包自动写入 0.1.0/draft 使首次创建必撞)、`GET /quests` 把「没任务书」报成 `pack_not_found`、launcher install 必填项到异步才报错、启动器接口零契约、catalog 域无「按物品反查配方」端点

  - 撤销的误判(下轮别再报):解析成功后**确实**自动重投目录重建(`mod_content_task.go:129`);任务终态按契约 `:50` 就是 `success`(不是 `succeeded`);`sourceRevision` 是跨包全局批次号,不是泄漏

- 2026-09-19 special 配方:后端 parseRecipeFile 将 `minecraft:crafting_special_*`/`decorated_pot`/recipe 路径下无 ingredients·result 的 JSON 标为 IsDynamic;前端 RecipeViewer 增加 special 分支与「特殊/动态」列。需 force 重解析后生效。

- 2026-09-20 T14 开发包收口：

  - **列表 padding**：`.wb-card` 默认 `padding: var(--wb-panel-padding)`（24px）；`.mod-content-list` / `.mod-toolbar-card` 与设计系统刻度对齐

  - **进度树画布 M1**：`AdvancementTreeView` + `advLayout`（拖动/缩放/k_fit 分离/环打断/§5bis 分组）；内容编辑→进度 Tab 可切换树/表格；单测 `apps/web/scripts/test-adv-layout.ts` 18/18

  - **任务书连线 M1**：edges 权威 + 坐标 + 前置同步；见下方专题条目

- 2026-09-20 任务书 M1：**M1 任务图编辑：边+坐标+前置同步；非完整 FTB；AND/OR 与游戏内导出后续**。UI 以 draft.edges 为权威，保存同步 prerequisites；Shift+点击连线；保存前本地环检测。验证：`scripts/verify-quest-m1.sh`（tsc/build + go quest 测试 + API A→B GET edges 非空）。



### 2026-09-20 · 任务书/进度：读原始实现后的体验级重做



- 设计权威：`docs/active/design/quest-book-ftb-experience.md` v1.1、`docs/active/design/advancement-vanilla-experience.md` v1.1（进度以 vanilla 稿为准；canvas 旧稿仅历史参考）

- 任务书：QuestBookEditor — 章节 rail + 可拖画布 + 分组 Inspector + 图例 + 编辑/预览；tasks/rewards/依赖 token（FTB）+ 预览模拟完成/锁定/领奖；migration **0020** meta 列

- 进度：Tab=有 display 的 root；recipes 不进玩家树；requirements **OR(AND)** 三态；hover+Inspector；有界 pan；滚轮平移；缩放标「工作台增强」

- 验证：go test/vet、tsc+build、test:quest、layout 28/28；独立测试+验收代理 **允许结束**

- 残余：跨章依赖点击跳转、连线箭头、size 视觉、章节重命名/排序、服务端未强制 edges→prerequisites、HANDOFF 外文档需 checkpoint 刷新

- **非完整 FTB 导出/SNBT/真实存档**；AND/OR/AND_N UI 已进预览求值



### 2026-09-19 · 中断会话收尾



- 用户点名问题:任务书报错、内容页排版、游戏目录选择器、发布页按钮、模组增删解析链路 —— 均已修复

- 后端:removed 模组可再次添加(migration 0017 + AddPackMod 复活行);`GET /api/fs/browse` 目录浏览

- schema version **18**；上手清单去 Prism 化：第4步改为「配置启动台（离线即可）」，`prismAccount` 契约字段恒 true（废弃）

- 环境:Evo SMB 上 `data/` 曾卡死 server(进程 UN);本轮验证用本地 `-data /tmp/mpack-data`

- 产物:`docs/active/tests/ui-click-regression-2026-09-18.md`



- 一键启停:`scripts/dev.sh`(启动前后端)、`scripts/dev-stop.sh`(停止)。**2026-10-03 已按新口径重写**为 macOS 唯一起停入口(硬绑 18872/5271 + 端口占用检查);`.ps1`/`.bat` 为 Windows 侧遗留,同一套逻辑但已不再是标准

- 前端 dev:`http://127.0.0.1:5271/`(apps/web3);后端 dev:`http://127.0.0.1:18872/api/health`。**5273/18871 等历史端口一律禁用**,见 `AGENTS.md`「服务与环境铁律」

- **当前机器是 macOS(arm64),项目已从 `D:\workIn\mPackStation` 迁到 `/Volumes/Evo/code/mPackStation`**;Go 1.27.1 darwin/arm64

- 正在跑的 dev 后端:`/tmp/mpackstation-server -addr 127.0.0.1:18872 -data /tmp/mpack-data`(**数据不在仓库 `data/`**,因 Evo 是 SMB 挂载,`data/` 曾卡死进程)。2026-10-03 16:22 实测在跑:该后端 + `apps/web3` 的 vite 5271

- 启动器内核:`launcherCore/`(Rust)。**已用本机 cargo 真编译真运行**(产物 `/tmp/mpack-launcher-target/debug/mpack-launcher`,target 目录必须在本地盘,不要放 SMB)。~~本机从未编译过、4.77MB binary 是 Windows 遗物~~ 那句是误判:工具链一直装着(brew rustup),只是 `~/.rustup/toolchains/stable-aarch64-apple-darwin/bin` 不在默认 PATH,脚本已做兜底

- 写操作需 header `X-MPack-Token`

- 数据库:schema version **27**(migrations 0001-0027;`0025` 目录物品 evidence 加 `lang`、`0026` 图标缺失原因 `icon_reason`、`0027` 包内模组自定义分类 `category`,与 `store.CurrentSchemaVersion = 27` 一致)



## 项目功能进展

### 2026-10-27 · 原包文件浏览与轻量索引进入正式流程

- 状态：已实现并通过自动验证；用户验收待定。
- 进展：直接列原 JAR 目录、读原字节、预览/下载；单文件/模组优先索引共用分段存储，后台搜索不依赖旧全量解析。
- 关联任务：`task-62acfa65`
- 验证：195 JAR/496021 个原文件、196 次原字节对照、重开无追加；Go 全量/vet、前端195项/构建及浏览器fixture交互通过；现有服务真实目录只读成功。
- 相关产物：`apps/server/internal/mountedindex/`、`apps/server/internal/service/archive_index.go`、`apps/web3/src/panels/ArchiveBrowser.tsx`、[正式报告](../tests/archive-index-production-2026-10-27.md)。


### 2026-10-15 · 渐进索引Demo功能与实包烟测

- 状态：Demo功能推进并烟测通过，待用户验收；生产未接入。
- 进展：直接读JAR、文件/模组优先去重、一个分段主索引、文件段复用、部分搜索与编辑覆盖、取消/替换/恢复。
- 验证：195来源/360529记录，首读89.822ms、全局基础搜索6.764秒、重开2.776秒；10交互命令和13项测试PASS。全仓最终16包通过/task锁等待用例失败，保留未解决项；vet/build/边界/diff通过。
- 相关产物：[烟测报告](../tests/demo-workspace-smoke-2026-10-15.md)、[证据](../tests/evidence/demo-workspace-2026-10-15/README.md)。



### 2026-10-14 · 轻量索引挂载Demo首次实包验证

- 状态：搜索原型已验证一分钟内；生产未接入、完整工作台性能未完成。
- 进展：独立每JAR索引、中文/英文/拼音/ID/路径/类型/来源搜索、原JAR按需正文，未复制正文/PNG/SQL投影。
- 验证：195 JAR/360529条，首次5.341秒、独立进程挂载1.931秒；9项实际索引与全量扫描对照一致；Go17包/vet、前端build/diff通过。
- 相关产物：[Demo报告](../tests/index-mount-demo-2026-10-14.md)、[源码](../../../apps/server/tools/index-mount-demo/main.go)。



### 2026-10-14 · 主Agent性能排查、局部写入修复与完整实包计时

- 状态：两处SQL优化已实现并通过门禁；60秒目标及F-02/F-05/B-09结构重构未完成。
- 进展：生产批处理模板统一；已存在key复用；解析事务内prepare缓存，原子性/权限/SecretBox要求保留。
- 验证：100物品400→8 SQL；同75模组采样69.339→47.010秒；194模组完整661.628秒，名称排序141.298秒。Go16包/vet、tsc/build、边界及原5项回归通过。
- 相关产物：[性能排查](../tests/catalog-performance-investigation-2026-10-14.md)、[证据](../tests/evidence/catalog-performance-investigation-2026-10-14/README.md)。



### 2026-10-14 · 主Agent接手权限/准入修复及实包计时

- 状态：本轮源码与fixture改善；完整架构/动态验收未完成，60秒性能目标失败。
- 进展：每轮独享authority；安装/启动前持久准入，session共事务、失败不启动、未知不重复。B-10只统一实施契约。
- 验证：原9项及正式回归PASS；Go16包/vet、tsc/build、schema49/50→51通过。实包194模组提取9.22秒，空库完整处理480秒仍未完成。
- 相关产物：[交付/性能报告](../tests/primary-repair-and-performance-2026-10-14.md)、[证据](../tests/evidence/primary-repair-2026-10-14/README.md)。



### 2026-10-14 · 第三批B-14独立完成情况复核

- 状态：局部改善已验证；B-14整体验收未通过，架构重构未完成。
- 进展：过期租约、事务内fence和内容摘要原4项回归通过；发现共享服务权限串用及启动器准入缺口，B-10候选契约仍不一致。
- 关联任务：`task-architecture-review-20261013`；稳定缺陷B-14/B-10/R-08/R-11。
- 验证：原9项PASS；新增对照PASS、3项FAIL；原Go全量16包/vet通过；394个Go文件摘要不变；共享环境及真实游戏未运行。
- 相关产物：[本次复核](../tests/batch3-independent-review-2026-10-14.md)、[证据](../tests/evidence/batch3-independent-review-2026-10-14/README.md)。



### 2026-10-13 · 三模块主Agent审查交付

- 状态：审查交付；功能重构未验收，后续修复deferred。
- 进展：确定资源权威/布局/生命周期、operation与任务owner、能力/配置/信任边界根问题；52稳定登记项重新核实。
- 关联任务：`task-architecture-review-20261013`。
- 验证：审查ID/链接/源码锚点及冻结指纹检查通过；动态故障和真实游戏未运行，当前Rust锁不一致已确认。
- 相关产物：[独立审查报告](../architecture/architecture-root-audit-2026-10-13.md)、[台账](../issues/architecture-defects-2026-10-13.md)。



### 2026-10-13 · 架构首批验证与第二批实施

- 状态：进行中，完整重构及真实包/游戏未验收。
- 进展：生产解析身份/发布门禁、composition/队列装配、下载/进程/会话契约通过首批源码验证；下一批统一投影与文件暂存/安装恢复设计已审并开始。
- 关联任务：task-architecture-review-20261013及三个模块refactor任务。
- 验证：Go全仓17包/vet；Rust127通过1既有ignored；web3构建及189契约通过。第一批版本指纹/原件已保存，第二批新改动需另验。
- 相关产物：[首批验证](../tests/evidence/architecture-review-2026-10-13/integration/README.md)、[缺陷台账](../issues/architecture-defects-2026-10-13.md)、[第二批工作包](../architecture/architecture-implementation-workpackages-2026-10-13.md)。


### 2026-10-13 · 架构首批并行实施

- 状态：进行中，完整40项缺陷未验收。
- 进展：三个GPT-6 Luna代理按领域所有权实施；主Agent复核来源身份DDL、发布权限、服务装配与进程/日志所有权，校正四份活跃规范的旧端口和写令牌要求。
- 关联任务：task-architecture-review-20261013及三个模块refactor任务。
- 验证：源码和DDL已读取复核；代理局部测试报告仍待原件与主Agent整体验证，不代表共享服务加载或真实游戏能力通过。
- 相关产物：[缺陷台账](../issues/architecture-defects-2026-10-13.md)、[模块工作包](../architecture/architecture-implementation-workpackages-2026-10-13.md)、[治理ADR](../decisions/ADR-2026-10-13-architecture-governance-alignment.md)。




- 2026-10-13 01:31:19：第二批真实完整索引555.479秒（9分15.479秒），输出对照通过，五分钟目标未达成。第三批依赖分组写入与首次插入完整元数据已通过Go测试/vet，未加载到共享服务，未做实包计时。文件与资源管理模块整体仍未完成。 现有服务保持第二批，第三批只完成源码和测试收口。[现状记录](history/2026-10-13-resourcefs-current-state.md)。





### 2026-10-12 21:21:51 · 发布复用与重跑执行隔离



- 状态：源码已实现，整体partial/用户pending。

- 进展：发布写入改为数量/字节/时间分批；精确输出及输入不变时复用当前版本；连接替换保留配置。发现并修复同一worker重跑租约编号复用，schema49持久序号保护文件解析接受。源码检查通过，真实加载待标准脚本完成；完整FS-00至FS-07未完成。

- 验证：后端14包/vet/前端构建；对照失败与迁移48→49通过。

- 相关产物：[报告](history/2026-10-12-resourcefs-publisher-lease.md)。





### 真实页面收尾 · 2026-10-12 20:29:40



共享库45→48升级、13次真实文件接口、改后整包构建及竹门图标/R/U页面回归通过；反向关系接口约109–110ms。全量构建17m23.787s，最近启动完整检查12m44.542s，性能与完整FS-00至FS-07仍未完成。 用户验收pending、完整目标active；下一步优先收敛全量构建/启动成本，打通文件变化后的增量索引发布；继续其他原生资源、来源启用/优先级、保存UI与外部核对，再做Git/固定构建、新包导入和长时间性能验收。原包/bak保留；本轮共享启动/迁移授权已收到。





### 真实文件与发布性能 · 2026-10-12 18:13:37



共享开发库已从45升级48并通过完整检查；真实包目录/预览/13次文件读写接口通过。配方新增/覆盖投影与语言排序冗余已修复并通过自动检查；改后整包重建与页面性能验收仍进行中，完整FS-00至FS-07未完成。 [报告](history/2026-10-12-resourcefs-runtime.md)。





### 2026-10-12 15:27:12 · 移动后的索引与过期任务



移动后保留旧路径事件为历史，并原子生成新路径观察/新序列，稳定文件ID不变；旧路径/删除后的排队任务安全退出。新路径资源ID重解析已验证。原生项目定义缺少发布投影已复现，完整文件/资源闭环仍未完成。 [阶段记录](history/2026-10-12-resourcefs-move-index.md)。



### 2026-10-12 14:39:46 · 已有文件登记与目录界面



已有文件/目录可按需登记，稳定身份与观察事件原子提交；schema48保留旧序列/解析。项目目录界面每页20项，选中后登记/预览，目录右键新建子目录落地。自动检查和隔离浏览器通过；真实包、资源发布与Git/构建闭环仍未验收。 自动检查通过；用户验收pending，Git仍工作树。[阶段记录](history/2026-10-12-resourcefs-registration.md)。



### 2026-10-12 10:34:12 · 统一项目文件客户端



统一项目文件客户端已覆盖八条现有端点，真实后端路由夹具与八项定向客户端测试落地；链路已按需读取，Provider常规全目录调用已移除。目录界面、既有文件登记、索引发布与文件/Git/构建闭环、真实包性能及新包验收尚未完成。 后端13包/vet、前端181项/构建通过。实现/自动验证已推进；用户验收pending、Git工作树未交付。[本阶段记录](history/2026-10-12-resourcefs-file-client.md)。



### 2026-10-12 10:01:35 · 顶部详情与进度物品元信息按需读取



- 状态：H06继续接入，完整验收待做。

- 进展：固定版本注释分页、真实翻译来源、进度当前页物品批量名称/图标；链路和Provider仍全量。

- 关联任务：task-9e6b402b。

- 验证：后端13包、vet、模块2包、前端165项及构建通过；浏览器/进度整来源/真实包未验收。

- 相关产物：[阶段记录](history/2026-10-12-resourcefs-item-details.md)、[证据](../tests/evidence/resourcefs-annotations-2026-10-12/verification.json)。







### 2026-10-12 09:44:07 · 物品魔改单条完整定义读取



- 状态：H06继续接入，游戏/文件应用及真实验收未做。

- 进展：分页相关配方、选中才取完整定义，保留未知字段、源身份与草稿保护；发布正文按版本绑定且去重。

- 关联任务：task-9e6b402b。

- 验证：后端13包、vet、模块2包、前端162项及构建通过；浏览器、游戏应用、正文GC待完成。

- 相关产物：[阶段记录](history/2026-10-12-resourcefs-item-edit.md)、[证据](../tests/evidence/resourcefs-edit-2026-10-12/verification.json)。







### 2026-10-12 09:13:44 · 物品/配方侧栏共用按需窗口



- 状态：H06部分接入，完整验收待做。

- 进展：侧栏每页20条、完整产物搜索、单资源右键名称；网格/RU/侧栏共用窗口。

- 关联任务：task-9e6b402b。

- 验证：后端13包、vet、模块2包、前端159项及构建通过；浏览器/真实包未运行。

- 相关产物：[阶段记录](history/2026-10-12-resourcefs-sidebar-reads.md)、[证据](../tests/evidence/resourcefs-sidebars-2026-10-12/verification.json)。







### 2026-10-12 08:52:12 · 配方展示、速览与 R/U 按需读取



- 状态：源码与自动化检查已推进，真实验收未做。

- 进展：固定版本小型展示投影，每页20配方/32标签候选，R/U与提及分开，未支持配方展开后查询；Provider仍全量。

- 关联任务：task-9e6b402b。

- 验证：13后端包、vet、模块/非MC示例2包、前端157项与构建通过。远处旧URL定位和浏览器操作待验证。

- 相关产物：[阶段记录](history/2026-10-12-resourcefs-recipe-reads.md)、[证据](../tests/evidence/resourcefs-recipes-2026-10-12/verification.json)。







### 2026-10-11 23:26:15 · 物品目录有界窗口接入



- 状态：源码已接入，运行时验收待做。

- 进展：网格/表格每页 200、最多三页；筛选/命名空间/数量由后端查询。修正资源类型契约，R/U 与全目录 Provider 仍待迁移。

- 关联任务：task-9e6b402b。

- 验证：13 后端包、vet、150 前端项、构建通过；浏览器、新包和真实性能未运行。

- 相关产物：[阶段记录](history/2026-10-11-resourcefs-catalog-window.md)、[证据](../tests/evidence/resourcefs-window-2026-10-11/verification.json)。







### 2026-10-11 22:45:52 · 文件版本与缓存修复，搜索首次接入按需查询



- 状态：部分实施；完整目标 active，用户验收 pending，Git working_tree。

- 进展：正文/ETag 与中文缓存预算缺陷已修复；快捷搜索 8 条、物品输入 12 条，通过固定 generation 单页/名称/图标查询，取消与刷新接入。

- 关联任务：`task-9e6b402b`；缺陷 `issue-1b770b9d`、`issue-c45303bf` 自动回归通过。

- 验证：后端 13 包、vet、前端 138 项和生产构建通过；共享服务、浏览器、新包和实际性能未运行。

- 相关产物：[接手报告](history/2026-10-11-resourcefs-takeover.md)、[验证记录](../tests/evidence/resourcefs-takeover-2026-10-11/verification.json)。







### 2026-10-11 22:23:25 · 文件资源能力独立复核



- 状态：阶段已有实现，整体验证未完成；新增两项缺陷confirmed。

- 关联任务：`task-9e6b402b`。

- 验证：当前源码对应基线核对，HTTP10项/请求存储16项通过，外部修改2子用例失败；无运行时性能验证。

- 相关产物：[复核报告](history/2026-10-11-resourcefs-independent-review.md)。





### 2026-10-10 12:35:24 · 文件与资源模块接力方案与当前状态校正（文档）



- 状态：文档交付；运行代码未变，模块整体未完成。

- 进展：新增H01—H11可执行任务、代码地图、调用链和完整验收审计，校正过时查询阶段描述；当前系统实施目标paused。

- 关联任务：`task-9e6b402b`。

- 验证：本地路径/任务范围与2348+219源码指纹核对通过；本轮未新增功能/性能/新包测试。

- 相关产物：[执行手册](../architecture/resourcefs-agent-playbook.md)、[文档证据](../tests/evidence/resourcefs-2026-10-10/playbook-document-verification.json)。





### 2026-10-10 12:20:57 · 完整索引排序、双向翻页与结果总数



- 状态：本阶段代码/门禁通过；完整文件资源核心仍in_progress。

- 进展：独立文件与资源库已接持久保存恢复、候选解析及固定版本索引查询；宿主已补中文/拼音/组合筛选/有界正则，并实现发布时生成排序键、四种升降序、双向/末尾seek及可选完整结果总数。名称语言回退与稳定同名顺序受生产前端对照保护。实际前端按需页面、全局可合成/配方统计与跨命名空间提示、完整来源/监听/增量发布、移动删除恢复、修改/Git/固定构建和新包性能回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：独立resourcefs、固定兼容组件及后端无缓存完整测试/vet、go mod verify均通过；2348个模块/后端/完整组件快照、SQL、夹具、许可及依赖文件指纹稳定。前端22文件92项Node回归及生产构建通过，219个源码/测试/夹具/配置指纹稳定。57名称8种完整排序/双向跨页/直接末尾与实际生产排序对照、完整计数与正则/语言回退、历史版本/相关性/游标绑定、12种实际索引seek计划、38升级/重开/作用域/级联/发布预算失败保留旧版本、HTTP与非MC库端口验证通过。实际页面与真实包性能仍未验收。

- 产物：资源查询契约、排序ADR、sort-final/前端证据、schema39与库端口。



### 2026-10-10 08:16:21 · 完整索引的有界正则查询



- 状态：正则查询阶段已实现并验证；完整文件资源核心仍in_progress。

- 进展：独立文件与资源库已接持久保存恢复、候选解析和固定版本查询；宿主已补中文/拼音、标签/命名空间/AND-OR筛选和有界正则。正则在已发布索引词上执行，支持现有断言与反向引用，匹配原始名称；超限整页失败并释放会话。实际前端分页、排序/计数/末尾导航、完整来源/监听/增量发布、移动删除恢复、修改/Git/固定构建及新包性能回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：独立resourcefs、固定兼容组件和后端无缓存完整测试/vet及go mod verify通过；2342个模块/后端/完整组件快照、SQL、夹具、许可及依赖文件指纹稳定。前端21文件91项Node回归与生产构建通过，217个源码/测试/夹具/配置指纹稳定。125表达式31250次词匹配和387组查询对照生产前端；241结果完整分页、原始名称、历史版本/游标、FTS计划、取消/预算/并发隔离和HTTP路径通过。实际页面、整包性能和新包尚未验收。

- 产物：`../api/catalog-resources.md`、`../decisions/ADR-2026-10-10-catalog-regex-query.md`、最终regex门禁/前端/上游快照证据。



### 2026-10-10 07:44:55 · 标签、命名空间与组合筛选查询完整索引



- 状态：查询筛选阶段已实现并验证；完整文件资源核心仍in_progress。

- 进展：独立文件与资源库已接持久保存恢复、候选解析和固定版本查询；宿主索引查询新增标签概念、原始标签、命名空间前缀及AND/OR组合条件，保留已验证的中文与拼音。MC概念由service解释，通用模块接受宿主字段，SQL查询完整索引后分页。实际前端按需加载、完整来源/监听/增量发布、移动删除恢复、修改/Git/固定构建及新包性能回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：独立模块/后端无缓存完整测试、vet及go mod verify通过，328个模块/后端源码、SQL、夹具、许可和依赖指纹稳定；前端20个文件90项Node回归与生产构建通过，215个源码/测试/夹具/配置指纹稳定。14物品1296组筛选和13个标签排序查询对照生产前端谓词；241成员跨页完整/去重、组合拼音、历史/当前成员隔离、游标绑定/预算/跨registry/SQL范围计划及真实HTTP回归通过。实际页面、整包性能和新包未验收。

- 产物：`../api/catalog-resources.md`、`../decisions/ADR-2026-10-10-catalog-query-filters.md`、最终filter门禁与前端证据。



### 2026-10-10 07:24:35 · 资源查询保留拼音规则，独立模块使用正式地址



- 状态：后端拼音索引与跨语言对照阶段已验证；完整文件资源核心仍in_progress。

- 进展：已发布资源查询增加全拼、首字母和中缀混合音节索引；转换只在宿主发布阶段做，查询不重新转换全目录。固定纯Go组件与前端生产谓词对照，241条结果分页完整、原文优先、禁止跳字与历史改名隔离通过。独立库改为与现有仓库对应的正式Go模块路径，同仓replace与无业务依赖边界保持。标签/来源/正则/组合筛选与更多别名、实际前端分页接入、来源/失效/增量generation、文件修改/Git/构建及真实包回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：最终独立模块/后端无缓存完整测试及vet、go mod verify全部通过；322个模块/后端源码、SQL、夹具、许可和依赖文件指纹稳定。前端19个Node文件的89项回归及生产构建通过，213个源码/测试/夹具/配置指纹稳定。41名称转换、883逐名称查询和311查询对全名称集合的跨语言生产谓词对照通过；37升级/FTS/作用域/级联/查询计划/HTTP拼音覆盖。真实页面、整包性能与新包回归未验收。

- 产物：`../api/catalog-resources.md`、`../decisions/ADR-2026-10-10-catalog-pinyin-index.md`、最终pinyin门禁/前端证据。



### 2026-10-10 02:10:15 · 独立资源模块接入索引查询与单条定义



- 状态：FS-04 的后端查询与前端API部分已实现并验证；完整文件资源核心仍 in_progress。

- 进展：独立库新增无需文件根/Journal/解析器的只读 View；宿主已实现已发布目录的 SQL 分页、中文短词/多语言 ID 名称索引搜索、固定版本游标、R/U 反向关系与单条赢家原文读取，并接入 HTTP 和前端 zod/API 适配。实际前端页面尚未切换，拼音/别名、来源规则/增量 generation、文件监听与完整修改/Git/固定构建及真实包回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：独立模块与后端无缓存全量测试/vet通过；313 个模块/后端源码、SQL及依赖文件指纹稳定。18个前端Node测试文件的88项回归和生产构建通过，211个前端源文件、夹具、测试及配置指纹稳定。真实SQLite验证36升级/重复打开、旧资源标识保留、FTS一致性/级联清理、实际SQL查询计划、中文短词/完整分页/版本隔离与直接/标签关系；HTTP recorder实测夹具经前端zod验证。未验证真实包性能或实际页面接入。

- 产物：`../api/catalog-resources.md`、`../issues/backend-project-filesystem-progress.md`、两份query验证摘要。



### 2026-10-10 01:34:53 · 独立文件模块接入任务保护的候选解析



- 状态：单文件候选解析阶段已实现并验证，完整文件与资源核心仍 in_progress。

- 进展：独立库已接持久文件 Journal 和受现有任务租约保护的单文件候选解析：有界事件派发、输入核对、解析批次/缓存/outbox 原子登记、旧事件淘汰、流式指纹和解析器预算。完整来源规则、监听/环境失效、增量 generation、SQL 分页/R/U、前端按需加载、Git/固定构建和真实包回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：独立模块与后端无缓存全量测试/vet、前端生产构建通过；305 个模块/后端源码与 SQL/依赖指纹稳定，前端源码指纹稳定。新增真实队列、数据库重开、租约/配置/文件 fencing、原子回滚、当前输入集合与未知来源隔离、35升级/完整性回归。共享服务/迁移、新包与性能未验收。

- 相关产物：`../architecture/resourcefs-indexing.md`、`../issues/backend-project-filesystem-progress.md`、`../tests/evidence/resourcefs-2026-10-10/native-index-verification.json`。



### 2026-10-10 00:54:09 · 独立文件模块接入持久保存与恢复



- 状态：保存/恢复阶段已实现并验证，整体文件与资源核心仍 in_progress。

- 进展：独立模块已接入真实 SQLite 文件 Journal：持久意图、保存确认、新文件/来源与待索引事件原子登记、重开恢复、幂等与冲突保护；索引适配器、监听、查询、构建及真实包回归仍未完成。

- 关联任务：`task-9e6b402b`。

- 验证：最终独立模块测试/vet、后端完整 go test -p 1 ./... 与 go vet ./...、前端 npm run build 均通过，证据含源码 SHA-256 且执行前后稳定。新增 11 个测试函数，包含真实 SQLite 重开、失败回滚与恢复、原始来源复用和 Unicode 路径别名子用例。 共享运行与性能未验收。

- 相关产物：`../architecture/resourcefs-persistence.md`、`../issues/backend-project-filesystem-progress.md`、`../tests/evidence/resourcefs-2026-10-10/`。





### 2026-10-09 18:36:46 · 游戏进度可读浏览



- 状态：部分完成。

- 进展：进度页由元数据表改为名称与图标目录、上级关系/分支、真实达成条件及奖励详情。仅读取选中来源，逐页200条完整取回，目录每页固定60条；搜索末项及关系跳转会定位对应页。语言使用真实原版和当前来源资源，中文优先于英文回退；条件保持“组间同时满足、组内任选”的语义，目录上级不被误当成达成前提。

- 关联任务：`task-3bd57831`（WK2-A01）。

- 验证：76项回归、真实1399条和实际名称/图标/关系跳转，以及固定60条分页通过；跨来源/自定义语义/编辑待处理。

- 相关产物：`current-validation-advancements.json`、`frontend-advancements.md`、WK2报告。



- 2026-10-09 09:46:55：原始配方定义改为字节保存、首次读取才还原；后台完成契约校验和提及索引之后，转移完整定义及偏移缓冲区，不复制全部原始对象。每份快照共享读取/写入函数，位置弱持有配方；首次读取后在原对象上保留普通属性，深层修改、显式赋值及身份不因缓存淘汰丢失。 67项门禁、全量数据一致与真实交付通过，总内存效果未证实。



- 2026-10-09 09:14:49：目录读取已改为一次性后台线程：转移响应缓冲区，在后台执行解码、现有校验、格式转换及索引构建，再一次发布目录和关联索引；完成、错误、取消及8秒期限都会退出线程。索引同一配方/检索键去重，原始refs、payload不改。平台无Worker时保留相同内联校验。 60项门禁及真实后台交付通过，内存下降未证实。



- 2026-10-09 08:41:47：搜索变化与网格键盘定位的时序已处理：修复前同轮清空搜索并End仍选旧列表末项；现在等当前URL补丁提交后，在最新已提交列表及列数上执行连续按键。动作排队只按提交信号唤醒，不持续轮询动画帧；关闭网格、空结果及项目切换撤销旧动作。移动前将键盘焦点放回网格，避免所聚焦格子被虚拟滚动卸载后丢失后续方向键。 构建52项回归及真实包一次End通过，整体性能仍待验收。



- 2026-10-09 08:31:41：连续URL补丁状态丢失已复现并修正：清空检索与选物品、连续输入与展开运行栏分别从不同组件操作，修复前新条件被旧快照覆盖。现在每个路由共享待提交的最新检索状态，保留无关筛选及push/replace，历史或外部导航接管后清除旧补丁。三种路由浏览器夹具的连续操作、前进后退及外部导航通过；前端构建和46项回归通过。 性能验收边界见当前会话。



- 2026-10-09 03:53:39：搜索缓存生命周期已调整：拼音缓存随物品对象弱持有，旧目录释放后不再被全局名字缓存持续保留；名字及翻译变化可重新计算，标签概念词缓存限制256项。全拼、首字母、混合拼音、名字/翻译变化、同ID不同项目及大量概念查询语义回归通过；真实包zhumen、zmen及中文均能找到竹门。前端构建与39项回归通过。未量化该改动释放旧目录的浏览器内存效果。 JS堆短观察边界见当前会话。



- 2026-10-09 03:28:17：读取失败新增只读重试：初次失败可重新读取，刷新失败保留已有网格、表格及配方；确认目录过期、未构建或构建失败时才另提供明确重建按钮。8秒读取期限现在显示可读超时原因，范围取消语义保持；自动化覆盖响应头及响应体取消，不回退或触发重建。9项闭合浏览器夹具均通过，所有重试仅GET；前端构建与35项回归通过。 短测边界见上述当前会话。



- 2026-10-09 02:56:46：悬停物品原先通过快捷键hook订阅触发AppFrame及编辑区重绘，已改为按键时读取最新悬停目标。生产hook浏览器夹具连续5次悬停变更，修复前根/编辑区各1→6次，修复后均保持1次；R/U最新目标、焦点回退、旧目标清理及输入保护通过。真实包竹门R为1条合成、U为5条已解析用途，前端构建及34项回归通过。该计数证据不等于浏览器内存或精确输入到绘制延迟达标，P01仍部分完成。



### 2026-10-08 23:56:19 · WK2物品与配方渲染范围收口



- 状态：部分实现，完整性能验收未完成。

- 进展：可视网格、折叠区按需创建与分页、速览40行上限、视图缓存256条、工作台语言投影和单物品详情按需读取。

- 关联任务：`task-93e819c1`

- 验证：完整源码门禁与真实包有界渲染通过；响应体减少64.27%，两次响应约11秒仍需继续优化。未量测浏览器内存或精确交互延迟。

- 相关产物：`docs/active/issues/workbench-iteration-2026-10-08-wk2.md`、`docs/active/tests/evidence/workbench-2026-10-08-wk2/current-validation.json`。



### 2026-10-08 22:13:33 · WK2物品与配方性能修复在途



- 状态：处理中，未完成验收

- 进展：可视范围物品网格、折叠配方按需创建及分页；工作台投影与请求取消已编码。

- 关联任务：`task-93e819c1`

- 验证：完整Go测试正在运行，新的浏览器与前端门禁待完成。

- 相关产物：`docs/active/issues/workbench-iteration-2026-10-08-wk2.md`、`.tmp/dev/catalog-performance-payload-analysis.json`



### 2026-10-08 19:30:15 · 新包回归结果：导入通过，完整验收未通过



- 原18项仍为15verified/3partial/0planned，用户验收pending；新增重导任务verification_failed，不写成全部通过。

- 真实新包导入与首次解析通过：195个下载文件、377个随包文件均与原始输入逐字节/哈希一致；194新解析/0跳过/0失败，目录38235物品/29621方块/6812标签/43216配方、source=built333849且stale=false，3任务recover_count均0。原版铁锭中文名/ID/32px图标、Mekanism简介与资源分类现场通过。完整新功能验收未通过：真实初始Git清单因origin=import被拒绝；构建产物保留195输入但遗漏全部377配置/项目文件。列表跨盘定位/导入后刷新和纯改名作废目录已修复并现场验证；import来源恢复已修复且完整Go门禁通过，运行服务尚未加载这一处修复。bak含独有数据继续保留。

- 任务时间：导入2026-10-08 18:51:32；解析2026-10-08 19:02:25；目录2026-10-08 19:08:05。[终态及目录证据](../tests/evidence/workbench-2026-10-08/fresh-import-regression-proof.json)、[195文件](../tests/evidence/workbench-2026-10-08/fresh-import-files-proof.json)、[377随包文件](../tests/evidence/workbench-2026-10-08/fresh-import-overrides-proof.json)。新项目名称已普通保存还原为原始名称，目录未失效；这不是一次成功的Git历史恢复。

- 新功能现场：[铁锭名称/ID/加载32px图标](../tests/evidence/workbench-2026-10-08/fresh-import-item-table.json)、[简介及标题按钮](../tests/evidence/workbench-2026-10-08/fresh-import-panels.json)、[最终工作台](../tests/evidence/workbench-2026-10-08/fresh-import-workbench-final.png)、[纯展示保存](../tests/evidence/workbench-2026-10-08/fresh-import-display-save.json)。实际新项目Git初始提交与仅选pack-log.json的一文件提交通过；其它配置仍未跟踪，项目代码仓库未提交或推送。

- 阻断A（V01）：[初始历史清单预览](../tests/evidence/workbench-2026-10-08/fresh-import-vcs-origin-proof.json)拒绝194个合法import来源成员，旧bak/手工添加夹具未覆盖。源码已允许该精确来源，成员恢复/事务回滚回归加入真实导入来源断言。运行PID30740仅包含纯展示更新修复，import来源修复尚未加载，现场恢复未执行。

- 阻断B（构建/项目文件）：[真实往返比对](../tests/evidence/workbench-2026-10-08/fresh-import-build-roundtrip.json)生成90817636字节、18 ZIP条目的产物0.1.0-fa8b71b5492c67b9.mrpack，195个下载或嵌入输入哈希正确，但377个配置/项目文件全缺失。原因：extractOverrides只复制到实例，未纳入权威装配登记，而构建只装配已登记来源；不能把返回201当成功。该产物仅作失败证据，不应交付或当作完整新包使用。

- 当前源码门禁：[完整Go test](../tests/evidence/workbench-2026-10-08/go-test-fresh-import.txt)、[Go vet](../tests/evidence/workbench-2026-10-08/go-vet-fresh-import.txt)、[前端构建](../tests/evidence/workbench-2026-10-08/frontend-build-import-navigation.txt)、[22项回归](../tests/evidence/workbench-2026-10-08/frontend-contracts-fresh-import.txt)通过，绑定当前源码指纹；不抵消上面两项现场失败。

- 启动等待：标准脚本19:12:30创建实际后端PID30740，19:18:05仍不可访问，19:18:45首次观察ready；9GB库启动前完整性检查超过脚本90秒。仅一次标准停止/启动，无重置、迁移、新端口或游戏运行。前端恢复连接后重新读到目录。仍不能把该现象当成此前整页刷新/电脑死机的根因。

- bak只读审计有独有Bookshelf/Sky Aesthetics、存档/截图/备份/配置；未覆盖旧pack-log、迁移或删除bak。旧清单覆盖问题暂不需要用户答复。

- 下一步：先补齐导入→登记→构建的377个配置/项目文件保留链路（不能扫描并打包整个实例）；完善有界、路径安全、精确输入与当前编辑语义，并补导入/导出往返回归。再串行加载Git导入来源修复、验证真实历史恢复；全部新包验收通过后安全保存bak独有存档/资源再处理清理。



### 2026-10-08 19:09:06 · 新包真实导入与回归推进



- 原18项状态仍为15verified/3partial/0planned；新增新包回归in_progress，不能宣称全量验收通过。

- 已从原始all-links.mrpack经实际界面导入新项目pack-c29379abbc4a7914c61475ba；195文件逐一哈希/大小一致，194模组与1资源包分类正确，首次解析194新解析/0跳过/0失败。导入18:51:32、解析19:02:25成功且recover_count=0。物品目录发布仍在途：Git回归安排的临时改名触发目录过期，任务正在重试。项目列表跨盘定位及导入后不刷新已修复；实际界面与失败恢复夹具、构建及22项回归通过。Git新项目初始化和仅勾选清单提交通过；历史恢复未执行。纯改名意外触发目录作废已定位并修复store更新逻辑，针对回归通过，完整后端门禁和运行服务更新待目录终态后执行。

- 原始输入：[源文件与哈希](../tests/evidence/workbench-2026-10-08/fresh-import-source.json)。新实例位于Documents/mPackStation Projects/Project Kindling NeoForge All Candidates Test-c61475ba；原bak与__a3probe未改动。使用原有18872/5271共享服务，无额外实例/重置/迁移/游戏启动。

- [文件与分类](../tests/evidence/workbench-2026-10-08/fresh-import-files-proof.json)、[解析及目录任务快照](../tests/evidence/workbench-2026-10-08/fresh-import-regression-proof.json)、[项目列表现场](../tests/evidence/workbench-2026-10-08/fresh-import-menu.png)、[列表失败恢复回归](../tests/evidence/workbench-2026-10-08/fresh-import-menu-regression.json)、[前端构建](../tests/evidence/workbench-2026-10-08/frontend-build-import-navigation.txt)、[22项回归](../tests/evidence/workbench-2026-10-08/frontend-contracts-fresh-import.txt)。新store修复尚未进入运行服务，旧完整Go证据不能冒充当前后端门禁。

- [bak只读审计](../tests/evidence/workbench-2026-10-08/fresh-import-bak-audit.json)：新包多7模组，bak独有Bookshelf/Sky Aesthetics；bak还包含441个存档文件约132MB、截图、备份及1364个不同或独有配置/自定义资源文件。数据库自建文档0、尚无任务书，但磁盘内容不能丢弃。新包成功不等于旧数据可删除；未删除、归档或迁移任何bak数据。

- 新测试项目Git已自动初始提交eaeaba328352e115e2ac08708fd547e8848d8c7f，仅含清单与.gitignore；GUI随后仅选择pack-log.json提交临时名称变化，其他配置仍未跟踪。项目代码仓库未提交/推送。

- 下一步：等待新项目目录任务终态；串行完成纯展示更新修复的Go test/vet，再用标准脚本更新现有服务；验证改名不再作废目录、Git历史恢复、原版名字/ID/图标和资源构建。bak保留，旧清单覆盖问题暂不需要用户回答。



### 2026-10-08 18:46:04 · 模组简介读取与真实页面验收



- 状态：原18项15verified/3partial/0planned，用户验收pending，源码working_tree。M04转verified；S01/P01/V01继续。另新增用户要求的新包导入回归任务，尚未完成。

- M04：简介链路已修复并验证：仅展开缺简介的成员时读取精确所选本地归档，用户自定义/本体/平台摘要优先；SHA-1校验、256条文字缓存、64KiB流式读取、元数据256KiB上限，无整包重解析或数据库写入。Fabric/Quilt/Forge/NeoForge描述已保留到新解析metadata。真实Mekanism API与页面正常显示，长文在293px侧栏完整换行无横向溢出；夹具覆盖失败重试、无声明、切换丢弃旧响应。Go test/vet、前端构建与22项回归通过，M04转verified；用户验收仍pending。 未猜测或翻译缺失简介；包装库无顶层声明可为空，不递归读取任意内嵌JAR。普通文件改动/错误版本明确失败，读取不覆盖用户描述。

- 验证：[完整Go测试](../tests/evidence/workbench-2026-10-08/go-test-mod-description.txt)、[Go vet](../tests/evidence/workbench-2026-10-08/go-vet-mod-description.txt)、[前端构建](../tests/evidence/workbench-2026-10-08/frontend-build-mod-description.txt)、[22项回归](../tests/evidence/workbench-2026-10-08/frontend-contracts-mod-description.txt)通过；构建既有体积/导入提示保留。缓存使用共享指针，事务API副本不复制锁。

- 现场：[API](../tests/evidence/workbench-2026-10-08/mod-description-live-proof.json)于18:41:44返回精确SHA-1和archive简介；[布局](../tests/evidence/workbench-2026-10-08/mod-description-live-layout.json)宽293px、scrollWidth293、whiteSpace=normal；[截图](../tests/evidence/workbench-2026-10-08/mod-description-live.png)。[夹具](../tests/evidence/workbench-2026-10-08/mod-description-ui-proof.json)覆盖自定义优先、失败重试、缺失声明与旧响应隔离。

- 运行环境：标准脚本启动后端实际PID11156，18872/5271仅回环、同一共享mpack-data，schema33；当前ready已观察。未迁移/重置/整包重解析/启动Minecraft/提交或推送Git。启动检查器90秒不足，不把该超时当进程退出；未重复启动。

- 新增验收要求：此前回归使用现有bak与独立夹具，未从原始包重新导入。用户要求导入新包做回归和新功能验证，全部通过后bak可清理；已记录独立验收任务，不把现有证据当成重导成功。原bak继续保留。

- 下一步：按用户新增验收要求找到原始整合包，在同一标准共享服务中导入新项目，完成导入回归及本批新功能验证；bak在新项目全部通过前保留。V01真实旧清单选择待用户回复，S01原刷新和P01完整菜单继续验收。



### 2026-10-08 15:52:24 · 资源引用历史恢复与简介原因确认



- 状态：原18项14verified/3partial/1planned，用户验收pending，源码working_tree。V01保留partial，M04原因确认、修复待处理。

- V01：新清单format3已纳入资源文件的精确引用；历史预览、完整旧清单转换、原子恢复、离线原版本缓存与构建均已实现。完整Go test/vet、前端构建和20项回归通过；实际组件夹具确认勾选清单恢复、资源面板刷新及失败保留选择。真实项目旧format1清单仍有190个模组，工作台现为189模组加1资源包，外部修改保护返回409；已保存对比，等待用户选择备份旧文件后同步或继续保留。未初始化/提交真实项目Git，V01保持partial。 依赖二进制不放进Git，清单记录身份和哈希；恢复只改变工作台选择，实例原文件不覆盖。被明确恢复的引用才可使用旧版本缓存；普通外部修改、缺失或错误输入明确失败。旧format1/2仅转换身份完整且可验证的记录，未记资源的旧历史保留当前资源；不保证身份不完整的旧清单可恢复。

- 验证：[完整Go测试](../tests/evidence/workbench-2026-10-08/go-test-vcs-assets.txt)、[Go vet](../tests/evidence/workbench-2026-10-08/go-vet-vcs-assets.txt)、[前端构建](../tests/evidence/workbench-2026-10-08/frontend-build-vcs-assets.txt)、[20项回归](../tests/evidence/workbench-2026-10-08/frontend-contracts-vcs-assets.txt)通过；精确原版本构建、缺失/污染缓存、错误下载、路径越界/身份跨包、过期预览与事务失败回滚均有覆盖。构建保留既有体积/导入提示。

- 浏览器：[实际组件夹具](../tests/evidence/workbench-2026-10-08/vcs-assets-ui-proof.json)验证只选清单恢复、资源引用刷新、旧历史转换说明；[失败界面](../tests/evidence/workbench-2026-10-08/vcs-assets-failure.png)保留勾选并禁用旧预览重试。[真实冲突对比](../tests/evidence/workbench-2026-10-08/vcs-assets-live-conflicts.json)与[真实界面](../tests/evidence/workbench-2026-10-08/vcs-assets-live-conflict.png)已保存，未选择覆盖。

- M04：原因已确认、修复待处理：真实本地Mekanism归档含description，但解析元数据仅保留loader/modid/version；列表简介仅使用自定义或平台描述，本地来源未走回退。当前解析已零失败仍可缺简介，不能单独归因于M01。后续补缓存式本地元数据读取，保留用户自定义优先级，避免每次轮询重读全部JAR。 [真实归档与来源观察](../tests/evidence/workbench-2026-10-08/mod-description-observation.json)。未实施修复，不以定位结果计完成。

- 运行环境：标准脚本重启后的后端PID20612，15:26:19已返回ready与同一共享数据目录；schema33。启动检查器90秒超时后继续等待原进程，未重复启动。未做迁移、重置、大批解析、Minecraft启动、Git提交或推送。此前目录与解析计数为14:36:23证据，此轮未重跑。

- 下一步：真实Git清单外部修改选择仍待用户回复，未获选择不覆盖；可独立推进M04本地模组简介。S01原自动刷新与P01原生窗口及其余菜单动作继续验收。保持标准共享服务，禁止重置/重复大解析。



### 2026-10-08 14:58:19 · 刷新来源记录与项目根菜单



- 状态：原18项14verified/3partial/1planned，用户验收pending，源码working_tree；S01/P01/V01保留partial。

- S01：开发期已加入有限刷新来源记录（40项/32Ki字符），区分Vite重载、模块更新、连接变化与实际新文档；生产构建不含该代码。现场捕获本轮源码更新的请求与新文档，到14:55:29未新增启动；原用户刷新原因仍未确认。单实例锁、读取隔离及恢复局部刷新已有证据，S01保持partial。 开发期记录只存来源/导航信息，无定时器、网络或用户正文；容量/坏数据/禁用存储/监听释放回归通过。[机制](../issues/workbench-refresh-diagnostics.md)、[实际记录](../tests/evidence/workbench-2026-10-08/refresh-context-observation.json)。该观察约8分钟，不替代原故障归因或长期验收。

- P01：原对象菜单范围保持；包根新增整树分组展开/收起，实际七组状态及标题按钮常驻均已核对；包名和资源文件名称/路径实际复制正确。已通过根菜单请求打开真实目录，无界面错误，但原生窗口仍待用户观察。其余分类、任务、文档等写动作验收及原生覆盖保留，P01保持partial。 [七组状态/实际复制](../tests/evidence/workbench-2026-10-08/context-root-toggle-proof.json)、[菜单](../tests/evidence/workbench-2026-10-08/context-root-menu.png)、[标题常驻](../tests/evidence/workbench-2026-10-08/context-root-collapsed.png)。目录请求无UI错误不等于已看到正确系统窗口；已向用户请求观察，未用模拟成功代替。

- V01代码核查：原Git选择提交、内容快照及恢复实现保持，完整后端门禁已有证据；当前collectVCSFiles仅导出模组清单、魔改和任务书，尚未纳入新资源文件。旧历史安全转换、真实清单恢复面板及资源文件跟踪/恢复仍待完成，V01保持partial。 此轮仅确认缺口，未初始化或提交真实实例Git。

- 验证：最终[7项前端适配/刷新回归](../tests/evidence/workbench-2026-10-08/refresh-context-adapter-tests.txt)通过；[生产构建](../tests/evidence/workbench-2026-10-08/frontend-build-refresh-context.txt)通过，构建JS不含refreshTrace标记；既有体积和动态导入提示保留。后端源码指纹与上一轮一致，沿用上一轮Go test/vet，不重复运行。标准18872/5271服务保持ready，schema33，无重启/迁移/重置/提交/推送。

- 下一步：S01记录已启用，原刷新原因待新的实际证据；保持当前服务，不重复大解析。继续P01对象写动作与原生窗口验收，同时推进V01旧历史转换、实际清单恢复和资源文件Git跟踪，随后M04本地归档简介。



### 2026-10-08 14:36:23 · 资源文件分类闭环与Windows启动锁修复



- 状态：M01-A已验证；原18项14verified/3partial/1planned，用户验收pending，源码仍working_tree。

- 进展：资源包误登记已修正：原文件留在resourcepacks、实测SHA-1与原记录一致、旧成员软移除并保留来源历史。导入按完整路径区分模组/资源包/数据包/项目文件；构建保留原路径，缺失或改动文件明确失败。最终真实增量批次新解析0/跳过189/失败0，目录38,235物品/29,613方块/6,823标签/43,216配方，source=built=341707、stale=false，两任务recover_count=0；M01-A转verified。

- 资源文件独立分组“资源包与项目文件”可见，右键名称和相对路径复制已现场执行。重归类操作只接本包、本地且无模组身份的原SHA-1文件，拒绝模组声明、篡改、越界和跨包；事务保留历史并登记资源来源。资源转类后的目录更新入队失败明确反馈已保存，前端仍刷新；最终现场接口地址遗漏已修正，精确API地址回归通过。

- 验证：完整Go test/vet通过；最终前端构建及4项接口适配测试通过。实际ImportService队列夹具包含1模组、资源包、配置和空文件，验证实例绑定/元数据分类；真实BuildPack夹具ZIP逐字节核对资源包位于原overrides路径，远程清单和修改文件拒绝亦有测试。当前190成员含Minecraft原版，最终189个有效模组增量跳过、失败0。未执行当前整个大包构建，构建证据是实际业务夹具，不能当成现场整包产物。

- 现场：目录任务`t-1791441029018923600-1`成功，增量任务`t-1791441213770290500-13`成功；[原始任务日志](../tests/evidence/workbench-2026-10-08/resourcepack-final-task-log.ndjson)、[结果](../tests/evidence/workbench-2026-10-08/resourcepack-final-observation.json)、[文件/来源/任务实证](../tests/evidence/workbench-2026-10-08/resourcepack-final-proof.json)、[页面](../tests/evidence/workbench-2026-10-08/resourcepack-final-page.png)。关联`task-5a88dd7f`。

- 启动：已修复Windows单实例锁把退出进程误判为存活的启动故障：保留句柄回归与完整门禁通过，标准启动实际接管锁并就绪。目录读取隔离、任务终态局部刷新已有实证；原反复整页刷新原因及长期交互仍待确认，S01保持partial，不归因于死机。 回归保持一个退出子进程的句柄，证实OpenProcess成功不等于存活，使用零等待判断退出；运行进程仍阻止重复实例。[现场证据](../tests/evidence/workbench-2026-10-08/windows-lock-false-alive.json)。标准脚本90秒观察超时后同一进程30196于14:21:10健康ready，不重复实例；前端5271可用。关联`task-5c103e41`。

- 边界：schema33，无迁移、重置、提交或推送。只接入显式导入清单文件，未扩展任意overrides目录扫描；既有metadata.json历史不改写，新资源文件的完整Git跟踪仍由V01处理。死机根因未定，本轮未观察到新的故障，非持续监控结论。下一步：保持18872/5271标准服务与共享数据；M01-A现场解析已零失败，不重复强制整包解析。继续S01原自动刷新与长期交互确认，按原顺序收口P01完整对象菜单/原生动作、V01真实Git工作流和M04本地归档简介。



### 2026-10-08 01:50:00 · 搜索验收与解析/目录补强



- M02/M03真实接口与页面通过，现13/4/1；全拼/首字母限名称种子，短拼音不扩展。

- M01-A修复静默续租、证据事务、force结果、真实Unicode配方和目录批量来源选择；全量test/vet/build通过，最新实际目录任务终态待验。

- 原服务/数据不另建，未提交推送。[证据](../tests/workbench-iteration-2026-10-07.md#真实整包解析搜索与目录缺陷)。





### 2026-10-08 01:03:27 · 真实模组解析与完成状态同步



- 进展：手工启动共享服务；AppleSkin／Ars Nouveau 真实归档解析成功，修复带本地时区时间导致成功任务一直“解析中”的前端契约问题。

- 验证：实际失败重跑显示配方708／标签215；真实响应及非法日期回归2通过，web3生产构建通过；整包任务正在执行，M01-A仍partial，完整18项未结案。

- 证据：[复验记录](../tests/workbench-iteration-2026-10-07.md#共享服务与真实解析复验)。后续：整包终态／失败原因、S01与搜索验证，V01完整后端门禁。





### 2026-10-07 22:45:47 +08:00 · 依赖清单恢复的当前实施状态



- 状态：V01 partial；其余台账状态不升格，验收 pending。

- 进展：当前工作区已具备包信息及精确依赖选择清单恢复代码，前端区分清单与草稿恢复，并接入内容刷新；不等于新一轮验证已完成。

- 验证：中断前定向日志有三个 Go 包的 ok 输出；完整 Go/vet、前端构建、实际面板与共享现场本轮仍待核验。

- 关联任务：task-22893ef1；[证据](../tests/workbench-iteration-2026-10-07.md#恢复推进与时间记录)。





### 2026-10-07 · 备份检索与重导入



- 状态：阶段已实现，V01 仍部分完成、用户验收 pending。

- 进展：成功审计授权的包作用域检索／稳定分页、预览、精确原文下载、最新及已应用内容恢复；原身份重建／保留既有 active、完整当前见证、恢复前备份与原子草稿证据。无需 Git 初始化或 checkout，普通 status 导出仍保护外部编辑。

- 验证：临时 DB／真实 Git、HTTP、实际面板桌面／390 px、搜索／分页／过期／忙状态、实际 ModeEdit 未保存文字保留和干净重读均通过。修复代码高亮容器塌陷并复核截图；完整 Go test／vet／前端 build 通过。

- 关联任务：task-22893ef1；18 行仍 11 verified／6 partial／1 planned。

- 相关产物：[接口](../api/vcs-backups.md)、[证据与源码指纹](../tests/workbench-iteration-2026-10-07.md#v01-备份检索与重导入)。

- 待办：依赖清单恢复／旧历史转换，再 M04；共享旧后端未重启、用户验收 pending、未提交／推送。





### 2026-10-07 · 实际删除与安全清理



- V01 接通文档／整本任务书删除→安全清理→提交删除→历史重建，使用真实产品接口和临时 Git／DB。双修订见证拒绝旧弹窗接管重建的新对象；删除前保留最新及应用快照，证据与删除原子提交，备份失败和证据失败均保留对象。

- managed 同步只移除登记过的内容快照，备份＋删除意图支撑中断恢复，未登记文件／用户 ignore 保留；外部修改旧文件保护并可明确确认删除，API 重建后继续。默认同步 API 不删除。

- 实际文档右键／任务书整本删除、失败保留／重新查看、忙状态／Escape、成功列表空态及桌面／390 px 有证据；事件刷新编辑区和摘要通过构建。完整 Go test／vet／前端 build 已通过；旧恢复用例改走真实删除提交，日志测试日期固定化，生产日志行为不变。

- 全范围保留，18 项仍 11 verified／6 partial／1 planned，V01 partial、验收 pending，未提交／推送。共享旧后端未重启；后续继续备份检索／重导入、依赖清单／旧历史转换，再 M04。

- [证据与指纹](../tests/workbench-iteration-2026-10-07.md#v01-实际删除与安全清理)、[删除契约](../api/content-delete.md)，task-22893ef1。





### 2026-10-07 · 缺失对象历史重建



- V01 支持缺失文档／任务书预览和明确重新创建为新草稿；原对象身份保持，新第 1 版修订、应用指针空，已占位项拒绝。事务再次核对空位／revision／绑定，后项过期时首个新对象和 audit 回滚，导出批准与新对象同事务。

- 真实临时 Git 删除并实际提交后，可从源历史重建；API 重建后 status 完成导出，HEAD／未选暂存保持。HTTP、桌面／390 px、revision=0 请求／失败保留／成功通知及完整 Go test／vet／前端 build／diff 通过。

- 本阶段发现生产没有文档／整本任务书删除接口，同步只写不删，完整删除流程仍待补齐；测试缺失状态仅在临时 DB 和 Git 构造。下一步补删除入口及安全文件清理，再旧历史／依赖清单／备份检索，之后 M04。

- 18 项仍 11 verified／6 partial／1 planned，V01 partial、验收 pending，未提交／推送。共享 PID 未变、新后端未加载，重启授权未答复；未操作用户 Git。

- [证据与指纹](../tests/workbench-iteration-2026-10-07.md#v01-缺失对象历史重建)、[API](../api/vcs.md)，task-22893ef1。





### 2026-10-07 · Git 外部冲突决策与恢复



- 18 项仍 11 verified／6 partial／1 planned，V01 部分实现，验收 pending，delivery=working_tree，未提交／推送。

- 新能力：只读两边比较、逐项 workspace／external 决策、精确备份、导入外部内容／任务书为新草稿；批准与草稿同事务，保留活动修订及 HEAD／暂存。普通同步重放持久批准，API 重建可完成；陈旧／重复确认拒绝，确认后再次编辑保留新文件，SQL 第二文件失败整批回滚，目录隔离／部分决策保留未选冲突。

- 证据：真实临时 Git／DB、HTTP／blobstore 回归、实际面板桌面／390 px、失败保留／明确选择／忙状态／ABA／读取恢复，完整 Go test／vet、前端 build／diff 通过。源码仍 schema 32，共享 PID 未变，未操作用户 Git。

- 未完成：已删除内容／任务书重建及删除导出、旧历史正文转换、依赖清单恢复、备份检索／重导入、共享现场与用户使用验收；然后 M04。共享重启授权尚未答复，不以夹具声称新后端已生效。

- [验证与指纹](../tests/workbench-iteration-2026-10-07.md#v01-外部冲突决策与恢复)、[API](../api/vcs.md)，task-22893ef1。





### 2026-10-07 · Git 历史内容恢复为新草稿



- 状态仍 11 verified／6 partial／1 planned，V01 完整范围保持，验收 pending，未提交／推送。

- 实现：既有内容及任务书的只读 Git 预览、正文比较、勾选、expected revision、一次 SQLite 事务追加新草稿；活动修订、原修订、HEAD 与未选暂存保留。二次修订过期整批回滚，DB 成功后重建 API 可继续导出。嵌套事务 savepoint 不泄漏失败写入，Git 对象读取有限制／取消。

- 验证：真实临时 Git 恢复正文 count=1、完整历史任务节点、当前活动仍第 2 版；HTTP／store／platform 拒绝与回滚通过；实际弹窗桌面／390 px、默认禁用、失败保留、成功精确请求、忙状态、Tab／Esc 和挂起恢复 A→B→A 通过。全量 Go test／vet、前端 build、diff 通过，fresh 页面控制台干净。

- 未完成：外部冲突显式决策、旧格式转换、已删除对象重建／删除导出、依赖清单恢复与完整使用验收。当前恢复为草稿，未自动应用到游戏；前几阶段“回 DB 未实现”为当时状态，已由本阶段的既有对象恢复取代。

- [验证及指纹](../tests/workbench-iteration-2026-10-07.md#v01-历史内容恢复为草稿)、[API](../api/vcs.md)，task-22893ef1。共享服务未重启，授权未答复；用户实例未初始化／提交。下一步补剩余 V01，再 M04。





### 2026-10-07 · Git 外部修改保护与导出恢复



- 状态仍为 11 verified／6 partial／1 planned；V01 保持部分实现，验收 pending，未提交／推送。

- 新增全量预检，外部编辑／删除／历史检出不被刷新覆盖；首次既有旧文件不同也保留，错误相对路径可见。blobstore 私有同步日志支持中断后继续，metadata 不进入实例 Git。提交前导出最后一次保存，冲突不改 HEAD／暂存。

- 4 个 blobstore、3 个 service 真实临时 Git 与 HTTP 拒绝回归通过；新 API 重建后能保护实际 checkout；全测／vet／构建／diff 通过。导出是可恢复的逐文件替换，非整批原子事务；真实 kill／掉电及 Windows 链接未验证。

- 仍待历史恢复回 DB、冲突决策、活动／草稿规则、旧格式升级及删除同步。上一阶段“刷新可能覆盖外部文件”已由本次保护替代，历史记录保留修复前事实。

- [当前证据](../tests/workbench-iteration-2026-10-07.md#v01-外部修改保护与导出恢复)、[API](../api/vcs.md)，task-22893ef1。共享服务未重启，已询问当轮授权未收到答复；用户实例未初始化或提交。





### 2026-10-07 · Git 正文跟踪与精确选择提交



- 状态：11 verified／6 partial／1 planned；V01 部分实现，恢复未缩减，用户验收 pending，未提交／推送。

- 进展：配方最新正文／活动修订、任务书完整结构进入导出文件；刷新不制造时间戳改动；用户忽略表保留。明确勾选提交、未选暂存保留，中文／字面路径、重命名与删除正确；历史真实分隔和计数。平台 Git 限时无交互。

- 验证：6 个 service 回归与 HTTP 契约使用真实临时 Git；实际组件夹具证实空选择禁用、HTTP／旧响应失败保留、迟到响应隔离与历史错误恢复，桌面／390 px。全测／vet／构建／diff 通过。

- 未完成：历史恢复回 DB、外部 checkout／编辑冲突保护、旧格式升级与删除同步；当前状态仍可能覆盖外部快照，不能当完整工作流已达成。共享实例未初始化或提交，新后端未重启。

- 关联 task-22893ef1；[验证与指纹](../tests/workbench-iteration-2026-10-07.md#v01-git-跟踪与选择提交第一阶段)、[API](../api/vcs.md)。下一步继续 V01 恢复，再 M04。





### 2026-10-07 · 递归菜单、条件 Hook 与中文模组搜索



- 状态：11 verified／5 partial／2 planned；用户验收 pending，未提交／推送。

- 能力：菜单每层独立定位，支持三级键盘返回、长菜单滚动与窄窗口；实际任务书 Delete 不穿透。清理不可达的旧新增模组搜索，新增统一商店。章节复制参数／拒绝反馈验证，原生剪贴板未确认。

- 稳定性：清除项目违反条件 Hook 的白屏已复现修复，恢复项目正常；不将该问题直接当自动刷新根因。

- 搜索：实际差分确认“通用”未扩展、“通用机”触发容错；Bookshelf 来自平台噪音并被已有分段提前。唯一中文前缀、现有 10 名称种子全拼／首字母、无依据候选过滤已实现，摘要／空查询／ID 直取保留。

- 验证：Go 全测／vet、前端 build、日志 6 项回归与 diff 检查通过；源码指纹及旧响应见[当前验证](../tests/workbench-iteration-2026-10-07.md#m02-m03-搜索执行机制与修复)。共享服务未重启，搜索真实生效待验收。

- 关联：task-dae8385f、task-5c103e41、task-7c9bdba0、task-cfa80661；下一步 V01／M04，按当轮明示补后端真实闭环。





### 2026-10-07 · 共用解析跟踪与可搜索运行栏



- 状态：11 verified／3 partial／4 planned；L02/L03 对应范围已验证，P01 仍部分实现；用户验收 pending，未提交／推送。

- 进展：模组右键与展开区共用解析任务状态；商店／版本、Git、运行会话及日志对象菜单已补。实际组件夹具验证右键 force、收起后失败、成功刷新、A → B → A 延迟响应隔离；章节排序边界与写冲突反馈通过，章节复制粘贴仍待定位。

- 运行栏：七个常规级别独立开关，搜索可组合筛选；固定工具区。按当前后端最后 N 行口径完整读取，历史／实时去重合并、错误可见、重连补历史。6 项 Node 回归通过；实际 1585 行、桌面／390 px 布局与夹具竞态恢复有证据。

- 关联任务：task-dae8385f、task-1c9fa0c5。后端未改／未重启，不把客户端夹具当真实归档解析或 Git 提交验收；长会话百万行性能未验证。

- 产物：[最新验证](../tests/workbench-iteration-2026-10-07.md#l02-l03-运行日志级别与搜索)、[对象矩阵](../issues/workbench-context-menu-2026-10-07.md)、tests/run-log.test.mjs 与 object-panels 实际组件夹具。





### 2026-10-07 · 目录真实接口与对象菜单扩展



- 状态：P01 仍部分实现，18 项总范围及 10／3／5 分布保持，用户验收 pending；未提交／推送。

- 进展：包目录 service／platform／薄 HTTP 接口及 schema、fixture、测试已补；显式绑定失效不打开其他实例。模组复制和失败反馈、导航分组、完整共享物品菜单、配方、共享文档、任务／日志及任务书节点菜单扩展；任务控制按状态提供，失败不静默。

- 交互：共用菜单增加键盘与焦点恢复，修复窄窗口子菜单越界、菜单内右键冒泡和 Delete 穿透画布。

- 关联任务：`task-dae8385f`；解析实机验证仍属于 `task-5a88dd7f`，不混同菜单接口测试。

- 验证：Go 全量测试／vet、前端构建通过。实际粘贴、物品合成与速览、任务日志、分组及键盘验证；隔离夹具验证非当前包接口、错误／重试清除、文档打开和剪贴板拒绝；实际任务画布夹具验证 Delete 不穿透。系统窗口、共享任务控制及文档写入未实测。

- 环境：原 PID 48244／52484 仍存活，后端未加载本阶段接口。仅改代码及隔离测试，不重启共享服务、不操作真实 Git。

- 相关产物：[P01 新验证](../tests/workbench-iteration-2026-10-07.md#p01-目录与对象菜单扩展)、[覆盖矩阵](../issues/workbench-context-menu-2026-10-07.md)。



### 2026-10-07 · 内部分栏完成与整合包右键起步



- 状态：U01 对应范围已验证，P01 部分实现；完整 18 项范围继续。

- 进展：内部任务列表、魔改文档列表／代码分隔、任务书检查器均支持拖动、键盘和尺寸保存；宿主变化更新边界，窄窗口支持横向浏览或检查器覆盖显示。三个整合包入口共用复制名称操作；搜索浮层 Esc 不再切换视图。

- 关联任务：`task-51abc5de`、`task-dae8385f`。

- 验证：最新 web3 TypeScript／构建通过；真实工作台拖动／保存和 390 px 视口验证，实际 ModeQuest 的隔离夹具验证检查器，不创建共享任务书；实际粘贴确认当前包和非当前包名称。目录打开、其余对象菜单、拒绝剪贴板场景及用户验收尚未完成。

- 相关产物：[边栏证据](../tests/workbench-iteration-2026-10-07.md#u01)、[右键覆盖矩阵](../issues/workbench-context-menu-2026-10-07.md)。



### 2026-10-07 · 工作台目录、标题栏与日志恢复



- 状态：9 项对应范围已验证，3 项部分实现；完整 18 项迭代继续进行。

- 进展：原版物品目录恢复 1,330 条及中文名／ID／可用图标；标题栏在树折叠时常驻；任务日志保留进度和可读滚动空间；构建与版本管理提供独立左侧入口，运行栏可以直接进入，移除无效包过滤与独立任务书图标。

- 关联任务：`task-6c618cf4`、`task-47677ba3`、`task-963fcb59`、`task-60d16fe2`、`task-b1f35ce8`、`task-6c861daa`、`task-a5c072bd`、`task-ad64a846`、`task-95709d56`。

- 验证：Go 全量测试／vet、web3 TypeScript／构建通过；桌面与窄窗口浏览器检查，真实目录任务、失败任务日志、导航入口及尺寸保存均有记录与截图。用户验收待确认。

- 相关产物：[验证记录](../tests/workbench-iteration-2026-10-07.md)、[逐项台账](../issues/workbench-iteration-2026-10-07.md)。



### 2026-10-07 · 解析真实归档与任务重跑修复



- 状态：已实现，真实共享服务验收待进行。

- 进展：优先读取包绑定实例中的模组文件；在途请求去重而终态可重跑；force 在提取层生效；整批失败不再报成功，保留其他成功成员；解析 handler 不重复写成功终态。失败后提供重新解析入口，轮询跟随任务终态及组件生命周期。

- 关联任务：`task-5a88dd7f`、`task-5c103e41`。

- 验证：service／task／HTTP 回归通过；本地归档哈希与路径拒绝通过。文件 symlink 逃逸用例因本机权限跳过，真实 190 模组解析和后端断开／重连尚未验收。

- 相关产物：[解析契约](../api/contract.md#61-内容解析与任务重跑2026-10-07)、[验证记录](../tests/workbench-iteration-2026-10-07.md#m01-a)。



### 2026-10-07 · 边栏尺寸第一批



- 状态：部分实现。

- 进展：主左栏与底栏支持指针拖动、键盘、最小值与尺寸保存；任务日志列表使用统一分隔条。内部宽度持久化、任务书检查器、魔改分栏仍需补齐。

- 关联任务：`task-51abc5de`。

- 验证：浏览器实际拖动、刷新保留、键盘复位通过；内部全部分栏尚未验收。

- 相关产物：[U01 验证范围](../tests/workbench-iteration-2026-10-07.md#u01)。



### 2026-10-03 · 新增：无图标物品「为什么没有」可见 + loader 拒绝类模型出图



- 状态：已实现

- 进展：来源树/目录里缺图标的物品悬停可见原因（`runtime_generated_model` 等，`icon_reason` 随目录条目落库并透传前端）；`item_layers`/`separate_transforms`/`composite` 三类原先被 loader 一票否决的模型现在能出图，composite 的 `#` 变量就地解引用并按 key 字典序合并；渲染器版本 v2 → v3。

- 关联任务：`task-icon-renderer-r0r2-20261003`

- 验证：已运行 `go test ./internal/service -count=1`（含两个新增合成夹具：金色 90 像素 + 铁 352 像素）结果通过；`go vet ./...` 干净。缺口未清零——R4 OBJ(+22)、R5 tint(+15)、R6 化学桶(+18) 未做，见 `issue-item-icon-coverage-gap`。

- 相关产物：`apps/server/internal/service/item_model_resources.go`、`mod_content_icons.go`、`item_icon_render_test.go`、`apps/server/internal/store/migrations/0026_catalog_item_icon_reason.sql`、`docs/active/design/item-icon-renderer-plan-2026-10-03.md`



### 2026-10-03 · 新增：模组搜索按「用户想找什么」排序（别名/复合打分/slug 直取）



- 状态：已实现

- 进展：搜 `ae2`、`aer`、`精致存储` 这类简称或中文名时，正主排第一位。做法 = 别名表展开 + 复合排序（slug 精确 100 > 别名命中 95 > 编辑距离≤1 容错 85 > 分词前缀 80）+ slug 直取，前端加防抖。取代原先「按平台下载量重排埋掉正主」的行为。

- 关联任务：`task-mod-search-alias-20261003`

- 验证：`go test ./internal/service -run "Alias|Search" -count=1` 通过（`TestExpandModSearchAlias`、`TestModSearchScoreOrdering`、`TestP5ModChainSearchAddResolveAndHealth`）；三案例真机首命中为会话内浏览器/API 实测，**未沉淀为可重放脚本**。

- 相关产物：`apps/server/internal/service/modsearch_alias.go`、`modsearch_alias_test.go`、`mods.go`、`apps/web3/src/panels/SourcesPanel.tsx`



### 2026-10-03 · 新增：包内模组自定义分类与来源树分组



- 状态：已实现，自带回归测试红（夹具数据不合法，非功能缺陷）

- 进展：给包内模组打自定义类目（「优化」/「科技」…），来源树按分类分组、空值归「未分类」；写入走 PATCH，两条读取路径（`ListPackMods` 与前端实际使用的 `includeBuiltin=true` → `ListPackMembers`）都带出 `category`。

- 关联任务：`task-pack-mod-category-20261003`、缺陷 `issue-category-testfixture-check`

- 验证：分类 PATCH 回读（JEI → 「优化」）与浏览器分组验收在会话内通过；`go test ./...` 当前**不为全绿** —— `TestPackModCategoryAcrossReads` FAIL（`category_test.go:23` 夹具 `source='modrinth'` + `project_id=NULL` 违反建表 CHECK），2026-10-03 16:22 `-count=1` 确定性复现。

- 相关产物：`apps/server/internal/store/migrations/0027_pack_mod_category.sql`、`store/mod_repo.go`、`store/pack_scoped_repo.go`、`store/category_test.go`、`service/mods.go`、`apps/web3/src/panels/SourcesPanel.tsx`



### 2026-09-19 · 任务书 M1 任务图编辑（诚实子集）



- 状态：已实现并通过 tsc/build + API 边回读验证

- 范围：**M1 任务图编辑：边+坐标+前置同步；非完整 FTB；AND/OR 与游戏内导出后续**

- 进展：

  - UI 以 `draft.edges` 为图权威；保存时把每个节点 `prerequisites` 同步为指向它的 `edges.fromNodeId` 列表

  - 画布使用 payload `x/y`（缺失时按 chapter 内 position 网格初始化并写回 draft）

  - SVG 父→子连线，画布可滚动；点击节点 A 再 Shift+点击节点 B = 创建 edge A→B

  - Inspector 显示 prerequisites 列表，可从画布/下拉添加、移除；可编辑 title/description

  - 选中边可删除；保存前本地 Kahn 环检测并提示（后端 validate/save 契约已有 cycle）

- 非目标（禁止扩 scope）：SNBT/FTB 导出、任务完成模拟/解锁运行时、AND/OR/AND_N UI

- 验证：`npx tsc -b` / `npm run build` 通过；纯函数断言通过；API 创建 A→B 保存后 GET 回来 `edges` 非空且 prerequisites 已同步

- 相关产物：`apps/web/src/features/quest/questGraph.ts`、`apps/web/src/pages/PackPages.tsx`（QuestEditorPage）、`apps/web/src/pages/pack-pages.css`、`scripts/verify-quest-m1.sh`、`docs/backup/project-state/history/quest-m1-verify-*.log`



### 2026-09-07 · 包内物品/方块/配方/标签/多语言目录



- 状态：已实现并在现有数据上验证，待用户验收，未提交。

- 表：新增目录状态、物品、方块、物品-方块、多语言名称、物品/方块标签、标签原始定义、直接边、展开成员、配方、配方引用和 PNG 图标表。

- 初始化：创建整合包或修改 MC 版本后自动提交 `catalog_init`；模组解析成功后自动提交重建。原版资源按版本 SHA-1 校验，中文通过 Mojang asset index 获取。

- 语义：名称不参与等价判断；配方具体物品精确匹配，标签材料才展开候选；同一成员支持反查所有标签。

- 实测：原版 1.21.1 为 1754 物品/1062 方块/1290 配方/331 标签；现有 KingingProject 合并 AE2 后为 2133/1164/1778/424。`c:dusts/ender_pearl` 展开为 `ae2:ender_dust`，中文名和样例图标读取成功。

- 验证：全量 Go test/vet、前端生产构建、迁移/FK/级联/API 鉴权、原版全量覆盖、Mojang 中文资源和 zod fixture 均通过。

- 决策：`docs/active/decisions/ADR-pack-content-catalog.md`；任务 `task-pack-content-catalog-20260907`。



### 2026-09-07 · 方块图标修复 + 原版资源与标签图标



- 状态：已验证，待用户验收，未提交。

- 进展：修正投影方向/可见面/UV；支持模型继承、elements、逐面纹理、半砖/楼梯、透明图层。新增按 MC 版本共享原版资源缓存，界面使用新 resolve 接口避开旧图标快照。

- 实测：MC 1.21.1 + AE2 生成 1766 张图标，其中 AE2 349 张；29 个 AE2 item 模型暂不支持（含辅助模型）。铁锭、红石粉、钻石及高级卡配方标签图标已在真实页面核对。

- 验证：go test ./...、go vet ./...、npm run build 通过，含专项回归；完整旧四层网络矩阵未重跑。

- 限制：自定义 loader/运行时染色/实体图标、跨模组资源叠加仍待补齐；通用标签代表成员仅核实 1.21.1 的铁锭/红石粉/钻石。

- 记录：`history/2026-09-07-item-icons-fix.md`；任务 `task-item-icons-fix-20260907`。



### 2026-09-07 · M6 模组内容解析: lang/recipe/ammo/texture/item_icon + 等距投影渲染器



- 状态:已实现,待用户验收(部分缺陷已记录)

- 进展:

  - **五种内容类型**: lang(语言文件翻译)、recipe(配方)、ammo_definition(物质炮弹药定义,非配方)、texture(原始纹理PNG)、item_icon(物品栏图标)

  - **migrations 0009-0012**: 扩展 mod_content.kind CHECK 约束

  - **等距投影渲染器**(`item_icon_render.go`): rotation[30,225,0],三面亮度分级(top1.0/right0.82/front0.65),仿射纹理映射,输出32×32 PNG

  - **JEI风格配方展示**: 3x3输入网格+箭头+输出物品,支持crafting_shaped/shapeless/transform

  - **ammo_definition分类**: matter_cannon不是配方(weight是权重不是重量,fish是标签不是鱼),68条从recipe迁移

  - **支持模型类型**: generated/handheld(2D layer0)、cube_all(3D等距)

  - **启动台菜单和页面**: 左侧新增启动台菜单,右侧启动台页面

- 关联任务:`task-mod-content-parse-m6`

- 验证: AE2 19.2.17解析——2367条内容,488真正配方,68ammo,190item_icon(145generated+45cube_all),614texture,589item_model,18lang

- 已知缺陷(见 state.json issues):

  - `issue-item-icon-coverage-gap`: 329物品无icon(复杂模型:自定义elements/半砖/楼梯/线缆部件)

  - `issue-content-page-layout`: 内容编辑页面排版问题

  - `issue-service-stability`: 前后端服务经常挂掉

  - `issue-dynamic-recipe-parse`: 动态代码配方无法解析(如AE2线缆伪装合成)

  - `issue-bottombar-mock-data`: 底边栏使用mock数据



### 2026-09-04 · mPackLauncher M5 后端集成(Go 后端调用 Rust 内核)



- 状态:后端完成,前端待设计图确认

- 进展:migration 0007 添加 launcher_install/launcher_launch task kind;service/launcher/runner.go 封装 binary exec + JSON Lines 解析;install/launch handler + 心跳保活;POST /api/launcher/install、/api/launcher/launch 端点。go build+test 全通过。前端集成被用户打断回滚(要求先出设计图再改代码)。

- 关联任务:`task-launcher-m5`

- 验证:go build ./... 通过;go test ./... 全通过;7 files changed, 370 insertions

- 提交:`b78cd27`(M5代码)、`2412a1a`(state)、`a363d8a`(checkpoint)



### 2026-09-04 · mPackLauncher M3+M4(Java下载+OAuth+错误处理+体积优化)



- 状态:已完成验证

- 进展:M3 Java自动下载(Mojang/BMCLAPI runtime清单+2并发+指数退避)、微软OAuth device flow(XBL→XSTS→Minecraft,client_id借Prism公开ID)、keyring凭证存储、离线账号UUID v3。M4 natives解压、19种错误类型+exit_code+suggestion、release 4.77MB。91测试全通过。

- 关联任务:`task-launcher-m3`、`task-launcher-m4`

- 验证:Java 17.0.15下载成功可运行;微软登录验证成功(用户名Suluo0);release binary 4.77MB<10MB目标



### 2026-09-03 · mPackLauncher M0-M2(骨架+下载层+加载器)



- 状态:已完成验证

- 进展:M0 CLI/error/protocol/platform/lock骨架;M1 自研下载层(BMCLAPI镜像+断点续传+SHA1校验+双Semaphore并发)+Vanilla安装+Java检测+启动;M2 四种加载器安装(Fabric/Quilt/Forge/NeoForge)。端到端验证:1.20.1 Vanilla+Fabric安装+离线启动成功。

- 关联任务:`task-launcher-m1`、`task-launcher-m2`

- 验证:74测试全通过;Fabric 1.20.1安装+离线启动成功(PID=13036)



### 2026-09-01 · 四层契约验收体系 + 后端架构改造 B1-B7(B5 暂缓)



- 状态:已完成(B5 用户拍板暂缓)

- 进展:`scripts/verify-contract.bat` 可重放四层验收(静态门禁/curl 矩阵/E2E 22×2/每项专属机械证据);B1 消灭 source any、B3 错误翻译官归一(幂等冲突 422)、B2 httpapi 1395→385 行拆 8 域文件(73 路由 diff 一致)、B6 空值恒发 null、B7 pN 改域名、B4 TaskView 移出 task 包。

- 关联任务:`task-verify-contract-4layer`、`task-b-series-refactor`

- 验证:每项改造后四层全绿才提交;基线 41 项矩阵起步。

- 验收:用户全程看脚本输出验收,逐项提交。

- 相关产物:`scripts/verify-contract.sh`、`scripts/contract/`、`apps/server/internal/httpapi/routes_*.go`、`apps/server/internal/service/task_api.go`



### 2026-09-01 · 交互三项:版本倒序 + 兼容优先 + CF key 配置



- 状态:已完成

- 进展:平台版本统一按日期新→旧;版本下拉兼容当前包的提前、默认选中最新兼容版;设置页 CF key 全链路(保存前真实验证/无效 400/即存即效/任何接口不回传/env 优先);启动探测双平台可达性修掉"未探测"假象。搜索交互用户拍板不动。

- 关联任务:`task-ux-trio-20260901`

- 验证:实测无效 key 400、真 key 保存/清除/恢复全通;矩阵扩到 48 项。

- 相关产物:`apps/server/internal/service/system_config.go`、`apps/web/src/hooks/useModSearch.ts`、`docs/active/api/contract.md`



### 2026-09-01 · 双平台模组身份合并 + 版本镜像钉死



- 状态:已完成

- 进展:同名模组双平台合并一张卡(身份表优先、名称规范化兜底、slug 否决);合并卡打双平台标签、下载量合并;pack_mods 一行+镜像字段(迁移 0005),添加时另一平台版本立即钉死永不追新;查不到照常添加标"仅单平台";内置只读身份知识库随 exe 分发,用户库永不进包(package.ps1 断言);主版本换版镜像重钉。

- 关联任务:`task-dual-source-merge`;关联决策:`decision-dual-source-naming`

- 验证:实测 JEI 合并卡;添加 MR JEI 自动钉 CF fileId(jei-1.21.1-neoforge-19.51.0.417.jar 同版本号);矩阵 50/50。

- 验收:用户批准方案("可以 就这么干")后实现,实测通过。

- 相关产物:`apps/server/internal/service/mods.go`、`mod_identity_baseline.{go,json}`、`apps/server/internal/store/migrations/0005_mod_identity.sql`



### 2026-09-01 · 兼容知识库:自动修复 + 推荐位



- 状态:已完成(knownIssues 等用户整理数据)

- 进展:内置只读兼容知识库(人工核实条目,source 必填);添加模组自动扫描已知冲突,有解法自动加装兼容补丁(可见/可移除/日志注明);修不掉的进冲突列表 `known_issue`;推荐位按包 MC/loader 过滤一键添加;种子 Polymorph/Sinytra 双平台实测核实;`docs/active/compat-knowledge.md` 为维护者整理指南。

- 关联任务:`task-compat-knowledge`;关联决策:`decision-compat-knowledge-autofix`

- 验证:neoforge 包推荐返回 2 条、fabric 包正确滤掉 Sinytra;5 个单测;矩阵 53/53。

- 相关产物:`apps/server/internal/service/compat_knowledge.{go,json}`、`docs/active/compat-knowledge.md`



### 2026-09-01 · 新登记需求:客户端采集上报(仅记录,不实现)



- 状态:已登记(用户明确先不实现)

- 进展:`idea-client-telemetry-upload` —— 分发出去的包在客户端跑出的兼容问题/配对确认,未来应能采集回流服务端,喂给知识库。设计候选方向已记在 idea 里。





### 2026-08-30 · 看板视觉问题收尾



- 状态:已完成

- 进展:用户确认将看板视觉问题标记为完成;第三轮图形丰富度、间距、响应式避让和首屏布局调整纳入完成记录。

- 关联任务:`task-f6b5c7d8`

- 验证:`npm run build` 已通过;桌面与 390×844 移动视口截图复测无横向溢出。

- 验收:用户明确确认标记为已完成。

- 相关产物:`apps/web/src/features/dashboard/OnboardingView.tsx`、`apps/web/src/features/dashboard/dashboard.css`、`apps/web/src/ui/workbench/workbench.css`



### 2026-08-30 · 模组页双平台真实链路(搜索/版本/添加)



- 状态:已验证(未推送)

- 进展:后端装配真实 provider registry(MR 免 key 默认启用,CF 需 CURSEFORGE_API_KEY);`ModSearchAll` 并发扇出双平台,单平台失败只做错误隔离;新增 `GET /api/packs/{id}/mod-versions`;修复 CF 适配器三个 fixture 造假型 bug(搜索参数是 MR 方言缺 gameId/logo 是对象/gameVersions 混排游戏版本与 loader);前端单框模糊名称搜索;清除写死的假包 tech(路由/侧栏/顶栏)。

- 关联任务:`task-690ee8ef`;关联问题:`issue-ac56a422`(已解决)

- 验证:curl 实测 sodium/JEI 双平台返回;CF 与 MR 同版本 sha1 一致交叉验证;go test/vet/gofmt 全绿;前端 tsc/build 通过。证据绑定提交 `76fb818`、`05aefa7`(+`6764228` gofmt、`a827e9b` Codex 尾巴)。

- 相关产物:`apps/server/internal/service/p5_mods.go`、`apps/server/internal/provider/http_adapter.go`、`apps/web/src/pages/PackPages.tsx`、`apps/web/src/main.tsx`



### 2026-08-30 · Prism 便携安装脚本 + 上手四步 + tool_install 任务化



- 状态:已验证(未提交)

- 进展:`scripts/prism-install.{sh,bat}` 便携安装 Prism 11.0.3 到 `.tools/prism`(零系统接触、相对路径、代理探测→GitCode 国内镜像兜底);上手三步变四步,第 4 步只登录(唤起便携 Prism GUI,检测 `accounts.json` 自动打勾);安装本体按用户拍板为一等任务 `tool_install`(脚本输出写任务日志,成败以任务终态+exe 存在为准);迁移 `0003` 扩展 tasks.kind CHECK;修掉租约回收(30s 租约 vs 静默下载,加 10s 心跳)与幂等键阻塞重装。

- 关联任务:`task-d0e1ded6`、`task-1bd4148d`;关联问题:`issue-670c4eeb`(已解决)

- 验证:e2e 三轮真实执行(删→装→验版本;任务日志 11 条闭环;唤起 GUI 便携目录生成);后端 build/vet/test、前端 tsc/build 全绿。

- 相关产物:`scripts/prism-install.bat`、`scripts/prism-install.sh`、`apps/server/internal/store/migrations/0003_task_kind_tool_install.sql`、`apps/web/src/features/dashboard/OnboardingChecklist.tsx`



### 2026-08-30 · 路线重定义:终局 = 启动 Minecraft;否决嵌 Prism 代码



- 状态:设计决策

- 进展:用户定调流水线终局必须启动 Minecraft(决策 `decision-9a0c8004`);调研否决嵌入 Prism 源码(实测 11.6 万行 C++/Qt 耦合/GPL-3.0-only 传染,`decision-f3ee0d92`);自研启动内核进入分段评估(`idea-ddc96879`,Phase 0 spike 待拍板);superpowers v6.3.0 已安装启用(`decision-7859b14d`,安装时曾被安全扫描拦截,227 条全为误报,抽审后直接装)。

- 验证:调研均有实测证据(LOC 统计、许可证原文、mrpack-install MIT/pkg.go.dev)。



### 2026-08-29 · P7 构建与发布回滚(后被 Codex 08f916a 重新交付)



- 状态:已重新交付 / 缺口未复核

- 进展:P7 曾按用户要求回滚(9cab5c4);2026-08-30 午间 Codex 轮以 `08f916a` 重新交付构建/发布/worker 基础。取消语义/重启恢复测试/HTTP 契约测试三项缺口未复核。

- 关联任务:`task-p7-build-publish`

- 验证:后续全量 go test/vet/gofmt 通过(含 task 包);三缺口未单独复验。



### 2026-08-29 · P6 内容编辑与任务书闭环



- 状态:已交付(暂停点)

- 进展:完成内容文档/revision 与任务书图模型的 repository/service/HTTP 闭环;支持 canonical 校验、If-Match 乐观并发、apply/rollback/history、环/孤立/跨包引用校验,以及 activity/outbox/audit 证据。

- 关联任务:`task-p6-content-quest`

- 验证:Luna 独立复验通过;P6 定向测试、HTTP 契约测试、全量 `go test ./...`、`go vet ./...`、`gofmt` 均通过,证据绑定提交 `7d5bf91`。

- 相关产物:`apps/server/internal/service/p6_content.go`、`apps/server/internal/store/p6_repo.go`、`docs/active/issues/ISSUE-P6-CONTENT-QUEST`



### 2026-08-28 · 引入 frontend-design-codex 并启动看板第三轮视觉重构



- 状态:已完成（2026-08-30 用户确认）

- 进展:引入 `frontend-design-codex`,建立 workbench 间距令牌,重整欢迎页 Hero、入口卡片、灵感卡片和工作台流程的布局规则;修复 CSS 预览组件样式误删,预览继续使用 HTML/CSS 绘制。

- 关联任务:`task-f6b5c7d8`

- 验证:`npm run build` 已通过;桌面与 390×844 移动视口截图复测无横向溢出。

- 相关产物:`C:/Users/<user>/.codex/skills/frontend-design-codex/SKILL.md`、`apps/web/src/ui/workbench/workbench.css`、`apps/web/src/features/dashboard/dashboard.css`、`apps/web/src/features/dashboard/OnboardingView.tsx`



### 2026-08-28 · 侧边栏菜单、包工作台页面与后端架构盲审



- 状态:页面已实现(mock)/后端审查完成

- 进展:恢复完整侧边栏菜单,新增包工作台、模组、依赖与冲突、内容编辑、任务书、打包与发布、设置路由页面;补充 `docs/active/architecture/backend-capability-draft.md`。三路 GPT-5.6-sol 盲审已发起,已回收两份完整报告。

- 结论:后端只有 `/api/health` 和 SQLite 初始 schema;耦合性、可维护性、可扩展性、健壮性、鉴权就绪度均不足,综合约 2.7/10。鉴权前必须完成 workspace/principal、migration、repository 授权边界、任务幂等与密钥隔离。

- 验证:`apps/web` `npm run build` 通过;源码紫色规则扫描零命中;Go `test/vet` 通过但无测试文件。

- 相关产物:`apps/web/src/app/AppShell.tsx`、`apps/web/src/pages/PackPages.tsx`、`apps/web/src/pages/pack-pages.css`、`docs/active/architecture/backend-capability-draft.md`



### 2026-08-28 · 欢迎页首屏响应式迭代



- 状态:已实现 / 待用户验收

- 进展:修正主标题中文语义断行;为独立悬浮的上手三步增加中等宽度避让;移动端限制装饰溢出并调整浮层位置与比例。

- 验证:桌面与 390×844 移动视口真实截图通过;移动 `scrollWidth=375`,未出现横向滚动;`npm run build` 通过。

- 相关产物:`apps/web/src/features/dashboard/OnboardingView.tsx`、`apps/web/src/features/dashboard/dashboard.css`



### 2026-08-27 · 看板视觉精修(redesign-skill 第二轮)



- 状态:已实现

- 进展:数据列等宽数字、健康信号两行堆叠(消除折行)、继续卡进度语义修正(模组安装 130/142)、全站动效令牌统一与按压/浮起反馈、空态按钮钉底对齐、环境状态数值层次。

- 关联任务:`task-e5a4b6c7`

- 验证:tsc 零错误、vite build 通过、双态截图回看确认;用户验收未通过("还是丑")

- 相关产物:`apps/web/src/features/dashboard/dashboard.css`、`apps/web/src/app/shell.css`、`.shots/dash-populated.png`、`.shots/dash-empty.png`(`.before.png` 为迭代前对比)



### 2026-08-27 · 看板视觉重做第一轮(对齐设计稿)



- 状态:已实现

- 进展:新增应用外壳(220px 侧边栏+顶栏,路由共享,可收起);紫色主题令牌化;空态 hero+三彩色入口卡+选锁改装流程条+上手三步;有包态 2:1 栅格、继续卡、行式包列表、右侧任务面板;封面按包 id 稳定渐变。

- 关联任务:`task-d4f3a5b6`

- 验证:tsc/build 通过、双态截图风格对齐设计稿框架;用户验收未通过

- 相关产物:`apps/web/src/app/AppShell.tsx`、`apps/web/src/features/dashboard/cover.ts`、`docs/active/design/dashboard-page-prompt.md` 6.1 节



### 2026-08-27 · Go 后端空壳与 SQLite schema



- 状态:已验证

- 进展:`apps/server` 可运行,18871 端口出 `/api/health`;初始 schema 落地 8 张表并写入四条纪律注释(单库/pack_id 分域/jar_index 共享/原始 JSON 不落库)。

- 关联任务:`task-c3d29e4a`

- 验证:go build 通过;curl 直连与 vite 代理均返回 `{"status":"ok","db":true}`

- 相关产物:`apps/server/cmd/server/main.go`、`apps/server/internal/store/`、`data/mpackstation.db`



### 2026-08-26 · 项目骨架与看板页功能



- 状态:已验证(功能)/ 视觉后被否决返工

- 进展:mPackStation monorepo 从零搭起;看板页按 `docs/active/design/dashboard-page-prompt.md` 实现全部功能(mock 驱动)。

- 关联任务:`task-a1f07c2e`、`task-b2e18d3f`

- 验证:tsc/build 通过、双态截图渲染正确;功能未被用户否定

- 相关产物:`apps/web/`、`README.md`、`docs/active/design/dashboard-page-prompt.md`



## 历史下一步 · 2026-10-03（非本轮执行队列）

> 2026-10-03（checkpoint 会话）重排：1-3 已完成；4-5 是新的最高优先安全项（跑任何验证脚本前先做 4）；6-8 本轮新排；原 6-12 顺延为 9-14。

> 2026-09-30 重写：原先列在此处的「先拍板 D1/D5 两条终局断点」「Phase 0 待拍板」「小缺陷批次(版本号 500→409 / quests 错误码 / install 同步必填 / 启动器进契约 / 配方反查端点)」**全部已完成并验证**，不再是待办。



1. ~~**先修一行让 `go test ./...` 归绿**~~ **已完成于 `6c0aa5d`**：`category_test.go:23` 夹具的 `project_id` 改真值 `'proj-jei'`，复跑 `cd apps/server && go test ./... -count=1` = **10 包 ok**（第 11 个包 `cmd/server` 无测试文件），`go vet ./...` 干净。

2. ~~**提交积压**~~ **已完成**：190 个路径（117 新增 + 73 修改，19742 插入 / 940 删除）随 `6c0aa5d` 入库，**已推送 `origin/DEV_2610-WK1`（本分支首推，upstream 已建立）**。

3. ~~**README 同步**~~ **已完成于 `65cf1e5`**：`:22` schema 26 → 27（补 `0027` 说明）、`:58` 与端口段改 5271/18872 并列作废端口；同批补了第 4 条的撞口警告。

4. **修 `chain-test-run.sh` 撞口（最高优先安全项，`issue-chain-test-port-collision`）**：该脚本 `:8` 默认后端端口就是 **18872 = 唯一开发实例端口**（`CHAIN_PORT` 可改），而它的 `pkill`（`:29-30`）只匹配自己的 `mpack-chain-server` 二进制，杀不掉 `dev.sh` 起的 `go run`；`wait_up`（`:20-26`）只看 `/api/health` 是否 200 —— 开发后端会答这个 200，于是 173 个用例（含建包/删包）直接打在 `/tmp/mpack-data` 上。这与 10-03 日常库被洗空同型。**修法**：起服务前用健康响应体校验实例身份（或让 `/api/health` 带数据目录/实例标记），不合就硬失败。**在修好之前跑它必须先 `scripts/dev-stop.sh`**。

5. **重跑两套终局脚本对齐 schema 27**：`chain-test-run.sh` run15（173 例）与 `verify-terminal-chain.sh --launch`（43 断言）的绿灯绑的是 schema 24，之后目录判据/搜索排序/分类三处行为都变了，旧结论对现状只算历史证据。**先做第 4 条再跑**。

6. **链路引擎 P0**：`docs/active/design/craft-chain-engine-plan-2026-10-03.md` §1 规格齐全（`apps/web3/src/chain/` 5 新文件 + 3 处挂载，≈350 行，后端零改动，不需要再拍板），代码零落地。

7. **图标渲染器第二批**（可选）：R4 OBJ 网格(+22)、R5 tint 近似(+15)、R6 化学桶(+18)，工单与收益预估在 `docs/active/design/item-icon-renderer-plan-2026-10-03.md` §3-§4。

8. **决定 `docs/active/tests/evidence/*.log` 要不要入库**（`issue-evidence-logs-untracked`）：`.gitignore:6` 的 `*.log` 让 chain-run15 / terminal-run 的原始日志留在本机，远端 clone 出来的报告引用了拿不到的证据。改名（`.txt`）入库或改成脚本自产可读报告，二选一。

9. **overrides 落盘**（唯一成体系的剩余功能缺口）：任务书/包内容/只有本机 jar 的模组目前不进 `.mrpack` 的 `overrides/`——`.mrpack` 规范要求 `files[]` 带 downloads URL，本地 jar 无 URL。先做设计再动代码。

10. **O5 删包 9.6s**：改入队异步+任务进度 vs 补 FK 覆盖索引，需用户拍板（chain `[29]` 已把耗时写进 note）。

11. **给内核补专属单测**：O16 后半（url-only 库）、O17（macOS runtime 布局）、O18（执行位）、O19（竞速 partial）现在只由终局实跑覆盖，没有 Rust 单测钉住，回归风险最高。

12. **B5 拆 service.API + Prism 移 platform**：B 系唯一暂缓项，随时可开。

13. 兼容知识库 `knownIssues` 等用户整理真实兼容数据后按 `docs/active/compat-knowledge.md` 格式填入。

14. 客户端采集上报（`idea-client-telemetry-upload`）仅登记，用户未拍板前不动。

15. 模板预制开局（`idea-2bc71628`）待讨论。



## 阻塞与已知问题



- ~~**前端残余假数据**:工作台右栏"包健康"(86/142/3 写死)、概览页模组列表 4 条写死(PackPages.tsx `const mods = [`)、设置页"已连接"/缓存演戏~~ **2026-09-30 已核实为过期**：包健康改读 `packHealth`/`listLocks`/`listConflicts`（`PackPages.tsx:180-207`），设置页平台状态与缓存/剩余空间读启动器 `status`（`:688-694`），`const mods = [` 全仓 grep 零命中。无真实数据源的块改为空态或移除。

- **P7 三缺口未复核**:取消语义/重启恢复测试/HTTP 契约测试(08f916a 之后)。

- **视觉验收**:第三轮已由用户确认完成；后续若提出新的视觉问题，另立新任务，不回写本任务历史状态。

- vite 993 kB chunk 警告为既有现象,未处理。

- **curl 矩阵网络项偶发假失败**:CF key/双平台合并等需真实网络的断言在平台超时时会红,重跑即绿;纯本地断言(53 项里绝大多数)是确定性的。

- **O5 删包 9.6s** 与 **overrides 未落盘**（任务书/内容/仅本机 jar 的模组）是当前仅有的两块功能性缺口，见「下一步」。

- ~~**`go test ./...` 当前不为全绿**~~ **已修**（`6c0aa5d`）：`TestPackModCategoryAcrossReads` 夹具自犯 CHECK（2026-10-03 16:22 复现，10 包 ok / 1 包 FAIL）→ `project_id` 给真值后 16:45 复跑 **10 包全绿**、vet 干净。

- **验证证据日志不在仓库里**：`docs/active/tests/evidence/*.log`（chain-run15 173 例、terminal-run 43 断言等）被 `.gitignore:6` 的 `*.log` 排除，测试报告引用的证据别人 `git clone` 拿不到，只能重跑脚本复现。要不要把关键 run 日志改名（如 `.txt`）入库，是个待拍板项（`issue-evidence-logs-untracked`）。

- **共享开发数据丢过一次性真实数据**：`/tmp/mpack-data` 里 readd-test 的任务书/目录/魔改记录已不可恢复（成因未定，无日志）；链路基座可由 `chain-test-run.sh` 再生。口径已入 `AGENTS.md` 铁律，任何会话不得再动该目录除非用户当轮明示。

- ~~**README 口径过期**（schema 26 vs 实际 27；端口 5273/18871 vs 铁律 5271/18872），会误导下一个会话。~~ **已修于 `65cf1e5`**：`:22` → schema 27（补 `0027`），`:58`/`:70-72` → 5271/18872 + 作废端口清单。

- **⚠ `scripts/chain-test-run.sh` 与唯一开发实例撞口（`issue-chain-test-port-collision`，high）**：脚本 `:8` 默认端口就是 **18872**，它的 `pkill` 只匹配自己的 `mpack-chain-server` 二进制（杀不掉 `dev.sh` 的 `go run`），`wait_up` 只看 `/api/health` 返回 200 —— 开发后端会答这个 200。不停开发实例就跑它，173 个用例（含建包/删包）会打在 `/tmp/mpack-data` 上，与 10-03 日常库被洗空同型。**当前处置**：跑前先 `scripts/dev-stop.sh`；根治见「下一步」第 4 条。（机制由代码阅读确认，本轮**未实跑验证**——实跑一次就可能污染唯一开发库。）



## 关键决策



- **流水线终局通向启动 Minecraft**(`decision-9a0c8004`)

- **双平台配对名称优先、添加即钉版、一行镜像字段、身份表双库分离**(`decision-dual-source-naming`,用户 2026-09-01 拍板)

- **兼容知识自动修复=自动但可见;知识起步只人工核实**(`decision-compat-knowledge-autofix`)

- **模组搜索:单框模糊名称、双平台并发、不加锁、错误隔离**(`decision-da2110dc`,用户钦定)

- **否决嵌入 Prism 代码**;CLI 调用不传染 GPL,保留兜底(`decision-f3ee0d92`)

- **引入 superpowers 方法论**(proposed,`decision-7859b14d`)

- 技术栈:前端 React19+TS+Vite7+antd6+zod4,后端 Go+SQLite(`decision-3af1a2b3`)

- SQLite 纪律:单库分域、jar_index 按 sha1 跨包共享、原始 JSON 不落库、pack_mods 唯一权威清单(`decision-4ba2b3c4`)

- 流程:每页 docs 提示词 → mock 先行 → 截图验收 → 接后端;AI 效果图内部文字不可信(`decision-5cb3c4d5`)

- ~~端口:前端 5273 / 后端 18871;旧项目端口一律不碰(`decision-6dc4d5e6`)~~ **2026-10-03 被 `decision-dev-service-singleton` 取代**

- **唯一开发服务（2026-10-03 用户定稿，`decision-dev-service-singleton`）**：后端 `127.0.0.1:18872 -data /tmp/mpack-data` + 前端 `5271`(apps/web3) 是唯一口径；5173/5273/5274/5275/5276/18871/18880 一律作废；`scripts/dev.sh`/`dev-stop.sh` 是唯一起停方式；动共享数据目录须用户当轮明示。权威文本 = 仓库根 `AGENTS.md`「服务与环境铁律」。

- 紫色视觉规范已成文(6.1 节)但标记 needs_review(`decision-7ed5e6f7`)



## 不要重复尝试



- **直连 go.dev / golang.google.cn 下载 Go**:被墙;用阿里云镜像 `mirrors.aliyun.com/golang/`。Go module 代理用 `GOPROXY=https://goproxy.cn,direct` + `GOSUMDB=sum.golang.google.cn`。

- **直连 github.com git clone**:TLS 被断;GitCode(gitcode.com)镜像与官方 release 同路径、等大、高速,为首选;gh-proxy/ghfast/gitclone 实测不可用或限速。

- **api.github.com 走代理**:会被 403;探活用 `https://www.gstatic.com/generate_204`,API 直连优先、代理兜底。

- **git-bash 里 GNU tar 解 zip**:不支持,必须调 `%SYSTEMROOT%\System32\tar.exe`(bsdtar);原生 curl/tar 只认 Windows 路径;`tasklist /FO CSV` 参数会被 MSYS 转换吃掉(用裸 tasklist 或 `MSYS_NO_PATHCONV=1`)。

- **bat 写中文**:UTF-8→GBK 转换丢引号;bat 一律纯 ASCII + CRLF;`()` 块内 `%CD%` 不更新要用 `!CD!`。

- **迁移 SQL 里写 BEGIN/COMMIT**:迁移执行器自带事务,会报 "cannot start a transaction within a transaction"。

- **模组页改回单平台单选**:用户钦定并行设计,绝不允许退化。

- **后端占用 18766** / **杀 5173 上的 PID**:旧项目端口,一律不碰。

- **每包一个 SQLite 库**:已被否决,单库分域。

- **按 `succeeded` 轮询任务终态**:契约 `docs/active/api/contract.md:50` 枚举是 `queued/running/paused/success/failed/cancelled`,任务用 **`success`**;`succeeded` 只属于 catalog status 与 mod_content run 两套独立词汇。e2e 脚本曾因此空转 200s。

- **以为 `/mod-search` 条目带 versionId**:字段只有 `provider/id/slug/name/downloads`,**不含版本**;添加模组必须先查 `/mod-versions` 再按 mcVersion+loader 过滤,否则必 404 `provider_not_found`。

- ~~**按契约省略 `files` 调 `POST /packs/{id}/build`**:契约 `:910` 写「files 可选」,但 `build.go:405` 要求非空,省略必 400(基线 D1)~~ **2026-09-30 已反转为正确用法**：省略 `files[]` 才是主路径，服务端按包内权威清单自行装配真 `.mrpack`；调用方自带 `files[]` 反而绕过构建闸门（O20 只装在装配路径上）。

- **由"仓库里没有 `target/`"推出"本机编译不了 Rust"**：`target/` 被 gitignore、且 SMB 上不放构建产物，都不代表没有工具链。任何"本机做不到"的结论前先跑 `which cargo` / `rustup which cargo`（本轮 O11 教训，已写进记忆口径）。

- **在仓库根跑 `go test ./...` / `go vet ./...`**：Go module 在 `apps/server`，根目录跑必报 `pattern ./...: directory prefix . does not contain main module`（2026-10-03 实测踩到）。固定 `cd apps/server && go test ./...`。

- **不经用户同意对 `/tmp/mpack-data` 重启/迁移/重建，或在双会话并行时把共享环境当私有环境**：2026-10-03 日常库就这么洗空了（真实数据丢失、成因未定）。另注意 `chain-test-run.sh` 每次运行**按设计**重置 `/tmp/mpack-chain`，那是正常行为，别当事故排查。

- **不停开发实例直接跑 `scripts/chain-test-run.sh`**：它默认端口 = 唯一开发后端的 18872，自己的后端 bind 不上而健康探活被开发后端答 200，于是 173 个用例（含建包/删包）打在 `/tmp/mpack-data` 上。先 `scripts/dev-stop.sh`，或 `CHAIN_PORT=` 换口（根治见「下一步」4）。



## 首先读取



- `AGENTS.md`（仓库根）—— **服务与环境铁律优先级最高**：只用 18872/5271 与 `/tmp/mpack-data`，禁历史端口、禁新开实例、动数据目录须当轮请示

- `docs/backup/project-state/history/2026-10-03-session-summary.md` —— 本轮（Z Code 会话）详录：进度、验证快照、遗留缺陷、下一步

- `docs/active/tests/incident-2026-10-03-shared-env-wipe.md` —— 共享库清空事故的事实、恢复尝试与判定

- `docs/active/design/craft-chain-engine-plan-2026-10-03.md` + `docs/active/design/item-icon-renderer-plan-2026-10-03.md` —— 两份未消化完的工单（链路引擎 P0 零代码；图标 R4/R5/R6 未做）

- `docs/active/tests/defects-2026-09-30.md` —— **缺陷台账与验证边界**（D*/L*/O* 逐条带可复现出处；§4 说清两套验证各证明了什么）

- `docs/active/tests/chain-test-2026-09-30.md` —— 前端→后端调用链路 173 例（run15 PASS 172/FAIL 0/SKIP 1）与逐轮红绿叙事

- `docs/active/tests/evidence/terminal-run-2026-09-30.log` —— 真内核终局链路 43 条断言全绿，最后一条是游戏真起窗

- `docs/active/tests/e2e-baseline-2026-09-29.md` —— 上一轮能力基线（终局两处断点已被 09-30 闭合，其「本机从未编译」一句已就地更正）

- `docs/active/project-state/state.json` —— 机器可读状态(任务/问题/想法/决策全量；09-30 已补 O14-O25 与终局任务)

- `docs/active/api/contract.md` —— API 契约（启动器域已补齐；冲突 kind 枚举含 `provider_unavailable`）

- `docs/active/compat-knowledge.md` —— 兼容知识库整理指南(knownIssues 待用户数据)

- `scripts/contract/README.md` —— 四层验收体系用法



## 验证状态



- 2026-10-03（checkpoint 会话复跑，绑定已提交状态 HEAD `65cf1e5`）：`cd apps/server && go test ./... -count=1` = **10 包 ok / 0 FAIL**（红夹具已修）、`go vet ./...` 干净；`git ls-remote` 实测 `origin/DEV_2610-WK1` = `65cf1e5`（分支首推成功，upstream 已建立）；`lsof` 实测唯一服务在跑（18872 后端 + 5271 前端）。**未重跑**：`chain-test-run.sh`、`verify-terminal-chain.sh`、`npm run build`（web3 构建在提交前跑过，绑定指纹 `sha256:a795433e…b7ef53`）。

- 2026-10-03（本轮 checkpoint 实测，绑定工作区指纹 `sha256:a795433e…b7ef53`、HEAD `fe7c4ea`）：`cd apps/server && go test ./... -count=1` = **10 包 ok / 1 包 FAIL**（`TestPackModCategoryAcrossReads` 夹具自犯 CHECK）；`go vet ./...` 干净；`npm --prefix apps/web3 run build` 通过（883 kB chunk 警告为既有现象）；`ps` 实测唯一服务在跑（18872 + vite 5271）。会话内另有无日志留存的实测：catalog 重建 1754→1330/无名 0/evidence 全 lang、模组搜索三案例首命中、分类 PATCH 回读与浏览器分组验收。

- 2026-09-30（上一轮）：`go test ./... -count=1` 12 包全绿；`scripts/chain-test-run.sh` run15 173 例 PASS 172/FAIL 0/SKIP 1；`scripts/verify-terminal-chain.sh --launch` 真内核 43 断言全绿并拉起 Minecraft 1.21.1/Fabric 0.16.14；schema 24（**现已被 0025-0027 推进到 27，chain/terminal 两套脚本自那以后未重跑**）

- 已运行并通过(2026-09-01,HEAD 3df1ce4):`scripts/verify-contract.sh` 四层全绿——go build/vet/test 9 包 + gofmt 基线制;curl 矩阵 53/53;E2E 22/22×2(直连 18899 + vite 代理 5274);前端 tsc 零错误

- 实测:JEI 双平台合并卡;添加自动钉镜像版本(CF fileId 8769490 = 同版本号 jei-1.21.1-neoforge-19.51.0.417.jar);推荐接口按 loader 正确过滤;CF key 无效 400/真 key 保存清除恢复

- 注意:含真实网络的断言在平台抖动时偶发假失败,重跑即绿

- 用户验收:本阶段五项功能均经用户拍板/批准后实现,实测证据逐条展示



### 2026-10-08 09:20:08 · 目录分批构建与阶段定位



- 保持原18项，13verified/4partial/1planned，用户验收pending。已补分批构建/原子发布、一次读取输入、同名item/block标签诊断与证据标识、阶段进度与事务内语句重用；完整Go test/vet及web3构建通过。最新实际目录任务成功，无恢复重跑；兼容目录事务占连接、23绑定缺文件、Cobblemon大包及Kotlin库声明支持仍待处理，M01-A/S01保持partial。

- 旧任务t-1791394470484617100-1最终恢复预算耗尽；t-1791419714751852700-1最终为同名标签诊断唯一约束冲突，均已确认终态，不再当作仍在运行。

- 新任务t-1791421583085631200-1，状态success。实际输入快照约1.3秒、图标约9.6秒；之前兼容发布约26秒，不能把分批方案单测通过等同于整个工作台无阻塞。最新时长见[阶段日志](../tests/evidence/workbench-2026-10-08/catalog-final-stages.txt)。

- 固定服务18872/5271均回环；通过指定脚本停启，未清空数据、未迁移、未启动Minecraft或压力测试。系统死机原因仍未建立。

- 下一步：兼容目录发布对单连接的占用；解析缺文件/大包/库声明；S01/P01/V01/M04剩余验收。未提交或推送。



### 2026-10-08 09:21:08 · 完成现场结果与列表恢复补充



最新目录任务09:06:25开始、09:08:56成功，150.7秒、recover_count=0；发布32,502物品、25,215方块、5,503标签和33,787配方。阶段耗时输入1347ms、整理2749ms、图标10043ms、兼容发布26693ms、规范化分批发布109824ms。分批发布期间实际任务读取192ms；兼容发布期间3秒读取超时，因此兼容阶段仍待优化。事务内语句重用未显示兼容阶段的明显改善。



SourcesPanel补SERVICE_RECONNECTED重新读取及失败重试按钮；在HMR重新读取后真实模组列表恢复，旧HTTP500消失，包/物品表格/成功日志保留。此证据不代替下一轮断开重连全路径验证。最新web3构建通过，原有大包体提示保留。



现场截图：[恢复后工作台](../tests/evidence/workbench-2026-10-08/catalog-publish-success-final.png)。最终任务/当前ready generation及计数已存catalog-final-observation.json；保持13verified/4partial/1planned，尚未完成整个目标。



### 2026-10-08 09:43:47 · 兼容目录分批准备的现场复验



- 兼容目录13张投影分批准备并原子切换，650条及取消/来源变化/重复/缺引用/跨包/清理/外键回归通过；真实任务t-1791423127171093400-1成功且recover_count=0，数量保持32,502物品/33,787配方。70次读取中最终切换仍有2次5秒超时，未解决长写事务期间的可读性。完整Go test/vet及web3构建通过，S01/M01-A继续partial。

- TEMP表只在当前唯一数据库连接中分批准备；最终切换仍在事务中执行正式FK/UNIQUE/CHECK，没有schema迁移、放宽约束或修改用户内容。准备期间旧目录可读；失败/取消保留完整旧投影。

- 实际阶段compatibility_publish为29,973ms（包含准备与切换），总任务150.3秒；任务终态success，未恢复重跑。70次两秒间隔读取有2次5秒超时，80%阶段成功采样最大3491ms，90%阶段早期采样最大382ms。不能据此宣称页面全程无等待。

- 固定验证：[Go全测](../tests/evidence/workbench-2026-10-08/go-test-compatibility-stage.txt)、[vet](../tests/evidence/workbench-2026-10-08/go-vet-compatibility-stage.txt)、[web3构建](../tests/evidence/workbench-2026-10-08/frontend-build-compatibility-stage.txt)。现场：[任务与读取结果](../tests/evidence/workbench-2026-10-08/compatibility-stage-observation.json)、[阶段计时](../tests/evidence/workbench-2026-10-08/compatibility-stage-phases.txt)。

- 仍为13verified/4partial/1planned，用户验收pending；保留完整18项和先后顺序。未提交推送，标准服务运行。

- 下一步：先保持当前18872/5271服务与共享数据，确认无活动任务。检查SQLite WAL下读取与写入的连接安排：现有单连接使最终批量切换仍阻塞API读取，不以本轮任务成功结案；再继续M01-A的23缺文件、Cobblemon大包及Kotlin运行库声明，按原台账收口P01/V01/M04。



### 2026-10-08 10:28:09 · WAL读取隔离的现场复验



- WAL只读连接与唯一写入连接分离；真实任务t-1791425043963701800-1成功，recover_count=0，总耗时140.1秒，目录数量保持32,502物品/25,215方块/5,503标签/33,787配方。68次任务读取全部成功、最大15ms，另42次就绪/目录状态/模组列表读取无超时。完整Go test/vet及web3构建通过；目录切换期间的读取阻塞分项已验证，S01自动刷新原因和M01-A剩余解析缺口仍未结案。

- 只读池最多2连接，mode=ro/query_only；写入仍只有1连接。事务内部保持同一连接以读到自己的修改；跨表目录读取使用一致快照。真实WAL与HTTP回归验证写事务未提交时能读完整旧数据，提交后读新数据，拒绝只读写入且不创建缺失数据库。

- compatibility_publish仍耗时23,000ms（含准备与切换），本轮没有用降低写入约束换取读取成功，也不宣称CPU/写盘已优化。任务续租与状态写入仍走写池，recover_count现场为0。

- 固定验证：[Go全测](../tests/evidence/workbench-2026-10-08/go-test-wal-readers.txt)、[vet](../tests/evidence/workbench-2026-10-08/go-vet-wal-readers.txt)、[web3构建](../tests/evidence/workbench-2026-10-08/frontend-build-wal-readers.txt)。现场：[任务和全部采样](../tests/evidence/workbench-2026-10-08/wal-readers-observation.json)、[阶段计时](../tests/evidence/workbench-2026-10-08/wal-readers-phases.txt)、[成功任务与物品表格](../tests/evidence/workbench-2026-10-08/wal-readers-success.png)。截图已检查，名称/ID/图标可见，成功任务100%。

- 原18项仍为13verified/4partial/1planned，用户验收pending；未提交、未推送、未重置数据。没有新死机证据，不能据此推断此前死机根因。

- 下一步：保持18872/5271标准服务与共享数据；无需重复目录重建。继续M01-A：检查Cobblemon大归档的有界读取支持、Kotlin运行库真实声明，以及23个缺失文件的精确缓存/来源；随后按原台账收口P01/V01/M04。



### 2026-10-08 11:23:05 · 大包／库包解析与失败后的目录可用性



- Cobblemon大包与Kotlin库包已实际解析成功：10,666/2条、错误0；增量批次新解析2/跳过165/失败23。目录成功更新为33,241物品/25,706方块/5,784标签/34,647配方。页面任务终态更新来源与目录数据，补齐旧计数和误报空内容的关联缺陷。migration0033排除未曾成功的失败诊断失效；最新代码再次增量解析0/跳过167/失败23，目录版本不变、stale=false、HTTP200；相关任务recover_count=0。剩余22缺模组文件+1资源包误登记，M01-A仍partial。

- 实际整包批次：t-1791427419605215200-1；新代码Kotlin声明复验及恢复目录见[最终目录任务](../tests/evidence/workbench-2026-10-08/failed-run-final-catalog.json)，再次失败增量批次：t-1791429671686132200-22。[完整现场结果](../tests/evidence/workbench-2026-10-08/failed-run-final-observation.json)。

- 大包统一200 MiB，复用随机读取字节、单次分配本地读取；保留条目/单条/总量限制，合计超限明确失败不保存截断结果。声明型库包仅支持一层显式清单和唯一真实游戏声明；保留哈希/选中身份与完整证据路径，不猜文件名，拒绝歧义与需要独立来源的内嵌游戏内容。

- 前端原本只重载单模组本地跟踪的任务，整包或其他入口完成后仍显示旧来源计数和旧目录。现在消费共享任务轮询终态，包含部分失败、取消及两次轮询之间结束的任务；历史任务只作为基线，其他包与无关任务不触发刷新。5项回归通过；实际页面Cobblemon配方860、进度777、战利品482、结构48可见。[页面证据](../tests/evidence/workbench-2026-10-08/failed-run-final-page.png)。

- migration0033只修改目录失效触发条件，不改变数据/约束；未成功的失败与运行中诊断保持现有目录，成功证据变动/撤回/删除及真实内容行变化仍触发失效。真实失败批次曾使目录409，修复后同类批次保持版本与HTTP200，未以改版本号伪装一致。

- 23条剩余失败中，22条缺mods文件且没有平台身份/登记下载地址/本机已知同包文件；Better GUI哈希一致文件在resourcepacks，pack.mcmeta且无模组声明，属于误归类。[缺文件定位](../tests/evidence/workbench-2026-10-08/missing-archive-locations.json)、[资源包证据](../tests/evidence/workbench-2026-10-08/resourcepack-misclassification.json)。未复制到mods、删除成员或替换其他版本。

- 固定门禁：[Go全测](../tests/evidence/workbench-2026-10-08/go-test-failed-run-revision.txt)、[vet](../tests/evidence/workbench-2026-10-08/go-vet-failed-run-revision.txt)、[web3构建](../tests/evidence/workbench-2026-10-08/frontend-build-failed-run-revision.txt)，[任务刷新5项](../tests/evidence/workbench-2026-10-08/content-task-refresh-tests.txt)通过。现有构建体积提示保留。

- 目录切换读取隔离已现场验证（68+42采样无超时）；本轮补齐相关任务终态的数据刷新，当前页不导航，实际Cobblemon内容分类与新目录计数可见。排除失败诊断导致目录过期的关联缺陷并复验HTTP200。原反复整页刷新的原因及长时间交互仍待确认，S01保持partial。

- 原18项保持13verified/4partial/1planned，验收pending；标准服务运行，schema33；未清空、提交或推送。下一步：保持标准18872/5271服务及共享数据；不要重复重建已验证目录。优先实现按实测SHA-1反查精确来源/校验恢复22缺文件，核查资源包误登记的导入与现有成员修正入口；然后按原报告收口P01原生动作、V01真实Git工作流和M04简介。自动整页刷新原因继续保留。



### 2026-10-08 13:42:49 · 缺失模组精确恢复



- 22个缺失JAR已按原SHA-1恢复并实际解析成功，原167项成功结果跳过；逐个实测哈希与原记录一致，精确平台项目/版本钉选和地址已保存。批次新解析22/跳过167/失败1，唯一失败是资源包误登记，未写入mods。新目录38,235物品/29,613方块/6,823标签/43,216配方，source=built=341706、stale=false；实际任务recover_count=0。M01-A保持partial，下一步修复资源包导入分类及现有误登记。

- 读取顺序补齐SHA-1精确反查，不凭名称、primary文件或新版替代；下载后校验实测哈希、平台哈希与大小，解析确认归档声明。只填没有平台身份的local成员；已有钉版保留，下载期间选择改变拒绝，分类和描述保留。

- 文件由blobstore打开目录句柄、同步临时文件并原子创建缺失目标，不覆盖已有文件；读取/Git预览仍只读。针对性测试覆盖竞争、不覆盖、取消、坏哈希、错误声明、版本冲突和恢复后离线重读；全量[Go测试](../tests/evidence/workbench-2026-10-08/go-test-archive-recovery.txt)、[vet](../tests/evidence/workbench-2026-10-08/go-vet-archive-recovery.txt)、[前端构建](../tests/evidence/workbench-2026-10-08/frontend-build-archive-recovery.txt)通过。现有前端体积提示保留。

- 实际增量任务`t-1791431619742317500-1`，11:53:41至11:55:12；目录任务`t-1791431712396797800-29`于11:58:08成功。原始API时间保留偏移。[现场结果](../tests/evidence/workbench-2026-10-08/archive-recovery-observation.json)、[22文件/精确钉版实证](../tests/evidence/workbench-2026-10-08/archive-recovery-file-proof.json)、[任务日志](../tests/evidence/workbench-2026-10-08/archive-recovery-task-log.json)、[页面](../tests/evidence/workbench-2026-10-08/archive-recovery-page.png)。服务按标准脚本串行检查后启动，当前运行；schema33，无清空、提交或推送。

- 资源包失败码为mod_identity_mismatch；验证未把资源包恢复成模组。已定位导入流程把mft.Files全部登记为pack_mods，尚未修改该导入/构建链路或现有成员，不能靠删除文件或忽略失败宣称完成。

- 原18项仍13verified/4partial/1planned，用户验收pending；原自动整页刷新原因及死机根因仍未确认。下一步：保持18872/5271标准服务与共享数据；22缺文件已恢复验证，不重复强制整包解析。优先修复资源包误登记：按清单路径区分文件，保留资源包来源/本机文件并覆盖构建，再通过受验证的业务入口修正现有成员；之后收口P01原生动作、V01实际Git工作流、M04简介与S01长期交互/原刷新原因。
