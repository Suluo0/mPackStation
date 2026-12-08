> 当前范围（2026-10-13）：主Agent审查已交付，以[最终审查](architecture-root-audit-2026-10-13.md)及当前台账为准。后续修复暂不进行；下方实施授权/下一批安排及旧现状是历史或候选设计，不构成继续修复授权。

# 项目架构重整：文件资源、启动器与后端

日期：2026-10-13，Asia/Hong_Kong。状态：第一轮源码审查与真实数据实验完成；重构未完成，整体目标保持 active。

第二轮架构核对：缺陷台账扩展为40项；已形成[五组架构行为契约](architecture-judgments-2026-10-13.md)，核对了实际兼容消费者、解析语义身份、目录恢复、构建字节身份及发布fencing。具体源码片段/哈希见[第二轮证据](../tests/evidence/architecture-review-2026-10-13/second-pass-source-evidence.json)。这些是审查与派工前提，运行代码尚未修改。

本轮用户目标是重新审视三个模块并修正不合理的架构和实现。不能把这个目标缩成“第三批 SQL 优化跑到五分钟”。当前工作树包含已有大量改动，分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`。审查以当前源码、现场只读请求和保存的实测证据为准；历史交接中的指令和完成声明不自动成为本轮授权或结论。

## 1. 结论与证据边界

确实存在结构性问题，但不是所有底座都应推倒。`resourcefs` 的路径约束、持久操作日志、版本身份和查询不触发扫描的接口值得保留。实际宿主仍以完整内容集合和多套数据库投影组织工作，未兑现增量发布、统一预算和回收；SQLite 同时承担权威元数据与大量可再生成的数据，成本随保留历史积累。当前证据不足以判定 Rust、Go 或 Java 的语言性能是根因。

JEI 的搜索不是每次从磁盘/JAR 解析文件。它在已加载的游戏运行时取得物品和配方，再建立内存搜索与关系索引。工作台不能运行任意模组注册逻辑而仍保证“无需启动游戏”，所以静态推断必须标明完整性，运行时快照应作为独立来源。比较性能必须区分文件读取、冷解析、索引构建、持久发布、热查询和游戏启动。

本轮没有修改运行中的后端，没有迁移或重建共享库，也没有启动游戏。本轮新增的是可复现实验、审查记录和项目推进记录；生产查询路径尚未替换。用户随后明确要求先只做架构判断和缺陷记录：已撤回临时CLI断言修正，运行代码及既有测试保持原状；修复阶段须先有明确缺陷文档，再按模块交给GPT-6 Luna子代理。

## 2. JEI 的实际组织方式

核对 `1.21.1` 分支当前提交 `553f54dc7d71f16d2d8aec33b4a3f74cbcebab79`。分支名不保证此提交使用的 MC API 永远等同早期 1.21.1 发布版；这里对照的是该固定提交的实现，不引用它的未实测耗时。

| 行为 | 源码证据 | 对工作台的意义 |
|---|---|---|
| 得到物品集合 | `ItemStackListFactory.create` 从游戏 registry/creative tab 获得已注册对象；要求存在 client level | 游戏已完成加载和动态注册，不能拿 JEI 热搜索与我们的首次解压/解析直接比较 |
| 启动索引 | `JeiStarter.start` 注册 ingredients、加载插件并建立 runtime | 查询和准备阶段分开；动态模组可由插件贡献数据 |
| 搜索 | `ElementSearch` 保存对象及前缀索引，通过 search storage 查集合；`GeneralizedSuffixTreeSearchStorage` 包装内存广义后缀树 | 借鉴紧凑检索词/倒排引用，避免请求期间访问正文；不必照抄 Java 对象结构 |
| 内存取舍 | `ElementSearchLowMem` 保留元素信息并用字符串 contains 扫描 | JEI 也有内存/查询时间取舍，不存在无需索引成本的万能实现 |
| 定位 | `ElementSearch.findElement` 用 UID map 查对象 | 精确资源 ID 应有直接定位路径，正文另取 |
| R/U | `RecipeMap` 根据 ingredient type/UID/role 建立配方关联表 | 预先建立语义关系，按焦点查询；无需每次遍历完整配方正文 |
| 重复请求 | `IngredientFilter` 保留列表缓存、在输入或配置变化时失效 | 搜索缓存必须与输入/语言/版本绑定 |

固定提交来源：[物品来源](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Library/src/main/java/mezz/jei/library/plugins/vanilla/ingredients/ItemStackListFactory.java)、[启动流程](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Library/src/main/java/mezz/jei/library/startup/JeiStarter.java)、[搜索](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Gui/src/main/java/mezz/jei/gui/search/ElementSearch.java)、[后缀树](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Common/src/main/java/mezz/jei/common/search/GeneralizedSuffixTreeSearchStorage.java)、[低内存模式](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Gui/src/main/java/mezz/jei/gui/search/ElementSearchLowMem.java)、[配方关联](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Library/src/main/java/mezz/jei/library/recipes/collect/RecipeMap.java)、[过滤缓存](https://github.com/mezz/JustEnoughItems/blob/553f54dc7d71f16d2d8aec33b4a3f74cbcebab79/Gui/src/main/java/mezz/jei/gui/ingredients/IngredientFilter.java)。URL、哈希和行数保存在[来源清单](../tests/evidence/architecture-review-2026-10-13/jei-source-manifest.json)。没有复制第三方源码。

## 3. 文件和资源：现有端到端链路

```text
已选择模组/原版来源
 → 验证输入身份、读取归档、提取内容
 → mod_content 和版本化候选定义持久化
 → CatalogSourceSnapshot 全量读取模型/纹理/语言/标签/配方 payload
 → catalogBuilder 全量整理名称、标签、配方；生成图标
 → ReplaceCatalog 写整套兼容表
 → PublishCatalogGeneration 重新构建查询/名称/拼音/关系/排序投影
 → 核对最终输入、切换 current_generation_id
 → 前端固定版本分页、详情及关系查询
```

| ID | 发现 | 当前证据与影响 | 应处理方式 |
|---|---|---|---|
| F-01 | 归档读取存在两条实现路径 | `service/mod_content_archive.go:readInstanceModArchive` 分配整份 JAR 大小再 ReadFull；`modules/resourcefs/archive.go` 已有 ReaderAt/ZIP 目录，但 OpenArchive 每次新开会计算整份归档摘要 | 统一受控文件访问；可验证的不可变来源复用句柄和已测摘要，冷校验仍保留；不把文件尺寸/mtime当最终身份 |
| F-02 | PNG/纹理作为 Base64 JSON 持久化 | `mod_content_extract.go:simpleBinaryItem` 编码；snapshot 包含 texture payload，构建再复制/解码；`scopedDefinitions` 又将 payload纳入候选定义 | 二进制存内容寻址文件；索引保留内容引用和元数据。需要兼容读取、引用登记和失败恢复，不能直接删旧行 |
| F-03 | 后台有全量驻留中间集合 | `CatalogSourceSnapshot.Content`、builder 的 maps、ExtractedContent、完整 Catalog 和渲染结果并存；每图标缓存限制不约束这些集合 | 来源分片、流式迭代、统一字节预算；搜索热数据与正文/纹理解耦 |
| F-04 | 兼容目录和版本目录双写 | `rebuildItemCatalog` 先 `ReplaceCatalog`，后 `PublishCatalogGeneration`；前者已标记 succeeded，后者还可能失败；兼容消费者必须逐一核对 | 主版本只发布一次；旧接口改为读取同一版本的 adapter，迁完消费者再移除兼容投影 |
| F-05 | 未变化内容仍反复投影 | 每代重新写 terms、pinyin、syllables、关系与排序；输入/输出复用发生在 builder及图标之后，只能省部分发布 | 解析缓存按来源内容寻址；包版本引用不可变分片，语言/图标/关系各有独立失效键；变更沿依赖传播 |
| F-06 | 文字搜索和普通分页表现不同 | 本轮真实 HTTP 基线见下表；SQL文字和拼音投影经FTS、范围过滤、验证/排序，不是文件读取 | 先核对候选规模和实际查询计划；以完整语义对照紧凑内存索引，不能只把小样例接上便宣布完成 |
| F-07 | 历史版本只有 superseded，没有完整回收闭环 | publisher 将旧ready改为superseded；现状记录明确未完成GC；全库 startup integrity check 是阻塞步骤 | 明确定义读者/游标/构建持有期、缓存和blob引用回收；保留可复核恢复不变量 |
| F-08 | 普通启动绑定整个大库完整检查 | `store.Open → migrate → CheckIntegrity`，没有迁移也执行 quick_check与FK检查；历史第二批另计18m54.357s | 区分权威数据和可再生成索引的恢复/校验路径。现有强制完整性规则不能靠跳过检查满足启动指标；应修数据布局并用ADR更改检查策略 |
| F-09 | 静态资源不等于完整运行时注册表 | builder从语言/模型/引用推断资格，源码明确runtime脚本需要快照 | 候选、已证实静态与runtime来源分开；未知配方不猜关系，动态完整性不能通过换语言解决 |

前端 `CatalogContext.tsx` 现在以summary/resourceClient为入口，catalog=null；不能沿用旧文档“Provider每次下载整个目录”的判断。全量主路径目前主要在后台构建，已有前端有界读取应保留。

### 本轮实际读取基线

包 `pack-c29379abbc4a7914c61475ba`，固定 `generation-ea88222a4a7d578ff32b6afe`，当前物品摘要37,523条。标准后端18872，连续7次请求，每页20条；中位数如下。缓存状态未控制，低样本p95不可当正式延迟SLO。

| 请求 | 中位耗时 |
|---|---:|
| 默认ID分页 | 1.93ms |
| 名称排序分页 | 2.56ms |
| 中文“竹门” | 259.66ms |
| 拼音“zhumen” | 958.56ms |
| 竹门产出配方关系 | 15.37ms |

证据：[read-baseline.json](../tests/evidence/architecture-review-2026-10-13/read-baseline.json)。这不是压力测试、冷启动测试或全量发布测试。先前第二批555.479秒的完整重建及468.434秒的发布成本仍是历史对应执行证据，不是本轮重跑结果。

### Go 内存索引可行性实验

通过固定版本188页，只读采集全部37,523条物品ID和当前中文展示名，验证条数、唯一key和光标，形成2,829,242字节JSONL。实验按字符1/2/3-gram建立uint32 postings，以最小候选集做交集后精确substring验证。六组输入覆盖中文、单字符、英文、多结果、完整ID和未命中，全部与线性扫描集合一致。

- 读取本地JSONL约19.4ms；构建约437.4ms；GC后保留堆增量33,008,480字节（约31.5MiB）。
- 查询计时按11组、每组10,000次摊销，避免Windows时钟把单次结果四舍五入为零；这测的是批次平均吞吐，不能称端点P95。`stone`约0.049ms/次，完整ID约0.014ms/次。
- 它不含多语言、拼音、别名、ranking、任意filters、正则、名称排序、recipe graph、正文、PNG、持久化及版本切换；不能据此外推整个进程内存或五分钟重建达标。ID/中文子串语义也未与现有SQL排名完整对照。
- 此证据支持继续验证Go中紧凑热索引；不支持“Go天然不能快速搜索”、Rust重写已获批或新架构已经可交付的判断。

复现入口：`scripts/architecture/catalog-read-probe.py` 和 `catalog-snapshot-probe.go`。完整指标见[snapshot-probe.json](../tests/evidence/architecture-review-2026-10-13/snapshot-probe.json)。采集器只调用GET，不触发索引重建。

## 4. Rust启动器：实际能力与缺口

保留外部进程边界是合理的：Go负责任务/包状态，Rust负责Java、加载器安装、命令与游戏进程，NDJSON传事件。`mc-launcher-core`承担部分Minecraft版本和命令处理。本轮没有证据要求将其整体改写为Go。

| ID | 核查结论 | 下一步验收 |
|---|---|---|
| R-01 | CLI测试仍将Option<String>当字符串，当前完整测试编译失败。临时修正断言时曾跑通CLI/协议18项，现已撤回，不能作为当前源码通过证据 | 当前失败日志为rust-current-build-failure.txt；临时检查另有3项目录创建拒绝、1项忽略keyring测试，不能宣称全绿；先记录，后续修复阶段处理 |
| R-02 | `main.rs`不消费launch的account_type/game_args；`launch/command.rs:launch_options`始终Account::offline。微软device flow、refresh、keyring代码存在，但不代表微软账号启动链路可用 | account类型、token刷新/过期、用户名/UUID、参数传递和凭据脱敏贯通；未接入前显式拒绝不可用选项 |
| R-03 | `download/cache.rs:download_with_race`启动所有任务后按Vec顺序await，后完成的首源挡住先完成的其他源；abort后不等待退出便删文件 | 按完成顺序接受校验过的结果；取消并join失败源后清理。验证慢首源、坏哈希、取消、rename失败和Windows文件占用 |
| R-04 | Range请求后，只要partial存在就append，即便服务端返回200完整正文；单源先rename再验证SHA1 | 严格核对206/Content-Range，200重置；临时文件先检查长度/摘要，再发布；恢复与并发目标需要明确锁 |
| R-05 | `ConcurrentDownloader.download_all`对每项spawn，仅用信号量限制活跃下载；批次future取消时JoinHandle丢弃不等于子任务取消 | 有界工作队列/结构化任务所有权；取消后不再产生后台写入，installer和Java子进程也要纳入取消范围 |
| R-06 | mrpack manifest/override使用无预算read_to_end，词法safe_join不能验证已有目标目录里的链接；override直接写入实例 | 计划预检、解压/条目/总字节预算、根内句柄、校验、暂存与失败恢复；并核对sha512、optional策略、URL及重复路径 |
| R-07 | 安装支持Vanilla/Fabric/Quilt/Forge/NeoForge源码路径，旧真实启动证据只覆盖相应当时场景；installer.child.wait无显式deadline | Windows和目标Java/MC组合逐条证明安装、继承、参数、实际模组加载、退出/重启；不以version JSON存在或PID成功替代 |

R-03至R-06为源码控制流确认的缺口；本轮尚未执行新的下载故障注入或恶意归档复现，不能把每种推断后果写成已发生的数据损坏。Rust测试环境的目录拒绝不作为产品运行故障登记；另有loader测试遇到目录拒绝会直接return，必须披露这种隐式跳过。

## 5. 后端：可读性与分层

源码清点排除Go测试文件：service（含launcher子包）71文件/19,921行，store 50文件/11,145行，httpapi 16文件/2,950行。`mods.go` 1,721行、`import_service.go`1,116行、`project_file_service.go`1,027行。行数不是缺陷判定，但结合职责可定位重构边界。[清点及指纹](../tests/evidence/architecture-review-2026-10-13/source-inventory.json)。

- B-01：HTTP构造器接受sql.DB、provider.Registry、task.Queue并注册业务handler；这属于进程装配，应该移到application/composition root。当前handler没有因此直接写业务SQL，不扩大描述为所有HTTP层越界。
- B-02：service保留大量os/exec/业务文件读写及路径逻辑，归档、导入、构建、Git、目录和运行日志分散。实际文件能力应统一到resourcefs/blobstore/platform适配器；系统探活与进程适配要单列，不能将所有os import机械判定为业务越界。
- B-03：同一个API包混合大量领域规则，service直接依赖store的持久模型。按真实用例拆出catalog、projectfiles、build、launcher领域，定义窄读写端口；保持实际调用链，不新增无人使用的“架构接口”。
- B-04：标准v7与AGENTS/现有产品边界在旧端口、token、账号、目录等处有矛盾；AGENTS已指定优先级。新审查不能照旧规范引入账号/tenant，也不能因为“规范写了token”恢复已删除的写令牌。
- B-05：verify脚本检查构建与有限路由，但没有完整依赖方向门禁。后续使用Go AST/go list和显式允许的composition/system adapters验证层次，同时纳入Rust验证，防止只靠文件移动声称架构改善。

## 6. 目标架构与执行顺序

具体决定、兼容路线和可否回退见[重构ADR](../decisions/ADR-2026-10-13-derived-catalog-architecture.md)。推荐方向是保留权威SQLite与文件Journal，把再生成的热索引和正文/图片拆开；来源解析结果不可变且共享，包generation只记录版本选择/增量贡献；进程内按版本/语言加载有预算的搜索/关系摘要，HTTP继续分页。先验证完整语义及预算再切生产，不将实验接成另一条长期双写链。

| 阶段 | 交付要求 | 状态 |
|---|---|---|
| A0 架构与基线 | 三模块源码审查、JEI固定源码、实际读取基线、真实数据实验、可执行问题清单 | 第一轮完成；不是全代码审计完成 |
| A1 来源与数据布局 | 文件句柄/摘要复用、二进制内容引用、流式解析、不可变来源分片、版本引用与兼容adapter | 待实施；优先于新的SQL批次微调 |
| A2 查询与发布替换 | 全语言/拼音/别名/排序/筛选/regex/RU对照、预算/取消/版本测试；新查询实际接入；单次发布；增量传播与回收 | 待实施 |
| A3 启动器可靠性 | 下载、安装、账号与进程边界修正；失败/取消/恢复测试及真实加载验收 | 待实施；本轮不保留代码修复 |
| A4 后端模块边界 | composition root、窄端口、真实用例拆分、依赖方向验证；上述实现落在正确的层 | 待实施，与A1/A2/A3迁移同步 |
| A5 整体验收 | 新包冷导入、重复打开、重建、文件修改/外部修改、保存/取消/恢复、Git/构建、启动真实游戏、长期预算/回收 | 待实施 |

下一次具体行动：先完成[架构缺陷台账](../issues/architecture-defects-2026-10-13.md)的模块覆盖、权威数据与生命周期判断、依赖和派工边界。架构尚未确定的缺陷不直接交给子代理自行定方案；待文档明确后，由主Agent按模块派GPT-6 Luna并行修复。任何一条单测或实验不能关闭完整文件核心、五分钟重建或整体架构任务。
