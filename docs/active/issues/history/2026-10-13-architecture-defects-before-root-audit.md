# 历史快照：被主Agent终版复核覆盖，不授权修复

# 架构缺陷台账：文件资源、Rust启动器、Go后端

日期：2026-10-13（Asia/Hong_Kong）。阶段：架构判断及40项缺陷登记后，已按[模块工作包](../architecture/architecture-implementation-workpackages-2026-10-13.md)启动三个GPT-6 Luna代理。主Agent负责架构、接口协调和验收；修复仍逐项关联本台账。

**用户最新范围覆盖上述实施安排（2026-10-13）**：本轮由主Agent亲自完成架构审查、系统性bug排查和健壮性检查，交付审查结果后结束；Luna不承担审查，审查后的修复暂不进行。所有代理工作和源码修改已停止，已有改动保留。下方实施记录仅供追溯，不能视为继续修复的授权。

主Agent独立复核当前登记49项：文件资源19、启动器13、后端17。下方“40项/第一批/第二批”指此前历史阶段；新增R-13和B-10至B-17有当前源码依据，审查尚未完成。

本表记录目前识别到的全部架构问题及关联实现缺陷，不声称已经穷尽每个文件中的所有潜在bug。按“数据权威 → 存储与访问 → 变化传播 → 生命周期 → 分层 → 具体实现”审查。新增发现继续沿用本台账，不另起一份竞争清单。总体审查、JEI来源和实测在[架构审查](../architecture/architecture-review-2026-10-13.md)。

第二轮补记：当前40项。已补齐兼容读取消费者、输入/解析复用与提交门禁的源码核对，并形成[五组架构判定](../architecture/architecture-judgments-2026-10-13.md)。具体缓存格式、完整查询替换和数值预算尚未验收；根问题的行为契约不再交给修复代理自行猜测。

## 登记规则与优先级

- **确认**：源码控制流或本轮真实结果已经证明该实现事实；不等同每种后果已在真实包复现。
- **缺失**：设计要求的闭环尚未实现/验证，属于交付缺口，不能伪称一个已经发生的运行故障。
- **待验证**：存在架构风险但需要故障注入、查询计划或端到端证据，子代理必须先复现。
- **根**：先决定权威、模块边界或生命周期，后续细节修复依赖该决定。
- **高**：直接影响一致性、恢复、主要能力或资源预算。
- **中**：分层、验收、可维护性或局部性能问题；不得挤占根问题的主线。

所有条目均**尚未通过完整验收**；本轮实施进度见下表，不再把已有代码记成尚未开始，也不把局部实现记成已关闭。表中“完成证据”是验收要求。现有测试、约束、已应用migration和已有用户改动不得删改以取得绿灯。

## 已验证的第一依赖批次

| 范围 | 实现和复核状态 | 尚未具备的完成证据 |
|---|---|---|
| F-10/F-16/F-19 | 首批纯resolver与typed InputSet已接入生产发布；同一只读快照取得pack/来源，首/最终事务重验身份及lease；migration50源码约束已复核，整体验证通过 | 可信来源顺序、定义级条件/tag合成、配置变化调度、唯一发布与统一投影；旧fixture wrapper仍在，兼容和generation两次提交未统一 |
| R-01/R-03/R-04/R-05/R-08/R-11/R-12/B-06 | 下载竞速/校验、inline镜像与48入场上限、实例锁、Windows suspended Job、预启动取消、lost/终态守卫、回放gap与前端消费已落地并通过当前测试 | Tokio阻塞磁盘工作仍需受监督drain/commit门禁；CLI仍活时OnLost位于Wait之后会延迟；安装恢复/认证/Java/跨重启及真实能力矩阵仍缺 |
| B-01/B-03/B-05/B-07/B-08 | production composition注入同一队列，9handler集合/注册错误及Provider构造错误有fixture证明；HTTP AST/递归脚本门禁通过；流式Provider核心与明确URL/Dial/redirect/proxy策略已落地 | 全下载消费者迁流式/暂存预算、领域/纯投影拆分、全边界与跨语言门禁、网络缓存/配额政策完整验收 |
| B-04 | 主Agent按AGENTS校正四份活跃规范的旧端口、写令牌、账号范围与前端路径；[治理ADR](../decisions/ADR-2026-10-13-architecture-governance-alignment.md)说明依据和职责 | 全活跃契约一致性复核及门禁；不能把规范修正算其他架构缺陷关闭 |
| 其余缺陷 | 已登记，仍按工作包依赖推进 | 各条原有验收要求保持 |

本批主Agent整体验证：[原始日志与范围](../tests/evidence/architecture-review-2026-10-13/integration/README.md)。Go全仓tests/vet、Rust127通过/1既有ignored、web3构建和189契约通过；共享服务仍schema49旧代码，未加载源码50。测试通过不关闭上述完整缺陷或整体目标。

## 第二依赖批次及架构复核

本节是当前实施状态。上表描述第一批冻结源码，不能作为随后改动的整体验证结论。

| 范围 | 当前证据及判断 | 未完成的架构边界 |
|---|---|---|
| F-04/F-11/B-09 | 单项item/tag/icon接口开始读取generation；旧icon路由和compact响应已添加可选代次。全量兼容接口迁移仍在实施，原fixture已揭示kind/locale范围回归，正在修复 | 必须由同一InputSet和资源专属resolver产生全部摘要、正文、关系、图标；不能让旧接口或未覆盖kind绕开选择与未知诊断；实际前端消费者必须传递代次 |
| F-11资源身份 | 真实函数fixture已确认：`data/demo/worldgen/biome/a.json`的项目入口为`worldgen/worldgen/biome/demo:a`（kind/registry/ID），模组入口为`worldgen/worldgen/demo:a`；[原始日志](../tests/evidence/architecture-review-2026-10-13/resource-second-batch/resource-focused-go-test.log)保存输出。统一资源身份尚未实现 | 区分原始文件组件身份与投影资源身份，统一来源adapter；旧parse不可伪装新解释版本，历史generation仍须可读。未将未经验证的同key碰撞登记为事实 |
| B-02/B-08 | ImportService已接流式暂存，独立摘要校验、sealed ReaderAt、root-relative提交及资源预算有定向证据；主Agent复核后仍在改进恢复入口和预算耗尽行为 | cleanup必须有已持有单实例锁的启动权限；同root共享一个owner/预算；不能因持有FD再等待额外FD而挂死；全部真实下载消费者仍未迁完 |
| R-05/R-11 | 即时lost与独立Wait回收已有fixture；受监督磁盘worker开始接入实际下载及安装调用链，尚未完成本批整体验证 | 取消/Drop后仍持锁直到阻塞工作退出；竞速只有校验成功stage获胜并单点提交；队列须限制字节而非仅消息数；安装Journal/恢复和完整能力矩阵仍缺 |

这些复核问题分别归入已有F-11、B-02/B-08、R-05/R-08，不靠增加重复ID掩盖根问题。当前总数仍为40项，没有完整缺陷被标为关闭。

## 一、文件与资源模块

该模块的首要问题是“来源定义怎样成为一个包的同一份可读视图”，不是ZIP读取API选哪一种。

| ID / 优先 | 架构问题与具体位置 | 影响及证据状态 | 完成证据 / 依赖 |
|---|---|---|---|
| F-10 / 根 | **缺少确定的来源覆盖规则。** `store/catalog_generation_repo.go:catalogDefinitionWinners`按parse_runs.created_at及definition ID选择；`catalogGenerationInputs`按source ID排序后登记priority | **确认**：重新解析时间参与“谁覆盖谁”，不能表达明确来源顺序；定义选择会受执行次序影响。真实错误覆盖样例待复现 | 先规定原版/模组/资源包/项目文件优先级、条件与标签合并；不同解析顺序输出同一选择，来源删除/禁用正确回退 |
| F-04 / 根 | **兼容目录与generation双权威。** `service/item_catalog.go:rebuildItemCatalog`先ReplaceCatalog后PublishCatalogGeneration；`store/catalog_repo.go:publish`提前标记succeeded | **确认**：两次发布之间可读状态不同，后一步可能失败；工作台新读与旧接口存在分叉入口 | 列出所有旧消费者、确定唯一发布边界、失败不能留下两种“当前”；依赖F-10 |
| F-11 / 根 | **选择定义与派生摘要没有统一投影入口。** `store/catalog_project_recipes.go:projectRecipeProjection`仅对recipe按获选正文重建；item_catalog builder的名称/标签/图标仍从兼容snapshot产生 | **确认**实现范围，**待验证**项目lang/tag/model覆盖后摘要、正文、图标或关系是否跨来源 | 所有支持资源的名称、关系、正文和图标引用从同一所选输入产生；未知类型保留诊断；依赖F-10/F-04 |
| F-05 / 根 | **包版本复制派生数据，缺乏来源级结构共享。** `catalog_generation_repo.go:PublishCatalogGeneration`每代写terms/pinyin/relations/orders；输出复用判定晚于builder和图标 | **确认**；保留历史时重复贡献和持久索引增长。第二批发布468.434s提供成本证据 | 来源解析结果与包成员/选择分开；不变来源不重算重写；记录写放大与磁盘增长，依赖前三项 |
| F-02 / 根 | **二进制与正文、摘要混装。** `service/mod_content_extract.go:simpleBinaryItem`PNG转Base64 JSON；`store/catalog_repo.go:CatalogSourceSnapshot`读取texture payload；`mod_content_task.go:scopedDefinitions`复用这些payload | **确认**：编码、持久化与驻留成本进入目录构建；没有测出各副本的精确字节占比 | 内容引用、摘要、定义、二进制分开；旧记录可读、引用和恢复正确，不以删除旧数据实现 |
| F-01 / 高 | **归档访问未统一到模块能力。** `service/mod_content_archive.go:readInstanceModArchive`整JAR分配+ReadFull；`resourcefs/archive.go:OpenArchive`有随机访问却每次新开做整份摘要 | **确认**两条通路；重复校验/拷贝成本和完整冷导入代价尚未测量 | 统一访问/身份和句柄所有权；冷校验、句柄复用、外部替换、关闭/取消测试；依赖F-02/F-05 |
| F-03 / 高 | **缺少全局预算与构建工作空间控制。** CatalogSource.Content、builder maps、ExtractedContent、Catalog和render结果并存；图标小缓存不是全局约束 | **确认**结构；历史WorkingSet约2.51GB只证明当时现场，不能直接当Go堆 | 汇总active/scratch/旧新代/正文/纹理/句柄预算；超限行为、峰值堆和进程内存实测；依赖数据布局 |
| F-12 / 根 | **文件解析与资源发布没有闭环。** `service/project_index_task.go:HandleProjectIndexTask`只接受一文件parse；成功不触发完成包视图的发布状态机 | **缺失**自动发布。当前文件保存/解析成功不能证明搜索/RU/构建已经反映变化 | durable事件 → 依赖传播 → 原子发布 → 用户可读状态贯通；删除/移动、连续修改、旧worker、失败和重启；依赖F-10/F-11/F-05 |
| F-13 / 高 | **外部变化发现与核对缺失。** RunProjectFileDispatcher只读已登记变化，不扫描；文件content read只据现场字节调整返回状态 | **缺失**监听/溢出/休眠/周期核对闭环；不等同读接口已返回旧字节 | 外部改动/删除/mtime-size不变替换发现；不可访问不判删除；预算与恢复；依赖F-12 |
| F-07 / 根 | **generation及派生正文/文件回收缺少生命周期契约。** publisher旧代标superseded，无完整GC；旧cursor、查询与构建需要保留引用 | **缺失**回收，不能直接删历史；数据库与blob宽限必须一起设计 | 定义持有期/过期响应、读者/构建引用、失败代清理；证明不会误删使用中的正文/图标，磁盘可收敛 |
| F-08 / 根 | **启动完整检查与再生成数据耦合。** `store/store.go:Open → migrate → CheckIntegrity`无迁移也扫全库 | **确认**启动设计；第二批18m54.357s另计。没有证据可直接删除一致性检查 | 权威/派生恢复边界；损坏发现、升级与普通启动分别验证，规范调整写ADR；依赖F-05/F-07 |
| F-06 / 高 | **热搜索路径与紧凑工作集不匹配。** `catalog_query_read/search/pinyin`SQL候选+过滤+验证；本轮中文259.66ms、拼音958.56ms，而分页约2ms | **确认**样本耗时；**待验证**FTS候选、历史代、排序各占比；不能把它统称读文件慢 | 完整查询计划与语义对照；中文/全拼/首字母/混拼/多语言/排序/filters/regex/RU，不缩减契约。37k实验只作方向证据 |
| F-09 / 根 | **静态资产、注册物品与runtime完整性的边界未完成。** `catalogBuilder.item/finish`依模型、语言和引用推断；动态代码需runtime snapshot | **确认**推断来源；runtime来源协议/完整验收**缺失** | 区分可证实静态与动态未知；明确用户能力边界、版本与来源；不让换语言成为“能执行任意模组注册”的假承诺 |
| F-14 / 高 | **目录分页只限制响应，不限制扫描。** `resourcefs/directory.go:ListDirectory → files.go:listLevel`ReadDir(-1)、逐项路径/Info、全排序，每页再执行 | **确认**工作量与本层总条目增长，cursor不是固定目录版本；巨型目录成本待测 | 决定目录观察/分页一致性及失效策略，再定义扫描预算、并发和取消；没有新增/删除时分页完整性与变化时行为可验证 |
| F-15 / 根 | **Git/构建与文件资源视图尚未共享固定输入契约。** `service/build_mrpack.go:assembleFromPackAuthority`从选择、实例文件和资产组装；`vcs*.go`另有文件访问与快照 | **缺失**统一固定输入端到端验收，尚不能断言每次已有构建错误 | 同一包版本输入可追溯；构建过程中外部替换/保存、删除/恢复、Git快照与产物一致性；依赖F-12/F-07/B-02 |
| F-16 / 根 | **解析复用没有核对预期解析器/环境。** `catalogGenerationInputs`按输入文件及最近成功run选批次，但无parser_version/environment筛选；`persistScopedParse`把environment_sha256写空；project parser版本虽含环境，dispatcher只派未解析事件 | **确认**复用条件缺口；同字节、不同parser/环境的错误复用后果待复现。config revision核对不能代替解析语义核对 | 来源快照明确所需parser/environment；旧结果不能冒充新规则；环境变更触发适当失效，依赖F-05/F-10 |
| F-17 / 高 | **目录创建的恢复模型与文件不同且幂等链断开。** `createProjectDirectory`先CreateDirectory后RegisterProjectFileDirectory，无durable intent；Root.CreateDirectory对已存在目录返回ErrConflict | **确认**：创建成功、登记失败时没有可恢复的创建证据；重复同key会在mkdir处冲突，源码注释“重放填登记”未由控制流支持。未做本轮故障注入 | 明确目录也是操作身份；登记故障/重启/重放恢复同一目录身份，绝不认领外部创建目录；依赖D3 |
| F-18 / 根 | **构建本地fallback脱离选中文件身份。** `build_mrpack.go:assembleFromPackAuthority`对无URL模组按basename遍历overrideSearchDirs，读到非空字节就打包；assembly_repo仅取平台pin摘要，未给该fallback本地file_objects身份 | **确认**选择/字节边界缺口；资产路径另有摘要校验，不能把所有构建均说成未校验 | 本地模组也通过selection→source input→file object选定字节及逻辑路径，构建固定输入并实测摘要；不同目录同名、外部替换与缺文件拒绝；依赖F-15 |
| F-19 / 根 | **任务执行权与目录发布没有同事务fencing。** project parse显式guard owner/epoch/expiry；PublishCatalogGeneration最终事务仅核对config/source/input，WithTx没有通用lease guard；catalog task失败defer用Background直接改pack级build状态 | **确认**最终提交缺少执行身份门禁；心跳取消ctx属于协作取消，不能等价于提交时拒绝旧epoch。过期worker发布/覆盖状态风险待竞争复现 | 发布提交与构建状态更新核对execution/expected state；直接人工重建有独立明确权限；输入相同也拒绝旧worker，依赖F-04/F-12/D2 |

## 二、Rust启动器及Go进程桥接

首要判断：安装计划、下载结果、账号、游戏会话谁拥有状态与取消。外部Rust进程边界可保留，但“存在功能函数”不等于能力链路可用。

| ID / 优先 | 架构问题与具体位置 | 影响及证据状态 | 完成证据 / 依赖 |
|---|---|---|---|
| R-08 / 根 | **完整安装缺少统一锁与恢复提交边界。** DirectoryLock只在install_vanilla生命周期内；loader/install_mrpack后续loader、override、mod下载不由统一安装事务持有锁；repair路径也不同 | **确认**锁范围；并发/中断的实际后果**待验证**。版本JSON先落地后下载 | 计划/执行/校验/提交状态与统一实例锁；首次/修复/重试/并发/取消/恢复结果可证明 |
| R-05 / 根 | **任务和子进程生命周期缺乏结构化所有权。** ConcurrentDownloader及java/install为每文件spawn；run_installer用阻塞child.wait；Go Runner取消父进程不证明Java后代停止 | **确认**所有权缺口；下载批次取消后后台写入、installer残留待复现 | 有界队列；失败/取消join；Windows/Unix子进程树、安装与游戏会话各有明确所有者；依赖R-08 |
| R-02 / 根 | **认证与启动断链。** CLI launch.account_type未消费，launch_options固定Account::offline；keyring/device-flow/refresh是独立代码，账号枚举函数返回空 | **确认**微软账号不能通过这条启动路径注入；status/account catalog语义不完整 | 启动账号选择、refresh、profile/UUID、keyring和过期处理完整链；密钥不进普通输出。若能力未实现则明确不可用 |
| R-12 / 高 | **协议缺少统一的中间结果与终态定义。** main.rs微软login在device_code发success，登录完成再次success；Go scanStdout视单条result为结束，而托管游戏另有result后日志 | **确认**调用场景协议不同；Go当前没有调用auth不能说已发生提前登录成功 | 文档明确phase/action-required/started/terminal/exit及协议版本；各调用者一致处理；依赖R-02/R-05 |
| R-06 / 根 | **mrpack计划与文件应用缺少统一信任/预算/恢复边界。** read_manifest/write_override_group无预算read_to_end，直接写目标；safe_join_relative只判断词法路径 | **确认**实现；越界链接/炸弹等后果待故障注入，不声称已发生 | 归档预算、根内文件句柄、摘要、临时提交、恢复；所有拒绝和中断保留合法原实例；依赖R-08 |
| R-03 / 高 | **多源竞速不是按完成顺序且退出清理不完整。** download_with_race对Vec handles顺序await；abort后立即清理，不等待句柄退出 | **确认**控制流；慢首源和Windows占用待复现 | 任意先完成且验证通过者获胜；坏源不挡好源；取消/rename错误后无活跃遗留写入；依赖R-05 |
| R-04 / 高 | **下载缓存的“有效文件”发布时点错误。** do_download_to有partial就append，不区分200/206及Content-Range；单源do_download先rename后摘要验证 | **确认**200响应会拼接旧partial；实际网络故障复现待做 | 200重下/206范围一致/416策略；长度摘要验证后发布，目标锁与临时名称身份明确；依赖R-08 |
| R-09 / 高 | **Java要求的来源与适配策略分散。** java/registry以版本字符串硬编码要求，find无合格项返回最高版本；launch补检查而Forge/NeoForge安装直接使用find | **确认**选择策略不一致；准确版本要求须与可信版本元数据逐一核对 | 元数据/loader要求作为计划输入；显式Java与自动Java一致校验，旧版/snapshot/新格式拒绝或正确支持；依赖R-08 |
| R-10 / 高 | **网络访问策略各实现自行决定。** download用共享timeout client，auth/microsoft多次Client::new；上游同步下载与自研下载并存，重试/代理/取消不统一 | **确认**策略分叉；不是要求所有请求强行同timeout | 定义metadata/auth/download策略和可取消deadline；代理、重定向、重试/429/断网与错误类型统一；依赖R-05 |
| R-11 / 高 | **Go托管启动桥接没有完整start/stop/reap契约。** service/launcher.Runner托管方法exec.Command、120s timer，无ctx取消分支；scanner协程cmd.Wait，退出前未必给failed信号 | **确认**超时返回不收回进程所有权；实际孤儿进程待复现 | 取消/无result/早退/timeout/游戏退出/服务器重启均有明确定义；与长期游戏会话区分；依赖R-05/R-12 |
| R-07 / 高 | **能力矩阵与验收证据不足。** 四loader源码存在，真实旧证据只覆盖当时组合；version JSON存在/list_installed不证明完整可启动 | **缺失**本轮安装/修复/模组实际加载/账号/进程恢复矩阵 | Windows目标环境各支持组合有当前证据，明确不支持组合；PID只是started不是游戏可用；依赖前述生命周期 |
| R-01 / 中 | **Rust验证入口未持续维护。** tests/cli.rs:24断言String而当前mc字段Option<String>；完整cargo test编译失败 | **确认**本轮复现，原断言已恢复；临时检查18项不能证明当前套件通过。另存在环境拒绝/隐式return跳过 | 完整验证与原场景断言恢复；显式记录忽略/环境不可验项，不能挑选窄测试掩盖失败 |

### 主Agent对启动器的新增复核

| ID / 优先 | 问题与位置 | 证据及具体影响 | 完成证据 |
|---|---|---|---|
| R-13 / 根 | **凭据适配器未选择真实系统后端。** `launcherCore/Cargo.toml:keyring="3"`、锁定3.6.3、`auth/store.rs:save_account/load_account` | **确认**：该依赖没有默认系统features；当前manifest未启用windows-native/apple-native/Linux持久后端，锁定依赖也只有log/zeroize。主Agent核对本地keyring3.6.3的lib.rs cfg和mock.rs：默认mock仅当前Entry保存，新的Entry不持久化。当前save后Entry销毁，不能证明Windows Credential Manager/Keychain已保存；已有真正keyring测试被ignored，注释不是能力证据 | 正确目标平台依赖/运行adapter与明确不可用错误；实际save→新Entry load→新进程load→delete、失败不报成功；凭据不进普通日志/输出 |

另已亲自核实并归入已有ID：R-02的status/logout只是success提示，CLI无提示中的username logout参数；R-12的main分支直接`?`可能绕过统一Protocol.failure/exit-code映射；R-07/R-09的install --java与launch --game-args声明后未被实际调用链消费。当前总数49项，审查仍在继续，未作修复。

## 三、Go后端架构及跨模块治理

首要判断：装配、领域规则、持久化、文件副作用及长期会话如何分层。不能以目录重新命名替代职责改变。

| ID / 优先 | 架构问题与具体位置 | 影响及证据状态 | 完成证据 / 依赖 |
|---|---|---|---|
| B-01 / 根 | **装配放在HTTP层。** httpapi.NewRouterWithProviders接受DB/providers/queue、构造service并RegisterHandler；cmd/server把基础设施传给router | **确认**违反v7依赖方向；handlers未因此直接写业务SQL | 独立composition root装配；HTTP只依赖明确服务端口；任务handler注册失败不得静默忽略 |
| B-02 / 根 | **业务文件副作用散布service，存在多个路径/快照入口。** import/build/mod_content/vcs/run_session/pack_directory直接os调用 | **确认**；需区分系统适配器与业务文件访问，不能机械删除全部os import | 统一文件/对象/快照边界与授权、恢复；service编排句柄，适配器执行副作用；依赖F-01/F-15/R-08 |
| B-03 / 根 | **领域边界扁平且API持久模型耦合。** service.API及同包约2万行承载pack/catalog/projectfiles/build/settings/process；store模型进入各用例 | **确认**维护结构；行数仅为辅助证据 | 按真实用例拆分；窄读取/提交端口；明确哪些业务跨领域，实际调用链可读；不新增无消费者接口 |
| B-09 / 根 | **投影规则与持久化边界含混。** store/catalog_project_recipes、catalog_query_projection承担配方展示/关系、拼音和排序变换及SQL执行 | **确认**职责混合；业务parser版本、投影版本、schema版本影响同一publish | 明确纯projection层与repository职责；同一投影逻辑供全量/增量使用，不复制算法；依赖F-10/F-11/B-03 |
| B-04 / 根 | **规范自身存在冲突。** v7/草案仍保留旧端口/token/账号/旧前端目录，AGENTS和实际本机产品边界已改 | **确认**，不能按过时文字把本机单用户项目改成账号/tenant系统 | 整理权威规范与覆盖关系；用户最终决定优先；架构/契约/验收必须描述同一系统 |
| B-05 / 高 | **架构与跨语言门禁缺失。** verify.ps1只有Go/front构建和有限路由文本检查，无完整依赖边界和Rust能力验证 | **确认**验证入口覆盖；绿构建不证明领域边界 | 可复核依赖方向、契约和三模块验收入口；composition与system adapter允许规则明确；依赖B-01/B-03/B-04 |
| B-06 / 高 | **长期会话状态、广播、磁盘日志无统一串行所有权。** RunSessionHub.Append解锁后迭代subs、写磁盘；Subscribe/unsubscribe修改同map，CloseSession关闭channel；ReadLines扫全文件再截limit | **确认**无锁共享map/channel与全日志扫描；panic/序号乱序待并发复现 | 生命周期/背压/订阅关闭与持久序列一致，重连有界读、日志保留/回收；依赖R-05/R-11/B-02 |
| B-07 / 高 | **外部网络信任与流控未形成统一Provider策略。** provider.DirectDownload仅scheme/host，import清单调用；DownloadClient和HTTPAdapter请求各有timeout但未见统一DNS/redirect目标约束/熔断限流包装 | **确认**已审路径策略缺口；实际私网访问/凭据重定向风险待测试；可信内置asset client有单独allowlist | 区分可信配置/不可信清单，原始及redirect/DNS目标核对；metadata/download预算和重试/缓存。不得以本机部署抹掉输入信任边界 |
| B-08 / 高 | **导入/下载通路以大字节数组传递，预算只限单文件。** provider.DirectDownload ReadAll至200MB，DownloadResult.Content；service再校验/保存/提取 | **确认**接口组织，整包并发峰值待实测 | 流式暂存+校验句柄，跨任务全局预算和取消；不牺牲摘要/失败恢复，依赖B-02/F-02/R-10 |

## 四、修复前必须形成的架构判定

### 主Agent独立复核新增（当前源码，审查仍在继续）

初轮40项之外，下列8项由主Agent亲自读取生产控制流及全目录调用检索确认；加启动器R-13后当前登记总数49项。未进行运行环境故障注入的后果均注明为验收要求，不伪称已在真实包发生。此次只登记，不实施修复。

| ID / 优先 | 根问题与生产位置 | 已确认事实 / 触发与影响 | 后续完成证据 |
|---|---|---|---|
| B-10 / 根 | **SQL所有权与规范未统一。** `task/task.go:Queue.submit/Lease/Recover/finish`直接持有sql.DB并执行队列SQL | **确认**：HTTP脱离SQL不代表全架构满足store唯一SQL层；队列语义与SQL适配同包，现有边界门禁没有覆盖这一冲突。不是认为已有lease算法本身无效 | 明确task领域协议与持久化adapter边界并让规范/实现一致；保持任务状态、幂等和fencing不变量 |
| B-11 / 根 | **启动配置不是有效的单一行为契约。** `config/config.go:Default/apply/Validate`、`cmd/server/main.go`、`httpapi/httpapi.go:validHost` | **确认**：默认18871/5273仍旧；非法数字/布尔值被忽略；main在CLI覆盖后不再Validate，MPACK_DATA还再次覆盖显式-data；QPS/并发/恢复间隔及部分超时只定义不接运行组件。ListenAddr非回环没有被Validate拒绝，Host还允许private IP，不能证明无凭据的回环产品边界强制成立。当前标准脚本绑定回环，无已发生LAN暴露结论 | 输入来源/优先级、拒绝非法值、最终配置验证、回环强制、每个可配置项的真实消费者和干净启动证据；不恢复已移除token或擅改标准环境 |
| B-12 / 根 | **任务运行/退出缺少完整宿主所有权。** `task/task.go:RunOnce/Recover`、`task/worker.go:Run`、`cmd/server/main.go` | **确认**：running deadline只在已过期lease恢复时检查，RunOnce仅WithCancel且心跳续租，活着但挂起的handler不会因声明deadline超时；handler调用无panic隔离；main等待dispatcher而不join worker/probe，再退出/关闭DB。故障/停服后果待注入 | running deadline、panic→明确任务失败、取消/drain/join/退出顺序及进程恢复测试；所有后台owner收束后再释放基础设施 |
| B-13 / 高 | **Provider凭据存储未实现设计边界。** `store/pack_repo.go:PutSecret/GetSecret`、`service/system_config.go`、`composition/providers.go` | **确认**：原始key直接写ciphertext列、GetSecret直接返回；v7要求OS保护/加密和轮换，现实现仅留字段。旧注释仍以已移除的token解释保护，不能当凭据保管证据。未读取或输出真实密钥 | 保持GET不回显，同时完成明确的OS/降级存储、版本/轮换恢复和日志/错误不泄漏验证；不引入本地账号体系 |
| B-14 / 根 | **队列fencing没有覆盖所有业务提交。** `service/publish_task.go`→`build.go/PublishPack`、`import_service.go:handleImportTask`及对应repository | **确认**：catalog/project parse有owner/epoch/expiry事务门禁；build/import/publish用例只收到taskID/requestID或ctx，业务提交无等价execution核对。合作取消不能代替最终事务权限，外部副作用还需要独立提交/恢复策略 | 按任务列出DB/文件/外部副作用门禁；过期/取消/旧worker竞争、直接调用与任务权限区分；不机械把所有副作用塞一个SQL事务 |
| B-15 / 根 | **outbox及缓存回收只有记录，没有运行闭环。** `store/pack_repo.go:AddOutbox`、content/mod仓库写入、`task.KindCacheGC`、composition/main | **缺失**：全生产Go/脚本检索只有outbox写入、remote_cache统计及GC kind声明，未见实际dispatcher/ack/retry/GC handler；表存在不能证明事件消费和存储收敛。资源generation GC另见F-07 | 持久事件owner、消费幂等/重试/背压/retention；引用及grace回收和重启收敛；若某类事件仅作审计，规范应明确，不能伪称驱动状态机 |
| B-16 / 根 | **导入没有固定输入和可恢复操作身份。** `import_service.go:Inspect/Confirm/handleImportTask/extractOverrides`、`store/import_repo.go` | **确认**：本地预览hash只取path+size，执行重开可变path且不重验预览字节；consume preview、submit task、记录taskID分三次提交；handler每次重新CreatePack，无已登记结果pack/阶段。路径字节被替换、提交中断或重试时可能导入不同内容、消耗确认但无task或遗留/重建包。override仍直接os.Create写正式目录，执行阶段无完整预检/Journal。实际故障注入待做 | 同一文件身份固定预览→执行；确认/任务原子绑定；同一操作恢复同一结果包/阶段；归档实际预算及root-handle、partial失败/覆盖/取消恢复 |
| B-17 / 高 | **任务幂等键不能区分完整操作身份。** `task/task.go:submit/canonicalPayload` | **确认**：全局idempotency key查回时只比较payload hash，不核对已记录kind或pack；相同key+payload、不同kind/pack的合法SubmitRequest可回放另一任务。不是多租户问题，而是同一本机队列跨用例别名 | 明确endpoint/kind/pack/请求语义命名空间，真实不同用例同key拒绝及同操作重放；保留已有幂等历史与消费语义 |

新增依据及审查范围见[主Agent审查](../architecture/architecture-root-audit-2026-10-13.md)。初轮条目还需要按冻结代码逐项区分历史事实、已改变的实现及当前剩余缺口；本节不把总数当审查完成标准。

以下不是用户确认清单，由主Agent根据代码、规范、实测继续判断并记录。缺少这些定义时，不给Luna一条“把它改快”的开放任务。

五组判定的行为契约现已在[架构判定文档](../architecture/architecture-judgments-2026-10-13.md)形成第一版。数据格式和迁移实施必须沿这些规则验证，不能据“第一版契约”把所有实现缺口记成已解决。

| 判定 | 必须明确的契约 | 对应缺陷 |
|---|---|---|
| D1 包资源权威 | 来源顺序/条件/合并、静态与runtime、输入及parser环境、获选定义与摘要关系 | F-10/F-11/F-09 |
| D2 发布与持有 | 唯一发布边界、来源分片复用、增量影响、旧cursor/构建引用、GC/启动恢复 | F-04/F-05/F-12/F-07/F-08/F-15 |
| D3 文件与预算 | 统一文件入口、二进制/正文引用、句柄/缓存/队列/构建scratch预算、外部核对 | F-01/F-02/F-03/F-13/F-14/B-02/B-08 |
| D4 启动器能力 | 安装plan→commit、账号、协议终态、进程树取消、网络/下载缓存信任 | R-08/R-05/R-02/R-12/R-06/R-10/R-11 |
| D5 后端分层 | composition、领域用例、纯projection、repository/adapter职责、规范覆盖与门禁 | B-01/B-03/B-09/B-04/B-05 |

## 五、后续GPT-6 Luna派工边界

用户已指定“文档明确后按模块并行修复”，不需要反复索取同一授权。已按台账和行为契约启动三个GPT-6 Luna模块代理，当前推进第二依赖批次；主Agent继续登记和复核架构问题。具体委派附缺陷ID、已定契约、允许文件、依赖与直接验收证据。

| 模块代理 | 负责范围 | 写入边界及依赖 |
|---|---|---|
| 文件与资源（GPT-6 Luna） | F组及对应projection实现 | modules/resourcefs、后端catalog/projectfiles相关service/store、对应消费者与契约；D1/D2/D3先由主Agent形成 |
| 启动器（GPT-6 Luna） | R组、长期游戏会话B-06 | launcherCore、service/launcher、launcher_task与run_session；先D4；不能改队列/HTTP装配或文件索引schema |
| 后端分层（GPT-6 Luna） | B组其余跨模块边界与规范 | cmd/application/httpapi/provider及领域装配；不同时重写catalog/projectfiles/launcher代理拥有的文件，接口变更主Agent协调 |

先并行不冲突的模块职责，存在共享schema/接口/版本语义的工作按依赖顺序推进。迁移取号与契约由主Agent串行协调。每轮交付按缺陷ID汇报，不以“新增很多文件”“单测全绿”或“某小样例更快”作为架构缺陷关闭证据。代码仍保留在既有工作树，不擅自重置、清理、提交或重启共享服务。

## 六、未被判定为缺陷的底座及审查缺口

应保留：os.Root路径约束、持久Journal、输入内容身份、候选解析的lease/fencing、旧generation构建中可读、前端按需摘要分页、Provider DTO边界、不可修改旧migration、Rust进程协议隔离。SQLite/Go/Rust选型本身目前不列为缺陷。

仍需继续核查：完整兼容消费者清单、所有schema和恢复路径、角色与任务fencing在每种副作用中的应用、生产query plan、全语言/pinyin内存、各种来源组合、真实安装能力矩阵、Git/构建固定输入。未完成这些核查前，这是一份有源码证据的第一轮缺陷台账，不能宣称整项目架构审计或重构完成。
