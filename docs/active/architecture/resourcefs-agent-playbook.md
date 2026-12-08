# 文件与资源模块：接力开发执行手册

记录时间：2026-10-10 12:33:25。时区：Asia/Hong_Kong。对应分支：`DEV_2610-WK2`。核对HEAD：`e683b07db64bce838964451e31f8267a0db4f3db`。

本文让没有此前聊天记录的开发者或Agent继续实现完整方案。**模块尚未整体完成，实际前端仍下载全目录，原1.7GB与R/U卡顿未验收。** 本文档交付不等于代码目标完成。系统中的实施目标目前为paused；本轮只交付接力材料，后续正式恢复实施时按本手册推进。

## 0. 从这里开始，不必重新推演方案

项目是MC整合包开发工作台。用户要的是统一文件访问、变更追踪、索引维护、高效查询和可验证修改，不是优先造文本编辑器。独立模块像依赖库一样在后端进程内引入；物品、配方、进度、群系等通过同一底座接入。

本轮用户优先要求制作可接力的详细文档，运行代码没有继续改动。前一轮被中断的统计/提示工作只有读代码和讨论，没有新增统计接口或实现。不要把聊天中的候选设计当成已经存在的代码。

恢复实施时先读本文第1—6节，然后只执行H01。H01验收后进入H02—H06。每项都要求证据，不能把本手册中的完成标准改成更容易通过的小目标。完整范围始终为原方案FS-00至FS-07。

| 权威入口 | 用途 |
|---|---|
| [完整方案](backend-project-filesystem.md) | 产品意图、完整范围、最终性能与正确性要求 |
| [实施进度](../issues/backend-project-filesystem-progress.md) | 最新实现/未完成状态；历史记录保留当时事实 |
| [机器状态](../project-state/state.json)与[交接](../project-state/HANDOFF.md) | `task-9e6b402b`、当前分支、验证/用户验收/交付轴 |
| [保存恢复契约](resourcefs-persistence.md)、[候选解析契约](resourcefs-indexing.md) | 已实现文件与任务链路 |
| [查询契约](../api/catalog-resources.md) | 已存在HTTP参数、DTO、预算、错误语义 |
| [WK2问题清单](../issues/workbench-iteration-2026-10-08-wk2.md) | 原始用户问题、性能优先、物品驱动魔改等未验收事项 |

出现矛盾时先核对当前代码、AGENTS.md和最新阶段证据。旧方案第11节的HTTP路径明确是候选，不是现有API。本文“建议新增”的文件、类型和端点同样不是现存契约。

## 1. 先分清六个概念

| 概念 | 例子 | 必须分清的关系 |
|---|---|---|
| 物理文件 | `config/example.json`、一个JAR | 文件是字节与路径，不自动等于游戏资源 |
| 文件版本 | SHA-256、大小 | 同一路径可以换字节；名称/mtime不能独立证明版本 |
| 来源与选择 | 当前选定模组版本、项目数据包 | 文件被解析不等于来源被游戏启用；JAR条目默认只读 |
| 候选定义 | 某来源中的 `demo:door` 或配方JSON | 多来源可以定义同一资源，必须保留证据和覆盖关系 |
| 已发布generation | 某组输入、配置、规则下的完整视图 | 只有完整发布后才能作为一致的查询版本；候选不是赢家 |
| 用户视图 | 一页物品、当前配方槽位 | 只读所需摘要/关系/正文，不把全量定义带到浏览器 |

三条状态不能合并：`Save成功` = 文件已保存并登记事件；`IndexFile成功` = 单文件候选解析已接受；`generation ready` = 全部输入经核对并发布可查询视图。前两步都不能自动标记第三步完成。

推荐完整链路：

```mermaid
flowchart LR
  A[用户从物品发起修改] --> B[MC适配器生成真实文件]
  B --> C[resourcefs保存与持久Journal]
  C --> D[文件变更事件]
  D --> E[既有任务队列解析候选]
  E --> F[来源启用与覆盖解析]
  F --> G[发布固定generation]
  G --> H[分页摘要与R/U关系]
  H --> A
  C --> I[Git项目差异]
  G --> J[固定文件与依赖输入构建]
```

图表示目标链路，**E之后的完整来源/增量发布，以及真实修改/Git/固定构建闭环仍未完成**。

## 2. 分层与不可破坏的约束

`modules/resourcefs`是独立Go module：`github.com/Suluo0/mPackStation/modules/resourcefs`。后端当前通过`v0.0.0`和`replace ../../modules/resourcefs`引入，尚未公开发布可下载版本。没有必要另起服务、数据库或文件管理应用。

| 层 | 负责 | 不要放进去 |
|---|---|---|
| resourcefs核心 | 授权根、相对路径、版本、预算、保存协议、解析/查询端口 | MC注册表、数据包优先级、SQLite、HTTP、MPS任务、游戏脚本语义 |
| blobstore | 后端业务文件访问外观、字节与恢复资产 | HTTP流程、直接判断配方语义 |
| store | 唯一SQL访问层、Journal/解析/查询适配、事务约束 | 外部Provider请求、UI状态 |
| service | MC规则、来源解释、事务编排、任务处理与API入口 | 随手直接覆盖业务文件、另一套任务状态 |
| task | 现有生产队列、租约、fencing与取消 | MC解析业务；另建无限并发worker |
| httpapi | 解码、调用service、序列化与错误 | SQL、Provider调用、业务磁盘读写 |
| 前端api | 请求、AbortSignal、zod边界 | 隐式全目录回退、组件直接依赖数据库字段 |
| 页面 | 用户操作、有限可视数据 | 对全目录反复reduce、整份原文对象常驻 |

必须保留以下约束：

1. 所有数据演进用新migration；不能编辑0035—0039或任何已应用迁移。先枚举迁移再取下一可用号，不能假设0040仍空闲。
2. 复用`file_objects`、`pack_content_sources/source_inputs`、`parse_runs/parse_run_inputs`、`content_keys/content_definitions`、`catalog_generations/catalog_entries`，不再建第二份资源权威库。
3. 文本/模型/标签/配方关系等投影归属于已有generation；保存旧输入历史用于解释、恢复和一致读取。
4. 修改入口必须有期望版本与幂等键；晚完成任务须验证文件、config、owner、epoch、租约到期，不准只核对taskId。
5. 生产不能注入示例内存Store作为“暂时能用”的回退；`examples/smallhost`只验证独立接口。
6. 索引词匹配、统计和排序针对完整指定版本，然后分页；不能截取前200条再筛选、排序或计数。
7. 解析未知资源保留原文和状态，不猜测输入/输出边；提及ID不等于物品参与合成。
8. `mods`按依赖清单、平台标识、版本与哈希管理。slug/文件名只帮助识别，不能锚定唯一字节；本地依赖还需要真实恢复资产。
9. 文档只维护`docs/active`，`docs/backup`只读；工作区有大量既有改动，不能reset/clean或广泛stage。
10. 界面使用玩家能理解的名称、状态与动作。generation、SQL、索引版本等实现细节留在契约与诊断，不堆进用户操作文案。

### 当前环境约束

仓库位于Windows的`D:\workIn\mPackStation`；唯一后端`127.0.0.1:18872`，唯一前端`127.0.0.1:5271`、`apps/web3`。AGENTS规定通过`scripts/dev.ps1`/`dev-stop.ps1`起停；禁止另起历史端口或隔离应用实例。共享开发数据是`%TEMP%\mpack-data`，**重启、迁移或重建须获得当轮用户明确授权**。单元测试的临时目录/SQLite和HTTP recorder与额外应用实例不同，现有测试一直使用前者。

当前代码schema39不等于共享运行库schema39；共享服务上次记录仍是旧版本，本文未重新探测运行库。不要为了“试一下”重启或重建共享数据。保留`pack-44a01868d84cd1248352802b`及原导入备份直到完整新包回归通过并明确处理。

此前发生一次蓝屏和一次无蓝屏冻结；不能把首轮图形超时记录说成两次共同原因。没有证据证明最终根因。优先普通有界测试，不自行运行游戏/GPU压力、分析器或强制GC。文档交接没有授权这些操作。

## 3. 当前代码地图：先复用，不重写

下表每行首个路径相对仓库根，后续只写文件名的条目位于首个路径的同一目录。打开文件时以当前签名为准。

| 文件/目录 | 已存在能力与接手注意点 |
|---|---|
| `modules/resourcefs/files.go`、`path.go`、`link_windows.go` | `OpenRoot`、`Read/ReadBounded`、流式`Inspect/Revision`、单层`List`、低层`Mkdir`；List当前`ReadDir(-1)`，不是有界目录分页 |
| `modules/resourcefs/archive.go` | `Root.OpenArchive`、`Archive.ReadEntry/Revision/Close`；只读、单条按需读、CRC/容量/重复路径等校验；ZIP中央目录仍有内存开销 |
| `modules/resourcefs/mutation.go` | `WriteOperation`与`PrepareWrite/ApplyWrite/RecoverWrite/FinishWrite`；只实现保存协议，不能当作移动/删除通用日志 |
| `modules/resourcefs/project.go` | `Journal/ParseStore/IndexStore`、`NewFileProject/NewParsingProject/NewProject`、`Save/Recover/IndexFile`、通用`Query/Page` |
| `modules/resourcefs/view.go` | 无文件根的`NewView(scope,IndexReader)`；可选`DefinitionReader`；构造/查询不扫描或隐式重建 |
| `apps/server/internal/blobstore/project_files.go` | `OpenProjectRoot`、`ReadProjectFile`；后端文件访问外观 |
| `apps/server/internal/service/project_files.go` | `API.OpenProjectFiles`绑定`pack.InstanceDir`与固定instance root；`projectFileWritable`拒绝mods、libraries、.git和运行目录直接写 |
| `apps/server/internal/store/project_file_journal.go` | `RegisterProjectRoot`、持久`ProjectFileJournal`、变更序列、现有来源复用、冲突保护 |
| `apps/server/internal/store/project_file_parse.go` | `ProjectParseStore`、真实SQL租约/config/input校验、单文件缓存、事件关联 |
| `apps/server/internal/service/project_index_task.go` | 40条事件一页，现有`KindIndex`任务派发、5秒持久事件轮询与单文件处理；没有磁盘递归监听 |
| `apps/server/internal/service/project_resource_parser.go` | MC JSON适配、环境指纹、16MiB预算；不支持脚本/纹理/NBT；物理路径被识别不等于游戏来源被启用 |
| `apps/server/cmd/server/main.go` | 注册Index handler/dispatcher和原有队列恢复；**queue.Recover不等于文件Project.Recover自动接入** |
| `apps/server/internal/store/catalog_generation_repo.go` | 有界发布、最终输入核对与pointer切换；`catalogGenerationInputs/catalogDefinitionWinners`在同包相关文件；不是局部增量投影发布 |
| `apps/server/internal/store/catalog_query_read.go` | `CatalogIndexReader`、`QueryCatalogResources`、`ReadCatalogDefinition`、游标/版本/SQL计划、关系批量读取 |
| `apps/server/internal/store/catalog_query_projection.go`、`catalog_query_order_projection.go` | 发布时构建摘要、检索词、ID/type及分语言name排序；只读查询不现算整份排序键 |
| `apps/server/internal/store/catalog_query_filters.go`、`catalog_query_pinyin.go`、`catalog_query_regex.go` | 完整索引文字/拼音/标签/组合筛选和预算内正则；不引入浏览器JS进程 |
| `apps/server/internal/catalogtext` | 固定拼音/正则/排序宿主适配与许可副本；不要放入通用模块 |
| `apps/server/internal/service/catalog_query.go`、`catalog_filters.go`、`catalog_tag_concepts.go` | MC语义解释、DTO与错误映射 |
| `apps/server/internal/httpapi/routes_catalog.go` | 真实只读资源分页/单条原文端点及旧兼容端点 |
| `apps/web3/src/api/catalogQuery.ts` | 新分页/原文请求与zod；`src`里目前**0个调用者**（只有`tests/catalog-query-contract.test.mjs`导入并校验），常规页面仍在用旧全目录 |
| `apps/web3/src/app/CatalogContext.tsx` | 当前进入包即`getWorkbenchSnapshot`；全量目录根入口，必须迁移 |
| `apps/web3/src/api/catalogSnapshot.ts`、`catalogIndex.ts`、`catalogDecode.worker.ts` | 旧完整快照/索引/worker；worker卸载主线程不等于减少全目录内存 |
| `apps/web3/src/editor/ModeIndex.tsx` | 仍对全量items筛选/排序/计数；表格cap仅限制显示，不限制已加载数据 |
| `apps/web3/src/editor/ItemGrid.tsx`、`ModeGraph.tsx`、`recipeView.ts` | 网格/速览、R/U、配方视图缓存；仍依赖全量item/tag/recipe Maps |
| `apps/web3/src/editor/ItemRecipeEditor.tsx`、`apps/web3/src/editor/itemRecipeDraft.ts`、`apps/web3/src/api/itemRecipeDraft.ts` | 物品驱动草稿探索；保存数据库草稿不等于生成游戏文件或生效 |
| `apps/server/internal/service/pack_assets.go`、`vcs_files.go`、`vcs_manifest.go`、`build_mrpack.go` | 既有导入资产/Git/依赖清单/构建基础；复用并逐调用链收敛，不另造工具 |

### 当前持久化增量

| migration | 作用 | 不能推断出来的能力 |
|---|---|---|
| 0035 | project_roots、project_file_entries、project_file_operations、project_file_changes；绑定、日志与序列保护 | 没有完整移动/删除/目录日志，也没有启动自动恢复 |
| 0036 | project_file_parses、事件parse_run_id、缓存guard和输入/关系索引 | 单文件接受没有将事件标indexed或发布完整generation |
| 0037 | generation.query_version、catalog_query_entries/terms/FTS/recipe_refs | 新接口代码存在不等于实际UI停用全目录 |
| 0038 | name term的拼音形态、音节、FTS与guard | 不包含MC别名知识库，仍需后续补充 |
| 0039 | id/type/name排序投影与索引 | 有排序/总数/末页，不代表已有人机性能证据 |

查询投影当前`resource-query-v3`并绑定固定拼音和SortVersion。旧generation不在迁移时自动补投影；新接口返回409要求显式重建。查询返回错误不能退回下载旧全目录以掩盖缺失。

## 4. 已实现链路的执行细节

### 4.1 保存与恢复

`OpenProjectFiles → blobstore.OpenProjectRoot → RegisterProjectRoot → NewProjectFileJournal → NewFileProject`。scope使用rootId，不是随意传packId；查询View则使用packId，不能混淆这两种scope。

调用`Project.Save(ctx, operationID, relativePath, expectedSHA256, bytes)`：新建文件的expected为空，含义是目标必须不存在；已有文件使用刚读取的版本。流程是校验路径/策略/预算与旧字节 → staging新旧字节 → 持久Prepare意图 → Apply写入 → Complete事务 → 尝试清理。

2026-10-10核对补充：这条Save链路目前**只有模块与store测试调用**。`apps/server`非测试代码里`Project.Save(`与`OpenProjectFiles`都只有定义没有调用点，HTTP也没有经这条链路写文件的端点；不要因为链路已实现就认为界面可以保存文件。写策略`projectFileWritable`（`service/project_files.go`）是**黑名单**，只拒绝`mods/libraries/versions/natives/.git/logs/crash-reports/cache/caches/saves/screenshots`这11个首段，其余首段（含`config`、`kubejs`、`data`）都可写。

Complete事务一起登记不可变file object、当前路径/来源输入、变更序列、config_revision变化、outbox及complete确认。同内容保存且已有entry时不重复创建待索引事件。丢失响应后用同一操作ID重试，不能生成新ID导致重复操作。

SQL确认失败而物理文件已写入时，保留意图与恢复字节，重开后Recover完成确认；外部文件冲突时保留恢复资产，不覆盖外部内容。`FinishWrite`清理失败不能把已确认保存改成失败。恢复测试已存在，但启动、未决操作管理和持续清理还没有完整接入。

`Root.Mkdir`是低层真实目录能力；`/folders`是现有工作台分组能力，不能把它们当成统一文件目录的可恢复事务。新移动、删除和目录操作须完成H07。

### 4.2 单文件解析

Journal.Complete留下pending事件 → Dispatcher读取持久未解析事件 → 队列按sequence与ParserVersion幂等 → Index handler核对事件/root/输入 → `NewParsingProject`/`IndexFile` → `ProjectParseStore.PublishFile`原子接受。

核心IndexFile先选支持的Parser，再按ParserBudget读取，解析后重新核对物理版本。SQL接受同时核对running、owner、epoch、未到期lease、captured config_revision、登记路径/文件/大小/指纹与完整输入。成功写parse_run、定义/子表、解析缓存、parse_run_id和outbox。

解析器能识别data/assets、kubejs/data/assets、datapacks目录中的受支持JSON，但来源`resource_enabled`未知时不能进入有效赢家。**不要为了让测试显示出配方，直接把所有来源设为启用。** 测试中显式启用只是夹具声明，不是生产MC规则。

### 4.3 查询与分页

`GET /api/packs/{packId}/catalog/resources`经service解释MC语义，调用`resourcefs.NewView(packId, store.NewCatalogIndexReader(repo))`。摘要不带正文，选定key和generation后才调用`/catalog/definition`。

已存在参数：`kind, registry, q, locale, sourceId, generation, cursor, limit, relatedTo, relatedRegistry, role, ns, f, fmode, sort, dir, seek, total`。精确格式见正式查询契约，不改成旧方案候选路径。

| 行为 | 当前正确用法 |
|---|---|
| 物品网格 | `kind=item_model&registry=item&sort=def`；limit默认60、最大200；必须明确sort，省略sort的搜索保留相关性 |
| R合成 | `relatedTo=<物品ID>&role=output`；默认recipe/recipe/item，默认30、最大100 |
| U用途 | 同上，但role=input；直接item与已确认item_tag成员反向关系去重 |
| 下一/上一页 | 原条件配nextCursor/previousCursor，不透明游标，不解码后重组 |
| Home/End | Home清空cursor/seek；End传seek=last；不能同时传cursor和seek |
| 结果数 | `total=1`返回全筛选集合，0命中为0；省略不返回total，不拿resources.length替代 |
| 当前定义 | `/catalog/definition?generation=<当前视图版本>&keyId=<稳定key>`，一次只读一个赢家原文 |

游标绑定包、generation、筛选、语言、排序、方向和limit。total只是访问选项可随翻页切换。末页直接取至多limit项，可以和从首页等量分段的最后一页重叠；客户端不能假设末页固定页号。旧版本被保留时允许继续读并标stale，不能混入新版本。

搜索保留中文单/双字、多语言、全拼/首字母/混合、#标签概念与原ID、@命名空间前缀、ns完整命名空间、f条件AND/OR、/正则。sourceId是文件来源，**不是**工作台@命名空间。正则非法沿用空匹配，预算失败422且整页失败；与计数共享会话预算。

### 4.4 已知查询缺口，迁移UI前必须处理

当前`CatalogResourceSummary`没有旧CatalogItem全部字段，例如iconStatus/iconReason、evidence、完整names/tags；recipe摘要也没有旧CatalogRecipe完整payload/status/diagnostics；关系列表未提供UI原来的全部viaTag说明、tag替代成员预览与未结构化提及查询。**不能强制类型转换，或用空数组假装这些字段已经有正确数据。**

`/catalog/icon`仍是UI在用取的图入口，不带generation参数。固定版本的字节读取`GET /api/packs/{packId}/catalog/resources/{keyId}/icon`已由H02第四段给出契约、实现与测试，但**页面还没切过去**：固定旧generation的界面若继续读当前图标就是混版本，切换与「四种没有字节的事实」各自的话术属H04。名称、图标状态、图标字节三个读取端口现在都按generation钉住，指定版本缺key一律404而不回退到最新目录；「原文body固定版本」与「图标固定版本」是两件事，前者不证明后者。

## 5. 预算、依赖和错误保持一致

| 项目 | 当前边界 |
|---|---|
| Root默认文件预算 | 200MiB；宿主及Parser必须显式收窄，不能把默认当普通JSON预算 |
| 当前MC JSON/单条定义 | 16MiB；在正文分配前检查；未知普通文件不猜资源关系 |
| 归档默认 | 最多100000条目、单条50MiB、声明总解压量500MiB；打开归档仍受root文件预算 |
| 普通摘要页 / 关系页 | 默认60/max200 / 默认30/max100 |
| 页关系 | 最多10000条；超限明确失败 |
| 文本筛选 | 160字符；最多16个启用条件、f最多4096 UTF-8字节 |
| 游标 | 最多65536字节；固定范围与查询形状 |
| 排序发布 | 64资源一批、名称元数据8MiB、最多256语言、原始ID/名称最多1024字符 |
| 正则 | 500ms会话含排队/编译/SQL，250000词预算、并发2、回溯栈8192；超限不可返回部分页 |

固定依赖以go.mod/go.sum为准：pinyin-pro-go固定pseudo-version；x/text v0.43.0；regexp2/v2 v2.8.4使用`third_party/regexp2`同仓完整快照和有限兼容修补。原始2000文件、原测试、语料、许可与指纹保留，`MPS_PATCHES.md/PATCHES.diff/UPSTREAM.json`说明差异，不能裁掉失败原测试。

x/text排序表是CLDR23/Unicode6.2.0，宿主调整中文汉字/拉丁主权重顺序。57样本8种排序与生产前端一致，不代表所有ICU/Unicode版本等价；增加真实名称样本，差异需修规则/提升SortVersion/显式重建，不修改对照预期掩盖差异。

错误信封保持现有项目形式：400参数；404包或定义；409未构建/查询投影未准备/游标冲突；413数据预算；422正则执行预算。取消与预算失败不返回部分成功页。新文件操作错误应在service稳定映射，不能把OS绝对路径和内部数据库错误直接写入用户文案。

## 6. 接下来的开发任务：每项独立验收

所有H编号是本文的工作分解，不替换FS编号，也不是新目标。下列新增接口/文件名是**建议设计**，提交实现前同步正式契约与真实fixture。

### H01：补全统计、命名空间与搜索辅助查询（实现与门禁已落地，验收待定）

**2026-10-10 实施状态：** 四个只读端点（`/catalog/stats`、`/catalog/namespaces`、`/catalog/tag-suggestions`、`/catalog/filter-counts`）、store 通用计数、service 的 MC 语义、前端 zod 边界和跨语言 oracle 已落地，正式契约与证据入口见[统计与搜索辅助契约](../api/catalog-metadata.md)。未新增 migration，未改 `query_version`，计数全部来自 0037/0038/0039 的已发布投影。Provider 全目录**尚未移除**：ModeIndex/FilterBuilder 继续按已加载目录计算，两处数字由同一份生产函数 oracle 对照；本项验收以§7.2门禁证据和下方验收条逐条核对为准，在验收通过前不得按第3条删掉全目录后声称计数等价。

逐条对照上面实现顺序的落地情况：第1条口径已写入契约并按夹具证明可合成含未出现在物品列表的直接输出（13物品对5可合成，`demo:ghost`）；第2条差异已量化——投影集合是兼容集合的超集（跨语言夹具两侧同为13，因该夹具标签成员都在物品表内；store 自己的夹具是 6 > 4，多出的是 `ensureEntry` 补进来的 `reference:only`/`reference:two`），不是口径自相矛盾；第3条按建议新增 `store/catalog_query_metadata.go`、service/HTTP 只读适配与 `src/api/catalogMetadata.ts`，端点名字先定契约再谈调用者，本轮**没有**新增前端调用者；第4条四个响应都带 `generation/stale/completeness`、各自单事务、命名空间有 limit/游标、标签建议与条件计数有硬上限，超限 400；第5条保留旧 `matchNamespace` 语义（prefix 只匹配命名空间本身，不搜物品名称、不解释 `f`），最大数即排序后的第一行，`ns` 空串分组与两侧都小写这两处与旧实现的差异已逐条写进契约；第6条并列改为 `count` 降序、`ns` 升序的可复现规则（属已记录行为改变），夹具覆盖同数、跨页、空集合、同 ID 不同 registry；第7条 `filter-counts` 与 `tag-suggestions` 提供有界查询，未加载不返回 0。§7.2 九道门禁全部 `exit=0`，变异 `craftable`/单个条件数/单个标签成员数会同时让 Node parity 与 Go oracle 失败。浏览器回归、真实包性能与新包导入不在本轮：固定服务实测未监听，未按当轮授权起停共享栈。

### H01：补全统计、命名空间与搜索辅助查询（任务书，落地情况见上一节）

**问题：** ModeIndex/FilterBuilder/SourcesPanel需要全局物品数、可合成种数、配方数、命名空间列表和建议；删掉全目录后这些不能再客户端计算。

**先读：** `ModeIndex.tsx`的craftable/crossHit、`catalogSearch.ts`的matchNamespace、`catalogIndex.ts`的namespaces、`FilterBuilder.tsx`、store的查询计划与已发布投影。

**实现顺序：**

1. 在契约列清计数：物品=指定generation的item_model/item；配方=recipe/recipe；可合成=该版本role=output/ref_kind=item的去重target ID，不只统计当前页，不把item_tag或mention算进来。明确是否按旧行为包含未出现在物品列表的直接输出；旧craftable会包含。
2. 核对tag解析可能补进reference-only资源的情况：当前publisher可ensureEntry补标签成员。测试比较兼容catalog与新索引集合，差异须解释/修正，不能让“筛选数/总物品数”口径自相矛盾。
3. 建议新增宿主`apps/server/internal/store/catalog_query_metadata.go`、service与HTTP只读适配及前端zod。端点名字先定正式契约再写调用者。计数从既有投影读取或发布阶段持久聚合，不查询正文或加载整个Catalog到Go内存。
4. 所有结果返回generation/stale/completeness，与页面绑定同一版本；聚合/辅助查询使用WAL事务。命名空间与标签建议也要有明确limit/游标/前缀边界，不能返回无限列表。
5. 当前crossHit只做“命名空间名称包含needle→最大物品数”，不搜索物品名称，忽略ns及高级f。若保留，按此写生产函数对照；若改成跨来源物品命中，要显式记录行为改变、保留f并测试中文/拼音/标签/正则，不能无声替换。
6. 最大数相同的命名空间需稳定tie规则（原代码按原始items首次出现选中）；夹具包括跨页、相同数、空集合、引用物品、重复输出、标签输出、未知配方、同ID不同registry和旧generation。
7. FilterBuilder目前每个条件命中数、最多12命名空间/20标签建议也来自全目录。补对应有界查询，不能删掉功能或把未加载当成0。

**验收：** 统计覆盖完整索引；0与不可用分开；没有body SQL/全Catalog读取；source/registry/历史隔离；实际HTTP夹具经zod通过。既有Go/Node门禁通过。未完成这项时不要移除Provider全目录后声称计数等价。

### H02：补齐按需详情、图标、标签和解析状态（四段已落地，验收待定）

**2026-10-10 第一段落地：** 第1条与第4条已实现，第2条只落到「状态」部分。新增两个只读端点：`GET /api/packs/{packId}/catalog/resources/{keyId}`（固定 generation 的单资源摘要＋完整关系）与 `GET /api/packs/{packId}/catalog/names`（有界批量名称与图标状态，去重后 ≤200 条）。列表页与本端点共用同一段 SQL 列/JOIN/扫描函数和同一个 `catalogResourceSummary`，前端 zod 详情 schema 复用页面 summary 的 `.shape`，键集相等由测试锁定，因此不存在第二份名称回退或摘要实现。资源 ID 与 keyId 严格分开：指定 generation 缺该 key 返回 404 `catalog_key_not_found`，绝不回退到别的 generation 或改查最新目录（由第二次真实发布证明）。图标只报 `ready`（有 `catalog_icons` 行）与 `none`（无行），并原样转发 `mime/width/height/rendererVersion/inputSha256`，不返回字节、不把「没有行」说成「不支持/失败」。未新增 migration、未改 `query_version`、未加依赖，本轮**没有**新增页面调用者。契约与证据入口见[固定版本的资源摘要、批量名称与图标状态契约](../api/catalog-resource-detail.md)。

**2026-10-10 第二段落地：** 第4条的 `viaTag` 匹配证据与标签成员有界分页已实现：`GET /api/packs/{packId}/catalog/tag-members`在固定 generation 内返回单个标签成员的 keyset 分页（按 `sort_key,key_id`，不用 `OFFSET`、不逐页拉取后丢弃、不把整标签成员装进 Go 内存；完整计数仅当 `total=1`）与逐成员证据行（每成员 ≤4 条、整页 ≤1000 行，超预算整次 413 且不返回部分结果）。成员行的显示名/图标沿用第一段同一份 SQL 列、JOIN 与扫描绑定，三层测试各自锁定同 key 在列表页、详情与成员页取值逐字段相同；成员响应有意**不带 `relations`**，因为该读取端口从不加载关系，返回恒空数组会被读成「这个成员没有关系」而非「本次没有问」。`entry_ordinal`与`nested_path`原样转发发布器写入值（当前恒为 `0` 与 `'[]'`），不伪造深层路径；`certainty` 按行转发且不提供过滤参数；`evidence: []` 是「该版本记录了成员但没有定义证据」的已发布事实。证据行的定义身份经 `content_definitions→parse_runs→pack_content_sources` 以 LEFT JOIN 读取，store 层用真实解析链路读回验证而非手工插行。未新增 migration、未改 `query_version`、未加依赖，本轮同样**没有**新增页面调用者。契约与证据入口见[固定版本的标签成员分页与匹配证据契约](../api/catalog-tag-members.md)。

**2026-10-10 第三段落地：** 第2条的图标状态从两态补成三态，方式是把事实真正写进 generation：发布器对渲染失败的 key 多落一行 `catalog_icons(status='missing', reason=<渲染器当时的原因>, source_kind='model', renderer_version=<尝试版本>)`，文件、宽高、mime 与 `input_sha256` 一律为 NULL，也不写 `catalog_icon_inputs`（`store/catalog_generation_repo.go:229-241`；成功行仍在 `:206-228`，两侧引用的渲染器版本取自同一常量 `catalogIconRendererVersion`，`:282`）。落行条件是 `IconStatus=='missing' && IconReason!=""`——没有原因的 missing 只来自手工夹具而不是渲染器，写出去等于把「未记录」伪装成「记录了一个没有原因的失败」；从未尝试渲染的 key（没有 item 模型）继续不落行，所以 `none` 仍然只由「本代没有图标行」推导，读取端口不会替它编造原因。无需新 migration：`reason` 列在 0015 就带 `NOT NULL DEFAULT ''`。两个读取投影（`/catalog/names` 与 `/catalog/tag-members`）各在已有的 `catalog_icons` 连接上多取 `COALESCE(ic.reason,'')`，service DTO 追加 `reason`，web3 的 `catalogIconStatusSchema` 扩为 `ready|missing|none` 并按状态约束负载（ready 必须带齐宽高、mime、64位 SHA 与渲染器版本且**不**带原因；missing 必须带原因与尝试过的版本且不得声称有字节；none 不得携带任何事实），未知状态照旧让整个读取在客户端边界失败而不是被猜近某个值；`reason` 有意保持开放字符串而不是枚举，因为它的取值来自渲染器（今天是 `missing_texture`/`requires_tint`/`unsupported_rotation`/`unsupported_model`），渲染器多一种判定不需要改契约。测试先行落在两处：store 的 `TestCatalogGenerationRecordsIconFailureReasons` 用一次真实发布（成功 key、两种失败原因各一个、从未尝试的 key）断言行的形状、外键完整、`catalog_icon_inputs` 零行、同一 key 在 `ResolveCatalogNames` 与 `ReadCatalogTagMembers` 逐字段一致，并在第二次发布修复其中一个 key 后证明被钉住的旧 generation 仍保留自己那代的失败事实；service 的 `TestCatalogIconStatusReportsOnlyPublishedFacts` 锁定 DTO 键顺序与四个入参分支，并用 `reflect.DeepEqual` 要求两个读取端口的图标映射不得各自演化。两个 HTTP 夹具由 `recordWeb3Fixture` 在 `MPACK_RECORD_WEB3_FIXTURES=1` 下从 live 响应重录，其它运行只逐字段比对，因此夹具无法手工编造、也不能靠改测试通过。本轮**没有**新增页面调用者，未重启或迁移共享服务，也**不回填旧 generation**：此前发布的版本对失败 key 仍读作 `none`，已在契约文档里作为「图标状态的历史不对称」写明。

**2026-10-10 第四段落地：** 第2条的图标字节按 generation 可寻址、可服务。`service/catalog_icon_bytes.go` 的 `recordIconBlobs` 在 `rebuildItemCatalog` **发布 generation 之前**把每个渲染结果写进 `<dataDir>/blobs/<sha1[:2]>/<sha1>`，把内容地址回填到 `store.CatalogIcon` 新增的 `SHA1/Location`，发布器随后经已有的 `registerScopedFile` 落成 `file_objects.sha1` 与一条 `availability='available'` 的 `file_locations`（`store/catalog_generation_repo.go:215`）。顺序是刻意的：先有可读副本、后有指向它的行，反过来只会得到无法服务的行；先写后发布意味着中断只留下孤立 blob（可回收），而不是指向空气的行。**未新增 migration**：`file_objects.sha1` 与 `file_locations(location,availability,verified_at)` 在 0015 就存在，本轮只把本来该填的列填上真值。落点形式由 `blobstore.Store.Location(digest)` 单独提供，`Put/Open/Remove` 与它共用同一份 `^[0-9a-f]{40}$` 校验（此前只校验长度），调用方不再手拼路径，从库里读出的坏值也不会变成越界路径。新增 `store/catalog_query_icon_file.go:ReadCatalogIconFile` 返回**这一代自己登记的**blob 事实（status、mime、宽高、`renderer_version`、`reason`、`file_id/sha256/sha1/size/location/availability`），区分「行不存在」与「key 不存在」，指定版本绝不跟随当前目录；`service.ReadCatalogIconBytes` 在出图前把长度与 SHA-256 跟本代记录逐字节比对，并把四种「没有字节」的事实分开：404 `catalog_key_not_found`（这代没这个 key）、404 `icon_not_recorded`（没有图标行）、404 `icon_failed`（非 ready 行）、404 `icon_bytes_unrecorded`（ready 行但本代未登记落点，正是本轮之前发布的每一代的真实形状），另有 409 `icon_blob_unavailable`（登记了落点而本机文件已不在）与 409 `icon_blob_corrupt`（文件在但指纹不符，或落点不是合法地址）。单个图标超过 1 MiB 时**不登记落点**，只在任务 `warnings` 里说明并继续发布：渲染器只产固定尺寸小 PNG，超过上限说明写入方错了而不是图标大。内容寻址用 SHA-1、完整性判定用 SHA-256，可信指纹只有后者。新端点 `GET /api/packs/{packId}/catalog/resources/{keyId}/icon` 只出字节：`Content-Type` 取该代记录的 mime、`X-Content-Type-Options: nosniff`、`ETag` 就是状态读取里的 `inputSha256`；带 `generation` 时 `Cache-Control: private, max-age=31536000, immutable`（一代的图标行写完不再改），省略时 `private, no-store`。本轮**没有**实现 `If-None-Match`/304，也**没有**新增调用者：工作台仍走旧 `/catalog/icon?itemId=`（旧兼容表 BLOB、无 generation），切图 URL 属 H04。测试先行落在四处：blobstore 的 `TestLocationRecordsThePathPutWrites` 钉住「登记的地址就是 `Put` 写过、`Open` 读回的那个」并拒绝非小写 SHA-1 与带分隔符的坏值；store 的 `TestCatalogIconFileReadReportsTheBlobItsOwnGenerationRecorded` 用两次真实发布证明被钉住的旧 generation 仍报自己那代的 `sha256`，`TestCatalogIconFileReadDistinguishesNoBytesFromNoIcon` 钉住无行与非 ready 行不互换；service 四个用例证明写入先于发布、超限只警告不登记、四种 404 与两种 409 各自独立；httpapi 的 `TestCatalogIconBytesEndpoint` 从 live 响应断言响应头、字节与逐条错误码，并在删掉 blob 文件后拿到 409 而不是空图或「没有图标」。契约见[固定版本的资源摘要、批量名称、图标状态与图标字节契约](../api/catalog-resource-detail.md)，原缺口第 1 条在该文档里标记闭合。

**仍未完成（H02 验收待定）：** 第2条的字节与状态都已落地，但**只对此后新发布的版本生效**：旧 generation 没有 `file_locations` 行，其图标读作 `icon_bytes_unrecorded`；此前发布的失败 key 仍没有行、读作 `none`；两者都不回填。把工作台的图片地址从旧 `/catalog/icon?itemId=` 换到新端点、并按四种「没有字节」的事实分别出话术，属 H04 的页面接线（需当轮授权起共享栈）。发布失败或换代留下的孤立 blob 不在本轮回收，GC 属 FS-07/H07。第3条只保证摘要的 `availability` 与 generation 级 `completeness` 如实透传，没有为每条配方展开正文，也没有 per-resource 的 parse/runtime/诊断字段。第4条只落到「已发布成员与已发布证据」：深层嵌套标签的逐成员证据（真实 `nested_path` 与多条目 `entry_ordinal`）需解析器与发布器一并改造，读取端口仅转发既有事实；成员计数与成员集合仍分属两个端点（`/catalog/tag-suggestions` 的 `members` 只算 `certainty='confirmed'`，`/catalog/tag-members` 的 `total` 算该标签在本 generation 的全部成员行），今天发布器只写 `confirmed` 故两数必然相等但口径不同，差异已写入契约；「某成员属于哪些标签」的反向分页未与本端点共用游标格式。第5条的未结构化提及与确定输入/输出的分开展示都还是缺口（投影里已有 `mention` 角色，读取端口未分离展示）。旧的 `/catalog/icon` 兼容调用未改，新缓存键含 generation 属 H03。

**前置：** 先明确H01的版本与计数契约，再按小步实施本项。

**入口：** `catalog_query_read.go`、`catalog_query.go`、`routes_catalog.go`、`catalog_item_read.go`、`recipeView.ts`、`ItemQuickView`、`RecipeCard`。

1. 给单个物品/标签摘要和有界批量名称补固定generation的读取端口；分清resourceId与keyId，禁止只按ID猜最新key或registry。
2. 给图标读取增加指定generation，沿用catalog_icons的不可变版本；对缺失/不支持/失败返回真实状态，列表不用加载图标字节。旧图标端点兼容调用保留，新的缓存键必须包含generation。
3. 配方摘要提供正确parse/runtime/诊断状态；body按选中key才读。不能对当前页每条配方自动展开所有正文。
4. 关系查询保留slot、alternative、count、certainty；UI需要viaTag时返回可验证的匹配证据，不从路径字符串猜。标签替代成员分页，有界取当前预览需要的成员/名称。
5. 未结构化提及和确定输入/输出分开查询/展示。若做提及索引，在发布/解析阶段生成证据，查询不扫描所有JSON正文。动态配方只给类型/原文/状态，不捏槽位。

**验收：** 同一旧generation的页、名称、关系、标签、原文、图标一致；换包/换语言/新版本不串缓存；未知状态可解释；大标签/高扇出有分页，原始未知字段保留。

### H03：实现前端统一请求、取消和有限缓存（存储层已落地，调用者与验收待定）

**2026-10-10 存储层落地：** 新增 `apps/web3/src/app/catalogRequestStore.ts`（不依赖框架，16 个 Node 用例通过 esbuild 在运行时加载生产模块本体验证，注入时钟与字节度量所以每条预算断言都落在确切数字上）。第2条已实现：同一键的并发读合并为一次请求，每个调用者有独立的释放/取消语义，最后一个等待者离开才真正取消底层请求。第3条按「核对序号」而非「单个 AbortController」实现：`bumpScope` 只推进序号并在投递时拒绝晚响应（`CatalogStaleError`），**不在这里**取消在飞请求，因为同一个键可能还有不关心该 scope 的订阅者，取消会让它一起丢结果；物理取消只发生在确实没有人等待的那一刻。第4条按条目数、字节数与存活时间三个预算同时约束，默认 240 条 / 8MiB / 10 分钟，依据是服务端本轮已定的上界（每页 ≤200 行、批量名称 ≤200 个 ID），单条目数十 KB 量级使 240 条早已越过 8MiB，因此真正生效的是字节预算、条目数只是扇出护栏，而 generation 固定的条目永不变化、TTL 只是内存释放界；淘汰按最近使用（命中即重插），取消后的迟到响应一律不写入缓存（传输层已被告知停止，晚到的正文可能是截断的，图标字节读取正是流式）。第1条由 `readGroup` 实现：各键先读，观察到不同 generation 就把所有键按最后观察到的版本钉住重读一次，第二次仍不一致抛 `CatalogGenerationConflict` 而不是拼接。第5条由 `observe` 的 `{pending|value|error}` 结果联合实现，0 结果走值通道。缓存键把 pack、generation、locale、view 与该读取的完整 parts 逐段长度前缀拼接（parts 按键排序），因此用户可改的包名无法拼出分隔符去借用别的包、别的版本或别的视图的响应。本轮没有组件调用它，第6条一行未动（重建轮询与 content change 处理保持原样），也没有替换任何既有调用链。

**仍未完成（H03 验收待定）：** 第1—5条只在存储层被证明：手册验收里的「快速输入A→B晚A不覆盖B」「切包语言后不显示旧数据」还需页面级调用者与浏览器回归（H04/H05）。`CatalogState.ts/CatalogContext.tsx`、`api/catalogQuery.ts`、`api/http.ts` 本轮未改动，`getWorkbenchSnapshot` 的既有调用未被替换，因此「不作为新链路回退」要到 H06 才算落地。键的构成已支持「定义和图标另按版本/key 缓存」，但按 key 出图的读取端口仍属 H02 剩余（需改发布链路）。预算的内存曲线未在真实包上测量。


**入口：** `CatalogState.ts/CatalogContext.tsx`、`api/catalogQuery.ts`、`api/http.ts`、`contentTaskRefresh.ts`。

建议将控制状态（包、语言、generation、状态/刷新错误）与资源页数据分离。可以新增小型请求存储/Hook文件，不强求某框架。缓存键至少包含pack/generation/locale/完整筛选/排序/方向/页定位；定义和图标另按版本/key缓存。

1. 首次获取控制信息/版本和所需首页；两个请求如果观察到不同版本，明确重试统一，不能拼接。
2. 相同key并发读合并；每个调用者有释放/取消语义，不能一个组件取消就让所有订阅者丢结果。
3. 切包、语言、筛选、页、unmount均取消旧请求并拒绝晚响应；单AbortController不够，还须核对scope与request序号。
4. 缓存必须同时有条目、字节与过期预算；预算选择先记录依据，用小夹具证明淘汰。Promise取消后不得永久占in-flight；不要无界Map或“所有访问过的页都保留”。
5. pending与0结果分开；版本冲突提示重读，预算错误提示收窄，不用完整快照兜底。
6. 保留重建任务轮询、content change和服务重连处理；重读不触发构建，构建不是每次搜索的副作用。

**验收：** 快速输入A→B晚A不覆盖B；切包语言后不显示旧数据；取消/失败可重新请求；有限缓存淘汰；请求合并与订阅释放；不调用getWorkbenchSnapshot作为新链路回退。

### H04：迁移物品列表、搜索和Home/End

**入口：** `ModeIndex.tsx`、`ItemGrid.tsx`、`useItemGridWindow.ts`、`gridKeyboard.ts/useGridKeyboard.ts`、`SourcesPanel.tsx`、`FilterBuilder.tsx`、`StubItemSearch.tsx`、`ItemIdInput.tsx`。

网格要同时减少网络数据与DOM。既有虚拟行仅减少DOM，不证明数据加载有界。先确定窗口/分页交互，保留键盘、焦点、单击速览、右键和R/U热键。

1. 将现有q/ns/f/fmode/sort/dir映射到服务端完整查询；grid显式sort=def，搜索预览可省略sort保留排名。
2. 首页仅请求有限页；向前/后滚动补相邻页并淘汰远页，不能从空数组开始无限append直至全部资源。
3. 前端按服务端顺序显示，不再对当前页排序。过滤改变清cursor并取消旧窗口。
4. Home请求首段；End直接seek=last；方向键跨窗口请求相邻页，选中ID维持稳定。延迟期间不得把当前页末项当整个列表末项。
5. 表格“显示更多”也须有界数据策略，不只是增加DOM cap；展示完整total与全局H01统计。
6. 来源/标签/高级筛选、物品输入框与快捷搜索迁移H01/H02端口。不要删掉中文、拼音、组合搜索或现有类型排序。

**验收：** 与生产搜索/排序对照结果一致，跨页无漏无重，Home/End与键盘连续操作可用；网络记录证明只取需要的页；pending不是“没有物品”；请求异常不下载全目录。

### H05：迁移R/U、速览、配方和物品驱动编辑

**入口：** `ItemQuickView`、`ModeGraph.tsx`、`RecipeCard.tsx`、`recipeView.ts`、`ItemRecipeEditor.tsx`、`chain/ChainView.tsx`、`panels/CatalogPanels.tsx`。

1. 当前选定物品是操作入口，R查output、U查input；加载配方摘要页，再按用户选中配方读body。不要要求用户先在左栏找一份文档。
2. 所需槽位引用名称/图标按H02有限批量读；不能为方便RecipeCard又恢复全量itemById/tagById Maps。
3. 关系跨页、标签替代、重复配方合并、未知/部分/动态状态、钻取路径和方向切换分别测试。
4. body视图缓存按generation/key/revision；更换generation不复用旧配方对象缓存。草稿独立保存，不能切包就丢编辑内容或把旧source套到新版本。
5. 物品驱动草稿保存能力保留；应用真实文件在H10验收，当前不宣称游戏生效。

**验收：** 竹门R/U、无配方物品、高扇出物品、标签输入、部分/未知配方、快速切物品/方向均正确；只有被选中body被读取；不用全量JSON stringify扫描提及。

### H06：切断旧全目录主链路，完成前端接入门槛

H01—H05接口和调用者可先逐项接入，但**此项通过前，不能宣称1.7GB修复或FS-04完成**。

必须检查整个应用，不只ModeIndex。下面命令用于重新枚举当前使用者，输出要逐个处理：

```powershell
rg -n 'useCatalog|catalog\?\.items|catalog\.items|recipesBy|itemById|tagById|unstructuredByMention|getWorkbenchSnapshot|getWorkbenchCatalog' apps/web3/src
```

当前已知使用者至少包括：CatalogContext、ModeIndex、ItemQuickView、ModeGraph、RecipeCard、ItemRecipeEditor、ChainView、CatalogPanels、FilterBuilder、SourcesPanel、StubItemSearch、ItemIdInput；重新搜索还可能更多。迁移后小型有限数据适配Map可以存在，无界全目录Map不行。

Provider常规进入包不再getWorkbenchSnapshot；重建完成、重连和文件变化只失效对应版本/数据，不又下载全量快照。旧端点可暂留显式兼容入口，但不允许被新常规流程调用。不要删API来掩盖调用者，也不要保留自动fallback。

**验收：** 首次进包、搜索、翻页、R/U、速览、配方编辑、切包/语言、刷新、错误恢复的网络记录均无全目录请求；后台worker不构造完整快照；缓存释放/窗口数据有界；功能对照及普通浏览器回归通过。

### H07：完善文件操作、启动恢复与变更登记（目录原语、移动/重命名、删除、启动恢复四段、FS-02正式HTTP契约、契约前置存储/ID寻址端口/service八个方法已落地，HTTP端点、前端调用者、递归与登记扫描及验收待定）

**对应：** FS-01/FS-02；入口Root/Project、Journal、project_files/service、现有folders和导入资产。

顺序为：明确统一授权根/读写类别 → 单层有界目录查询 → 新建文件/目录 → 移动/重命名 → 删除 → 启动恢复/持续清理。每类操作都要操作ID、期望版本、持久意图、可恢复字节与一次变更摄取。

移动需要同时核对源/目标、大小写别名、目标冲突与跨根限制；删除须保留恢复需要的字节和索引tombstone，不能只remove磁盘。目录递归操作先定规模预算与中断恢复，再实现。不要把现有WriteOperation序列化格式原地改坏，新增日志类型/版本与migration并覆盖旧保存恢复。

打开项目不自动开始扫描；启动恢复由明确宿主生命周期入口执行，完成后才放行相关写入。恢复遇外部冲突提供状态，不能一直无限retry或自动覆盖。未确认操作阻止删根/重绑的既有保护必须保留。

**2026-10-11 实施状态（第一段：单个已记录文件的移动/重命名，仅Windows已验证）：** `modules/resourcefs/rename.go`新增**可选**的`RenameJournal`契约（`Rename/PrepareRename/CompleteRename/PendingRenames`）；未实现该半部的宿主journal使`Project.Rename`返回`ErrUnsupported`且不产生任何磁盘改动。意图在动磁盘之前落盘，重开时`Recover`按「先结算写入、再重放移动」的顺序执行：同一来源至多一个未完成操作，源被暂存写入占住的路径要等那次写入判定完才能定论。移动**不携带字节**——`RenameOperation`记`ID/From/To/Revision/Size`，恢复靠比对内容版本号而不是搬运副本；这一条有意偏离上文「可恢复字节」的措辞，因为移动从不修改内容，staging一份副本只会造出第二个可能各自演化的事实。`Root.ApplyRename`按四种磁盘状态判定：两端都在→冲突且两份都不动（选择其一等于销毁意图从未命名的内容）；两端都不在→冲突，恢复不得凭空造内容；只在目标→已完成，核对`Revision`与`Size`后直接确认；只在源→执行移动，移动后仍要求源消失且目标内容相符。目标父目录缺失或不是目录在写意图之前即拒（`renameTargetParent`），否则每次恢复都会重放一个永不能完成的操作。大小写别名分层处理：模块拒绝把文件移向任何已存在的条目（在不区分大小写的文件系统上那是同一个文件，什么都没移动，记录下的移动永远无法被验证为一次），主机拒绝把不同拼写的源写成意图（`project_file_entries UNIQUE(pack_id,root_id,path_key)`一个路径只允许一种拼写）；纯改拼写（`from_key==to_key`且条目`path==op.From`）两层都放行，那正是区分大小写平台上的真实移动。**证据规则：本段只有Windows证据。** 用例跑在NTFS上，`a.json`→`A.json`按别名被拒；在区分大小写的平台上同一请求是一次真移动。下方验收条要求三个平台分别有证据，因此Linux/macOS标为**待验收**，不得由「测试通过」外推。

主机侧`apps/server/internal/store/project_file_rename.go`把意图落进新表`project_file_renames`（migration 0040，`CurrentSchemaVersion` 39→40）。为什么是新表：0035要求每条日志意图只说一个`$.Path`，而移动说两个路径，`project_file_changes`也引用不到移动意图。prepared意图不可修改、不可被重新打开，并像写入意图一样阻止删包、删根与重绑实例目录（`pack_repo.go`两处pending计数同时数两张表）。完成时在一个事务里做五件事且整体可重放：`project_file_entries`按新路径重键（保留`file_id/source_id/mode/modified_at`，`file_objects`与其字节一概不动——删除才需要保留恢复字节，移动本就不产生新内容）；`source_inputs.logical_path`跟着改，否则`PublishFile`那条`i.logical_path=e.path`的连接再也找不到这个文件；旧路径上已被接受的`project_file_parses`行随外键级联退出（它们描述的是「从别处读到的文件」，且0036的`project_file_parse_immutable`禁止原地更新），`parse_runs`/`parse_run_inputs`作为历史保留；仍为`pending`的`project_file_changes.path`跟着改，让现有轮询调度器（它拒绝`event.Path != input.Path`）继续跟得上这个文件；`config_revision+1`并写一条`project.file.moved` outbox事件与Save对称。**两处仍未落地**：`outbox_events`今天没有任何消费者（`delivered_at`从未被写入），该事件只是对称残留而非驱动；已经`indexed`的文件被移动后不会触发重解析——需要一张认识移动的重解析队列（新migration加调度器改造），手册第3条「更新来源/事件与正文一致」到那一步才算补齐。本轮没有新增HTTP端点、也没有为FS-02定任何端点名字：对外契约须先于调用者确定。

**2026-10-11 实施状态（第二段：单个已记录文件的删除与索引tombstone，仅Windows已验证）：** `modules/resourcefs/delete.go`新增**可选**的`DeleteJournal`契约（`Delete/PrepareDelete/CompleteDelete/PendingDeletes`）与`DeleteOperation{ID,Path,Revision,Size,Recovery}`；未实现这半部的宿主journal使`Project.Delete`返回`ErrUnsupported`且不产生任何磁盘改动。`Project.Recover`的次序是「先结算暂存写入、再重放未确认移动、最后重放未确认移除」。与第一段相反，删除**确实带着可恢复字节**，这正面满足了上文「不能只 remove 磁盘」：破坏性动作恰好是一次原子`rename(path → .<base>.resourcefs-<32hex>.deleted)`，把内容挪进同目录内一个内部名字，该名字对`ValidatePath`永远不可寻址（含`.resourcefs-`的片段一律拒）、`List`也跳过它，因此被删内容退出项目视野但仍是这条意图可核验的副本；`FinishDelete`只在journal ack**之后**收集它，收集失败不把已提交的删除说成失败。**暂存用rename而不是copy**：copy会让「journal已ack、副本未删」这个崩溃窗口里两个路径都占着内容，而那正是本包无法判定该保留哪一份的形状；rename之后一个已prepare的意图只剩两种形状，两种都能定论。`PrepareDelete`完全不动磁盘——只观察、核对调用方期望的`Revision`、分配暂存名并在该名字已被占用时先拒（撞名的删除无法被证明）。`ApplyDelete`仍把四种形状各写成一枝（两端都在→冲突且两份都不动；两端都不在→冲突，不凭空造完成；只在暂存名→已完成并核对`Revision`/`Size`；只在源→执行那一次rename且事后仍要求源已消失、暂存内容相符），前两种本包自己的时序造不出来、只有外部改盘能造出来。**证据规则与第一段相同：本段只有Windows证据**，`a.json`→`A.json`在NTFS上按冲突被拒，区分大小写平台上的形状未跑过，验收条的Linux/macOS仍标**待验收**。

主机侧新增`apps/server/internal/store/project_file_delete.go`与migration`0041_project_file_deletes.sql`（`CurrentSchemaVersion`40→41）。这张表**既是意图也是tombstone**：`path/path_key/recovery/revision/size/intent/status/created_at/completed_at`，`status`只有`prepared|complete`且与`completed_at`严格成对，`intent`的五个字段被CHECK逐字段钉成列的镜像，兄弟目录形状由`ValidateDeleteOperation`在每次读出时复验；`UNIQUE(pack_id,root_id,path_key) WHERE status='prepared'`使一个路径至多挂一个未完成的删除；三个触发器在未确认期间阻止删包/删根/重绑实例目录，另有一条禁止删掉`prepared`行（抹掉它等于把挪了位置的字节永久留在一个文件列表从不显示的名字下），加意图不可改、完成后不可重开两条。为什么是新表而不是复用0035或编一条change行：`project_file_changes.operation_id`的外键指向`project_file_operations`，删除意图在那里没有归属；0035的CHECK把`intent.$.Path`钉成`path`，change行也引用不到删除；更根本的是那条序列是**索引工作**，调度器读`status='pending'`的行去打开文件，为一个已不存在的文件开租约是错的。完成时一个事务里做四件事且整体可重放：把该路径仍为`pending`的`project_file_changes`改为`superseded`（不用`SupersedeProjectChange`，它的EXISTS前提随entry一起消失）；删掉`project_file_entries`——它是位置事实，也是generation输入的唯一准入条件（`catalog_generation_repo.go:406-408`要求`resource_indexed=1`**且**该路径在本包当前`instance_dir`的根里有活entry），故删掉它本身就取消了该文件的索引贡献，其`project_file_parses`随外键级联退出；`config_revision+1`并写一条`project.file.deleted`。**`source_inputs`/`pack_content_sources`/`file_objects`/`file_locations`全部保留**：删input会让按`NewScopedID("project-source", packID, rootID+"\x00"+name)`确定性生成的来源行失去归属，之后同一内容再保存会撞主键而不是回到同一个权威；`PublishFile`要求活的entry与`source_inputs(input_no=0, logical_path=e.path)`同时存在、否则`ErrConflict`，所以晚到的解析任务不会让被删文件重新出现在索引里。**跨意图守卫收紧为一处**：`unfinishedPaths`现在同时数`project_file_operations`/`project_file_renames`/`project_file_deletes`三张表，且写入Prepare、移动Prepare、删除Prepare三个入口都调它，于是「一个路径能否接新工作」不再取决于哪个调用方先到。副作用已实测并如实保留：本binary的`Save`在没有0040/0041的库上会失败（它要查一张尚未迁移的表），因此两个既有升级用例改用`seedLegacyProjectFile`以裸SQL播下旧二进制真正留下的行，守卫本身没有削弱也没有加容错。**仍未落地**：`outbox_events`没有任何消费者，`project.file.deleted`与Save/Move同为对称残留；删除被别的文件引用的资源时，引用方的已接受解析要到各自下次重解析才改口（认识移动/删除的重解析队列仍未做）；只有单文件被处理——`Save`仍不建父目录、无递归删除、启动恢复仍无宿主生命周期入口，故`Project.Recover`在生产里还没有调用者；本轮没有新增HTTP端点，`backend-project-filesystem.md`第332行画的`DELETE /api/packs/{packId}/project-files/{entryId}`仍只是待定的正式契约。

**2026-10-11 实施状态（第三段：启动恢复的宿主生命周期入口，仅Windows已验证）：** 本段**不改**`modules/resourcefs`——`Project.Recover`已把「先结算暂存写入、再重放未确认移动、最后重放未确认移除」做完了，缺的是上文第331行的两件事：由一个明确的宿主入口执行它，以及执行期间磁盘不能被同时改。主机侧新增migration`0042_project_file_recovery.sql`（`CurrentSchemaVersion`41→42）与表`project_file_recovery`：一个根目录一条生命周期判定，`status ∈ reconciling|clear|blocked`。**为什么是落库的一张表而不是进程内的一个开关**：`httpapi.NewRouterWithProviders`自己`service.New(db, readers...)`另建实例，进程内的门传不过去，判定必须住在两边共同读到的地方。**没有行＝放行**：升级不能把每个既有包挡在一次从未跑过的恢复之后（`TestProjectFileRecoveryUpgradeFrom41LeavesSavesAdmissible`钉住0041库原地升级后不写任何判定行、原文件仍在、`CheckIntegrity`通过、`Save`照旧被接受）。规则各由一个命名CHECK守住：只有`blocked`必须点名`reason ∈ external_conflict|infrastructure_error`且只有它能带`detail`（≤512字符），`applied`不得超过本次发现的三类意图之和且`reconciling`必须为0。三个计数从一条表级CHECK改成逐列CHECK（`project_file_recovery_writes/renames/deletes`）是实测出来的修正：SQLite按列序求值列约束，负数会先撞上排在后面的`applied`规则，报出的名字就不是真正不可能的那一条。两条触发器：`blocked`判定在这些意图仍pend时不可被删（抹掉结论不是解决问题），判定行的`pack_id/root_id`不可改（一个根目录的当前生命周期状态是被替换，不是被叠加）。门放在且仅放在三个写入意图入口——`Prepare`/`PrepareRename`/`PrepareDelete`在`authorize`之后、`unfinishedPaths`之前查一次判定；顺序有意：先按根目录判定，调用方看到的才是「这个根目录正在恢复」，而不是它自己那条路径上的幻影冲突。读侧（`Pending`/`PendingRenames`/`PendingDeletes`、`Operation`）与`Complete*`、`Project.Recover`一律不受门约束——**一道挡住重放的门会让这个根目录永远无法被修好**。于是`reconciling`以`store.ErrProjectFileRecoveryRequired`拒绝新意图，`blocked`以`resourcefs.ErrRecoveryConflict`拒绝，`clear`或无行放行。`service.API.RecoverProjectFiles(ctx)`是那个入口：它枚举的**不只是**还有意图的根目录，也枚举判定仍未落地的根目录——一次把意图全重放完却没写出结论的pass会留下一个`reconciling`行，若只按意图枚举，该目录就会被一条再也无人复查的判定永久挡住。每根先落`reconciling`再碰磁盘，然后走与普通调用者**同一个**`openBoundProject`（它会重新登记自己即将使用的绑定，故恢复从不在包已不再选择的目录上动手；`OpenProjectFiles`亦改走这条路径，未新增第二份打开逻辑），调`Project.Recover`，**测量**还剩多少未确认意图后写`clear`（`applied = 发现 - 剩余`）或`blocked`+reason/detail；`applied`是量出来的而不是假设的，因为停在冲突的那一轮确实重放了它之前的那些操作。单根失败不中断整轮：一块打不开的盘只是它自己被判`infrastructure_error`，同一次pass里其余根目录照常结算——只有枚举不出意图或写不进结论才作为error返回，`cmd/server`据`log.Fatalf`停在启动阶段而不是带着无人知晓的挂起状态开始服务。调用点在`queue.Recover`之后、task worker／项目文件调度器／HTTP监听之前，至此「打开项目不自动扫描、恢复完成后才放行相关写入」才是对**进程**成立而不是对某个调用者成立。已知限制（如实保留）：本入口今天只挂在进程启动上；若在同一根目录有写入在途时再跑一次pass，`reconciling`/`blocked`的写入会与那次保存交错，判定行本身是唯一的排序手段，启动调用点才是安全上下文。**证据规则与一、二段相同：本段只有Windows证据**，重放三类意图与外部冲突判定都跑在NTFS上，Linux/macOS未跑过，验收条的另两个平台仍标**待验收**。**仍未落地**：共享开发库`%TEMP%\mpack-data`仍是schema39、跑着旧binary，0040/0041/0042都未在它上面应用（起停与迁移需当轮明示），故该入口由调用点与下列套件证明，未经实机重启验证；`Save`仍不建父目录、无递归目录操作、无暂存残留与孤立blob回收（FS-07）、无认识移动/删除的重解析队列、`outbox_events`仍无消费者；FS-02的HTTP契约（`backend-project-filesystem.md`第332行的`DELETE /api/packs/{packId}/project-files/{entryId}`）仍未定名，本轮没有新增端点、也没有为任何端点造调用者。

**2026-10-11 实施状态（第四段：模块侧目录原语——新建目录与有界单层列目录，即上文顺序里排在移动之前的两步，仅Windows已验证）：** `modules/resourcefs/directory.go`新增`Root/Project.CreateDirectory`、`Root/Project.ListDirectory`与`DirectoryPage{Parent,Entries,NextCursor}`。**不落journal、不暂存字节**：空目录没有可恢复的内容，也没有可核对的内容版本，一条持久意图只会声明这次调用已经做完的事，因此新建的结果由后续`List`呈现。这与第一、二段相反（那里可恢复字节是意图成立的条件），也是有意识地偏离上文第327行「每类操作都要……持久意图、可恢复字节」的措辞，理由与第一段对移动的处理同源：不在没有需要保护的事实之处制造第二份事实。`CreateDirectory`在动磁盘之前按固定次序拒：`ValidatePath`→写策略（`ErrReadOnly`，**先于父目录是否存在**，被排除在可写区域之外的调用方不该听到一条它本无权重试的路径事实）→父目录必须是本根内真实存在的目录（缺失、普通文件、reparse point一律`ErrPath`）→`check`复验每一级前缀→目标已被占用则`ErrConflict`（文件与目录同等：请求造目录却撞上已有内容，是要调用方做的决定，不是可以代答的成功）→恰好一次`Mkdir`。**一次调用只建一层**：`top/deeper/deeperstill`在`deeper`缺失时被拒且不留中间目录，与`Save`从不创建父目录是同一条规则；递归等上文第329行的规模预算与中断恢复先定下来。`Root.Mkdir`原先是绕过这些判定的`os.Root.Mkdir`直通，现改为`CreateDirectory`的薄封装，于是「一个目录如何出现」在本包内只剩一个权威：三个既有`Mkdir`用例仍然通过，而它对缺失父目录改报`ErrPath`、对已存在改报`ErrConflict`，不再漏出平台errno。`ListDirectory`与`List`共用同一个读取者（`listLevel`），因此分页不可能与列目录对「哪些名字可寻址」给出不同答案，`.resourcefs-`暂存名同样被隐藏；页大小默认200、上限500，越界请求按`Project.Query`既有约定报`ErrPath`而**不新增sentinel**（本包已把「这条请求不予执行」统一说成`ErrPath`，再造一个只会把一次拒绝裂成两类，`errors.go`未改，`ErrInvalidArgument`本轮明确没有加）；cursor是一个名字而不是路径（含`/`、`..`、尾随空格或`.resourcefs-`一律`ErrPath`），窗口从严格大于cursor处开始，取尽即不再给cursor，且页内容复制后不再持有整层数组。**有界的是响应而不是扫描**：`os.Root`没有可seek的目录游标，一页仍要读一层一次，这一点如实记为未落地。父目录是文件或缺失时报`ErrPath`而不是平台errno，因为两台机器会用两个词说同一件事。**证据规则与前三段相同：本段只有Windows证据**，13条目录用例0 skip，其中符号链接父目录走本包的`makeDirectoryLink`helper（该进程无建符号链接特权，裸`os.Symlink`会被拒从而让这条用例skip而非真的测到，改用junction后才成立）；Linux/macOS（区分大小写、`ValidatePath`不拦`CON`）未跑过，验收条的另两个平台仍标**待验收**。**仍未落地**：主机侧一个调用者也没有——没有目录的journal半部、没有migration（`project_file_entries`要求`file_id`，空目录在库里尚无表示；`CurrentSchemaVersion`仍为42）、没有service方法、没有HTTP端点，FS-02第329行画的`POST /api/packs/{packId}/project-files`必须先成为正式契约才允许有调用者；`Rename`/`Delete`仍不认识目录；递归目录操作、暂存残留与孤立blob回收（FS-07）、认识移动/删除的重解析队列、`outbox_events`消费者全部未做。

**2026-10-11 实施状态（第五段：FS-02的正式HTTP契约，纯文档段、代码零改动）：** 按「端点名字先定正式契约再写调用者」，[项目文件读写与变更序列契约](../api/project-files.md) 把完整方案第327—332行与第336行的项目文件候选路径定成八条端点（一层列表、元信息、取字节、创建、保存、移动、删除、变更序列轮询），并在 `docs/active/api/contract.md` 顶部登记指针段（standards §8.1）。契约的承重事实全部来自核对而不是设想：一个包只有一个已绑定根（`service/project_files.go:16,45`，每次取文件能力都要重新登记绑定），所以草案第327行的 `rootId=` 参数被取消——多一个入参只是给调用方一次指向别的目录的机会。条目寻址今天做不到：`project_file_entries` 主键是 `(pack_id,root_id,path)`、没有任何 ID 列，目录在库里根本没有行（`0035:11-23`；生产只有 `project_file_journal.go:251` 与 `project_file_rename.go:210` 两处写它，两处都必须带 `file_id`），因此契约要求一次新 migration 加 `entry_id`（`NewScopedID("pfile", …)`，首次登记时铸造、移动不改写、删除后永不复用）与目录表 `project_file_directories`，而**不是**放开 `file_id NOT NULL … RESTRICT`——那条「每行都指向一份真实字节」的不变量是blob回收与完整性判定的依据。期望修订的传输形式定为**带英文双引号的64位小写十六进制内容指纹**：项目文件没有整数 revision（`file_objects.sha256 CHECK(length=64)`、意图表 `revision TEXT CHECK(length=64 AND lower)`，模块把 `expected` 当不透明串比较），而本项目已把 `ETag` 设成内容指纹（`routes_catalog.go:75`）；这与 standards §3.5 示例的 `If-Match: "3"` 是有意差异，同一头部、同一引号形式、同一412，只是不透明值的内容是指纹，差异写在契约里而不是留给实现时临场决定；`parseIfMatch`（`httpapi.go:182-192`）保持整数版，另加十六进制版，两套语义都留着。幂等沿用 §3.4 与既有实现体：`Idempotency-Key` 就是意图 ID（`0035:26` 的 1—128 字符，作用域 `(pack,root)`），首次/同载荷重放/异载荷冲突三段已经在 `Save`/`Rename`/`Delete` 里写好（`project.go:208-216` 及其同形两例）；目录创建是唯一例外——它刻意不落恢复意图，幂等记录因此落在目录表自己的 `origin_key`+`payload_sha256` 上。四种磁盘形状各自的对外结论、`ErrConflict` 这一类哨兵必须由宿主按「这次调用有没有带期望修订」的位置区分（同一错误对象承载「名字已被占」与「内容已变」两种事实）、`ErrProjectFileRecoveryRequired` → 409 且今天只有重启能清除，都逐条进了契约的错误表；形状错误按 §5.1/D-3 拆成 400 与 422 两档，判据是 service 在进模块之前先调**同一个**导出的 `resourcefs.ValidatePath`（`path.go:11`）自判一次，共享判定函数使这不是两套规则而是同一条规则的两次调用时刻。**`outbox_events` 的定性由「待查」改为「已核实的残留」**：`0002:298-312` 建表，本领域三个写入点是 `journal.go:249`／`rename.go:219`／`delete.go:155`（都经 `AddOutbox`，`pack_repo.go:444-451`）；生产代码零 SELECT、UPDATE、DELETE——`FROM outbox_events` 在 Go 里出现7次且全在5份测试文件中，`delivered_at` 在整个 Go 代码树出现**0**次（只有 `0002:309` 的列与 `:312` 的索引），因此它从未被写过也从未被读过。契约既不删除这些插入，也不新增投递器——那同时牵动 0002 的这张表、9 个生产文件里的17处写入（15处 `AddOutbox` 加 `content_repo.go:89`、`mod_content_repo.go:45` 两条直接 INSERT）、5 份测试里的7条读取，以及 `backend-architecture.md` 第399行那台仍在描述理想投递器的 dispatcher，是一个独立决定，连同这些行持续累积的清理责任一起登记为 FS-07 收尾项；对外「知道发生了什么」的唯一机制是 `GET …/project-files/changes`，它把已实现但零调用者的 `ListProjectFileChanges` 暴露出来，游标按 §3.3 定名 `cursor`（不采用草案第336行的 `afterSequence=`），store 内部上限200由 service 挡在前面并守 §3.3 的默认20／上限100与D-15。本段的证据是**文档与事实核对**：本轮没有新增端点、没有 `routes_project_files.go`、没有 service 方法、没有 migration、`CurrentSchemaVersion` 仍为42、`apps/web3` 一行未动、也没有任何调用者——契约先发布的意义正是让实现段有唯一准绳。已知缺口按事实列七条，第一条最关键：既有文件与既有目录没有 ID，在登记扫描落地前**只能列出、不能按 ID 写**，契约明确拒绝「改成按路径写」的临时绕法，因为那会把路径塞进路由并让 ID 稳定性失去意义。另有一处文档冲突被登记而非擅自统一：`errors.md` 把 `idempotency_conflict` 放在409，standards §3.4／§6.2 与既有代码（`httpapi.go:273-274`、`:298-299`）都是422，契约按422定，纠正 `errors.md` 那行文本属后续独立动作。**仍未落地**：契约「实现本契约所需的改动」那 7 条编号项全部未动（新 migration 的目录表与 `entry_id`、`DirectoryPage` 带出整层计数以填满 `total`、目录创建的成功登记与 `origin_key` 重放、`ListProjectFileChanges` 的 pending 计数、八个 service 方法、`routes_project_files.go` 加十六进制指纹版 `parseIfMatch`、web3 的 zod 与契约测试）；递归目录操作、目录级批次意图、暂存残留与孤立blob回收（FS-07）、认识移动/删除的重解析队列、恢复入口的再入与可见性、Linux/macOS 证据与共享库迁移全部照旧。

**2026-10-11 实施状态（第六段：把契约的前置存储补齐——migration 0043、整层计数、pending 计数；无端点、无调用者）：** 本段只做契约「实现本契约所需的改动」第 1、2、4 条，第 5—7 条仍不动，因此八个端点、`routes_project_files.go`、service 方法与 `apps/web3` 的调用者依然一个都没有。新增 `apps/server/internal/store/migrations/0043_project_file_directory_identity.sql`（55 行）：目录表 `project_file_directories` 八列（`pack_id`/`root_id`/`id`/`path`/`path_key`/可空 `origin_key`/可空 `payload_sha256`/`created_at`）带 `CHECK(length(id) BETWEEN 1 AND 128)`、主键 `(pack_id,root_id,id)`、`UNIQUE(pack_id,root_id,path_key)`、外键指向 `project_roots` 并 `ON DELETE CASCADE`（`:7-21`）；路径互斥写成**双向四个触发器**（`:26-37`）——目录插入与目录改路径都要撞得过文件条目，文件插入与文件改路径也要撞得过目录，`UPDATE OF path,path_key` 一起纳入是因为移动就是一次路径变更，只挡 INSERT 等于给移动留了一条绕过同一条规则的缝；目录身份不可变只冻 `id`/`root_id`/`pack_id` 三列（`:40-41`），`path`/`path_key` 必须可改，否则移动无处落——这正是「ID 稳定、路径可变」的存储表达；未决意图阻止清理是一条 `BEFORE DELETE`（`:44-46`，按 `(pack_id,root_id,path_key)` 找 `status='prepared'` 的意图），实现契约第 1 条末句的保留策略。文件侧 `ALTER TABLE project_file_entries ADD COLUMN entry_id TEXT`（`:48`）＋部分唯一索引 `WHERE entry_id IS NOT NULL`（`:49`）＋`BEFORE UPDATE OF entry_id` 不可变触发器（`:53-55`）。`CurrentSchemaVersion` 42→43（`store.go:41`），`migration_test.go` 的 `MAX(version)` 与 `COUNT(*)` 两处断言都读这个常量，因此没有测试号需要跟着改。**两处对契约措辞的有意偏离必须登记**：一是契约说 `entry_id` 的触发器「形状照 `0035:63`」，而 `0035:63` 无条件，实现加了 `WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`——SQLite 在迁移里算不出 sha256，既有行只能带 `NULL` 升级，无条件触发器会让后续那次「把 `NULL` 填成正式 ID」的登记扫描被自己的约束拒绝；二是 `UNIQUE(pack_id,root_id,entry_id)` 用部分唯一索引而不是表级约束，因为 `ALTER TABLE` 加不了表级唯一约束，而 `0015:14` 已经是同一个先例。第 2 条落地为 `DirectoryPage.Total`（`directory.go:30-35`、赋值 `:166` 取同一次扫描的整层长度，不是第二次扫描；与 `Query` 的可选 `*int` total 有意不同：整层本来就扫过，所以这里的计数恒在）；第 4 条落地为 `CountPendingProjectFileChanges`（`project_file_journal.go:398-415`，只计 `status='pending'`、按包作用域、无游标，空包名 `ErrInvalidArgument`，未知包回 0 与既有序列读取同形）。**本段测到的三条存储事实值得单独留下**：`RegisterProjectRoot` 拒绝任何不等于该包已绑定 `instance_dir` 的目录（`project_file_journal.go:38`），所以「一个包多个根」在这套 API 下写不出来，测试里的第二个根是直接 `INSERT INTO project_roots` 得到的——每根作用域是表的深度，不是服务的能力；`project_roots` 的 `UNIQUE(pack_id,directory)` 意味着第二个根必须是第二个目录；`project_file_changes.status='indexed'` 在生产代码里**没有任何写入点**（只有默认 `pending`、删除与解析路径写 `superseded`），这坐实了「认识移动/删除的再索引队列不存在」那条缺口。测试先行仍是红→绿两次：`project_file_directory_identity_test.go` 11 条 + `project_file_changes_pending_count_test.go` 1 条 + 模块 `TestListDirectoryTotalCountsTheWholeLevelInOnePass`，迁移前的红分别是 `no such table: project_file_directories` 与 `first.Total undefined`。回归：后端无缓存 `go test -count=1 -p 1 ./...` 13 个包 ok、独立模块 `GOWORK=off go test -count=1 -p 1 ./...` 全绿、`gofmt`/`go vet` 干净；`-race` 本机不可用（cgo 需 gcc），本段不声称竞态证据。**上一段与第四段里的四句快照被本段取代**：`CurrentSchemaVersion` 不再为 42、`DirectoryPage` 不再只有三个字段、契约的 7 条编号项不再「全部未动」，第五段那句「目录在库里根本没有行、`project_file_entries` 没有任何 ID 列」说的是 0043 之前的库——今天目录表已存在但 0 行、`entry_id` 列已加但全为 `NULL`，所以「既有内容没有可用 ID」这条结论仍然成立，只是它的成因从「没有列」变成了「列还没被填」；`directory.go` 因新增注释与字段整体下移 6 行，凡引用其行号处（含本文与 `project-files.md`）已按原文逐条重新核对。**仍未落地**：既有文件与既有目录仍没有 ID（`entry_id` 全为 `NULL`、目录表为空），登记扫描、目录递归（规模预算与中断中段恢复先定）、目录级批次意图、创建成功后的原子登记与 `origin_key` 重放、八个 service 方法、`routes_project_files.go` 与十六进制版 `parseIfMatch`、web3 的 zod 与契约测试、FS-07 的暂存残留与孤立 blob 回收、`outbox_events` 消费者、`errors.md` 里 `idempotency_conflict` 那行的 409→422 纠正全部未做。共享开发库仍是 schema 版本 39，0040/0041/0042/0043 四条迁移都**未应用**——本段没有起停 `scripts/dev.ps1`/`dev-stop.ps1`、没有触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储回归与文档门禁证明，而不是由任何运行时行为证明；Linux/macOS 同样没有证据。

**2026-10-11 实施状态（第七段·上：ID 寻址与目录登记端口，外加「写入完成时铸造」这一半；无端点、无 service 方法、无调用者）：** 本段只补契约前置第 1 条剩下的那半句「首次登记时按本文规则铸造」，并落下寻址与登记端口；第 5—7 条仍不动。**没有新增迁移**——0043 的形状本来就够用，缺的是把 ID 真的写进去的人。铸造点选在写入完成那一句 upsert 里（`project_file_journal.go:251`），冲突分支写 `entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`：这一句同时满足三件事——改写只换内容版本不换身份、0043:54 那条「铸过就不许改」的触发器不被违反（`WHEN OLD.entry_id IS NOT NULL` 只放行走空值那一次）、一条扫描还没触及的旧行会在它下次被写入时自愈。移动那处（`project_file_rename.go:210`）**不**铸造，它把 `:58` 读到的原行 ID 原样带过新路径，原行没有 ID 就仍写 `NULL`（`nilIfEmpty`）——一次移动顺手造身份，等于让「未登记」这个事实悄悄变成「已登记」。ID 规则也在此定稿并写回契约：文件侧 `pfile` 掺入**首次登记那一刻**的 `revision`（`project_file_identity.go:56`），理由只有一个——同位置删掉再用不同字节重建必须得到新 ID，而不是让客户端拿着一个指向已消失字节的旧 ID；目录侧 `pdir` 只掺 `root+path`（`:62`，导出为 `NewProjectFileDirectoryID`），因为目录没有字节可指，也就没有版本可掺，同时让 `POST` 与将来的登记扫描共用一个函数。端口五个：`ProjectFileEntryByID`（`:87`）、`ProjectFileDirectoryByID`（`:116`）、`ProjectFileDirectoryByPath`（`:127`，按折叠过的 `path_key` 命中并报回存储时拼写）、`RegisterProjectFileDirectory`（`:140`，同键同载荷即重放返回原行，同键异载荷冲突，一个键指向两行按歧义拒绝，路径被文件占位映射成 `ErrProjectFileDirectoryConflict` 而不是把驱动消息透出去）、`ProjectFileIdentitiesByPaths`（`:249`，一页两条查询、上限 500 条路径、按请求拼写作键）；四个哨兵把 `ErrNotFound`/`ErrConflict` 分包成 service 将来能直接翻译成 404/409/410 的形状。**本段测出来的四条事实值得单独留下**：一，`indexed` 不能用手工插入的解析行来证明——0036 的 `project_file_parse_input_guard` 会连 `parse_run_inputs` 一起查，手造的假权威直接被拒（红是 `constraint failed: project parse input mismatch (1811)`），测试因此改用真实发布器 `newProjectParseFixture`+`PublishFile`，这条错误的教训是「不要在身份测试里造第二套解析台账」；二，移动只把 `status='pending'` 的变更行改到新路径（`project_file_rename.go:200`），所以 `operationId` 的含义是「本路径最新那条变更行背后的意图」，早已作废的行不会冒充新位置上的写入意图；三，`project_file_directories` 在生产里唯一的 INSERT 就是 `RegisterProjectFileDirectory` 内部那一条（`:183`），而这方法**零调用者**，所以表仍为 0 行——登记端口不等于登记已经发生；四，删除把携带 ID 的条目行一起删掉（`project_file_delete.go:147`），0041 的删除意图按 `path`/`path_key` 记账不认 ID，因此契约承诺的 410 `project_file_gone` 今天**不可达**，这一条作为第 8 条已知缺口写进契约，并要求在写 service 之前定夺（补一份 ID 备忘，或把 410 并进 404），不许在实现段用「按路径查 tombstone」硬凑，因为 service 手里只有 ID。顺带更正两处文档欠账：`outbox_events` 在本领域的写入点是**四处**不是三处（漏了 `project_file_parse.go:129` 的 `project_file_parsed`），以及 `ProjectFileDirectoryByPath` 原本自加的长度上限被去掉——0043 对目录路径只要求 `length(path)>0`，登记得了却查不回是一个假约束。测试先行照旧两轮：`project_file_identity_test.go` 12 条，首红是 `TestWriteCompletionMintsTheEntryIDOnce` 读到 `entry_id` 为空——那句断言报的就是「这个路径与内容版本本该铸出某个 ID」，因为当时两条写入路径都还没有这一列；次红是上述 0036 守卫与 `Save` 不会创建父目录导致的 `openat …tmp: system cannot find the path`。**这两红的日志当时没有单独留在盘上**，只作为会话内观测记下，本段留在盘上的失败原件是脚本自己的四处：`gofmt` 那道沿用第六段那个把仓库相对路径拼进 `cd apps/server` 之后子目录的老 bug（`h07g7a-gofmt-broken-first-attempt.txt`，4 条 `GetFileAttributesEx … cannot find the path`、exit=2），以及「说的必须是现在的真话」那道新写的文档门禁跑六遍里的三遍红（第一遍把 `AddOutbox` 按整个 store 包数却要求 4，实测 6 行＝本领域 4 处 + `mod_repo.go:355` 的 pack_lock + `pack_repo.go:444` 方法定义行——这一遍的日志被后一遍覆盖，没留下，按事实登记为一次疏失；第二遍把裸串 `07:21` 当成陈旧说法禁止，而契约有权在记录「07:21 是错宣称」时留下这个串，于是断言改成只禁止完整日期形态，红原件留在 `h07g7a-doc-anchors-red-timestamp-assertion.txt`；第三遍是收尾重测才抓到的：只禁止完整日期形态仍然过宽，因为它照样拒绝那些记录这次更正本身的句子，断言再收紧成「每一处出现都必须在那一行里被推翻」并把检查的文件从 3 份增到 5 份，红原件留在 `h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt`，绿为 43 条锚点全部命中）；第四处不在门禁里而在收尾脚本自己：它把 `state.json` 里的字符串状态 `task.verification` 当数组 push，在两处 HANDOFF 措辞纠正落盘之后、写 `state.json` 之前抛异常而死（`h07g7a-close-first-attempt-crashed.txt`），那一跑没碰 `state.json`、没碰两份指纹记录、也没碰台账，push 删掉（每段的验收结论本来就走 `task.evidence` 四条）、两句纠正按原锚点还原之后重跑，收尾记录才是第二次运行的产物。四处都是**改脚本而不是放松断言**，且第二、第三处正是本段自己刚写下的那个错：文档里那句 07:21 既不是任何实测写入时刻也不是任何门禁时刻，已按 mtime 全部改成本来存在的 07:14（`project_file_journal.go` 07:14:21、`project_file_rename.go` 07:14:42、`project_file_identity.go` 07:29:49 是注释更正、进度条目 07:33:50）。回归：后端 `go build`/`go vet` 干净、无缓存 `go test -count=1 -p 1 ./...` 13 个包 ok（`internal/store` 38.2s）、独立模块 `GOWORK=off go test`+`vet` 全绿、两个 Go 模块 `go mod verify` 均 `all modules verified`、`gofmt -l` 对四个改动文件无输出、`apps/web3` 契约测试 130/130 且 `tsc --noEmit` 与生产构建通过（第一次采集 7.38s，带退出标记的重跑 7.06s，留在盘上的是后一份）；`-race` 本机不可用（cgo 需 gcc），本段不声称竞态证据。台账 `h07g7a-gates-summary.txt`／`.json` 共 **25 行＝22 行命令（16 道 pass/fail 门禁全部 exit=0、2 行快照、4 行保留的脚本自身失败）＋3 行按已落盘记录求值的断言**，命令日志的采集时刻从 07:35:34 延伸到 08:26:09（07:46:06 之前是第一批命令，08:11:40 与 08:12:01 是文档门禁在收尾重测里的一红一绿，08:26:09 是收尾脚本第一次崩溃的 console 被归档的时刻），每一行按自己的落盘时刻登记而不是并成一个窗口，这一轮不像前几轮那样由一份电池一次性跑出，而是一道一道命令分开执行、日志由 `h07g7a-gates-summary.mjs` 从盘上重读再汇编，所以每行的 `detail` 都是从日志本身解析出来的而不是手抄的；有五道门禁第一次采集时没带退出标记，在 07:42—07:45 重跑了一遍补上标记，重跑前逐字节不变的证据是记录器随后又跑了一遍、2389＋233 个源码哈希与第一份记录**差异 0**。**上一段的两句被本段取代**：第六段那句「既有文件的 `entry_id` 全是 `NULL`」今天只对 07:14 之前登记过的行成立，此后写过或新建的文件都有 ID；契约「已知缺口」第 1 条的成因也从「没有列／列没被填」收窄成「登记扫描尚未实现（旧行与既有目录）＋端口零调用者」。本轮两处插入推了行号：`project_file_journal.go` 在 `:232` 之后 +4、`project_file_rename.go` 在 `:208` 之后 +2，契约与本手册引用处已按现状重新核对（`:236`/`:253`/`:354-358`/`:362-380`/`:390-399` 与 `:210`/`:221`）。**仍未落地**：登记扫描（读磁盘、用这两个生成器铸 ID、落两张表、不动字节、不宣称已解析）、八个 service 方法（前置第 5 条）、`routes_project_files.go` 与十六进制版 `parseIfMatch`、web3 的 zod 与契约测试、目录递归、目录级批次意图、FS-07 的暂存残留与孤立 blob 回收与 `outbox_events` 消费者、`errors.md` 里 `idempotency_conflict` 那行的 409→422 纠正。共享开发库仍是 schema 版本 39，0040/0041/0042/0043 四条迁移**未应用**——本段没有起停 `scripts/dev.ps1`/`dev-stop.ps1`、没有触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），因此这一段由存储回归与文档门禁证明，不由任何运行时行为证明；Linux/macOS 同样没有证据。本段收尾已落盘：`state.json` 的 checkpoint 是 `cp-2026-10-11-h07-entry-identity-ports`，逐项重测的 **37 条断言／0 条失败**记在 `../tests/evidence/resourcefs-2026-10-11/h07g7a-post-checkpoint-verification.json`，而这一段收尾**不可重复执行**——两处 HANDOFF 措辞纠正的一次性锚点与 `repository.structure` 那句改口都会在第二遍把断言打红（这一点用打桩的 `fs.writeFileSync` 实测过：第二遍拒绝写 `state.json`，`state.json` 与 `HANDOFF.md` 逐字节未变）。

**2026-10-11 实施状态（第七段·下之一：契约「已知缺口」第 8 条定夺，迁移 0044 把退役身份记上 tombstone；无端点、无 service 方法、无调用者）：** 本段做一件上一段明确禁止拖到实现段再临场决定的事——定夺 410 `project_file_gone` 的落点。取「保留 410」，理由只有一条：那个状态码已经写进契约的错误表并被前端契约引用，把它并进 404 是拿一个**已发布的语义**去迁就实现缺口。落法是给删除自己留下的那条记录补上身份，而不是新建一张会与它漂移的表——`0041:7` 本来就写着删除意图表「doubles as the tombstone record」。新迁移 `apps/server/internal/store/migrations/0044_project_file_delete_entry_identity.sql` 只做三件事：可空 `entry_id`（`:7`，named CHECK 长度 1—128，形状照 `0043:48`）、一条**故意不唯一**的查找索引 `(pack_id,root_id,entry_id,created_at,id)`（`:12`）、写一次不可改的触发器（`:15-17`，与 `0043:53-55` 同一条「只放行 `NULL`→值」例外）。索引不唯一不是妥协而是本轮测出的规则后果：`projectFileEntryID` 掺的是路径与**首次登记那一刻**的内容版本，同一路径删掉再用**逐字节相同**的内容重建，两个输入都没变，于是同一个 ID 合法地第二次出现，两次合法删除必须各留一行——回归 `TestIdenticalRecreationAfterDeleteReturnsTheSameEntryID` 钉住它并断言查找报最新那条。**因此 410 的判据必须是有序的**：先查活条目，查不到才查 tombstone；顺序反了就把一个还活着的条目报成已消失。写入点在 `FinishDelete`：条目行删掉（`store/project_file_delete.go:147`）之后、同一事务里把 `:128` 从 `entryAt` 读到的 ID 以 `entry_id=COALESCE(entry_id,?)` 写上（`:161`），`nilIfEmpty` 保证登记于铸造落地之前的行不会在被删除那一刻凭空获得身份。读端口 `Repository.ProjectFileGoneByEntryID`（`store/project_file_identity.go:326`，记录类型 `:316`）只认 `status='complete'`、`ORDER BY created_at DESC,id DESC LIMIT 1`。`CurrentSchemaVersion` 由 43 推到 44（`store.go:41`），当前代码 schema 44、实测 0001—0044 连续无缺号、44 个文件、本轮新增 1 条；`migration_test` 的 `MAX(version)` 与 `COUNT(*)` 两处断言读的就是这个常量，没有测试号要跟着改。保留策略沿用 0041 自己写明的两条：未决意图不许擦掉（`0041:45-47`），已完成的 tombstone 随根目录级联退出——根都没了就没有 ID 空间可回答 410，本段不新增任何清理任务。测试先行有可复现的红：`project_file_delete_identity_test.go` 四条先败在 `f.repo.ProjectFileGoneByEntryID undefined`（`../tests/evidence/resourcefs-2026-10-11/h07g7b-store-red.txt`、exit=1），实现后 4/4 `--- PASS`、0 FAIL、0 SKIP，`internal/store` 全量 44.046s ok。回归：`gofmt -l` 对 4 个改动 Go 文件无输出、`go build` 与 `go vet ./...` 无输出、后端无缓存 `go test -count=1 -p 1 ./...` 13 个包 ok、独立模块 `GOWORK=off` 测试与 `vet` 全绿、vendored matcher 测试与 `vet` 全绿、两个 Go 模块 `go mod verify` 皆 `all modules verified`、`apps/web3` 契约测试 130/130 且 `tsc --noEmit` 与生产构建（7.35s）通过——本段一行前端代码未动，这三道是全量纪律。台账 `h07g7b-gates-summary.txt`／`.json` 共 **25 行＝22 行带日志的命令（16 道 pass/fail 全部 `exit=0`、2 行快照、4 行保留的失败原件——test-first 那道红与文档门禁自己的三遍红，四处过宽的断言全部改的是检查本身而不是放松它）＋3 行按已落盘记录求值的断言**，那 22 份日志的落盘时刻由台账逐行登记（起点实测 08:40:59，最后落盘的是文档门禁自己那份绿日志，本段不把窗口并成一个数）；源码指纹后端 **2391**／前端 **233** 个文件：相对上一段 `h07g7a`（2389）新增 2（0044 与它的测试）＋改动 3（`store.go`/`project_file_delete.go`/`project_file_identity.go`）＝恰好本轮声明的 5 个文件，相对长程基线 `h02d-icon-bytes`（2367）新增 24＋改动 9、其余 2358 逐字节未变，解释不了的 28 条（改动 8＋新增 20）逐条归属到**具名**的更早一轮，而且认领的那一轮自己的记录里必须真的持有该路径的哈希，归属不了 0 条，前端相对两份基线的改动／新增／移除全为 0。**对外仍然到不了 410**：这个端口在生产里零调用者，八个端点、`routes_project_files.go`、service 方法与 `apps/web3` 的调用者一条都没多，前置第 5—7 条仍是下一步的唯一路径。**上一段的两句被本段取代**：第七段·上那句「契约承诺的 410 今天不可达」现在只对传输层成立，存储侧已到；契约「已知缺口」第 8 条从「待定夺」改为「已定夺并落地」。`h07g7a-doc-anchors.mjs` 里那条 `const CurrentSchemaVersion = 43` 的锚点按它捕获时刻的意思保留不动（它是那一份日志的产出物，改它会让脚本与自己留下的记录不一致），本段的门禁是新写的 `h07g7b-doc-anchors.mjs`。共享开发库仍是 schema 版本 **39**，0040—0044 五条迁移**未应用**——本段没有起停 `scripts/dev.ps1`/`dev-stop.ps1`、没有触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），因此这一段由存储回归与文档门禁证明，不由任何运行时行为证明；`-race` 本机不可用（cgo 需 gcc），本段不声称竞态证据；Linux/macOS 同样没有证据。收尾脚本自己红了五遍才写下去，五遍红的都是它自己的测量：把长程基线遗留的归属依据手抄成两轮记录（28 条里 20 条无人认领，改成除本轮之外的全部后端指纹记录，并要求认领的那一轮自己持有该路径的哈希、报告里点名是哪一轮）、取退出码时读到日志里被某条断言引用的那句 `exit=0`（改成只认独占一行且取最后一处的 `exit=N` 标记）、把两个代码文件各自的落盘分钟记串了位（按盘实测改正，08:41:55 是 `project_file_delete.go`、08:42:12 是 `project_file_identity.go`，而 08:42:31 属于它的测试，四个分钟因此变成五个）、要求五份文档都晚于那个时钟读数（API 契约 08:51:42 写在读数之前，改按两种时刻分别衡量：四份接力文档晚于读数，契约晚于它描述的那批代码而早于读数）、以及用 `\w+` 去切 porcelain 的状态列（切不掉未跟踪条目的 `??`，本段自己的迁移、测试与报告被说成外人；改成按固定宽度切列，两边同一个函数）。每一次拒绝都发生在写 `state.json` 之前，状态文件没有被半写过。按疏失登记：五份失败记录同名、后一遍覆盖前一遍，盘上只剩最后一遍的完整断言表，控制台日志同样被覆盖了五次。最终那一遍 41 条断言 0 败（`h07g7b-close-console.txt`、exit=0）。

**2026-10-11 实施状态（第七段·下之二：契约前置第 5 条——service 的八个项目文件方法；无端点、无前端调用者）：** 本段只做契约「实现本契约所需的改动」第 5 条，第 6、7 条不动：不新增路由文件、`httpapi.go` 的 `newRouter` 注册列表未变、`writeHTTPError` 的大 switch 未加任何 case、`apps/web3` 无调用者。八个方法落在 `apps/server/internal/service/project_file_service.go`（`ListProjectFiles`/`GetProjectFile`/`ReadProjectFileContent`/`CreateProjectFile`/`SaveProjectFile`/`MoveProjectFile`/`DeleteProjectFile`/`ListProjectFileChanges`），四个写入方法各多回一个 `reused bool` 留给 handler 注进响应体；回归是 `project_file_service_test.go` 的 8 条。store 侧为它们补了四个字段与端口（`ProjectFileEntryRecord.Size`、`ProjectFileChangeRecord.CreatedAt`、导出的 `ProjectFileJournal.UnfinishedPathsOn` 与 `Repository.ProjectFileDirectoryByOrigin`），回归 5 条在 `store/project_file_service_ports_test.go`。**判定的分工是这一段的全部设计**：`projectFileFailure` 只翻不需要额外事实的哨兵（`ErrTooLarge`→413、`ErrReadOnly`→403、`ErrClosed`/`ErrNotReady`→503、`ErrProjectFileRecoveryRequired`→409 recovery_required、`ErrRecoveryConflict`→409 external、两个 NotFound→两个不同的 404、`ErrProjectFileDirectoryConflict`→422，表外的一律原样返回，让取消仍是边界自己判的 408）；`ErrPath` 与 `ErrConflict` 这两族必须由宿主查清后回答，靠六个助手：`parentState`（先 `Root.ListDirectory` 再 `Root.Revision`，把 `requireDirectory` 压成一个哨兵的三种磁盘形状分开）、`occupation`（「什么都没有」与「被占住但读不出指纹」）、`pendingOn`（模块自己用的那三条 pending 计数）、`replayWrite`、`writeFailure`、`moveFailure`。次序按理由定：形状 400 → 策略 403（判定输入是**整条目标路径**，首段由父目录决定，所以父目录 ID 先解析、解析不出就是 404）→ 条目 404/410（有序判据）→ 重放（同键同字段→`reused`，任一字段不同→422）→ 期望修订 412 → 在途意图 409 → 目标占用与父目录状态 409/422 → 才调模块；需要读盘才能做的漂移核对（期望指纹 vs 磁盘实际指纹）排在模块失败之后，只在错误路径上花一次哈希。这样两条同时成立：不被拒的请求不会在根里留下暂存字节，而模块那一句裸 `ErrConflict` 从不被信任成某一个结论。三条新判定已回写契约：无变化的目标→400、**已完成移动的重放拼法**（活行已经在意图终点上，`from` 取意图原值才命中模块的已完成分支）、`details` 的键按码定死那张表。一处对第 5 条措辞的说明也回写了：`GetProjectFile` 与 `ListProjectFileChanges` 不开磁盘句柄，因为那条规则约束的是「谁都不能绕过 `openBoundProject` 摸磁盘」，而这两个方法根本不摸磁盘；其余六个都经 `boundProjectFiles`（`openBoundProject` + `Close`）。**「端口零调用者」这句话从本段起作废**，第六段与第七段·上写的「今天零调用者」在当时是真话，现在 `ProjectFileEntryByID`、`ProjectFileDirectoryByID/ByPath`、`ProjectFileIdentitiesByPaths`、`RegisterProjectFileDirectory`、`ProjectFileDirectoryByOrigin`、`ProjectFileGoneByEntryID`、`ListProjectFileChanges`、`CountPendingProjectFileChanges`、`UnfinishedPathsOn` 各自有了第一个调用者；410 `project_file_gone` 在 service 侧已可达，对外仍要等第 6 条。**门禁与证据**（下面这组数字是台账`h07g7c-gates-summary.mjs`从盘上逐份日志重读出来的实测值，电池跑在10:39:19→10:43:51、台账在收尾时重跑过；不是写这一段时那次中途跑的数：中途那三次`ok 2.532s`／`59.737s`／`43.403s`已被电池取代）：`gofmt -l`对本轮5个Go文件空输出、`go build ./...`与`go vet ./...`空输出，`go test -run ProjectFile`**14条`--- PASS`／0 FAIL／0 SKIP**（本轮8条＋既有同族6条，包行`ok mpackstation/internal/service 2.575s`），store定向5条PASS，整包无缓存`store 33.455s`／`service 60.758s`／`httpapi 17.794s`，后端全量`go test -count=1 -p 1 ./...`13个包ok、FAIL 0，独立模块`GOWORK=off`测试2包ok＋vet空，两个Go模块`go mod verify`皆`all modules verified`，vendored原生匹配器4包ok＋vet空，`apps/web3`契约测试130/130且`tsc --noEmit`、`tsc -b`、`vite build`（3687 modules、5.68s）全过——本段一行前端代码未动，这三道是全量纪律。台账`h07g7c-gates-summary.txt`共**30行＝27行带日志的命令（20道pass/fail全部`exit=0`＋3行快照＋4行保留的失败原件）＋3行按已落盘记录求值的断言**，由`h07g7c-gates-summary.mjs`从盘上重读汇编，每行`detail`是解析出来的而不是手抄的。**收尾**`h07g7c-close.mjs`两遍才绿、第三遍44条断言0红：前两遍那7条红全是它自己的毛病而不是这一轮的账目错——三份指纹记录按`path.relative`（这台机器上是反斜杠）键存放、却被拿正斜杠去查，于是delta报成「新增5、改动0」；「test-first那道红的时刻早于本轮最新代码文件」被写成断言，而实现`10:22:28`落盘、红`10:39:19`是从仓库临时拷贝里复现的，这句假话若通过就被抄进`state.json`；文档里用引号点名旧说法并在同一句里推翻它的写法被当成违规；`added===52`被钉死而钉住的正是它自己每跑一遍会改写的文件数；第二遍还发现它以为独立模块带一份`go.sum`，实测两个独立模块的`go.sum`都不在树上也不在记录里。第一遍拒写的那份JSON被第二遍覆盖，只有console`h07g7c-close-first-attempt-refused.txt`留在盘上。checkpoint写成`cp-2026-10-11-h07-service-project-file-methods`，载体任务`task-9e6b402b`的证据70→74、`related_files`201→211，登记的工作树清单由3196行推到收尾时的3253行（新增57条里本段52、上一段收尾之后落盘5、外人0、消失0），文档门禁在收尾里重跑一遍79/79/0（`h07g7c-doc-anchors-inside-close.txt`）。**收尾之后还有一份补记**`h07g7c-post-close-addendum.mjs`：它对代码树只读、按盘重测收尾那一刻之后的一切，自己三遍才绿，那三遍是第9、10、11处。第9处不在它身上而在收尾那份记录里——那条工作树断言的detail印着`distinct_now=undefined`，同一行的条件问Set取`size`（判据没错），detail却问同一个Set取`length`，于是记录里那一格不携带任何信息，补记不引用它而是自己重算无重复（3257行去重仍3257、登记的3253条去重仍3253、3253＋补记这一系的4条＝3257）。第10处是它第一遍拒写：从门禁日志里读出三个数（total、pass、fail）却去问第四个下标，`gateCounts[3]`永远是`undefined`，79/79全绿被读成不合格。第11处是第二遍拒写：把九个方法名塞进一条alternation交给`lineOf`，而`lineOf`只回第一处命中，于是`:170`那一行把其余八个锚点都遮掉，报出8条「未命中」——**一条只回第一处命中的定位函数不能同时服务多条锚点，要么一条一项，要么明确只取第一处**，改成一条锚点一条正则并双向断言（12条正则所在行都在记录里、记录里12行各有正则命中）。两遍的`-refused.json`与console同名、后一遍覆盖前一遍，盘上只留得下第二遍那份。最终一遍20条断言、0条红：两份指纹记录2394＋233个路径重开哈希漂移0，`state.json`往返一致、载体任务证据74→75、`related_files`211不变、仍`partial`，**收尾那句主张里的9个工作树数字与它自己那份记录的字段逐个对上、连「登记的那3196行」也是从主张文本读回来的**（这条「记录与自己的主张不许各说各话」的检查是本段新加的），台账重跑仍30行＝20／3／4／3、盘上`.txt`无一无人认领，12条锚点双向命中，第6、7条前置仍不在树上，共享库仍只`stat`。补记之后文档链又改了一次，所以门禁最后一次重跑单独立在`h07g7c-doc-anchors-after-addendum.txt`、不去覆盖补记读过的那一份。**没有跑 `-race`**（本机 cgo 缺 gcc，已登记），本段不声称竞态证据；本段没有引入新的平台语义差异，但上文第二段那条大小写别名规则仍只有 Windows 一份证据，Linux/macOS 继续标待验收。共享运行库未起停、未迁移（那边仍是 39，0040—0044 只在代码树里），`%TEMP%\mpack-data` 未触碰，无 commit、无 push，暂存区 0。

**2026-10-11 实施状态（第七段·下之三：契约前置第 6 条——httpapi 的八条项目文件端点；无前端调用者）：** 本段只做契约「实现本契约所需的改动」第 6 条，第 7 条不动：`apps/web3` 一行未改、`src/api/projectFiles.ts` 仍不在树上。落法是新增 `apps/server/internal/httpapi/routes_project_files.go`（277 行）＋同目录 589 行的 10 条回归，`httpapi.go` **只加一行**（`:120` 的 `registerProjectFileRoutes(mux, app)`），注册表从 137 条升到 **145 条**、其中 **8 条**指向项目文件。**handler 不做任何需要磁盘或日志才能做的判断**——契约已经把「412/409/422 各由什么事实决定」全判给 service（上一段的八个方法与 `*service.DomainError`），而 `DomainError` 就是 `writeHTTPError` 的第一分支（`httpapi.go:250-251` 的 `errors.As` 在 `:260` 那个大 switch 之前），所以本段对那张 switch **0 个新 case**、`ErrProjectFile` 开头的 case 0 条、handler 里 `project_file_gone` 字面量 0 处，410 却从此**对外可达**（`TestProjectFileDeleteEndpointIsNoContentThenGone` 按 HTTP 410 断言两次）。handler 自己只回答**结构性**问题：缺 `If-Match`、`If-Match` 不是带引号的 64 位小写十六进制、base64 解不开，三种一律 `service.ErrInvalidArgument`（`httpapi.go:320-321`→400 `invalid_argument`，**不带 `details`**，因为契约把每个码的 `details` 键表的唯一来源钉在 service 的构造器上，handler 再填一份就是第二个真相源）。传输语义四条：指纹解析器另起 `parseIfMatchFingerprint:215` 而**不加宽**整数版 `parseIfMatch`（`httpapi.go:182` 原样保留）——同一个 header 名在内容与任务草稿那边寻址整数修订号，一个同时接受两种的解析器不报错、只会在下一次写入给出一个谁也想不到的 412；`etagToken:231` 只认引号对，裸值与 `*` 因此是 400 而不是一条调用方没要求过的 precondition；`Cache-Control: private, no-store` 由 `projectFileNoStore:201-202` 一处发出（字面量 1 次、调用 7 次），因为一层列目录可能刚被外部写者改过；写入回体一律是 `projectFileWriteResponse{service.ProjectFileEntry; Reused bool}:196`（3 处），把 store 算出的 `reused` 嵌进去，于是同一个条目在列表、元信息、写入三种答案里不可能有两套键名。取字节那条只出字节（`application/octet-stream`＋`X-Content-Type-Options: nosniff`，`:82-85` 的 `If-None-Match` 命中回空 304）；DELETE 是 204 空体、没地方挂 `reused`，于是 `:184` 把 service 仍然返回的那个 bool 丢掉——契约把这件事记为**定夺**而不是疏漏。**这一段的主张被从两个方向证伪**：临时拷贝里删掉整个路由文件得到编译红（`exit=1`、`[build failed]`、2 行 `undefined:`，首条 `httpapi.go:120:2`），而**只删 `:120` 那一行注册**时包照常编译、10 条里 **9 FAIL／1 PASS** 并发出 9 个 `"code":"not_found"` 信封——第二道才是判据，它证明那 10 条传输回归真的依赖注册而不只是依赖包能编译；它同时抓出一个真疏失：覆盖面测试的负例分支原先断言一个**全树不存在的错误码 `route_not_found`**（`fallbackEnvelopeMiddleware`，`httpapi.go:594-607`，只发 `not_found` 与 `method_not_allowed`），那条断言在实现正确的树上永远不会红，已改成 `not_found`。代价是一处插入推了行号（其后每个锚点 +1），`h07g7d-doc-citation-repair.mjs` 按 6 个键一次性改掉 **15 处**活文档引用；`HANDOFF.md`「错误码收敛」那一条里引 `httpapi.go:258/262` 的「两个兜底映射」按事实**没动**（不按行号引 HANDOFF：每轮都在它顶部插新会话段，行号必被推走）——机械 +1 会落到一个 `}` 上，而实测 HEAD 里 258 是 `switch {`、262 是 `case errors.Is(err, service.ErrImportUnsafeArchive):`，两边都不是兜底映射，那条引用在本轮之前就已陈旧，纠正它是独立动作。回归 10 条全 PASS（`ok mpackstation/internal/httpapi 2.061s`），整包 `httpapi 25.518s`／`store 38.469s`／`service 67.228s`、后端全量 13 包 ok／FAIL 0、`gofmt` 空、独立模块 `GOWORK=off` 2 包 ok、两个 `go mod verify` 皆 `all modules verified`、原生匹配器 4 包 ok、web3 130/130＋`tsc --noEmit`＋`tsc -b`＋`vite build`（3687 modules、6.90s）；电池 console 索引 23 道 spawned 门禁＝18 道 `exit=0`＋2 道按形状验收的证伪红＋3 行快照、`unexpected_failures=0`（窗口 14:29:56→14:35:19）。**汇编出来的台账（`h07g7d-gates-summary.txt`）是 35 行、不是 23 行**——23 是电池自己的口径，台账还收进了电池之外的四份日志（文档门禁最终那道绿、13:43 那次红之后的绿、引用改号脚本、以及文档门禁的前两遍），按种类是 2 行索引＋21 行 gate＋4 行快照＋5 行保留的失败原件＋1 行保留的中间绿＋2 行按已落盘记录求值的断言；汇编脚本自己**56 条断言 0 红**，其中两条是本轮新加的纪律：盘上 34 份 `h07g7d-*.txt` 无一无人认领（33 份被台账持有、4 份点名排除，含它自己那份输出），以及活文档里引用的每个数字（10 条回归、9 FAIL／1 PASS、130/130、13 个包 ok、81 条 0 红、44 个文件、常量 44、共享库 size 与 mtime、后端 2396、前端 233、引用改号 15 处、HEAD、staged 0）都先从对应日志里读回来再与文档比对，一处不符就红。源码指纹后端 **2396**：相对上一段只多本轮声明的 3 个文件（新增 2＋改动 1，两个 leftover 字段皆空），相对长程基线 `h02d`（2367）新增 29＋改动 10、2357 个逐字节未变、36 条解释不了的逐条归属到具名轮次（归属不了 0 条）；前端 **233** 相对两份基线 0 改动。**没有跑 `-race`**（本机 cgo 缺 gcc），本段不声称竞态证据。**未验收与保留**：八条端点**没有任何运行时证据**——共享栈未起停、没有一次真实请求打过它们；共享运行库仍是 schema **39**（0040—0044 都只在代码树里）、本段对它只 `stat`；登记扫描仍不存在，真实包里的既有文件与既有目录照旧**没有 ID**，因此今天能被这八条地址服务的只有写入链路新登记的内容；`If-None-Match`／304 只在本段自己的测试里被证明；Linux/macOS 无证据。第 7 条（web3 的 zod、夹具与一条 `*-contract.test.mjs`）未动，八条端点没有任何前端调用者。**这一段不等于 FS-02 完成**，更不等于 FS-00 至 FS-07 完成。

**验收：** 每个物理/SQL阶段注入失败后重开可恢复或稳定报告冲突；同请求重试只应用一次；更新来源/事件与正文一致；Windows/Linux/macOS语义分别有证据，未验证平台标待验收。

### H08：来源启用、覆盖、外部变化与增量generation

**对应：** FS-03；入口catalog输入/赢家、document来源descriptor、ParserVersion、task租约、Journal事件。

1. 用目标MC/Loader与实际资源类别判断datapack/resourcepack/脚本启用、优先级和条件。不能固定“项目文件总压过模组”，不能仅因为文件位于data目录就加载。
2. 小型来源夹具覆盖两定义同key、禁用高优先来源、删除后回退、条件未知、换MC/Loader、语言变更和标签嵌套/循环。
3. 外部文件监听只是事件提示，预算内重新核对字节后登记统一变更；Git checkout/外部编辑/目录替换都走摄取链路。
4. 监听溢出/不可访问/丢事件提供有界核对与状态；mtime/size不能作为最终版本。内部写入回声按已确认指纹去重，不能把真实外部修改去掉。
5. 复用未变文件解析，失效资源及依赖关系局部更新；最终发布核对完整输入和fencing。即使首版仍完整重投影，也明确记录成本，不能叫作已完成局部增量。
6. generation发布成功后才将对应事件标indexed；失败保留旧generation/stale和诊断，旧任务晚完成不能覆盖新输入。

**验收：** 新增/保存/移动/删除/外部修改→正确新版本；标签/语言/纹理依赖传播；来源回退；并发配置/旧任务/失败不误发布；暖小修改发现到发布目标2s实测，而非只计算Parser时间。

### H09：统一加载预算、句柄与缓存生命周期

**对应：** FS-01/FS-04/FS-07。Root/Archive/文本/图标/解析任务都受宿主预算，不为每种资源无限独立开池。

先记录字节与句柄容量、并发上限、优先级、超限/取消规则；用户当前页/当前物品查询优先于预读和后台重解析。不把大JAR整体复制到内存后再处理，不把共享句柄关闭留给GC。

实现有限缓存与明确owner/refcount或同等生命周期：根关闭前取消相关任务；句柄正在用不能提前关闭；淘汰与关闭幂等；失败/取消释放配额。ZIP条目目录的开销也算预算。

**验收：** 大小文件混合、取消/失败、重复切包、同指纹复用、关闭与并发读取、超限均稳定；不存在只限制条数却无限正文的缓存。需要测试真实字节/句柄释放，不仅断言Map长度。

### H10：物品修改→真实文件→Git→固定构建

**对应：** FS-05；入口ItemRecipeEditor、content草稿、Project.Save、来源适配、pack_assets、vcs、build_mrpack。

1. 当前物品操作确定创建/替换/禁用及关联配方，再选择适合MC版本与已启用能力的输出（数据包或受支持脚本）。没有适配器明确返回不支持，禁止直接改依赖JAR。
2. 原始定义未知字段保留；输出路径、命名、recipes/recipe及result语法按目标版本验证。数据库草稿需显式应用；未应用草稿不默认进入游戏文件与构建。
3. 真实文件统一Save→候选→启用/赢家→generation，界面明确区分已保存/已索引/可构建。
4. Git跟踪项目文件和依赖清单；mods二进制默认依赖资产。现有VCS导出`collectVCSFiles/materializeVCSFiles`要收敛至真实项目文件，不能保留两个可互相覆盖的权威。
5. Git恢复/checkouts进入同一变更摄取；保留本地依赖精确hash与恢复资产，不能只写slug/版本号。
6. 构建先固定依赖、文件版本清单、目标环境、generation及输入指纹，再读取不可变字节；构建中修改文件不能混入后来字节。
7. 配置、脚本、数据包、任务文件、资源包和明确地图模板纳入同一分类。原回归中的项目文件遗漏必须加入清单比较，不只数mods。

**验收：** 新包导入→索引→物品改配方→真实文件→查询可见→Git差异/恢复→构建→解包逐路径/哈希核对；未知/缺失输入阻止构建，不静默漏文件；游戏语义生效与产物字节正确分别验收。

### H11：其他资源与完整回归收尾

**对应：** FS-06/FS-07。进度/群系/地形/结构/任务使用同一文件/候选/查询/修改协议，业务适配仍逐类型实现。进度给名称、达成条件和前置链，群系/地形给可读业务信息，不只是key/路径浏览器。

未知NBT/脚本/NPC/剧情等不能写成已有能力；保持原文/动态状态和明确缺口。用户关于NPC的设想不意味着本阶段要擅自造完整剧情编辑器。

结束前对原FS-00..FS-07逐条审计，尤其迁移/兼容、全部旧调用者收敛、真实新包回归、内存/长时间使用。原备份只有全部相关验证通过后再处理，不能因为unit test绿色就删除。

**验收：** 每种接入资源都能展示可读名称、业务关系与真实状态；修改支持范围与原文保留规则有夹具。新包回归、完整FS矩阵、原WK2未完成项逐项记录结果；未验证项保留待验收。

## 7. 测试与证据：怎样才算真的通过

### 7.1 已有基线，避免重做与夸大

最新完整代码基线来自`2026-10-10 12:20:57`阶段。独立模块/原生兼容组件/后端无缓存完整test与vet、go mod verify通过；前端22文件92项Node回归和生产构建通过。已观察到2348个后端/模块/完整第三方快照文件、219个前端源/夹具/配置指纹稳定。

证据位于`docs/active/tests/evidence/resourcefs-2026-10-10`：`sort-final-verification.json`、`sort-frontend-verification.json`及`sort-post-checkpoint-verification.json`。它们只证明该代码状态的阶段门禁。后续改代码必须重新绑定证据；不能把历史日志当新代码结果。既有Zod注释、混合导入和大包构建警告仍有，未因此宣称卡顿修复。

对应回归入口（下表同一行仅写文件名的条目位于前述目录；前端测试与生成器均在apps/web3/tests）：

| 主题 | 优先参考 |
|---|---|
| 非MC独立库/保存/路径/归档 | `modules/resourcefs/*_test.go`、`modules/resourcefs/examples/smallhost/main_test.go` |
| 持久恢复/幂等/SQL重开 | `apps/server/internal/store/project_file_journal_test.go`：PersistsPreparedIntentAndRecoversAfterReopen、AtomicFailurePreservesAppliedBytesAndRecovers、ExternalConflictRetainsRecoveryAndBlocksDeletion |
| 任务/config/input拒绝 | `apps/server/internal/service/project_index_task_test.go`：SaveQueueParseKeepsDirectoryPublicationSeparate、LeaseConfigInputAndTransactionFence、PendingFileIsDispatchedAfterDatabaseReopen |
| 完整发布/赢家 | `apps/server/internal/store/catalog_generation_batch_test.go`、`catalog_winners_test.go` |
| 完整索引/分页/筛选/拼音/正则/排序 | `apps/server/internal/store/catalog_query_*_test.go`；不要只测试SQL字符串 |
| 真实HTTP→zod | `apps/server/internal/httpapi/catalog_query_test.go`、`apps/web3/tests/catalog-query-contract.test.mjs`及真实fixtures |
| 生产前端语义对照 | `generate-*-contract.mjs`与filter/pinyin/regex/sort parity测试；生成器调用实际生产函数 |
| 网格/配方/草稿/取消 | `grid-keyboard.test.mjs`、`recipe-view-cache.test.mjs`、`item-recipe-draft.test.mjs`、`catalog-query-contract.test.mjs` |
| 依赖与资产恢复 | `apps/server/internal/service/vcs_manifest_test.go`、pack_assets/build相关用例及原WK2证据 |

### 7.2 标准门禁，使用明确工作目录

先运行受影响的有意义回归，修复后跑完整门禁。不要频繁全量重跑节省不了配额；完整阶段结束仍需要要求的全量结果。

```powershell
# cwd: modules/resourcefs；临时关闭workspace，完成后恢复原环境
$previousGoWork = $env:GOWORK
try {
  $env:GOWORK = 'off'
  go test -count=1 -p 1 ./...
  if ($LASTEXITCODE -ne 0) { throw 'resourcefs tests failed' }
  go vet ./...
  if ($LASTEXITCODE -ne 0) { throw 'resourcefs vet failed' }
} finally { $env:GOWORK = $previousGoWork }
```

```powershell
# cwd: third_party/regexp2；完整来源/兼容门禁，不改原测试
go test -count=1 -p 1 -parallel 1 ./...
if ($LASTEXITCODE -ne 0) { throw 'native matcher tests failed' }
go vet ./...
if ($LASTEXITCODE -ne 0) { throw 'native matcher vet failed' }
```

```powershell
# cwd: apps/server
go test -count=1 -p 1 ./...
if ($LASTEXITCODE -ne 0) { throw 'backend tests failed' }
go vet ./...
if ($LASTEXITCODE -ne 0) { throw 'backend vet failed' }
go mod verify
if ($LASTEXITCODE -ne 0) { throw 'module verification failed' }
```

```powershell
# cwd: apps/web3；不要将Windows通配符当成已展开文件列表
$testFiles = Get-ChildItem -LiteralPath tests -Filter '*.test.mjs' -File |
  Sort-Object Name | ForEach-Object { $_.FullName }
node --test --test-concurrency=1 @testFiles
if ($LASTEXITCODE -ne 0) { throw 'frontend tests failed' }
npm.cmd run build
if ($LASTEXITCODE -ne 0) { throw 'frontend build failed' }
```

这些命令不启动应用服务。普通阶段顺序执行，限定并发，保存开始/结束时间、cwd、参数、退出码、日志及源码SHA-256。若命令返回session handle就继续观察同一handle，观察超时不等于进程失败，不要重复启动。交接时列明任何仍在运行的handle。

变更API/migration/task/DTO时同步正式契约、实际HTTP夹具和zod。旧fixture里缺字段不能随便填默认值绕过验证；必须证明确实由当前服务产生。失败是修实现/补规则的证据，不能删测试、缩小搜索范围或放宽约束。

### 7.3 真实性能和完整交付标准

方案拟定暖索引目标：搜索/首批关系后端p95≤100ms；普通文本定义p95≤150ms；R/U到可见内容端到端p95≤200ms；小文件发现到索引发布初始目标≤2s。**这些都是目标，没有当前真实包达标证据。**

经授权在唯一开发环境使用真实新包，固定机器/包/操作序列/样本数；分开记录查询、网络、解码、渲染，冷索引与暖查询分开。普通小型验证先行，禁止把纯函数耗时或一次点击替代用户体感。

内存记录浏览器与后端总进程、缓存/句柄、取消后释放、重复切包及较长使用趋势。网络必须证明常规页面不请求全量定义/快照，不能仅看JS堆或DOM少。新包回归还要配置/脚本/任务/数据包等清单与内容哈希完整。

## 8. 交接/完成审计矩阵

| 原范围 | 主要对应任务 | 标记完成必须有的证据 |
|---|---|---|
| FS-00 独立模块 | 已有基础；后续所有H项保持边界 | 非MC独立运行、公开契约、无反向依赖；版本/发布状态真实 |
| FS-01 文件来源 | H07/H08/H09 | 授权根/来源/归档统一访问、目录有界、读写策略和预算/句柄 |
| FS-02 修改恢复 | H07 | 创建/保存/移动/删除/目录、中断重开、冲突/幂等/清理/启动接入 |
| FS-03 索引发布 | H08 | 外部与内部变化登记、来源覆盖/回退、传播、完整发布fencing及成本 |
| FS-04 查询加载 | H01—H06/H09 | 完整搜索/统计/关系/版本一致、实际所有页面按需、有界缓存、真实性能 |
| FS-05 修改构建 | H10 | 物品修改真实文件、索引可见、Git差异恢复、固定构建清单/哈希 |
| FS-06 其他资源 | H11 | 各适配器可读业务投影/修改/动态状态逐项验证 |
| FS-07 完整回归 | H06/H09/H10/H11 | 旧调用收敛、兼容迁移、新包/较长使用/内存/构建遗漏回归 |

任务实现、测试、用户验收、文档、Git提交分别记录。代码存在=implemented；测试对应源码通过才verified；用户未验证不标accepted。目标当前paused；恢复后的阶段通过不调用目标complete；只有完整FS矩阵逐项有证明才标记整个目标完成。

## 9. 给后续Agent的可复制任务提示

### 第一个接手任务

> 继续mPackStation独立文件与资源模块。先读AGENTS.md、docs/active/architecture/resourcefs-agent-playbook.md第0—6节和project-state/HANDOFF.md。仅推进H01：全局统计、命名空间与搜索辅助查询；读取ModeIndex/FilterBuilder/SourcesPanel及现有store投影确定完整口径。新接口目前不存在，先同步正式契约与fixture，再实现同generation、有界、无正文/全Catalog加载的store→service→HTTP→zod链路。保持中文/拼音/标签/正则/排序语义；核对crossHit仅匹配命名空间和tag reference-only物品差异。跑受影响回归及规定完整门禁，按Asia/Hong_Kong年月日时分秒更新现有进度/状态/交接。保留完整FS-00..FS-07，H01通过不标整个目标完成。不得重启/迁移共享服务、另起实例、删除bak或改他人的既有变更。

### 后续单项任务

> 执行resourcefs-agent-playbook.md中的H编号任务：先列当前已实现/未实现和前置项证据，确认调用入口、范围与验收项；不重写已验证底座。只在授权范围内完成本项真实实现/契约/fixture/测试；发现前置缺口先补或记录具体缺口，不用全目录回退/空数据/猜关系让界面看似可用。最后记录源码指纹、测试结果与尚缺证据，保留完整目标和原问题。

### 每次结束的报告模板

```text
记录时间：YYYY-MM-DD HH:mm:ss（Asia/Hong_Kong）
本次H编号 / 原FS编号：
实际改动文件与行为：
完整验收项逐项结果及证据路径：
测试cwd/参数/退出码/日志/源码指纹：
未运行的真实环境/性能/新包/游戏验收：
遗留缺口与下一项第一步：
运行中进程handle（没有则写无）：
共享服务/数据操作及授权（没有则写未操作）：
任务/验证/用户验收/文档/Git状态分别记录：
目标当前状态（本次为paused；后续按实际系统记录），完整FS-00..FS-07未验收不得标完成：
```

每次更新原有进度、state与HANDOFF，不只在聊天或新散乱TODO中留事实。历史文件记录本次结果；不要抹掉之前用户提出但本轮没做的问题。交接文档与测试证据保存在仓库，不能依赖某个Agent的临时脚本或记忆才能继续。
