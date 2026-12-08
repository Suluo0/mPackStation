# 主Agent独立审查：架构、系统bug与健壮性

日期：2026-10-13。状态：本轮审查完成，后续修复不启动。审查人：主Agent本人。

用户最新要求是亲自审查文件资源、Rust启动器及Go后端，交付后结束本轮。Luna代理全部停止。审查阶段只记录文档与证据，没有修改生产源码、测试、配置或依赖，没有提交、推送、重启、迁移、实包重建或启动游戏；此前实施阶段的改动保留。附带文档的历史实施指令不构成本轮修复授权。

结论：项目有可保留的底座，但整体仍未形成一致的“输入身份 → 领域解释 → 原子提交 → 对外能力 → 生命周期恢复”链路。主要债务跨模块，单独改小函数或换语言无法解决。关键生产链路与主要故障类别的本轮源码审查已经完成；这不等于实现验收、逐行穷尽所有文件或保证不存在未知bug。

[当前台账](../issues/architecture-defects-2026-10-13.md)保留52个稳定登记ID：文件资源19、启动器13、后端20，包含已有改善的历史条目。**52不是52个已复现且仍在发生的bug**；每条区分当前实现、残余缺口、触发条件和验收要求。

## 一、主要架构判断

### 资源权威：发布统一了，领域解释尚未统一

当前生产目录走generation发布，旧item/tag/icon及全量读从generation适配；最终事务核对输入和执行权。原F-04“双发布”、F-19“目录最终事务没有lease guard”已不适用于冻结源码，应保留这些改进。

剩余根问题：service按原始组件选择普通资源，lang/tag仍交旧builder处理；store再按公开key选定义并投影配方、名称、拼音和排序。原始组件与公开资源身份没有贯通，项目worldgen与模组worldgen adapter不一致。可信顺序未知时，普通资源能保留unknown，但lang/tag的覆盖、replace/remove和未知条件没有相同闭环。摘要、正文、关系与图标尚不能共同证明来自同一套解释。（F-10/F-11/B-09）

应由一个版本化的纯resolver/projector产生领域结果，publisher验证输入及执行权后持久化，reader读取该结果；不能用解析时间、UUID或数组顺序代替游戏加载顺序。

### 数据布局：全代复制、混装大对象和生命周期缺口

解析payload、Base64 PNG、builder映射、渲染结果、持久投影和旧新generation并存；不变来源按代复制名称、拼音、关系和排序。局部SQL批次/图标缓存上限不是全局内存、磁盘或FD预算。旧cursor、构建读者、正文/blob与历史代没有完整持有和GC协议。（F-01/F-02/F-03/F-05/F-07/F-08/B-08）

先分离不可变来源贡献与包内选择、摘要与大对象，确定读者和构建持有期，再决定索引布局、冷启动恢复与回收。保留完整性检查；不能在权威/派生恢复模型未定义时直接删除它。

### 操作身份：队列fencing没有覆盖全部副作用

队列owner/epoch/expiry保护任务行，catalog/project parse也在业务事务核对；import/build/publish和安装副作用没有同等边界。导入重试重新创建pack，预览消费与入队分三次提交；安装只有实例锁，没有持久计划和完成证明；构建先改文件再登记；外部发布存在结果不确定窗口。（B-14/B-16/B-18/B-20/R-08）

需统一操作ID、固定输入、阶段和恢复规则。旧worker不能提交当前状态，重试不能创建另一个业务对象，未知远端结果不能当普通失败重发；不必把网络和所有文件I/O塞进长SQL事务。

### 分层与所有者：目录结构改善，实际职责仍分叉

application/composition接管HTTP装配和handler注册，注册错误阻止启动，方向正确。但TaskAPI→HTTPAdapter另建Queue，HTTP取消/暂停与worker的running映射不共享；service.API仍包揽领域规则、文件操作和后台补拉；task直接执行SQL；store仍承担领域解释。（B-01/B-03/B-09/B-10/B-12/B-18）

按catalog、projectfiles、import、build/publish、launcher/session真实用例拆分，保留兼容facade，明确长期资源与任务执行的唯一owner。机械分文件和空接口体系不能替代职责收敛。

### 能力与配置：声明没有完全落实到调用链

启动链当前只支持offline，拒绝其他账号模式是正确边界。status/logout只是成功提示；keyring没启用系统后端，默认mock不能跨Entry持久化。install --java和launch --game-args未实际消费；Java/metadata/四loader验收不一致。version JSON存在或PID出现不证明已安装可用。（R-02/R-07/R-09/R-10/R-12/R-13）

配置仍有旧默认端口、CLI覆盖后不再验证、MPACK_DATA覆盖显式-data、预算/deadline字段未消费。dev脚本实际仍用18872/5271，不能据源码默认值推断共享服务已暴露LAN。（B-11）

### 信任边界：类型和字段名不能替代真实校验

Provider URL/DNS/Dial/redirect政策及import流式暂存、独立摘要已落地。其他路径仍有整对象读取、可变路径重复打开、metadata路径直接join、ZIP覆盖与总量缺预算；Provider secret将原文写入ciphertext列。需要固定字节、授权根、可信摘要与真实凭据adapter。（B-02/B-08/B-13/B-16/R-04/R-06/R-10/R-13）

## 二、当前模块数据流

```mermaid
flowchart TD
  Entry[cmd：配置、锁、启动退出] --> App[application/composition]
  App --> HTTP[HTTP：解码与响应]
  App --> Worker[任务执行器]
  HTTP --> Usecase[service / Import / P7 / TaskAPI]
  Usecase --> Queue[worker Queue]
  Usecase --> OtherQueue[TaskAPI另建Queue]
  Worker --> Queue
  Queue --> Usecase
  Usecase --> File[resourcefs / blobstore / 直接文件访问]
  Usecase --> Rust[Rust CLI：安装、Java、认证、游戏]
  Usecase --> Provider[Provider网络适配]
  Usecase --> Store[store：事务、读模型及部分投影]
  Usecase --> Resolver[纯resolver：部分普通资源]
  Store --> Generation[generation：原子current指针]
  Generation --> Read[View / 兼容reader / Web API]
```

图中同时存在的Queue、文件入口和领域投影入口是当前源码事实，不是建议保留的最终结构。

## 三、主Agent亲自审查覆盖

[输入盘点](../tests/evidence/architecture-review-2026-10-13/integration/root-audit-source-manifest.json)包含344份资料及SHA256；[最终核对](../tests/evidence/architecture-review-2026-10-13/integration/root-audit-final-verification.json)逐份复算，344份与审查开始一致。盘点不代表每份逐行全读，以下按实际读过的入口、状态机和关键提交分支记录。

| 模块/链路 | 亲自核实的入口与状态 | 结论对应 |
|---|---|---|
| Root/目录/归档 | resourcefs path/files/directory/archive：根授权、文件类型、摘要、分页、ZIP限额 | 根能力可保留；重复摘要、全扫描、外部变化、总预算不足。F-01/F-03/F-13/F-14 |
| 文件写/移动/删除/恢复 | mutation/project/rename/delete的Prepare→Apply→Complete→Finish；project_files/project_file_service/project_recovery；SQL Journal Prepare/Complete | 持久意图、拒绝外部冲突、忙路径门禁可保留；目录无intent、清理与历史持有不足。F-07/F-17/B-02 |
| 解析与变化传播 | project_index_task/project_resource_parser/dispatcher、固定revision、环境和接受事务 | parse有lease guard；未自动完成包视图发布，外部核对和环境重派缺失。F-12/F-13/F-16 |
| 来源/条件/解释 | catalog_input_set/contributions、catalogresolver overlay/projector/environment、mod_content提取、store input/winner | 预期parser/environment已接入；普通unknown保留；lang/tag、可信顺序和kind身份未统一。F-10/F-11/F-16 |
| generation发布/查询 | item_catalog rebuild/兼容读、publisher首末事务与批次；catalog query/definition/cursor校验 | 单代原子发布和固定代读取可保留；二次选择、全代复制和检索成本未解决。F-04/F-05/F-06/F-19/B-09 |
| 图标/正文/blob | mod_content_extract/icon_resources/catalog_icon_bytes、renderer局部缓存、blob先落盘 | 大对象混装、多副本、全局预算及GC未闭合。F-02/F-03/F-07 |
| Git/构建固定输入 | vcs_files collect/materialize、vcs_restore预览和事务重核、vcs_conflicts及asset摘要、build/build_mrpack rename→登记 | 冲突保护保留；多次读未统一快照、basename fallback、文件与SQL提交恢复不足。F-15/F-18/B-02 |
| Rust CLI/协议 | cli/main/error/protocol、参数传递、账号及错误分支 | 参数/错误通道断链，device-code action-required已有改善。R-02/R-07/R-09/R-12 |
| Rust安装/修复 | install、四loader、InstallContext、version metadata、补全校验 | 全安装实例锁有改善；缺持久计划/提交/恢复和实际能力矩阵。R-07/R-08 |
| 下载/镜像/磁盘owner | concurrent/cache/item/mirror/owned_io：race、Range、摘要、目标锁、stage、Drop | 校验后发布和完成顺序竞速有改善；partial别名、缺摘要和整体预算不足。R-03/R-04/R-05/R-10 |
| mrpack/Java/platform | manifest→plan→loader→override→files；java registry/detect/install及platform | ZIP、metadata路径与预算不足；选择/探测/installer deadline不足。R-05/R-06/R-09/R-10 |
| 认证/凭据 | auth store/microsoft/offline，本机锁定keyring3.6.3 cfg/mock源代码 | 默认EntryOnly mock；OAuth未接launch，status/logout没有真实操作。R-02/R-13 |
| Go进程/session/SSE | launcher generic/managed、Windows Job/Unix group、launcher_task入队/回调、Hub/API/recovery/SSE | Job/lost/reap保留；PackID漏填、owner分叉、日志预算与恢复缺口。R-05/R-08/R-11/R-12/B-06/B-18 |
| 配置/启动/退出 | cmd/server/main、config、instlock、composition、recovery、worker/shutdown | 锁在恢复前；effective config与全部后台join不足。B-01/B-11/B-12 |
| HTTP安全/错误/生产调用 | Host/Origin/recover/body限额及task/project/catalog/import/build/publish/session关键routes | 局部预算保留；LAN约束、尾随JSON、重活在请求执行等缺口。B-05/B-11/B-12 |
| store/迁移/读模型 | Open/migrate/完整检查/read_pool/WithTx、主要领域事务及约束 | 单writer/WAL/有界reader/checksum可保留；全库启动成本和职责不足。F-08/B-09/B-10 |
| task状态机 | submit、Lease/Begin/Heartbeat、Pause/Resume/Retry/Recover、RunOnce/finish、HTTPAdapter | lease底座保留；deadline、幂等scope、终态/取消owner不足。B-12/B-14/B-17/B-18 |
| Provider/import | URL/DNS/Dial/redirect/proxy、HTTP/direct streaming、inspect/confirm/task/流式落盘 | 网络拒绝与暂存保留；配额/cache、明文secret、mutable preview与重试身份不足。B-07/B-08/B-13/B-16 |
| mods/content/quest | 删除与generation失效、ResolvePack读及CreateLock、content canonical/validate/apply/rollback、quest图与revision事务 | 草稿历史/If-Match/图循环检查保留；领域验证、读取提交快照与交付证明不足。F-15/B-03/B-19 |
| build/publish/outbox | 输入指纹/临时ZIP/交付check，publish幂等/一次外呼/finish/poll/retry，outbox消费及handler检索 | 副作用恢复、check绑定、unknown outcome及outbox/GC闭环缺失。B-14/B-15/B-19/B-20 |
| Web及门禁 | catalog generation/cursor/body/detail/compact schema/解码、task/launcher/session接口、边界脚本和测试日志 | 只审接口与消费者边界，不作全UI逐页审查；有契约测试不等于端到端能力验收。F-04/B-05/R-07 |

## 四、系统bug与关键触发路径

“源码确认”确认分支/身份事实，不把未做故障注入的后果说成真实环境复现。完整位置、残余问题和验收要求见台账。

1. R-13：keyring未选系统features，默认mock为EntryOnly；save销毁Entry，load新建Entry，不能持久取回。未读写用户凭据。
2. B-18/R-12：launcher handler先ex.Succeed，RunOnce在nil返回后再q.Succeed；第一次清lease，第二次ErrLeaseLost，DB成功而worker报错。
3. B-01/B-18：TaskAPI另建Queue，HTTP Pause/Cancel不能立即取消worker.running，只能等后续heartbeat发现失权。
4. B-18：同一Queue暂停后立即恢复，旧handler迟到的context.Canceled可走无epoch的q.Cancel(id)，取消已恢复任务。源码存在合法竞争调度，未做并发注入；HTTP不同Queue还需区分其延迟路径。
5. B-17：同idempotency key/payload，未核kind/PackID可返回别的业务任务；SubmitActive另有作用域检查。
6. R-11/B-14：launcher SubmitRequest漏PackID，payload虽有pack，DeletePack按tasks.pack_id检查活动任务时不可见。
7. B-06/R-11：Subscribe创建live映射，IsLive据此判有owner，重启后SSE订阅可阻止lost判定；旧starting且PID/日志均0一直跳过。
8. R-11：LaunchManaged先startProcessTree再检查ctx；取消分支还允许50ms内started胜出。启动前有清理不等于已取消输入保证不创建游戏。
9. R-04：a.jar/a.json分别持目标锁，却都用a.partial；多源同URL也会共享stem。带摘要时通常拒绝/重下，不声称已静默成功；实际竞争待复现。
10. R-07/R-09/R-12：install --java和launch --game-args未消费；main若干分支直接?绕过统一Protocol.failure/错误码。
11. B-16：localPath预览hash仅path+size，确认不核真实字节，执行重新开路径；ConsumePreview→Submit→SetConsumedTask三次提交有失败窗口。
12. F-17：mkdir后登记失败，无durable intent，同key重试被已存在目录阻断；注释所称“补登记”没有控制流支持。
13. B-19：recipe字段存在即可，type/input/output可为null；ApplyContent最新修订检查在事务外，事务仅核draft，插入新草稿后旧修订仍可能应用。
14. B-19：build提供非空Checks时只检查这份输入的blocked，跳过已有blocked查询；RunDeliveryChecks保存调用者finding且指纹只含pack/version，不能证明本次领域和产物。
15. B-20：远端成功到FinishRelease之间失败可留下publishing/空remoteID，poll依赖remoteID、retry仅接受failed；网络error被记failed时远端可能已经接受，重试有重复风险。
16. B-11：MPACK_DATA覆盖显式-data，Load.Validate早于CLI覆盖，effective cfg不再验证，多项配置未消费。

其余明确登记：worldgen来源adapter差异、local mod basename fallback、Provider secret原文、活handler无总deadline/panic隔离、构建登记失败清理的并发/恢复风险等。

纠正审查线索：当前catalogRawComponentKey与projector都调用五字段RawResourceIdentity.Key；不登记“四字段/五字段导致诊断丢失”为当前bug。blockstate同key碰撞也没有足够证据，不登记为确认问题。

## 五、健壮性覆盖

| 故障类 | 文件资源 | 启动器/桥接 | 后端 |
|---|---|---|---|
| 损坏/非法输入 | Root/ZIP/JSON局部有界；kind/unknown及总量不足 | 有摘要下载可拒坏字节；metadata/ZIP/无摘要路径不足 | HTTP/content局部有界；领域语义、尾随JSON、effective cfg不足 |
| 执行中输入变化 | revision和parse/generation重核；Git/构建固定输入不足 | mrpack反复打开、artifact仅Stat、计划字节身份不足 | import preview可变、publish重开路径、Resolve多读快照不足 |
| 取消/超时 | ctx可停止；清理/预算推进仍需闭环 | 磁盘owner改进；installer wait、探测、日志drain缺deadline | 失权可取消；活handler deadline、TaskAPI owner、旧Cancel缺口 |
| 并发/旧执行 | Journal忙路径和catalog/parse guard可保留 | 实例/目标锁保留；partial别名及operation身份不足 | SQL guard保留；幂等scope、终态owner、副作用门禁不足 |
| 磁盘/SQL失败 | 文件intent恢复；目录无intent、cleanup待保留 | stage单点提交；完整安装缺Journal | build rename→Register、导入分次提交缺恢复 |
| 崩溃/重启 | 遇冲突拒绝；外部核对/GC缺失 | PID仅证据；session及安装恢复缺口 | task Recover有budget；发布unknown/outbox未闭环 |
| 内存/磁盘/FD预算 | 全代复制和全扫描，局部缓存非总预算 | 48入场/4磁盘worker/分块仅局部；ZIP/metadata/log无总界 | import共享Stager和FD峰值预留；其他[]byte/补拉/日志不足 |
| 背压/慢消费 | 响应有限、扫描和持有不足 | 日志无界mpsc/BufRead.lines，installer输出可阻塞wait | Hub全局锁内写盘，订阅数/总字节无预算；回放gap已有改善 |
| 平台/真实能力 | rename/链接竞态/断电未完整验证 | Windows Job fixture有证据；Unix/四loader/凭据实用矩阵不足 | 运行schema49，源码50迁移及损坏恢复未动态验证 |

各类别已完成源码层检查及缺口记录；不将“有测试”算作所有故障模式已验收。

## 六、保留底座及后续重构依赖

保留SQLite单writer/WAL、有界reader、迁移checksum/外键约束；Root与Journal冲突保护；固定generation/cursor读及输入/lease门禁；纯resolver unknown；流式暂存、独立摘要、完成顺序竞速、全安装实例锁；Windows suspended Job、started/exit/lost区分；有序日志和有界回放gap；Git预览/冲突保护、草稿历史/If-Match/图循环检查。

后续建议仅作为审查结论，不派工：

1. 先定产品能力、输入/组件/公开身份、加载顺序、unknown，以及task/session/install operation唯一owner和终态职责。
2. 统一纯资源解释、唯一发布输入、不可变来源贡献、大对象引用和全局预算。
3. 补变化发现→解析→依赖传播→发布；确定持有、GC及普通启动/迁移/损坏恢复。
4. import/build/publish/install采用固定输入、持久阶段、执行权与副作用恢复；补凭据adapter、effective config和能力拒绝。
5. 按领域收敛service/store/task，建立Go/Rust/Web契约及目标平台能力门禁。
6. 再优化SQL/索引布局及局部性能，做同语义冷/热实测；不以改Rust代替架构决策。

## 七、验证证据及限制

[第二批冻结测试](../tests/evidence/architecture-review-2026-10-13/integration/README-second-batch.md)由主Agent记录：Go17包/vet、resourcefs2包、Rust130通过/1既有ignored、web构建/191契约。之后Cargo.toml增加windows-sys直接依赖。本轮只读cargo tree --locked --offline明确失败，证明manifest需更新lock；**没有修改lock，没有声称当前Rust整仓通过**。最终证据JSON记录退出码与限制。

[keyring源证据](../tests/evidence/architecture-review-2026-10-13/integration/root-keyring-source-evidence.json)绑定本机3.6.3的cfg/mock，不把被ignored的系统存储测试算通过。

[用户提供的资源现状](../project-state/history/2026-10-13-resourcefs-current-state.md)：第二批完整目录重建555.479秒、发布468.434秒、启动完整检查另计18分54.357秒、WorkingSet峰值约2.51GB。均是旧运行版本历史实测，不是当前源码新结果；WorkingSet不等于Go堆，物理SQLite大小不等于全部活数据。37k内存检索实验只支持方向；JEI游戏内热索引不能与冷持久重建直接比较总时间。

本轮没有执行源码50加载/迁移、损坏试验、实包重新导入/重建、真实游戏/微软登录/系统凭据写入、远端发布、断电/磁盘满/句柄拒绝/旧worker故障注入、所有OS/loader组合、完整UI逐页回归、全部查询成本分解。这些动态验收缺口已登记，不用推断冒充实测。

本轮交付主Agent架构与关键链路审查、当前台账及证据边界；交付后结束，修复须用户另行启动。
