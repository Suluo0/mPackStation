# Git 版本管理契约

当前范围：本机实例仓库的内容文件、勾选提交和历史读取。共享开发服务只用 AGENTS.md 指定的回环端口；本文不授权重启或提交用户实例。

| 方法／路径 | 请求 | 成功响应 |
|---|---|---|
| GET `/api/packs/{packId}/vcs/status` | 无 | VCSStatus |
| POST `/api/packs/{packId}/vcs/init` | `{}` | VCSStatus，初始化本实例并首次提交生成的包清单、内容、任务书和忽略文件 |
| POST `/api/packs/{packId}/vcs/commit` | `{message:string,paths:string[]}` | VCSStatus |
| GET `/api/packs/{packId}/vcs/history?limit=30` | limit 默认 30，最大 100 | `{commits:VCSCommit[]}` |
| POST `/api/packs/{packId}/vcs/restore/preview` | `{commit:string}` 完整 40／64 位哈希 | VCSRestorePreview，只读 |
| POST `/api/packs/{packId}/vcs/restore` | `{commit,paths:string[],expectedRevisions:Record<path,number>,currentHashes?:Record<path,string>}` | VCSRestoreResult，恢复为新草稿 |
| GET `/api/packs/{packId}/vcs/conflicts` | 无 | `{files:VCSConflict[]}`，只读比较 |
| POST `/api/packs/{packId}/vcs/conflicts/resolve` | `{decisions:[{path,choice,diskHash,workspaceHash}]}` | `{resolvedPaths,importedPaths,exportPending:true,warning:string}` |

VCSStatus：`{available:boolean,initialized:boolean,dir:string,branch:string,changes:VCSChange[],materialized:boolean,error?:string}`。未初始化／空列表仍有完整字段与数组。`error` 兼容原有状态查询的 Git 执行反馈；提交和物化业务拒绝使用标准 HTTP 错误信封，不以缺少其他字段的 `{error:...}` 冒充成功 DTO。

VCSChange：`{path:string,status:string,oldPath?:string}`。path 是仓库根下的真实文件名，保留中文、空格及两字符 porcelain 状态（例如 ` M`／`R `）；重命名追加 oldPath。使用 Git `-z` 读取，不解析引号转义或文字箭头。前端显示 shortened hash；VCSCommit.hash 返回完整哈希，复制时使用完整值。其他字段为 author/date/message/changedFiles；changedFiles 使用 NUL 分隔的真实文件数。

提交要求非空说明及非空选择。空选择不等于全选；全选由客户端明确发送所有 path。提交前同步最后一次保存的工作台内容，外部改动冲突在暂存前拒绝。每个 path 必须仍存在于当前改动列表，拒绝绝对路径、越界路径、路径语法和陈旧选择；使用 literal pathspec 与 `--` 传参。暂存并 `commit --only` 选中文件，未选择的现有暂存项保留，不进入该提交；重命名同时提交旧／新路径，已暂存删除不再次强行 git add。初始化首次提交只选择应用生成文件，不扫入实例全部其他文件。已存在的仓库与用户 .gitignore 不被替换或重新配置；新默认忽略表不排除作者的 config/。

| HTTP | code | 含义 |
|---|---|---|
| 400 | vcs_message_required | 提交说明为空 |
| 400 | vcs_paths_required | 未选择文件 |
| 400 | vcs_invalid_path | 文件路径不合法 |
| 409 | vcs_selection_stale | 文件已经变化，需刷新 |
| 409 | vcs_repository_required／vcs_repository_root_mismatch | 未初始化或根目录不等于当前实例 |
| 409 | vcs_instance_missing | 显式绑定的实例不存在，不自动重建／换目录 |
| 409 | vcs_external_changes | 文件被外部编辑、删除或检出到不同内容；保留文件，未开始暂存／提交 |
| 409 | vcs_sync_state_invalid | 私有同步记录损坏或格式不支持；保留现有文件 |
| 409 | vcs_export_failed | 目录／文件不可写或导出失败；保留同步记录以便继续 |
| 400 | vcs_invalid_commit | 不是完整的提交哈希，禁止直接发送 refs／路径语法 |
| 400 | vcs_restore_path_unsupported／vcs_restore_revision_required | 未预览／所选文件不可恢复 |
| 409 | vcs_commit_unavailable／vcs_snapshot_unavailable／vcs_snapshot_unsupported | 提交缺失、对象超限、其他包或旧格式 |
| 409 | vcs_restore_dirty | 所选文件尚有未提交改动，需要先保存为 Git 提交 |
| 409 | vcs_restore_stale | 预览后修订发生变化，整批恢复已回滚，需要重新预览 |
| 409 | vcs_git_path_unavailable | Windows 上的 Git 拒绝访问此路径。保留现有文件，将实例移到更短的路径并重新绑定后可重试。 |
| 409 | vcs_stage_failed／vcs_commit_failed／vcs_init_failed／vcs_history_failed | Git 操作失败；前端保留选择与说明，显示失败 |
| 404 | pack_not_found | 包不存在 |

Windows 上应用通过进程参数启用 Git 长路径支持。历史快照从提交树给出的 blob 对象 ID 读取。部分 Git for Windows 版本仍可能拒绝过长的对象库路径，接口保留原始 Git 诊断。

物化文件：pack-log.json format=3，没有每次刷新的生成时间，包含模组版本身份、启用状态与分类，以及资源文件精确引用；content/<documentId>.json format=1 包含 document、最新 revision.payload 和可选 activeRevision；quests/book.json format=1 包含任务书、章节、节点、边与可选 activeRevision。相同字节不改文件 mtime，写入用同目录临时文件再替换；写入／数据库错误可见，用户忽略表只在不存在时生成。目录内应用操作按目录互斥，Git CLI 无 shell、无凭据交互并限时 30 秒。

同步保护：blobstore 在写任一导出前，核对所有目标文件与上次同步的 SHA-256；外部编辑／删除导致整个预检拒绝，不覆盖现有文件。首次接入时，不同于当前导出的既有文件（含旧版快照）也不会自动替换；相同字节可建立基线。私有同步记录位于服务数据目录的 vcs-export/，按包 ID 与绑定目录隔离，未进入实例 Git；写文件前先记录原哈希与待写哈希，导出中断后可继续。当前是逐文件原子替换，可在中断后恢复，并非整个文件批次的原子事务；外部进程不参加应用目录锁，无法承诺杜绝所有写入竞争。

历史恢复：VCSRestorePreview 为 `{commit,files:[{path,label,kind,supported,recreate,changed,currentRevision,reason,before,after}]}`，before／after 是正文或任务书草稿 JSON；不可恢复文件展示原因，不被隐藏或默认勾选。recreate=true 表示当前对象缺失，before=null、currentRevision=0，after 为待重建正文；既有对象为 false，前端适配缺少此新增字段的旧响应时默认 false。源清单必须 format=1/2/3 且 packId 匹配；完整旧清单按精确身份转换，无法唯一识别或缺少必要版本/哈希时拒绝；内容 format=1、文档 ID／kind／slug／包及任务书 ID 必须匹配当前对象，缺失对象通过 ID／标识空位检查后可重建。读取普通 Git blob，拒绝链接／特殊对象；单文档 1 MiB、任务书 8 MiB、累计开发快照 32 MiB、数量最多 1000。对象读取经过 platform.ReadGit，30 秒期限、调用者取消、独立有限 stderr，输出超限立即取消子进程。预览不物化、不写 DB、不改变 Git HEAD 或暂存区。

恢复明确选择的既有内容及任务书；每个路径必须有 currentRevision 对应的 expectedRevisions。提交恢复前检测外部冲突，并拒绝所选文件的未提交改动；未选的其他 Git 改动和暂存可以保留。在一个 SQLite 事务中追加新 draft，保留旧修订和当前 activeRevision，恢复文档标题，记录源提交与路径的 audit／outbox／activity；任一修订过期或保存失败整批回滚。嵌套 repository.WithTx 使用 savepoint，子操作失败即使被外层捕获也不能留下部分数据。VCSRestoreResult 为 `{commit,restoredPaths:string[],exportPending:true}`：成功说明 DB 已恢复，文件由后续普通 status 同步；DB 成功后、文件导出前退出，重建 API 后仍能继续导出。恢复不执行 Git checkout／reset，不自动提交或自动应用到游戏。前端成功后读取状态／历史，显示恢复草稿结果；后续文件同步失败独立可见，不能误称 DB 恢复失败。

缺失对象重建：选择 recreate=true 的路径，expectedRevisions 必须为 0。保留源文档／任务书 ID、文档 kind／slug／标题及正文／任务图，创建新的第 1 版 draft 和全新修订 ID／时间，activeRevision 为空，不复活旧应用指针或旧物理修订。原文档 ID 为全局占位、kind+slug 为包内占位；任务书 ID 为全局占位且每包只能一本，任何已被占用的候选都显示原因、禁止重建。确认事务再次检查空位、修订及包绑定；第二个对象过期／保存失败时，前面新建的对象及批准证据一起回滚。当前缺失任务书不再导致整个预览失败。

重建路径还会加入同一事务的持久导出批准：确认前读取并备份当前磁盘字节，批准记录精确磁盘哈希；不存在的路径用空哈希记录。后续 status 才重放批准并导出，以支持已经提交的 Git 删除和 DB 重建后、导出前退出；磁盘再次变化仍按外部冲突保护，成功草稿与文件同步失败分开反馈。所选路径有未提交 Git 删除时仍要求先提交，不偷偷恢复暂存区或 HEAD。现已接入[实际内容删除及安全清理](content-delete.md)，临时 Git／HTTP 测试走真实删除接口、提交删除后再恢复；共享用户实例未操作。

外部冲突决策：VCSConflict 为 `{path,label,kind,diskHash,workspaceHash,diskExists,canImport,reason,workspace,external}`。两边返回完整快照文本，diskHash／workspaceHash 为对应 SHA-256；不存在的外部文件用空 diskHash、diskExists=false 与空 external 表示，与存在的空文件区分。预览不导出、写 DB／私有同步记录或改变 Git；累计两边文本最多 32 MiB、文件最多 1000，普通文件上限 32 MiB，拒绝链接／越界／特殊文件。内容导入要求当前 format=1、包／ID／kind／slug 身份及合法正文，单文档最多 1 MiB；任务书最多 8 MiB，身份与结构校验通过。外部删除、旧元数据／无正文及包依赖清单不能导入，原因可见；用户仍能明确选择 workspace，用当前完整快照替换／重建该文件。此举会备份旧字节，不能当作旧历史正文被成功恢复。

确认要求非空、无重复的明确 decisions，choice 仅 workspace／external，两份哈希必须仍匹配当前预览；未选择文件保留冲突。先将两边精确字节备份到私有数据目录 vcs-backups/<SHA-256>.bin，再复查磁盘见证；在短 SQL 事务中复查包绑定及工作台完整快照，external 追加新 draft、保留旧修订与当前 activeRevision，workspace 不追加修订。草稿与决策 audit／outbox／activity 在同一事务提交，任何失败整体回滚，不提前授权覆盖。备份不进入实例 Git，缺失外部文件记录空备份地址；当前尚无界面中的备份浏览／重导入入口。

成功仅表示处理方式与外部草稿已落库，exportPending=true；前端关闭弹窗后读取普通 status。决策由现有 append-only audit 流承载，按包和实例目录隔离，无 schema／migration 修改。后续 status 在导出前重放未完成的批准，只有磁盘仍为批准字节或当前工作台字节时更新私有基线，然后继续常规同步；确认后再次外部编辑会保留新文件、结束过期批准并返回 vcs_external_changes，之前成功保存的草稿仍在。暂时性恢复失败保留批准供重试；重复确认尚待导出的同一文件返回 409 vcs_resolution_pending，不能重复追加草稿。更换实例不重放旧目录的批准；未选冲突依然阻止全量导出。备份、基线和文件逐个原子写，不等于全批文件系统事务；仍不保证外部进程参与目录锁或消除最后检查与替换间的所有竞争。

新增错误：400 vcs_decisions_required／vcs_import_unsupported；409 vcs_resolution_stale（两边见证过期）、vcs_resolution_pending（已批准待同步）、vcs_conflicts_unavailable（预览不可读取／超限）、vcs_backup_failed（备份失败，未批准）。确认成功后的同步错误由 status 独立返回，不冒充数据库保存失败。

**V01 整体验收仍在进行**：当前已有内容／任务书、精确模组及资源引用恢复、实际删除／清理、外部冲突显式决策，以及 [备份检索、原文下载和最新／应用内容重导入](vcs-backups.md)。完整format=1/2依赖清单支持安全转换；旧内容/任务书缺少正文时仍不可恢复。共享实际使用验收尚待补齐，不能把自动化测试当作用户已验收。同步损坏时不自动丢弃基线，不建议删除同步记录绕过冲突。删除后的外部冲突及空 workspaceHash 决策见[内容删除契约](content-delete.md)。

验证：service vcs_test.go／vcs_sync_test.go／vcs_restore_test.go（真实临时 Git、恢复正文／完整任务书、活动修订保持、第二文件过期整批回滚、DB 恢复后 API 重建导出）；blobstore snapshots_test.go；store nested_transaction_test.go；platform git_read_test.go；HTTP vcs_contract_test.go／vcs_restore_test.go；前端 api/vcs.ts zod 适配、VcsRestoreDialog 与实际 VcsPanel 的全拦截对象夹具。未初始化、提交或改动共享用户实例。

冲突决策验证：service vcs_conflicts_test.go、blobstore snapshot_conflicts_test.go、store vcs_resolution_test.go、HTTP vcs_conflicts_test.go；前端 VcsConflictDialog 与实际 VcsPanel 的全拦截夹具，覆盖默认零选择、失败保留、精确选择、外部删除、只处理部分文件、忙状态／迟到响应、桌面／窄窗口。批准日志 101 条积压仍可读取，不以任意行数门槛阻止恢复；包／实例隔离、两种终态与事务回滚有存储层证据。

## 资源文件版本引用与恢复

记录时间：2026-10-08 15:20:09。

pack-log.json format=3 的 assets 必须为数组，空数组表示不选择资源文件；每项包括 id、kind、name、path、sha1、sha256、sha512、sizeBytes、required 和可选 downloadUrl。详见[DTO](dto.md#packlogasset)。资源包二进制仍按默认忽略规则留在 Git 外；已登记项目文件的引用参与清单差异，作者的 config 文件仍可自行勾选提交。清单最多1000项资源、1 MiB，资源单文件最多200 MiB；不扫描任意未登记文件。

新导入/重归类及普通物化会保存验证过的原始资源输入到服务私有 vcs-asset-inputs，按SHA-256命名，原子发布且不覆盖已存在文件；空文件由完整空输入哈希验证，不需要磁盘缓存。已登记文件缺失/修改时不以当前字节代替历史版本，也不因不能补缓存而阻止其它作者文件提交。该缓存是本机恢复来源，不等于远端备份；Git清单单独克隆后若原实例/原始下载地址都不可用，明确拒绝恢复。

预览只读资源元数据及Git对象，不缓存、下载或写实例。恢复清单须提交预览返回的 currentHash 为 currentHashes['pack-log.json']，在事务内复核；准备阶段依次读验证缓存、绑定实例相同路径、原始downloadUrl，逐一核对完整SHA-1/SHA-256/SHA-512及大小，不查询最新版本。准备失败不改数据库/HEAD/索引；资源选择、模组、内容/任务书及审计在一个短事务中保存，任一失败整批回滚。包有活动任务时拒绝依赖替换。旧来源及文件记录保留，只退出当前装配。

完整format=1/2历史不含assets字段或为null时，保留当前资源选择，界面明确显示“旧清单按已验证身份转换；未记录的资源文件保持当前选择”；旧格式携带非空资源数组不被猜测转换。format=3缺少assets或非法路径/哈希/跨包身份/Windows大小写冲突被拒绝。

恢复不覆盖实例文件，也不执行Git checkout/reset。仅显式恢复过的资源选择允许本地装配回退到校验后的历史缓存；普通已修改文件仍阻止构建。游戏运行内容须重新构建/部署。前端发布清单恢复事件，资源文件分组随当前选择重新加载。

新增409错误：vcs_asset_input_unavailable（原输入不可取回、校验或保存）；vcs_asset_cache_failed（普通物化保存验证输入失败，未同步清单）。

## 读取工作树差异

`GET /api/packs/{packId}/vcs/diff?path={path}` 返回 `{path, patch}`。路径须为当前实例 Git 改动列表中的项目文件。已跟踪文件以 HEAD 为基线，预览包含暂存和工作树的合计文本差异。未跟踪的 UTF-8 文本以空文件为基线。差异限制为 256 KiB。改动已消失返回 `vcs_change_not_found`，内容超过上限或无法预览时返回 `vcs_diff_unavailable`。请求不物化文件，不暂存，也不改写 Git index。
