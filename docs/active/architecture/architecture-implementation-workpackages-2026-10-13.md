# 架构重构模块工作包与依赖

日期：2026-10-13（Asia/Hong_Kong）。阶段：按用户要求，架构缺陷/行为契约形成后启动GPT-6 Luna模块代理修复。主Agent保留架构、共享契约、迁移协调与验收责任。40项缺陷的目标完整保留。

输入：[架构判定](architecture-judgments-2026-10-13.md)、[缺陷台账](../issues/architecture-defects-2026-10-13.md)。本工作包只安排执行顺序，不将整项目目标缩减为第一批修复。

**当前暂停执行**：用户最新指示要求主Agent亲自完成审查，审查报告交付后结束本轮，后续修复暂不进行。三个Luna已停止全部工作；本文件所有“授权/正在执行/下一批”条目是此前历史安排，不构成恢复修复授权。源码、测试、配置和依赖均冻结，主Agent仅审查并维护文档/证据。

## 1. 正在执行的第一依赖批次

第一批源码已完成[主Agent整体验证](../tests/evidence/architecture-review-2026-10-13/integration/README.md)，完整缺陷按剩余范围继续。当前已审阅并启动第二依赖批次，见本节末；第一批表格保留用于追溯。

| 模块 / 代理 | 本批交付 | 必须通过的门槛 | 写入所有权 |
|---|---|---|---|
| 文件资源 / resource_architecture，GPT-6 Luna | F-10/F-16/F-19：来源候选规则实际接入，预期parser/environment身份持久化，发布与build状态同事务execution fencing | 无时间/UUID/输入次序winner fallback；唯一生效候选可直接选择；竞争未知顺序保留ambiguous；旧parser/环境拒绝；过期/错误execution不能提交或覆盖状态；真实调用链清点 | modules/resourcefs、catalog/projectfiles service/store及新catalogresolver；迁移50保留给此代理，最终DDL由主Agent审核 |
| 启动器 / launcher_architecture，GPT-6 Luna | 首批R-03/R-04/R-05/R-11/B-06：下载子任务和校验发布生命周期、Go启动前取消/回收、started后会话、日志广播所有权 | 慢首源/坏摘要/Range200与206/取消/失败清理直接回归；started后task结束不杀游戏；startup timeout收回进程；map/channel/日志序列有明确所有权 | launcherCore、service/launcher、launcher_task、run_session及测试 |
| 后端 / backend_architecture，GPT-6 Luna | B-01/B-03/B-05：真实composition root，HTTP去基础设施依赖，handler注册唯一且错误不吞；随后Provider流式/网络策略核心 | httpapi无sql/provider/task运行依赖；生产cmd通过application实际装配；原HTTP行为断言保留；专用边界检查通过 | cmd/server、httpapi、provider、application与相应测试；额外仅授权service/task_api错误分类函数 |

不因新增一个纯包或单项测试通过关闭缺陷。module任务汇报区分源码实现、真实主链路接入、fixture证明、共享服务加载和真实包验收。

### 已审阅并启动的第二依赖批次

| 模块 | 当前授权与交付 | 根契约及验收 |
|---|---|---|
| 资源 | F-11/F-04/B-09：typed InputSet选定不可变runs→资源专属resolver→统一纯projector；逐个legacy GET/item/tag/icon读generation adapter，移除生产先ReplaceCatalog双写 | [资源设计](catalog-projection-design-2026-10-13.md)；artifact不含pack activation/order/UUID，BoundContribution另绑定；同代summary/关系/bodyRef/IconPlan；最终pointer/status/outbox唯一提交；完整kind/locale/查询语义不缩减 |
| 后端 | B-08/B-02：现有blobstore扩展Reserve/Write/Seal/Commit/Discard及预算，fetchImportFile真实streaming；随后清点并逐个协调其他消费者 | [staging设计](backend-composition-refactor.md)；独立测摘要/size、受控root、existing真实校验、跨volume暂存/双份预算、在读写drain后释放；sealed reader支持ReaderAt，不转回全量bytes |
| 启动器 | R-11即时lost+独立reaper；R-05受监督磁盘worker/token/lock/permit/commit gate；再R-06/R-08归档计划/Journal恢复及R-09统一JavaRequirement | [后续设计](../api/launcher-next-work-design.md)；取消/Drop后仍有owner直到drain，blocked磁盘故障注入；完整安装事务/root-handle；runtime和installer同resolver，官方metadata/loader要求有来源 |

第二批是继续完整目标的依赖步骤，不是三项独立小功能的新终点。共享环境仍未加载50；本批新增迁移先提交DDL依据与恢复设计，主Agent再分编号。

## 2. 已协调的共享决定

### 来源与解析

- 单个已证实生效候选不依赖rank；多个可覆盖候选才需要同一来源顺序方案及可比较证据。未知参与者不能被静默抹掉，未知/并列竞争不猜winner。
- 标签合成遵守领域语义：已知纯加法贡献可合并；replace/remove、unknown条件或顺序必须保留完整性与来源证据，不能套普通winner逻辑。
- generation保存所要求的parser/environment/source规则/condition规则快照。parse_runs的环境字段必须实际写入，cache身份包含环境；旧不可变结果不回填伪证据。
- 第一批沿现有source/file/parse/generation身份接入，不先创建第二数据库或未经检验的自定义缓存文件格式。未来来源分片和完整内存查询按真实语义与预算进一步验证。
- 当前parser/environment期望由service读取pack与SourceManifest事实后生成CatalogInputSet；store不解释Minecraft配置，不能从旧run写过的descriptor自证当前期望。InputSet绑定配置、完整来源成员及输入指纹，最终事务重新核对当前事实。

### 发布权限

- requestID只用于相关性，不能替代execution。提交能力明确分为受任务lease约束与授权同步重建；Direct mode不暴露为可任意设置的bool。
- 最终提交、复用后的状态及失败状态核对task/owner/epoch/expiry、包及预期配置/输入。ctx只是取消通知，不能替代事务门禁。
- 暂存的旧发布wrapper若只用于fixture，生产调用必须清点并迁完；不得让任务通过旧wrapper绕过权限。剩余wrapper随旧API迁移清理。

### 启动器协议和长期会话

- 保留现有JSONL兼容字段，明确action-required、started和terminal语义；不会立即把所有客户端强制替换成新终态类型。
- managed CLI在started后继续到游戏退出以转发日志。started只结束Go启动task，不退出CLI、不新增常驻daemon。
- 启动前取消/timeout收回CLI与安装后代；started后task取消不杀游戏。服务退出不误杀已started游戏，无法恢复观察时明确unknown/lost，不能虚构exited。
- coordinator持锁覆盖vanilla/loader/repair/mrpack计划，内部无锁实现只由持锁coordinator使用，避免嵌套再取同一OS锁。
- 结构化取消必须穿透内部镜像竞速，外层drop不得留下独立写入任务；started后观察器断流有独立lost状态，快速exit不能被晚到running覆盖。Windows启动和Job绑定之间的窗口需要真实所有权设计及证据。
- 有界日志回放保留lines并增加gap/earliest/watermark。HTTP和前端共同消费，显示较早日志缺失和运行状态未知，不把窗口或观察丢失伪装成完整日志/真实游戏退出。

### 后端与Provider

- application装配现有真实service与handler；HTTP只依赖服务边界。错误sentinel分类通过service/task_api集中翻译，不留下httpapi→task旁路。
- Provider流式端口采用中立的`DownloadTo(ctx, request, io.Writer) → DownloadReceipt`，receipt带摘要/大小/来源。Provider不import blobstore，临时对象与预算/commit归文件适配器，service编排。
- 有上限的[]byte旧接口可暂作streaming core的adapter，不能据此关闭B-08；必须后续迁完实际消费者。
- 不可信清单URL与可信配置平台分开，redirect及实际Dial目标都验证。显式proxy行为也要记录验证边界，不能悄悄禁用现有代理功能。

## 3. 迁移与共享文件控制

共享运行库仍为schema49；源码新增50，旧migration不可改。主Agent已复核0050为catalog_generation_sources追加parser/environment/source规则/condition规则快照：parser最多256字符，规则版本各128，environment为空或64位小写hex。旧generation默认空值保留历史，不伪装为新规则完整性；新writer实际写入和核验仍须验收。未对共享数据库运行迁移。

资源代理不写HTTP/application/launcher/provider/task；启动器代理不写catalog/projectfiles/store/HTTP；后端代理不写资源和启动器代理的文件。后端代理的精确service例外：task_api错误分类；import_service和publish构造器移除私建队列、setter与fixture适配，生产由composition注入。会话回放契约由启动器代理提供service端口，后端代理在routes_run_session配合HTTP/SSE与fixture。公共台账、state/HANDOFF、主规范和跨模块契约由主Agent维护。

后续精确例外：启动器代理增加web3的api/launcher、dock/RunBar、dock/runLog及对应契约测试，用于回放gap/lost状态消费。后端代理新增API实例provider direct executor字段/注入，并只替换mod_content_task fallback与vcs_assets直链调用点；import_direct/import_identity/vcs_assets三份fixture显式注入允许回环的测试executor，生产零值策略保持限制。资源代理继续拥有mod_content_task解析上半部，交叉点必须重读和协调，禁止全文件覆盖。

第二批新增所有权：后端拥有blobstore staging/budget新文件及blobstore.go/missing_file扩展、ImportService/fixture；其他service消费者须逐文件协调，不得覆盖资源代理。启动器拥有run_session_repo expected-state端口及测试。资源不写后端staging或HTTP/前端；若需旧图标消费者迁移，先报具体路径协调。第一批source指纹和测试不代表第二批后续源码已经通过。

第二批共享图标契约：资源拥有service DTO/catalog_wire及generation adapter，后端拥有routes_catalog和web3 api/catalog、catalogWire与契约fixture。旧compact v1 tuple保持原形，增加可选顶层generation与必须等长的itemKeyIds；全集items可用顶层代次，单条item detail必须明确generation。后端另获精确授权修改editor/recipeUtils、RecipeCard、ModeQuest、ItemGrid、PublishedRecipeCard及app/ItemIcon和对应fixture；先清点实际生产caller，已有published上下文不回退latest。无生产调用的兼容组件仅适配可选pin，不引入新全量读取。后端main中持instlock后的显式staging恢复入口亦属授权范围，普通composition构造不自动清理暂存。

禁止重置/清理他人改动、提交/推送、重启/迁移/重建共享库、另起开发实例或启动真实游戏。单元和fixture验证按现有规范执行；不将环境拒绝变成静默skip。需要运行环境动作时按AGENTS现有明确授权规则处理。

## 4. 后续依赖批次与整体验收

| 批次 | 完整要求 | 前置 |
|---|---|---|
| 资源视图合成 | F-11/F-04：所有类型获选/合成结果统一产生摘要/关系/正文/图标；旧接口adapter读同一generation，逐项迁消费者 | 来源/解析语义和提交权限 |
| 来源存储及访问 | F-01/F-02/F-03/F-05/B-02/B-08：归档随机访问、内容引用、流式传递、共享贡献及全局预算实际落地 | 统一输入/投影端口及Provider执行core |
| 变化、持有与回收 | F-12/F-13/F-07/F-08/F-14：发现/核对/增量/发布/旧cursor/引用GC/启动恢复/目录观察 | 唯一视图及存储布局 |
| 固定构建与Git | F-15/F-17/F-18：目录创建恢复、selected字节固定、Git/构建共用输入 | 文件/对象边界与状态生命周期 |
| 启动器完整能力 | R-08/R-06/R-09/R-02/R-12/R-10/R-07/R-01：计划锁/导入预算/Java/认证/协议/网络/能力矩阵/验证入口 | 下载与会话生命周期 |
| 后端治理 | B-03/B-09/B-04/B-05/B-07：实际领域拆分、pure projector、规范冲突、跨语言门禁及Provider政策 | 模块端口明确，主Agent协调相邻模块 |
| 全项目验收 | 真实新包冷导入、重复打开、完整重建、全部搜索语义、文件/外部修改、保存/取消/恢复、Git/构建、真实游戏模组加载、长期预算/回收 | 前述模块交付；当前任何实验都不能代替 |

当前共享服务仍运行第二批代码。新的migration/source代码、纯resolver或测试结果不代表运行服务已具备新能力，也不证明五分钟重建、全进程内存或完整游戏启动目标达标。
