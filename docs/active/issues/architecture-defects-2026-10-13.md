## 2026-12-19 WK3 挂载目录复验

以下范围以[挂载目录决策](../decisions/ADR-2026-12-19-mounted-catalog.md)和[同清单实测](../tests/mounted-catalog-2026-12-19.md)为准。下文按时间保留各阶段判断。

| 缺陷 | 本次解决 | 未覆盖的范围 |
|---|---|---|
| F-02 | 新语义构建不把 JAR 正文、模型、语言和 PNG 写入内容表或来源定义。按文件身份和 ZIP 区间读原文，页面按需渲染。新库实测两类正文行均为零。 | 旧库保留正文，显式索要完整旧格式快照仍需逐条读配方。 |
| F-05 | 按来源共享压缩分段。新发布写输入绑定和版本，当前语言检索、拼音、排序、标签和反向图在内存。重开不追加，切语言不发布，换一份配方有变的模组只新增一段。 | 未证明任意资源大改都能在半秒内合并。旧 SQL 版本继续保留原实现。 |
| F-03 | 语义构建串行准入，包内有界并发，单个活动视图，分段和图标有独立限制，Go 软内存预算可覆盖。已采样真实输入的工作集、私有字节与句柄。 | 软限制不等于整机硬上限。跨构建、导出和其他后台任务的统一字节及句柄账户仍待验。 |
| F-07 | 分段、绑定提示与 PNG 具有容量和时间回收。删缓存后由已验证来源恢复，错源拒绝，历史快照不与新页混用。 | 不删除用户原包、既有历史代或未登记文件。旧 Journal、构建持有和全库回收仍需各自依据。 |

> **2026-12-19 WK3**　B-10 的队列持久化边界与 B-19 的交付输入边界已关闭。F-05、F-03、F-07 和 B-15 仍有待验范围。B-20 按本轮要求跳过 Modrinth 上传测试。CurseForge 已验收不支持发布时的拒绝与原回执保留，未进行外部发布。[WK3 验收](../tests/wk3-integration-2026-12-19.md)。下文保留分期历史。

> **2026-12-13 本周复验**　B-10 队列生产 SQL 已归入 store，27 项用例各重复 20 次。B-19 构建输入绑定及配方、依赖、文件变更后的交付检查失效已复验，原条目中的其他内容校验问题仍须按各自证据判断。B-20 Modrinth 已有远端核对和本机超时、丢回执回归，真实项目发布仍待验收。以下为原登记和历史结论。[任务清单](../project-state/weekly-2026-12-07.md) · [本机复验](../tests/workbench-local-2026-12-12.md)

> **性能排查更新（2026-10-14T10:11:23+08:00）**：同194模组完整冷语义空库处理661.628秒，60秒未达。生产SQL模板与事务内prepare两处已修（100物品400→8 SQL；同75模组采样69.339→47.010秒），但发布仍368.6万逻辑操作，名称排序141.298秒。75模组175.3MB正文双份存储已量化；F-02/F-05/B-09/F-07继续开放。详见[性能排查](../tests/catalog-performance-investigation-2026-10-14.md)。共享未重启/迁移。

> **主Agent直接修复与性能核查（2026-10-14T01:10:56+08:00）**：用户授权接手。B-14共享权限串用已改为调用级独享视图；启动器持久准入/会话共事务、未知拒绝同task重放已接入schema51并通过fixture；原9项仍PASS。B-10只修候选契约未搬SQL，完整恢复/全部副作用仍未验收。当前194模组提取9.22秒，但临时空库完整处理480秒仍未完成，60秒目标未达；F-02/F-05等性能架构仍待推进。详见[修复/性能报告](../tests/primary-repair-and-performance-2026-10-14.md)。共享schema49未重启/迁移；旧失败记录保留为历史。

> **第三批主Agent独立复核（2026-10-14T00:38:17+08:00）**：原B-14的4项及原3组阻断的5项全部PASS；新增共享权限对照PASS、3项缺陷回归FAIL，B-14仍未整体验收。共享API/P7Service.commitFn导致跨包借权、取消串用与交错恢复残留；启动器持久准入仍有缺口。B-10未实施，候选ADR正文仍有反向依赖与仅审计端口。详见[第三批独立复核](../tests/batch3-independent-review-2026-10-14.md)。本轮未修生产代码或操作共享环境；下方旧失败描述受各批次复核范围限定。

> **第二批主Agent独立复核（2026-10-13T22:32:26+08:00）**：上一轮3组具体阻断的5项回归复跑通过；B-14新增4项回归失败：过期lease仍获准、取消穿过授权读取与写事务、等长快照/不同包版本指纹碰撞。B-14的当前Authorize/Commit只是前置检查+审计，没有保护真实业务提交，不能按“已实施”验收。B-10仍仅计划。详见[本批独立复核](../tests/batch2-independent-review-2026-10-13.md)。本轮未修生产代码或操作共享环境。

> **主Agent独立完成复核（2026-10-13T20:33:14+08:00）**：第一批不合格。B-13生产reader/事务仓库丢SecretBox、B-12超时handler与重试重叠、B-18终态与heartbeat竞争均已由新增fixture复现。原“第一批已修复/生产接入✅”不足以关闭这些项。当前Node24下Web191契约已复跑全部通过。详见[完成情况复核](../tests/repair-completion-check-2026-10-13.md)及[复现证据](../tests/evidence/repair-completion-check-2026-10-13/summary.json)。本轮仅检查，没有修生产代码。

# 架构缺陷台账：主Agent最终复核

日期：2026-10-13。状态：**审查已交付；第一批修复已获用户授权并实施（2026-10-13 下午）**。审查人：主Agent本人，Luna未承担本轮审查与验收。

用户最新要求优先于此前实施安排及附带文档。所有代理已经停止，已有源码改动保留。总体结论、覆盖矩阵及盲区见[独立审查报告](../architecture/architecture-root-audit-2026-10-13.md)。

**第一批已完成（本次会话，主Agent本人实施并复核）**：R-01、B-01、B-12、B-13、B-17、B-18，以及 R-11 的「入队漏 PackID」部分；另修一处 flaky 测试（`service/launcher` Windows Job 标记文件竞态）。逐条的源码实现／生产接入／自动测试／动态验收／剩余风险见下方各行的「第一批」小段，证据索引见 `../tests/evidence/batch1-2026-10-13/README.md`，架构决定见 [ADR-2026-10-13 执行所有权与凭据信封](../decisions/ADR-2026-10-13-execution-ownership-and-secret-envelope.md)。

**第一批未做**：B-10（task 包直接执行 SQL）与 B-14（业务提交权限）未改，理由见各行；R-05 剩余、B-11、R-13 未开始。共享服务未重启、未迁移、未另起实例或数据目录。

**第二批已完成（2026-10-13 晚，主Agent本人实施并复核）**：独立复核指出的 3 组阻断（B-13 加密适配器未贯通真实装配链、B-12 超时后 handler 脱离监督与重试重叠、B-18 已成功任务被心跳失权覆盖）全部收口，5 项复核回归由 FAIL 转 PASS；并在第二批继续推进 B-14（业务提交授权）接入 import/build/publish/启动器安装/启动器启动。逐条记录见下方各行「第二批」小段，证据索引见 `../tests/evidence/batch2-2026-10-13/README.md`，架构决定见 [ADR-2026-10-13 提交授权与任务持久化计划](../decisions/ADR-2026-10-13-commit-authority-and-task-persistence-plan.md)。

**第二批未做**：B-10（SQL 归 store）本轮只完成设计与搬迁计划，未动源码——半截迁移会让「谁在写 SQL」比现状更难回答；重试恢复同一对象（B-16）、发布 unknown outcome（B-20）、R-05 阻塞工作监督的剩余部分仍未开始。共享服务仍未重启、未迁移、未另起实例或数据目录。

本台账保留52个稳定登记ID：F-01至F-19、R-01至R-13、B-01至B-20。**计数含已改善的历史登记项，不是52个当前已复现bug。** 原40项及后来9项均按冻结源码重新判断，新增B-18/B-19/B-20。历史实施记录原文保存在[复核前快照](history/2026-10-13-architecture-defects-before-root-audit.md)，只供追溯，不授权继续修复。

## 记录规则

- **确认**：亲自读取源码证明实现事实/分支；具体事故未做故障注入时明确标注“后果待复现”。
- **缺口**：缺少能力或闭环，是交付债务，不伪装成已经发生的事故。
- **源码改善**：原触发路径已经修正，有对应测试窗口；完整端到端或故障验收不足，不能继续用旧代码描述现状。
- **根**：先决定权威、身份、所有者或生命周期；**高**：一致性、恢复、主要能力、预算；**中**：边界/门禁/维护性。优先级不代替证据强弱。

每条的验收列是以后修复的完成条件，本轮没有执行这些修复。当前定位使用文件+函数，避免因未提交大改动导致旧行号误导；冻结文件SHA256见报告中的证据链接。

## 一、文件与资源：19个登记项

| ID / 优先 | 当前判断及源码定位 | 触发/影响和证据界限 | 后续完成证据 |
|---|---|---|---|
| F-10 / 根 | **12 月复核：静态顺序保守处理，运行时仍有证据缺口。** 已对语言冲突、标签覆盖与未求值的显式条件保留未决。 | 十一月 AE2 两版归档存档均按 vanilla、mod_data 启用，世界自己的数据包目录为空。两份真实日志均加载 3,419 个配方。 [存档证据](../tests/evidence/historical-resolution-2026-12-08/archived-ae2-world.json) | 仍需世界数据包冲突用例、NeoForge 动态条件及本版实机对照。 |
| F-04 / 根 | **源码改善：生产双发布已移除，兼容读走generation。** item_catalog.rebuildItemCatalog只PublishCatalogGenerationWithInputSet；GetItemCatalog/Item/Tag/Icon及store generation reader | current指针、状态及outbox同末事务；旧ReplaceCatalog仍存在不能证明生产双写。残余是消费者代次传递及全部真实交互验收，领域不一致另归F-11 | 新旧所有消费者固定代一致；重建失败/发布窗口/旧cursor；源码50加载后真实端到端 |
| F-11 / 根 | **确认：部分纯投影与二次领域选择并存。** catalogresolver/projector.go、service/catalog_contributions.go、item_catalog.go；store/catalog_generation_repo.go及catalog_project_recipes.go | 原始组件按path/component选，publisher再按公开key选；lang/tag、名称/图标及全部kind未共用纯领域结果。项目worldgen/biome与模组worldgen registry adapter差异已由原函数fixture证明。当前RawResourceIdentity.Key两端都是五字段，不登记旧四/五字段猜测 | 原始组件/公开资源身份及adapter版本统一；摘要/正文/关系/icon同一解释；未知kind保留诊断；旧代兼容 |
| F-05 / 根 | **确认：generation复制派生数据，来源结构共享不足。** store/catalog_generation_repo的各投影/term/pinyin/relation/name-order写入 | 不变来源仍重写；复用判定晚于builder/icon成本。历史发布468.434秒是旧运行观测，不归因于单一语言或磁盘 | 不变artifact共享，pack绑定分离；写放大/磁盘增长/全量增量同语义数据 |
| F-02 / 根 | **确认：PNG/正文/摘要混装。** service/mod_content_extract.simpleBinaryItem、catalog贡献payload及图标渲染 | PNG转Base64 JSON，SQL读取及渲染发生拷贝；局部blob引用没有迁完来源链；75模组实测175.3MB正文分别保存在definition及兼容mod_content，库约860MB（非全库副本比例） | 摘要/正文/二进制引用分离，旧记录可读、引用恢复正确；不删旧数据冒充解决 |
| F-01 / 高 | **确认：归档访问分叉与重复整份校验。** service/mod_content_archive.readInstanceModArchive；resourcefs/archive.OpenArchive | 前者整JAR分配/ReadFull，后者随机访问仍每次整摘要；冷导入、外部替换及复用成本未完整测 | 统一固定字节/句柄owner，冷校验与复用、替换/取消/关闭；与F-02/F-05配合 |
| F-03 / 高 | **确认：缺少进程全局资源预算。** contributions/builder/ExtractedContent/icons/generation及build工作集 | 旧新代、payload、解码纹理、队列/扫描、scratch并存；图标局部限额不等于全局。2.51GB WorkingSet不是Go堆 | 全局字节/FD/磁盘账户和超限政策；峰值、并发、取消释放及持有者验证 |
| F-12 / 根 | **缺口：文件parse到包视图发布未闭环。** project_index_task.HandleProjectIndexTask、project dispatcher、file changes/outbox | 接受单文件批次不能证明目录搜索/RU/构建反映最新修改；保存/移动/删除失效传播不完整 | durable事件→依赖传播→原子发布→用户可读状态；连续修改/旧执行/失败/重启 |
| F-13 / 高 | **缺口：外部变化发现与核对。** RunProjectFileDispatcher处理已登记变化；Root现场读取 | 未见完整监听、溢出、休眠与周期核对；同size/mtime替换和外部删除不靠事件自动发现。不能声称现场read一定返回旧字节 | 外部改/删/移动及不可访问区别，监听溢出补扫、周期预算与恢复 |
| F-07 / 根 | **缺口：generation/blob/正文/Journal清理与读者生命周期。** publisher superseded、resourcefs.FinishWrite、Hub等持有者 | 旧代只标superseded；没有完整引用保留和GC。FinishWrite失败被忽略，已完成intent不在Pending，需宿主清理闭环；不能直接删历史 | 旧cursor/查询/构建持有，过期响应、失败代/暂存清理，磁盘收敛且不误删 |
| F-08 / 根 | **确认：普通启动仍完整扫库。** store.Open→migrate→CheckIntegrity | 无新迁移仍quick_check/foreign_key_check；18分54秒为旧运行检查单独计时，不是当前新实测，不据此直接删除校验 | 权威/派生恢复与校验政策；正常启动/迁移/损坏分别验收并记录ADR |
| F-06 / 高 | **确认样本/缺口：热搜索工作集与完整性能证据。** catalog_query_read/search/pinyin SQL路径 | 历史中文259.66ms/拼音958.56ms、分页约2ms；成本未完全分解。37k/约33MB实验不是全部语义预算，JEI热路径不等于冷重建 | 全查询计划与语义对照：中文/全拼/首字母/混拼/多语言/排序/filter/regex/RU；冷/热全量增量 |
| F-09 / 根 | **缺口：静态推断与runtime能力。** catalogBuilder.item/finish、mod_content解析与runtime声明 | lang/model/recipe引用只能证明静态线索，不能完整证明任意模组游戏注册；runtime snapshot协议和验收未完成 | 静态/动态unknown边界，runtime来源/版本/完整性与用户能力声明 |
| F-14 / 高 | **确认：目录分页只限响应。** resourcefs.ListDirectory→listLevel ReadDir(-1)/Info/sort | 每页重扫全层；cursor是名字而非固定观察版本，巨目录成本/变化缺项重复待动态测 | 观察版本/失效策略、扫描/并发/取消预算，静态完整分页与变化行为 |
| F-15 / 根 | **确认边界缺口：Git/构建/Resolve未共用固定输入。** vcs_files.collectVCSFiles、mods.ResolvePack、build_mrpack.assembleFromPackAuthority | 多次SQL读取/资产读取与现场文件读取不统一；Git预览/restore有事务重核应保留，不能说所有VCS操作都无保护 | 一致selection/config/revision/file input清单；执行中外部变动和历史恢复；产物可追溯 |
| F-16 / 根 | **源码改善+缺口：预期parser/environment已绑定，环境失效调度不足。** catalog_input_set、currentCatalogParseRun、project parser/dispatcher | production typed InputSet按expected版本/环境选run，首末事务核对；旧“完全不核parser/environment”已过时。环境变更后重派所有必要来源、adapter新版本迁移未闭环 | 同字节跨parser/env不误复用；配置/环境变化触发正确新run，旧事实不回写冒充新解释 |
| F-17 / 高 | **确认：目录mkdir与登记无恢复意图。** service/project_file_service.createProjectDirectory、resourcefs.CreateDirectory | mkdir成功、Register失败后无origin记录，下次同key再次CreateDirectory因已存在冲突；注释称补登记与代码不符。未做SQL失败注入 | durable目录操作ID、登记故障/重启/重放，不能认领外部已有目录 |
| F-18 / 根 | **确认：构建local fallback脱离选中字节身份。** build_mrpack.assembleFromPackAuthority、store/assembly_repo.go | 无URL模组按basename在overrideSearchDirs找非空字节；未由selected file_object定位。资产分支另有摘要不能混为全未校验 | 本地和平台同一selection→input→file对象；同名/替换/缺失明确拒绝 |
| F-19 / 根 | **源码改善：catalog执行权已入首末事务。** CatalogPublicationAuthority/checkCatalogPublicationAuthority及project parse guard | owner/epoch/expiry与input重核已接入，失败状态亦有授权入口；旧“catalog最后无fencing”不再成立。跨业务副作用问题在B-14，真实竞争验收仍缺 | 源码50实测过期worker不得发布/改状态、direct权限与复用分支同门禁 |

## 二、Rust启动器与Go桥接：13个登记项

| ID / 优先 | 当前判断及位置 | 触发/影响和证据界限 | 后续完成证据 |
|---|---|---|---|
| R-08 / 根 | **源码改善+缺口：全实例锁、后端单次准入已接入，内核安装提交/固定计划/恢复仍欠缺。** Rust lock.InstallContext、install/loader/mrpack；Go artifactForInstall/recordLauncherInstall | 当前owner Arc保留到实际阻塞工作退出，不再说只有vanilla持锁。version JSON先写、list只看JSON；安装artifact只Stat、不核SHA/size；记录实际MC/loader身份不足 | 固定计划及Journal/installed证明，安装/repair/retry/取消/恢复，产物摘要与实际身份绑定 |
| R-05 / 根 | **部分改善：下载磁盘owner；installer/日志/整体生命周期欠缺。** download/owned_io、loader.run_installer、java.detect、main.stream_game_output；Go launcher | 四磁盘worker、Drop后持锁/owner改善；installer child.wait和探测output无独立deadline；无界日志mpsc/单行及pipe drain可能拖住退出。Go generic也用processTree，不能再说仅杀父进程 | 结构化取消/join、子进程deadline/reap、按字节背压、全流程owner和host退出政策 |
| R-02 / 根 | **缺口：真实账号能力链和status/logout。** main/auth/launch.command；Go SubmitLauncherLaunch | 当前非offline明确拒绝，不能再说忽略后偷偷offline；微软flow/refresh未接launch，status/logout只是success，提示的logout --username也非CLI参数 | 真实账号profile/refresh/存储/退出登录链，或明确不可用；设备码为中间事件 |
| R-12 / 高 | **部分改善+确认：统一终态/错误通道不足。** main.rs ?分支、protocol、Go scanStdout及launcher handler | device-code action-required已修正；若干?绕统一failure/exit-code；handler ex.Succeed与RunOnce重复终态见B-18；跨命令result语义需完整contract | 每command明确action-required/installed/started/terminal/exit；一次终态、统一失败及Go消费 |
| R-06 / 根 | **确认：mrpack/metadata计划的信任、预算与恢复不足。** mrpack read_manifest/plan/extract_overrides、java.install component_dir.join(rel_path) | ZIP read_to_end与直接override写目标无总限额；路径只有词法检查，无统一根cap/链接/别名检查；manifest与override重开可变路径；SHA512/多download未完整消费；Java metadata path直接join | 固定归档、预检预算、根内受控提交、路径别名/链接/摘要/重复目标，失败不损合法实例 |
| R-03 / 高 | **源码改善：按校验完成竞速，winner stage单点提交。** download/cache FuturesUnordered、StagedFile/owned_io | 原Vec顺序await与先rename后验证已不成立；坏快源/慢源/取消等fixture在冻结测试窗口通过；真实网络/Windows拒绝清理/重启仍未完整验收 | 真实多源及取消/提交失败/cleanup拒绝无活跃写入或错误winner；与R-05/R-08一起验收 |
| R-04 / 高 | **部分改善+确认：resume身份及缺元数据校验。** cache.download_source_stage_with_client、item.FileChecker | 200重下/206起点核对及校验后发布已修正；a.jar/a.json都with_extension(partial)→a.partial，目标锁不同。206只看起点前缀；416和无SHA/size路径缺完整验证，已有无摘要文件即skip | unique operation/target/source临时身份；完整Range/416/缺摘要政策，碰撞与竞争fixture |
| R-09 / 高 | **确认：Java要求/显式选择不一致。** java.registry.find/required、java.detect/install、Forge/NeoForge、main.run_install | 无合格find返回最高低版本，launch补下限而installer直接用；显式launch只查文件，install --java丢弃；版本硬编码/格式策略和metadata javaVersion未统一 | 可信MC/loader计划要求、显式/自动一致检查，旧版/snapshot/未来格式、探测deadline |
| R-10 / 高 | **确认：网络/metadata信任分叉。** cache client、auth Client::new、java reqwest::get、Fabric/Quilt上游同步请求、install metadata | download有timeout但auth/metadata政策不同且总JSON字节限额不足；manifest sha1/size未核，installer常无digest。代理/重试/429/断网策略未贯通 | 分用途明确deadline/取消/配额/代理/重定向，metadata摘要/总量与错误语义 |
| R-11 / 高 | **第一批修复其中一项；其余仍缺。** Go launcher generic/LaunchManaged/process_windows；launcher_task；run_session API/Hub | Windows suspended Job、即时lost与独立reap已改善。**第一批**：`launcher_task.SubmitLauncherInstall/SubmitLauncherLaunch`入队补`PackID: strPtr(p.PackID)`（原为NULL），删包活动任务守卫重新可见 | **源码实现**✅ 两处提交点；**生产接入**✅ 走真实入队链；**自动测试**✅ `TestLauncherSubmitCarriesPackScope`（回读库里`pack_id`，修复前`<nil>`失败）；**动态验收** 待（需真实游戏启动，需用户授权）；**剩余风险** LaunchManaged启动前无ctx检查、取消分支允许started胜出、Subscribe伪造IsLive、PID0/log0旧starting永久跳过、stop/reconnect/host退出协议 —— 均未开始 |
| R-07 / 高 | **缺口：能力声明与当前目标平台矩阵。** cli/install/list_installed/main、Go安装记录 | 四loader函数不是实游戏证据，JSON/PID不证明完整安装/模组可用；game-args声明未消费。旧历史成功不能验收当前源码 | Windows各支持MC/loader/Java/account组合实测安装/repair/加载/退出/恢复；明确unsupported |
| R-01 / 中 | **第一批已修复：lock 已与 manifest 一致。** Cargo.toml/Cargo.lock与Rust tests | 根因是`Cargo.lock`里`mpack-launcher`的依赖清单少了直接依赖`windows-sys`（包本身已在lock中）。`cargo update --offline`只补这一条依赖边（0 个包升版），`cargo tree --locked --offline`由退出101变为退出0 | **源码实现**✅ lock +1 行（`git diff --numstat`：`1 0`）；**生产接入** N/A（构建期）；**自动测试**✅ `cargo test --locked --all-targets` = 130 通过 / 0 失败 / 1 既有 ignored（keyring 真实凭据，未冒充通过）；**动态验收** 无（纯依赖解析）；**剩余风险** 无。证据：`batch1-2026-10-13/cargo-test-locked.txt` |
| R-13 / 根 | **12 月 Windows 凭据专项已通过。** 十月发现的默认非持久 mock 已由平台系统适配器替代。 | 真实系统凭据专项以独立进程写、读、删随机合成条目，再验证不存在。常规 Rust 套件默认略过此专项，未使用外部账号。 [专项证据](../tests/evidence/historical-resolution-2026-12-08/windows-credential-fixture.json) | 其他操作系统的凭据存取需分别验证。 |

## 三、Go后端：20个登记项

| ID / 优先 | 当前判断及位置 | 触发/影响和证据界限 | 后续完成证据 |
|---|---|---|---|
| B-01 / 根 | **第一批已修复：Queue owner 唯一。** application/composition.HTTP；service.NewTaskAPI→task.NewHTTPAdapter | 原`NewHTTPAdapter(db)`在传输侧另建Queue，`running`映射不共享。**第一批**：`NewHTTPAdapter`只接受composition装配好的`*task.Queue`；`service.NewTaskAPI(queue)`；composition把worker队列注入；httpapi测试夹具改走`newTaskAPIForTest`（同一queue）。类型上已不可能再造第二个队列 | **源码实现**✅ `task/http_adapter.go`、`service/task_api.go`、`composition.go`、9处测试夹具；**生产接入**✅ 唯一HTTP装配路径；**自动测试**✅ `TestHTTPAdapterPauseCancelsRunningHandlerOnSameQueue`（断言pause在2s内到达运行中的handler ctx）、`TestHTTPAdapterWithoutQueueIsUnavailable`；**动态验收** 待（需起真实服务，需用户授权）；**剩余风险** 退出join/注册失败仍属B-12/B-01残余，未做 |
| B-02 / 根 | **部分改善：流式暂存，业务文件副作用未统一。** blobstore/staging、import下载；build/vcs/override | 共享root Stager、独立摘要、sealed reader、受控root提交及startup恢复可保留。其余文件/SQL提交缺operation恢复；build rename后Register失败直接Remove(finalPath)可影响并发同path，后果待注入 | file capability/固定字节/operation journal统一；跨卷/占用/权限/SQL失败/并发同产物与恢复 |
| B-03 / 根 | **确认：API facade承担过多领域和生命周期。** service.API、P7 wrapper、mods/content/vcs/catalog/launcher | 同对象拥有数据库/provider/queue/Hub、规则和文件副作用；展示补拉fire-and-forget仅每请求限5，无全局去重/退出owner | 按真实用例拆分并保留兼容facade；明确依赖端口、后台owner和事务责任，避免空接口 |
| B-09 / 根 | **确认：store仍含领域解释及投影。** catalogDefinitionWinners/projectRecipeProjection、name/pinyin/orders | publisher与service普通projector并行决定结果；存储测试不能独立证明领域全量/增量一致 | 纯版本化resolver/projector结果由store持久化，领域与SQL独立对照 |
| B-04 / 中 | **部分改善：活跃规范冲突已校正，源码配置仍旧。** AGENTS/v7/开发规范/治理ADR及config | 已修四规范的端口/token/账号/web3口径；不恢复用户已移除token/tenant。全规范+源码/脚本一致门禁不足，具体运行缺陷B-11 | 单一有效政策，规范/配置/脚本/契约门禁，剩余冲突明确范围 |
| B-05 / 中 | **缺口：门禁只覆盖部分架构边界。** HTTP AST/递归验证脚本、Go/Rust/Web验证入口 | HTTP无infra依赖通过不证明task/store所有SQL边界或全跨语言能力；当前Rust锁已失败，完整UI/真实游戏未覆盖 | 全边界和跨语言/目标平台release gate，失败/忽略/环境不可验清楚记录 |
| B-06 / 高 | **部分改善+确认：日志与session observer身份、预算、恢复。** run_session.Append/Subscribe/IsLive/ReadReplay、StaleRunSessions/SSE | 串行写和close/send竞态及回放gap改善；全局锁内写盘可阻塞全部session，订阅数/字节及retention无完整预算；Subscribe创建live误当进程owner，旧零PIDstarting跳过 | observer与subscriber分离、背压/持久水位/保留/重启；终态SSE、慢盘和慢消费验收 |
| B-07 / 高 | **部分改善：Provider网络拒绝；配额/缓存政策未闭合。** provider/network_policy/http_adapter/direct | URL/DNS实际Dial/redirect/private拒绝可保留；ReadOnlySideEffectQPS等未消费，remote cache/circuit/retry治理欠缺；proxy另有可信配置边界 | 明确metadata/download信任、QPS/并发/429/cache/代理/熔断及deadline，原拒绝场景保留 |
| B-08 / 高 | **部分改善：import流式；其他消费者仍整对象。** direct.Download兼容、mods.Add/Update、vcs_assets、archive、build/readArtifact | 当前真实路径仍[]byte/ReadAll/ReadFile、Base64 task payload及build复制。streaming core并不证明全生产消费者有总预算 | 所有大对象端口/暂存/ReaderAt迁移，进程全局预算、取消/cleanup/峰值证据 |
| B-10 / 根 | **已关闭**。队列状态机留在 task，持久化和 SQL 位于 store。 | 生产文件扫描新增普通和带上下文的查询、写入、预编译方法及 SQL 驱动导入检查，保留反向依赖检查。 | [边界测试](../../../apps/server/internal/task/persistence_boundary_test.go)覆盖适配层，队列取消、恢复、过期提交与重试回归保留。 |
| B-11 / 高 | **确认：effective config合并/校验与消费不一致。** config.Load/apply/Validate、cmd/server/main | Default18871/5273仍旧；非法值忽略；Validate先于CLI覆盖且不重验；MPACK_DATA盖显式-data；QPS/concurrency/recover及read timeout未消费；无最终强制loopback。实际dev运行18872/5271，不声称当前LAN暴露 | 最终配置单一权威、明确优先级/错误、实际消费与禁止LAN政策；不恢复token |
| B-12 / 高 | **独立复核不合格：panic有改善，deadline留下活跃handler；shutdown join仍缺。** task.RunOnce/runHandler、task_worker、cmd/main退出 | **第一批**：每次handler调用在`executionTimeout`内运行（默认=task deadline，`WithExecutionTimeout`可覆盖）；只有`DeadlineExceeded`算超时，暂停/取消继承的`Canceled`走保留持久状态的取消路径；panic在runner内recover，落成不可重试`task_panic` | **源码实现**✅ `task.go` runHandler/RunOnce；**生产接入**✅ 所有经RunOnce的handler；**自动测试**✅ `TestHandlerPanicBecomesDurableFailure`、`TestExecutionDeadlineFailsHungHandler`（修复前：panic 逃逸杀死进程、挂起handler永不返回）；**动态验收** 待（需真实长任务hang/退出故障注入）；**剩余风险** 退出未join所有worker/probe/补拉、HTTP recover不保护worker —— 未开始 |
> **第二批（2026-10-13 晚）**：明确「任务这一轮结束 ≠ 实际工作结束」。`runHandler` 返回 `handlerRun{abandoned}`；遗留 goroutine 由 `supervise` 接管，持有 owner 记录（`SupervisedExecutions`）、有界收尾预算（`defaultDrainGrace=5s`，`WithDrainGrace` 可调）与提交 fence（旧 epoch 的 Succeed/Fail 被拒）。状态机 draining→quarantined→退出释放。**重试准入契约变更（已写 ADR）**：上一轮工作未退出时拒绝启动新一次执行（`ErrOrphanWorkActive` / `task_orphan_work_active`，可重试）；隔离后不再重复消耗等待预算。进程退出 `main.go` 调 `queue.Drain` 并日志残留。**复核回归** `TestPrimaryReviewTimedOutHandlerCannotOverlapRetry` ✅；新增 6 项回归（重叠、事后提交被拒、owner 记录、隔离即拒、配合收尾不阻塞下一次、drain 报告），其中 4 项经「回退关键改动」验证修复前失败。**剩余风险** 遗留工作若永不退出只能停在隔离态（需人工/重启）；真实长任务 hang 与退出故障注入仍待动态验收。
| B-13 / 根 | **独立复核不合格：底层加密有实现，生产及事务仓库接入断链。** platform/secretbox.go、store/pack_repo.PutSecret/GetSecret | 原实现原文写`ciphertext`且`key_version`恒为1。**第一批**：`platform`成为密钥保护唯一owner（用户配置目录`mPackStation/secretbox.key`，32字节随机密钥、tmp+rename、0600），AES-256-GCM封装写`key_version=2`；`key_version=1`历史行按原文返回并在下次写入升级；无密钥时`PutSecret`失败关闭 | **源码实现**✅ `platform/secretbox.go`、`pack_repo.go`（`NewRepositoryWithSecrets`）；**生产接入**❌ NewRepositoryWithReader及WithTx/WithReadTx未携带SecretBox，生产读写与事务读取的独立回归均失败；SetCurseForgeKey存储阶段返回secret box unavailable；**自动测试**✅ 8项：明文不入库/版本=2/往返一致、篡改密文拒绝、异密钥拒绝、旧行可读并升级、无密钥失败关闭且不落行、空读、密钥文件权限（Windows因os.FileMode无法表达owner-only ACL而显式Skip并说明）；**动态验收** 待（需重启服务验证旧key可读，需用户授权）；**剩余风险** `config.SecretsPath()`的跨重启`secrets.json`仍是明文；密钥轮换未实现 |
> **第二批**：密钥归属收口到 composition：新增 `application/composition/secrets.go`（`SecretKeyPath` + `installSecretBox`），装配前 `store.SetDefaultSecretBox` 安装为进程默认。store 内只有**一个构造点** `newRepository`，`NewRepositoryWithReader(AndSecrets)`、`WithTx`、`WithReadTx`、嵌套事务一律经 `withExecutor` 继承同一 box；装配失败保留 `secretsErr`（失败关闭）。**复核三项回归全部通过** ✅；新增 7 项回归（reader 视图、显式 box 不混淆、写/读/嵌套事务、异密钥拒绝、失败关闭逐视图、旧 v1 行经 reader 与事务可读）+ service 生产构造链（`service.New(db, reader)`）+ composition 安装链测试。**剩余风险** `secrets.json` 明文双写仍在；密钥轮换未实现；Windows owner-only ACL 无法用 os.FileMode 表达（已显式记录）；真实进程端到端读取待授权重启。**门禁追加加固**：`SecretBox.Open` 由非严格 base64 改为 `Strict()`——非规范编码此前被静默重解释成另一串字节，把「信封损坏」误诊成 tag 失败；新回归把 `payload%3==2` 的尾随 padding 位情形钉在「信封损坏」这个诊断上，回退 `Strict()` 即失败。
| B-14 / 根 | **源码改善：调用级权限隔离及启动器持久准入已接入；全部副作用/固定输入/恢复仍未整体验收。** service/api.withFencedCommit、launcher_admission、store.launcher_operations；详见2026-10-14修复/性能报告 | ctx取消是协作，不能替代事务提交权限；旧执行可进行文件/外呼/记录。launcher入队漏PackID还绕开DeletePack活动守卫，具体归R-11 | operation/execution authority在业务提交核对，外部不可逆动作采用明确单次/unknown协议；旧worker竞争 |
> **第二批**：新增提交授权（`task.Execution.Authorize`/`Commit`，`ErrCommitNotAuthorized`）：绑定 operation 身份（kind/pack/key）、owner+epoch、预期持久状态、输入版本；授权读取走独立有界 context（取消后仍能给出「无权提交」而非 `context canceled`）；每次授权通过写 `task_events` 审计。已接入 import / build / publish / 启动器安装 / 启动器启动 五个实际副作用入口，各自指纹化输入。新增 task 层 6 项 + service 生产层 1 项回归（build handler 在其轮次结束后醒来必须拒绝且不产生产物；去掉授权调用后该测试失败）。**剩余风险** import/publish/launcher 的真实副作用动态验收待共享环境重启；重试恢复同一对象（B-16）与发布 unknown outcome（B-20）仍需单独收口。
> **第三批（复核后收口）**：第二批独立复核判 B-14 不合格，给出 3 组问题、4 个失败回归，本轮按根因重做。**（1）租约过期即失权**——`running` 行在「租约过期」到「Recover 重置」之间保持同一 owner/epoch，只查 status/owner 会放行队列已放弃的执行；`assertAuthority` 把 `lease_expires_at > now` 作为 fence 第四项，`Authorize` 与 `Commit` 共用。**（2）提交即一个受 fence 保护的写事务**——核对改为在写事务**内部**读行，审计事件与调用方的业务库写入（`CommitEffect` 的 `fn`）同事务落库，写不成立则整笔回滚；审计区分 `attempted` 与 `applied`，不再用「business commit authorized」暗示业务已提交。**（3）输入版本改为内容身份**——`digestFields`（长度前缀 + SHA-256）绑定快照字节、文件字节、包版本 ID、远端 version ID、制品路径与实例目录；等长不同字节的输入不再共享同一个版本号；import 从 size/mtime 改为暂存包内容摘要。**（4）准入读取不受取消影响**——`admissionContext` 让「我是否还能提交」在取消后仍可回答，而不是退化成 `context canceled`。**生产接入**：import（建包 + 实例目录绑定）、build（构建输入登记 + 产物登记）、publish（release 准入行）、launcher install（安装记录）的库写入都进同一条 fence；文件/网络/进程留在事务之外，由准入记录保护。**回归**：复核 4 项 overlay 全部 FAIL→PASS（`../tests/evidence/batch3-2026-10-13/authority-regressions-after.log`）；新增仓库内正式回归 `task/commit_fence_regression_test.go`（3 项）、`service/input_version_identity_test.go`（5 项）、`service/publish_commit_boundary_test.go`（先授权→再取消→后写准入，release 无行）。**剩余风险** 外部副作用的 unknown outcome 属 B-20；install 部分落盘的恢复属 B-16；B-10 的 SQL 搬迁仍未实施（方向已在 ADR 中明确为 task → store）；真实进程动态验收待共享环境动作。
| B-15 / 根 | **12 月复核：项目索引本地投递与限定范围回收已运行。** | 项目改动、移动、登记事件原子入队和确认，短暂失败退避，无效事件保留及放行原变更日志，其他事件为事务留痕。周期任务限批清理过期已确认行、失败目录派生行、图标暂存和按引用保护的旧导入副本。 [本轮验收](historical-resolution-2026-12-08.md) | 通用 blob 引用宽限、磁盘远端缓存和有效发布代次回收待实现。 |
| B-16 / 根 | **确认：导入预览可变、入队与操作身份断开。** import_service.Inspect/Confirm/handleImportTask、import_repo | local hash=path+size，不是真实byte hash；保存用户原路径，执行重开；Consume→Submit→SetConsumedTask三次提交；重试再CreatePack而非恢复同operation。override词法路径+直接写目标，半成品缺恢复 | 固定预览字节/摘要、确认与入队原子身份、pack/阶段持久化、拒变动与恢复同对象；归档预算与受控根 |
| B-17 / 高 | **第一批已修复：幂等身份含业务操作。** task.Queue.submit/task_idem_keys lookup | 原只比较canonical Payload hash。**第一批**：命中键时先比`task_idem_keys.kind`，再载入原任务比kind与pack作用域，不一致即`ErrIdempotencyConflict`；同包同kind的规范payload仍可重放 | **源码实现**✅ `task.go` submit + `samePackScope`；**生产接入**✅ 所有带幂等键的提交；**自动测试**✅ `TestSubmitRejectsIdempotencyKeyReusedAcrossKind`、`TestSubmitRejectsIdempotencyKeyReusedAcrossPack`（含同包重放仍通过的反向断言）；**动态验收** 待；**剩余风险** 无新增迁移，作用域判定依赖已存行；`endpoint`目前固定`task.submit`，多端点复用同一键尚未区分 |
| B-18 / 根 | **独立复核不合格：epoch取消有改善，终态与心跳仍有伪失败竞争。** RunOnce/finish/running map；launcher handler | 原handler `ex.Succeed()`后RunOnce再Succeed→ErrLeaseLost（DB对而worker报错）；取消走无epoch的`q.Cancel`，Pause→Resume后旧handler迟到取消可改新状态。**第一批**：`Execution`记录本次调用是否已提交终态，已提交则runner不补写；取消改`cancelOwned`（owner+epoch UPDATE，未命中不动）；`running`按epoch记账，`stopRunningEpoch`只停同代 | **源码实现**✅ `task.go` Execution/RunOnce/cancelOwned/trackRunning；**生产接入**✅ 所有RunOnce执行；**自动测试**✅ `TestRunOnceAcceptsHandlerOwnedTerminalState`、`TestRunOnceAcceptsHandlerOwnedFailure`、`TestStaleHandlerCancellationDoesNotCancelResumedTask`（修复前者返回ErrLeaseLost、后者把已恢复任务变canceled）；**动态验收** 待（并发pause/resume/cancel故障注入）；**剩余风险** Recover路径的`stopRunning`仍按用户/恢复意图忽略epoch（有意保留）；launcher handler自身的重复终态需随R-12一并复验 |
> **第二批**：终态与续租结束统一协调——join 心跳后**先**看本执行是否已提交终态，已提交则心跳的 `ErrLeaseLost` 只记 debug 不报错；未提交时的真实失权仍然上报（`TestGenuineLeaseLossStillSurfaces`：假时钟让 lease 在 handler 未提交时过期，runner 必须返回 `ErrLeaseLost`，防止「吞掉所有失权」）。**复核回归** `TestPrimaryReviewTerminalCommitSurvivesHeartbeat` ✅。
| B-19 / 根 | **实际版本与输入追溯已关闭**。交付检查、制品来源清单及安装目标按同一版本与输入指纹核对。 | 补查发现先前同指纹阻断可在构建期间被覆盖。现于写入输入、登记产物和复用缓存的事务内复核，保留失败检查及原安装目标。 | [三处并发回归](../../../apps/server/internal/service/build_delivery_race_test.go)与[契约](../api/delivery-checks.md)。各模组特有内容能否实际运行仍需逐项验证。 |
| B-20 / 根 | **确认窗口/后果待动态复现：外部发布未知结果无恢复协议。** publish.publishOnce/finishPublishFailure/PollRelease/RetryPublish | 远端成功至FinishRelease失败留下publishing/空remoteID，poll缺定位，retry仅failed；外呼error可能已远端接受却标failed，显式重试会有重复。已做durable key/不自动重复外呼值得保留 | pending→sending→unknown/confirmed/failed及远端operation定位，crash/timeout/回包丢失/DB失败，不贸然重发 |

## 四、修复准入与边界

先处理资源身份/解释/发布权威、operation与owner、固定输入和全局预算，再做增量传播/恢复/GC、分层与能力门禁，最后做完整语义性能优化。依赖顺序详见主报告。既有设计文档是候选行为契约，不意味着所有技术格式和数值已经验证。

**授权状态（2026-10-13 下午更新）**：用户已授权开始修复，第一批见文首。以下为此前的暂停口径，仅在无新指令时有效：不得据历史工作包或本文件的验收列重新唤醒代理、自动实现、改lock、迁移或测试真实游戏。

### 附：两批顺带修复的测试与集成缺陷（不占 52 个 ID）

`apps/server/internal/service/launcher` 的 `TestStartProcessTreeAssignsJobBeforeDescendantCanSpawn` 在本机基线里间歇失败（`strconv.ParseUint: parsing ""`）。根因不在被测代码：辅助子进程用非原子 `os.WriteFile` 发布 PID 标记，父进程可以读到创建出来但尚未写入的 0 字节文件。改为子进程 tmp+rename 发布、父进程把空/半写视为「未就绪」继续轮询。重复运行 3 次稳定通过。这是测试自身的竞态，不是 Windows Job 能力缺陷。

`apps/server/internal/platform` 的 `TestSecretBoxRejectsTamperedCiphertext` 在第二批门禁中失败。两个问题：**（1）断言不可靠**——原实现在 base64 *文本* 上翻位，翻到最后一个数据字符低位时该位落在尾随 padding 位上；Go 的非严格解码器会把这种非规范文本静默重解释成另一串字节，于是「信封被改」被误报成 `cipher: message authentication failed`，用 `|=` 时甚至是空操作。**（2）真实加固**——`SecretBox.Open` 改用 `base64.StdEncoding.Strict()`，非规范编码直接报 `decode sealed secret: illegal base64 data`。新测试对 tag 内、密文体内、文本层三种形状分别断言，并把 `payload%3==2` 的尾随 padding 位情形**专门要求报「信封损坏」**；回退 `Strict()` 即失败，恢复后 `-count=10` 稳定通过。

### 验证范围与本次实测

- 第一批实测：`go test -count=1 ./...` 17 包全绿（含上述 flaky 修复）；`go vet ./...` 无输出；`modules/resourcefs` 2 包通过；`cargo test --locked --all-targets` 130 通过 / 0 失败 / 1 既有 ignored；`npm run test`（tsc --noEmit）与 `npm run build` 均退出 0。
- **前端契约的权威结果是 Node v24.19.0 下的 191/191 通过**（本会话 PATH 上的托管 Node 是 v22.22.2，同一套测试在其上 190 通过 / 1 失败：`catalog-regex-parity.test.mjs` 的「backend regex oracle」，`(?<a>a)|(?<a>b)` 重复命名捕获组在该引擎上的语义与 oracle 夹具不一致）。这是**引擎版本差异，不是当前代码回归**；`npm run test` 只是 `tsc --noEmit`，不能当作契约测试已运行。两版日志分别为 `../tests/evidence/batch2-2026-10-13/web3-contract-tests-node24.txt` 与 `web3-contract-tests.txt`。
- `gofmt -l` 报 2 个文件（`internal/service/import_manifest_test.go`、`internal/store/catalog_generation_legacy_adapter.go`），均为本批之前就存在的文档注释重排差异，未改他人文件。
- HTTP 依赖边界检查（等价 `scripts/architecture/check-httpapi-boundary.ps1`，该 .ps1 在本机因 PowerShell 执行策略无法直接运行：`AuthorizationManager 检查失败`，改用同规则的 grep 复现）：无命中。`git diff --check` 干净（仅既有 CRLF 提示）。
- 运行环境未重启、未迁移、未另起实例或数据目录；共享库仍为 schema49，源码 50 未加载。竞争/崩溃/磁盘满/远端结果及实游戏后果仍未做故障注入。
