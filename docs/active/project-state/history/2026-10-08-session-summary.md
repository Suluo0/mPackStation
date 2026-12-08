
## 2026-10-08 01:03:27 · 工作台实际问题继续推进

- 用户要求后续按本机年月日时分秒登记，机器时间保留ISO时区。
- 原服务手工启动已完成；AppleSkin 24条及 Ars Nouveau 旧失败重跑成功，实际内容自动显示。
- 修复任务详情带时区时间校验；2回归通过、前端构建通过。整包任务 t-1791392420404805300-33 正在增量执行。
- 18项11verified/6partial/1planned、全部用户验收pending；未提交推送。S01断开重连、M01-A整包终态、M02/M03、P01、V01后端门禁/旧历史及M04仍保留。

## 2026-10-08 01:50:00 · 搜索验收与真实解析/目录缺陷

- 当前13verified/4partial/1planned，用户验收pending；搜索两项有真实接口/页面证据。
- 解析165成功结果、25失败已分类；时区、续租、事务、force、Unicode槽位、目录重复查询修复及完整门禁通过。
- 最新目录t-1791394470484617100-1恢复终态待确认，继续M01-A/S01，再P01/V01/M04。没有schema变化、清空、提交推送；死机因果未建立。

### 2026-10-08 09:20:08 · 目录分批构建与阶段定位

- 保持原18项，13verified/4partial/1planned，用户验收pending。已补分批构建/原子发布、一次读取输入、同名item/block标签诊断与证据标识、阶段进度与事务内语句重用；完整Go test/vet及web3构建通过。最新实际目录任务成功，无恢复重跑；兼容目录事务占连接、23绑定缺文件、Cobblemon大包及Kotlin库声明支持仍待处理，M01-A/S01保持partial。
- 旧任务t-1791394470484617100-1最终恢复预算耗尽；t-1791419714751852700-1最终为同名标签诊断唯一约束冲突，均已确认终态，不再当作仍在运行。
- 新任务t-1791421583085631200-1，状态success。实际输入快照约1.3秒、图标约9.6秒；之前兼容发布约26秒，不能把分批方案单测通过等同于整个工作台无阻塞。最新时长见[阶段日志](../../tests/evidence/workbench-2026-10-08/catalog-final-stages.txt)。
- 固定服务18872/5271均回环；通过指定脚本停启，未清空数据、未迁移、未启动Minecraft或压力测试。系统死机原因仍未建立。
- 下一步：兼容目录发布对单连接的占用；解析缺文件/大包/库声明；S01/P01/V01/M04剩余验收。未提交或推送。

### 2026-10-08 09:21:08 · 完成现场结果与列表恢复补充

最新目录任务09:06:25开始、09:08:56成功，150.7秒、recover_count=0；发布32,502物品、25,215方块、5,503标签和33,787配方。阶段耗时输入1347ms、整理2749ms、图标10043ms、兼容发布26693ms、规范化分批发布109824ms。分批发布期间实际任务读取192ms；兼容发布期间3秒读取超时，因此兼容阶段仍待优化。事务内语句重用未显示兼容阶段的明显改善。

SourcesPanel补SERVICE_RECONNECTED重新读取及失败重试按钮；在HMR重新读取后真实模组列表恢复，旧HTTP500消失，包/物品表格/成功日志保留。此证据不代替下一轮断开重连全路径验证。最新web3构建通过，原有大包体提示保留。

现场截图：[恢复后工作台](../../tests/evidence/workbench-2026-10-08/catalog-publish-success-final.png)。最终任务/当前ready generation及计数已存catalog-final-observation.json；保持13verified/4partial/1planned，尚未完成整个目标。

### 2026-10-08 09:43:47 · 兼容目录分批准备的现场复验

- 兼容目录13张投影分批准备并原子切换，650条及取消/来源变化/重复/缺引用/跨包/清理/外键回归通过；真实任务t-1791423127171093400-1成功且recover_count=0，数量保持32,502物品/33,787配方。70次读取中最终切换仍有2次5秒超时，未解决长写事务期间的可读性。完整Go test/vet及web3构建通过，S01/M01-A继续partial。
- TEMP表只在当前唯一数据库连接中分批准备；最终切换仍在事务中执行正式FK/UNIQUE/CHECK，没有schema迁移、放宽约束或修改用户内容。准备期间旧目录可读；失败/取消保留完整旧投影。
- 实际阶段compatibility_publish为29,973ms（包含准备与切换），总任务150.3秒；任务终态success，未恢复重跑。70次两秒间隔读取有2次5秒超时，80%阶段成功采样最大3491ms，90%阶段早期采样最大382ms。不能据此宣称页面全程无等待。
- 固定验证：[Go全测](../../tests/evidence/workbench-2026-10-08/go-test-compatibility-stage.txt)、[vet](../../tests/evidence/workbench-2026-10-08/go-vet-compatibility-stage.txt)、[web3构建](../../tests/evidence/workbench-2026-10-08/frontend-build-compatibility-stage.txt)。现场：[任务与读取结果](../../tests/evidence/workbench-2026-10-08/compatibility-stage-observation.json)、[阶段计时](../../tests/evidence/workbench-2026-10-08/compatibility-stage-phases.txt)。
- 仍为13verified/4partial/1planned，用户验收pending；保留完整18项和先后顺序。未提交推送，标准服务运行。
- 下一步：先保持当前18872/5271服务与共享数据，确认无活动任务。检查SQLite WAL下读取与写入的连接安排：现有单连接使最终批量切换仍阻塞API读取，不以本轮任务成功结案；再继续M01-A的23缺文件、Cobblemon大包及Kotlin运行库声明，按原台账收口P01/V01/M04。

### 2026-10-08 10:28:09 · WAL读取隔离的现场复验

- WAL只读连接与唯一写入连接分离；真实任务t-1791425043963701800-1成功，recover_count=0，总耗时140.1秒，目录数量保持32,502物品/25,215方块/5,503标签/33,787配方。68次任务读取全部成功、最大15ms，另42次就绪/目录状态/模组列表读取无超时。完整Go test/vet及web3构建通过；目录切换期间的读取阻塞分项已验证，S01自动刷新原因和M01-A剩余解析缺口仍未结案。
- 只读池最多2连接，mode=ro/query_only；写入仍只有1连接。事务内部保持同一连接以读到自己的修改；跨表目录读取使用一致快照。真实WAL与HTTP回归验证写事务未提交时能读完整旧数据，提交后读新数据，拒绝只读写入且不创建缺失数据库。
- compatibility_publish仍耗时23,000ms（含准备与切换），本轮没有用降低写入约束换取读取成功，也不宣称CPU/写盘已优化。任务续租与状态写入仍走写池，recover_count现场为0。
- 固定验证：[Go全测](../../tests/evidence/workbench-2026-10-08/go-test-wal-readers.txt)、[vet](../../tests/evidence/workbench-2026-10-08/go-vet-wal-readers.txt)、[web3构建](../../tests/evidence/workbench-2026-10-08/frontend-build-wal-readers.txt)。现场：[任务和全部采样](../../tests/evidence/workbench-2026-10-08/wal-readers-observation.json)、[阶段计时](../../tests/evidence/workbench-2026-10-08/wal-readers-phases.txt)、[成功任务与物品表格](../../tests/evidence/workbench-2026-10-08/wal-readers-success.png)。截图已检查，名称/ID/图标可见，成功任务100%。
- 原18项仍为13verified/4partial/1planned，用户验收pending；未提交、未推送、未重置数据。没有新死机证据，不能据此推断此前死机根因。
- 下一步：保持18872/5271标准服务与共享数据；无需重复目录重建。继续M01-A：检查Cobblemon大归档的有界读取支持、Kotlin运行库真实声明，以及23个缺失文件的精确缓存/来源；随后按原台账收口P01/V01/M04。

### 2026-10-08 11:23:05 · 大包／库包解析与失败后的目录可用性

- Cobblemon大包与Kotlin库包已实际解析成功：10,666/2条、错误0；增量批次新解析2/跳过165/失败23。目录成功更新为33,241物品/25,706方块/5,784标签/34,647配方。页面任务终态更新来源与目录数据，补齐旧计数和误报空内容的关联缺陷。migration0033排除未曾成功的失败诊断失效；最新代码再次增量解析0/跳过167/失败23，目录版本不变、stale=false、HTTP200；相关任务recover_count=0。剩余22缺模组文件+1资源包误登记，M01-A仍partial。
- 实际整包批次：t-1791427419605215200-1；新代码Kotlin声明复验及恢复目录见[最终目录任务](../../tests/evidence/workbench-2026-10-08/failed-run-final-catalog.json)，再次失败增量批次：t-1791429671686132200-22。[完整现场结果](../../tests/evidence/workbench-2026-10-08/failed-run-final-observation.json)。
- 大包统一200 MiB，复用随机读取字节、单次分配本地读取；保留条目/单条/总量限制，合计超限明确失败不保存截断结果。声明型库包仅支持一层显式清单和唯一真实游戏声明；保留哈希/选中身份与完整证据路径，不猜文件名，拒绝歧义与需要独立来源的内嵌游戏内容。
- 前端原本只重载单模组本地跟踪的任务，整包或其他入口完成后仍显示旧来源计数和旧目录。现在消费共享任务轮询终态，包含部分失败、取消及两次轮询之间结束的任务；历史任务只作为基线，其他包与无关任务不触发刷新。5项回归通过；实际页面Cobblemon配方860、进度777、战利品482、结构48可见。[页面证据](../../tests/evidence/workbench-2026-10-08/failed-run-final-page.png)。
- migration0033只修改目录失效触发条件，不改变数据/约束；未成功的失败与运行中诊断保持现有目录，成功证据变动/撤回/删除及真实内容行变化仍触发失效。真实失败批次曾使目录409，修复后同类批次保持版本与HTTP200，未以改版本号伪装一致。
- 23条剩余失败中，22条缺mods文件且没有平台身份/登记下载地址/本机已知同包文件；Better GUI哈希一致文件在resourcepacks，pack.mcmeta且无模组声明，属于误归类。[缺文件定位](../../tests/evidence/workbench-2026-10-08/missing-archive-locations.json)、[资源包证据](../../tests/evidence/workbench-2026-10-08/resourcepack-misclassification.json)。未复制到mods、删除成员或替换其他版本。
- 固定门禁：[Go全测](../../tests/evidence/workbench-2026-10-08/go-test-failed-run-revision.txt)、[vet](../../tests/evidence/workbench-2026-10-08/go-vet-failed-run-revision.txt)、[web3构建](../../tests/evidence/workbench-2026-10-08/frontend-build-failed-run-revision.txt)，[任务刷新5项](../../tests/evidence/workbench-2026-10-08/content-task-refresh-tests.txt)通过。现有构建体积提示保留。
- 目录切换读取隔离已现场验证（68+42采样无超时）；本轮补齐相关任务终态的数据刷新，当前页不导航，实际Cobblemon内容分类与新目录计数可见。排除失败诊断导致目录过期的关联缺陷并复验HTTP200。原反复整页刷新的原因及长时间交互仍待确认，S01保持partial。
- 原18项保持13verified/4partial/1planned，验收pending；标准服务运行，schema33；未清空、提交或推送。下一步：保持标准18872/5271服务及共享数据；不要重复重建已验证目录。优先实现按实测SHA-1反查精确来源/校验恢复22缺文件，核查资源包误登记的导入与现有成员修正入口；然后按原报告收口P01原生动作、V01真实Git工作流和M04简介。自动整页刷新原因继续保留。

### 2026-10-08 13:42:49 · 缺失模组精确恢复

- 22个缺失JAR已按原SHA-1恢复并实际解析成功，原167项成功结果跳过；逐个实测哈希与原记录一致，精确平台项目/版本钉选和地址已保存。批次新解析22/跳过167/失败1，唯一失败是资源包误登记，未写入mods。新目录38,235物品/29,613方块/6,823标签/43,216配方，source=built=341706、stale=false；实际任务recover_count=0。M01-A保持partial，下一步修复资源包导入分类及现有误登记。
- 读取顺序补齐SHA-1精确反查，不凭名称、primary文件或新版替代；下载后校验实测哈希、平台哈希与大小，解析确认归档声明。只填没有平台身份的local成员；已有钉版保留，下载期间选择改变拒绝，分类和描述保留。
- 文件由blobstore打开目录句柄、同步临时文件并原子创建缺失目标，不覆盖已有文件；读取/Git预览仍只读。针对性测试覆盖竞争、不覆盖、取消、坏哈希、错误声明、版本冲突和恢复后离线重读；全量[Go测试](../../tests/evidence/workbench-2026-10-08/go-test-archive-recovery.txt)、[vet](../../tests/evidence/workbench-2026-10-08/go-vet-archive-recovery.txt)、[前端构建](../../tests/evidence/workbench-2026-10-08/frontend-build-archive-recovery.txt)通过。现有前端体积提示保留。
- 实际增量任务`t-1791431619742317500-1`，11:53:41至11:55:12；目录任务`t-1791431712396797800-29`于11:58:08成功。原始API时间保留偏移。[现场结果](../../tests/evidence/workbench-2026-10-08/archive-recovery-observation.json)、[22文件/精确钉版实证](../../tests/evidence/workbench-2026-10-08/archive-recovery-file-proof.json)、[任务日志](../../tests/evidence/workbench-2026-10-08/archive-recovery-task-log.json)、[页面](../../tests/evidence/workbench-2026-10-08/archive-recovery-page.png)。服务按标准脚本串行检查后启动，当前运行；schema33，无清空、提交或推送。
- 资源包失败码为mod_identity_mismatch；验证未把资源包恢复成模组。已定位导入流程把mft.Files全部登记为pack_mods，尚未修改该导入/构建链路或现有成员，不能靠删除文件或忽略失败宣称完成。
- 原18项仍13verified/4partial/1planned，用户验收pending；原自动整页刷新原因及死机根因仍未确认。下一步：保持18872/5271标准服务与共享数据；22缺文件已恢复验证，不重复强制整包解析。优先修复资源包误登记：按清单路径区分文件，保留资源包来源/本机文件并覆盖构建，再通过受验证的业务入口修正现有成员；之后收口P01原生动作、V01实际Git工作流、M04简介与S01长期交互/原刷新原因。

### 2026-10-08 14:36:23 · 资源文件分类闭环与Windows启动锁修复

- 状态：M01-A已验证；原18项14verified/3partial/1planned，用户验收pending，源码仍working_tree。
- 进展：资源包误登记已修正：原文件留在resourcepacks、实测SHA-1与原记录一致、旧成员软移除并保留来源历史。导入按完整路径区分模组/资源包/数据包/项目文件；构建保留原路径，缺失或改动文件明确失败。最终真实增量批次新解析0/跳过189/失败0，目录38,235物品/29,613方块/6,823标签/43,216配方，source=built=341707、stale=false，两任务recover_count=0；M01-A转verified。
- 资源文件独立分组“资源包与项目文件”可见，右键名称和相对路径复制已现场执行。重归类操作只接本包、本地且无模组身份的原SHA-1文件，拒绝模组声明、篡改、越界和跨包；事务保留历史并登记资源来源。资源转类后的目录更新入队失败明确反馈已保存，前端仍刷新；最终现场接口地址遗漏已修正，精确API地址回归通过。
- 验证：完整Go test/vet通过；最终前端构建及4项接口适配测试通过。实际ImportService队列夹具包含1模组、资源包、配置和空文件，验证实例绑定/元数据分类；真实BuildPack夹具ZIP逐字节核对资源包位于原overrides路径，远程清单和修改文件拒绝亦有测试。当前190成员含Minecraft原版，最终189个有效模组增量跳过、失败0。未执行当前整个大包构建，构建证据是实际业务夹具，不能当成现场整包产物。
- 现场：目录任务`t-1791441029018923600-1`成功，增量任务`t-1791441213770290500-13`成功；[原始任务日志](../../tests/evidence/workbench-2026-10-08/resourcepack-final-task-log.ndjson)、[结果](../../tests/evidence/workbench-2026-10-08/resourcepack-final-observation.json)、[文件/来源/任务实证](../../tests/evidence/workbench-2026-10-08/resourcepack-final-proof.json)、[页面](../../tests/evidence/workbench-2026-10-08/resourcepack-final-page.png)。关联`task-5a88dd7f`。
- 启动：已修复Windows单实例锁把退出进程误判为存活的启动故障：保留句柄回归与完整门禁通过，标准启动实际接管锁并就绪。目录读取隔离、任务终态局部刷新已有实证；原反复整页刷新原因及长期交互仍待确认，S01保持partial，不归因于死机。 回归保持一个退出子进程的句柄，证实OpenProcess成功不等于存活，使用零等待判断退出；运行进程仍阻止重复实例。[现场证据](../../tests/evidence/workbench-2026-10-08/windows-lock-false-alive.json)。标准脚本90秒观察超时后同一进程30196于14:21:10健康ready，不重复实例；前端5271可用。关联`task-5c103e41`。
- 边界：schema33，无迁移、重置、提交或推送。只接入显式导入清单文件，未扩展任意overrides目录扫描；既有metadata.json历史不改写，新资源文件的完整Git跟踪仍由V01处理。死机根因未定，本轮未观察到新的故障，非持续监控结论。下一步：保持18872/5271标准服务与共享数据；M01-A现场解析已零失败，不重复强制整包解析。继续S01原自动刷新与长期交互确认，按原顺序收口P01完整对象菜单/原生动作、V01真实Git工作流和M04本地归档简介。

### 2026-10-08 14:58:19 · 刷新来源记录与项目根菜单

- 状态：原18项14verified/3partial/1planned，用户验收pending，源码working_tree；S01/P01/V01保留partial。
- S01：开发期已加入有限刷新来源记录（40项/32Ki字符），区分Vite重载、模块更新、连接变化与实际新文档；生产构建不含该代码。现场捕获本轮源码更新的请求与新文档，到14:55:29未新增启动；原用户刷新原因仍未确认。单实例锁、读取隔离及恢复局部刷新已有证据，S01保持partial。 开发期记录只存来源/导航信息，无定时器、网络或用户正文；容量/坏数据/禁用存储/监听释放回归通过。[机制](../../issues/workbench-refresh-diagnostics.md)、[实际记录](../../tests/evidence/workbench-2026-10-08/refresh-context-observation.json)。该观察约8分钟，不替代原故障归因或长期验收。
- P01：原对象菜单范围保持；包根新增整树分组展开/收起，实际七组状态及标题按钮常驻均已核对；包名和资源文件名称/路径实际复制正确。已通过根菜单请求打开真实目录，无界面错误，但原生窗口仍待用户观察。其余分类、任务、文档等写动作验收及原生覆盖保留，P01保持partial。 [七组状态/实际复制](../../tests/evidence/workbench-2026-10-08/context-root-toggle-proof.json)、[菜单](../../tests/evidence/workbench-2026-10-08/context-root-menu.png)、[标题常驻](../../tests/evidence/workbench-2026-10-08/context-root-collapsed.png)。目录请求无UI错误不等于已看到正确系统窗口；已向用户请求观察，未用模拟成功代替。
- V01代码核查：原Git选择提交、内容快照及恢复实现保持，完整后端门禁已有证据；当前collectVCSFiles仅导出模组清单、魔改和任务书，尚未纳入新资源文件。旧历史安全转换、真实清单恢复面板及资源文件跟踪/恢复仍待完成，V01保持partial。 此轮仅确认缺口，未初始化或提交真实实例Git。
- 验证：最终[7项前端适配/刷新回归](../../tests/evidence/workbench-2026-10-08/refresh-context-adapter-tests.txt)通过；[生产构建](../../tests/evidence/workbench-2026-10-08/frontend-build-refresh-context.txt)通过，构建JS不含refreshTrace标记；既有体积和动态导入提示保留。后端源码指纹与上一轮一致，沿用上一轮Go test/vet，不重复运行。标准18872/5271服务保持ready，schema33，无重启/迁移/重置/提交/推送。
- 下一步：S01记录已启用，原刷新原因待新的实际证据；保持当前服务，不重复大解析。继续P01对象写动作与原生窗口验收，同时推进V01旧历史转换、实际清单恢复和资源文件Git跟踪，随后M04本地归档简介。

### 2026-10-08 15:52:24 · 资源引用历史恢复与简介原因确认

- 状态：原18项14verified/3partial/1planned，用户验收pending，源码working_tree。V01保留partial，M04原因确认、修复待处理。
- V01：新清单format3已纳入资源文件的精确引用；历史预览、完整旧清单转换、原子恢复、离线原版本缓存与构建均已实现。完整Go test/vet、前端构建和20项回归通过；实际组件夹具确认勾选清单恢复、资源面板刷新及失败保留选择。真实项目旧format1清单仍有190个模组，工作台现为189模组加1资源包，外部修改保护返回409；已保存对比，等待用户选择备份旧文件后同步或继续保留。未初始化/提交真实项目Git，V01保持partial。 依赖二进制不放进Git，清单记录身份和哈希；恢复只改变工作台选择，实例原文件不覆盖。被明确恢复的引用才可使用旧版本缓存；普通外部修改、缺失或错误输入明确失败。旧format1/2仅转换身份完整且可验证的记录，未记资源的旧历史保留当前资源；不保证身份不完整的旧清单可恢复。
- 验证：[完整Go测试](../../tests/evidence/workbench-2026-10-08/go-test-vcs-assets.txt)、[Go vet](../../tests/evidence/workbench-2026-10-08/go-vet-vcs-assets.txt)、[前端构建](../../tests/evidence/workbench-2026-10-08/frontend-build-vcs-assets.txt)、[20项回归](../../tests/evidence/workbench-2026-10-08/frontend-contracts-vcs-assets.txt)通过；精确原版本构建、缺失/污染缓存、错误下载、路径越界/身份跨包、过期预览与事务失败回滚均有覆盖。构建保留既有体积/导入提示。
- 浏览器：[实际组件夹具](../../tests/evidence/workbench-2026-10-08/vcs-assets-ui-proof.json)验证只选清单恢复、资源引用刷新、旧历史转换说明；[失败界面](../../tests/evidence/workbench-2026-10-08/vcs-assets-failure.png)保留勾选并禁用旧预览重试。[真实冲突对比](../../tests/evidence/workbench-2026-10-08/vcs-assets-live-conflicts.json)与[真实界面](../../tests/evidence/workbench-2026-10-08/vcs-assets-live-conflict.png)已保存，未选择覆盖。
- M04：原因已确认、修复待处理：真实本地Mekanism归档含description，但解析元数据仅保留loader/modid/version；列表简介仅使用自定义或平台描述，本地来源未走回退。当前解析已零失败仍可缺简介，不能单独归因于M01。后续补缓存式本地元数据读取，保留用户自定义优先级，避免每次轮询重读全部JAR。 [真实归档与来源观察](../../tests/evidence/workbench-2026-10-08/mod-description-observation.json)。未实施修复，不以定位结果计完成。
- 运行环境：标准脚本重启后的后端PID20612，15:26:19已返回ready与同一共享数据目录；schema33。启动检查器90秒超时后继续等待原进程，未重复启动。未做迁移、重置、大批解析、Minecraft启动、Git提交或推送。此前目录与解析计数为14:36:23证据，此轮未重跑。
- 下一步：真实Git清单外部修改选择仍待用户回复，未获选择不覆盖；可独立推进M04本地模组简介。S01原自动刷新与P01原生窗口及其余菜单动作继续验收。保持标准共享服务，禁止重置/重复大解析。

### 2026-10-08 18:46:04 · 模组简介读取与真实页面验收

- 状态：原18项15verified/3partial/0planned，用户验收pending，源码working_tree。M04转verified；S01/P01/V01继续。另新增用户要求的新包导入回归任务，尚未完成。
- M04：简介链路已修复并验证：仅展开缺简介的成员时读取精确所选本地归档，用户自定义/本体/平台摘要优先；SHA-1校验、256条文字缓存、64KiB流式读取、元数据256KiB上限，无整包重解析或数据库写入。Fabric/Quilt/Forge/NeoForge描述已保留到新解析metadata。真实Mekanism API与页面正常显示，长文在293px侧栏完整换行无横向溢出；夹具覆盖失败重试、无声明、切换丢弃旧响应。Go test/vet、前端构建与22项回归通过，M04转verified；用户验收仍pending。 未猜测或翻译缺失简介；包装库无顶层声明可为空，不递归读取任意内嵌JAR。普通文件改动/错误版本明确失败，读取不覆盖用户描述。
- 验证：[完整Go测试](../../tests/evidence/workbench-2026-10-08/go-test-mod-description.txt)、[Go vet](../../tests/evidence/workbench-2026-10-08/go-vet-mod-description.txt)、[前端构建](../../tests/evidence/workbench-2026-10-08/frontend-build-mod-description.txt)、[22项回归](../../tests/evidence/workbench-2026-10-08/frontend-contracts-mod-description.txt)通过；构建既有体积/导入提示保留。缓存使用共享指针，事务API副本不复制锁。
- 现场：[API](../../tests/evidence/workbench-2026-10-08/mod-description-live-proof.json)于18:41:44返回精确SHA-1和archive简介；[布局](../../tests/evidence/workbench-2026-10-08/mod-description-live-layout.json)宽293px、scrollWidth293、whiteSpace=normal；[截图](../../tests/evidence/workbench-2026-10-08/mod-description-live.png)。[夹具](../../tests/evidence/workbench-2026-10-08/mod-description-ui-proof.json)覆盖自定义优先、失败重试、缺失声明与旧响应隔离。
- 运行环境：标准脚本启动后端实际PID11156，18872/5271仅回环、同一共享mpack-data，schema33；当前ready已观察。未迁移/重置/整包重解析/启动Minecraft/提交或推送Git。启动检查器90秒不足，不把该超时当进程退出；未重复启动。
- 新增验收要求：此前回归使用现有bak与独立夹具，未从原始包重新导入。用户要求导入新包做回归和新功能验证，全部通过后bak可清理；已记录独立验收任务，不把现有证据当成重导成功。原bak继续保留。
- 下一步：按用户新增验收要求找到原始整合包，在同一标准共享服务中导入新项目，完成导入回归及本批新功能验证；bak在新项目全部通过前保留。V01真实旧清单选择待用户回复，S01原刷新和P01完整菜单继续验收。

### 2026-10-08 19:09:06 · 新包真实导入与回归推进

- 原18项状态仍为15verified/3partial/0planned；新增新包回归in_progress，不能宣称全量验收通过。
- 已从原始all-links.mrpack经实际界面导入新项目pack-c29379abbc4a7914c61475ba；195文件逐一哈希/大小一致，194模组与1资源包分类正确，首次解析194新解析/0跳过/0失败。导入18:51:32、解析19:02:25成功且recover_count=0。物品目录发布仍在途：Git回归安排的临时改名触发目录过期，任务正在重试。项目列表跨盘定位及导入后不刷新已修复；实际界面与失败恢复夹具、构建及22项回归通过。Git新项目初始化和仅勾选清单提交通过；历史恢复未执行。纯改名意外触发目录作废已定位并修复store更新逻辑，针对回归通过，完整后端门禁和运行服务更新待目录终态后执行。
- 原始输入：[源文件与哈希](../../tests/evidence/workbench-2026-10-08/fresh-import-source.json)。新实例位于Documents/mPackStation Projects/Project Kindling NeoForge All Candidates Test-c61475ba；原bak与__a3probe未改动。使用原有18872/5271共享服务，无额外实例/重置/迁移/游戏启动。
- [文件与分类](../../tests/evidence/workbench-2026-10-08/fresh-import-files-proof.json)、[解析及目录任务快照](../../tests/evidence/workbench-2026-10-08/fresh-import-regression-proof.json)、[项目列表现场](../../tests/evidence/workbench-2026-10-08/fresh-import-menu.png)、[列表失败恢复回归](../../tests/evidence/workbench-2026-10-08/fresh-import-menu-regression.json)、[前端构建](../../tests/evidence/workbench-2026-10-08/frontend-build-import-navigation.txt)、[22项回归](../../tests/evidence/workbench-2026-10-08/frontend-contracts-fresh-import.txt)。新store修复尚未进入运行服务，旧完整Go证据不能冒充当前后端门禁。
- [bak只读审计](../../tests/evidence/workbench-2026-10-08/fresh-import-bak-audit.json)：新包多7模组，bak独有Bookshelf/Sky Aesthetics；bak还包含441个存档文件约132MB、截图、备份及1364个不同或独有配置/自定义资源文件。数据库自建文档0、尚无任务书，但磁盘内容不能丢弃。新包成功不等于旧数据可删除；未删除、归档或迁移任何bak数据。
- 新测试项目Git已自动初始提交eaeaba328352e115e2ac08708fd547e8848d8c7f，仅含清单与.gitignore；GUI随后仅选择pack-log.json提交临时名称变化，其他配置仍未跟踪。项目代码仓库未提交/推送。
- 下一步：等待新项目目录任务终态；串行完成纯展示更新修复的Go test/vet，再用标准脚本更新现有服务；验证改名不再作废目录、Git历史恢复、原版名字/ID/图标和资源构建。bak保留，旧清单覆盖问题暂不需要用户回答。

### 2026-10-08 19:30:15 · 新包回归结果：导入通过，完整验收未通过

- 原18项仍为15verified/3partial/0planned，用户验收pending；新增重导任务verification_failed，不写成全部通过。
- 真实新包导入与首次解析通过：195个下载文件、377个随包文件均与原始输入逐字节/哈希一致；194新解析/0跳过/0失败，目录38235物品/29621方块/6812标签/43216配方、source=built333849且stale=false，3任务recover_count均0。原版铁锭中文名/ID/32px图标、Mekanism简介与资源分类现场通过。完整新功能验收未通过：真实初始Git清单因origin=import被拒绝；构建产物保留195输入但遗漏全部377配置/项目文件。列表跨盘定位/导入后刷新和纯改名作废目录已修复并现场验证；import来源恢复已修复且完整Go门禁通过，运行服务尚未加载这一处修复。bak含独有数据继续保留。
- 任务时间：导入2026-10-08 18:51:32；解析2026-10-08 19:02:25；目录2026-10-08 19:08:05。[终态及目录证据](../../tests/evidence/workbench-2026-10-08/fresh-import-regression-proof.json)、[195文件](../../tests/evidence/workbench-2026-10-08/fresh-import-files-proof.json)、[377随包文件](../../tests/evidence/workbench-2026-10-08/fresh-import-overrides-proof.json)。新项目名称已普通保存还原为原始名称，目录未失效；这不是一次成功的Git历史恢复。
- 新功能现场：[铁锭名称/ID/加载32px图标](../../tests/evidence/workbench-2026-10-08/fresh-import-item-table.json)、[简介及标题按钮](../../tests/evidence/workbench-2026-10-08/fresh-import-panels.json)、[最终工作台](../../tests/evidence/workbench-2026-10-08/fresh-import-workbench-final.png)、[纯展示保存](../../tests/evidence/workbench-2026-10-08/fresh-import-display-save.json)。实际新项目Git初始提交与仅选pack-log.json的一文件提交通过；其它配置仍未跟踪，项目代码仓库未提交或推送。
- 阻断A（V01）：[初始历史清单预览](../../tests/evidence/workbench-2026-10-08/fresh-import-vcs-origin-proof.json)拒绝194个合法import来源成员，旧bak/手工添加夹具未覆盖。源码已允许该精确来源，成员恢复/事务回滚回归加入真实导入来源断言。运行PID30740仅包含纯展示更新修复，import来源修复尚未加载，现场恢复未执行。
- 阻断B（构建/项目文件）：[真实往返比对](../../tests/evidence/workbench-2026-10-08/fresh-import-build-roundtrip.json)生成90817636字节、18 ZIP条目的产物0.1.0-fa8b71b5492c67b9.mrpack，195个下载或嵌入输入哈希正确，但377个配置/项目文件全缺失。原因：extractOverrides只复制到实例，未纳入权威装配登记，而构建只装配已登记来源；不能把返回201当成功。该产物仅作失败证据，不应交付或当作完整新包使用。
- 当前源码门禁：[完整Go test](../../tests/evidence/workbench-2026-10-08/go-test-fresh-import.txt)、[Go vet](../../tests/evidence/workbench-2026-10-08/go-vet-fresh-import.txt)、[前端构建](../../tests/evidence/workbench-2026-10-08/frontend-build-import-navigation.txt)、[22项回归](../../tests/evidence/workbench-2026-10-08/frontend-contracts-fresh-import.txt)通过，绑定当前源码指纹；不抵消上面两项现场失败。
- 启动等待：标准脚本19:12:30创建实际后端PID30740，19:18:05仍不可访问，19:18:45首次观察ready；9GB库启动前完整性检查超过脚本90秒。仅一次标准停止/启动，无重置、迁移、新端口或游戏运行。前端恢复连接后重新读到目录。仍不能把该现象当成此前整页刷新/电脑死机的根因。
- bak只读审计有独有Bookshelf/Sky Aesthetics、存档/截图/备份/配置；未覆盖旧pack-log、迁移或删除bak。旧清单覆盖问题暂不需要用户答复。
- 下一步：先补齐导入→登记→构建的377个配置/项目文件保留链路（不能扫描并打包整个实例）；完善有界、路径安全、精确输入与当前编辑语义，并补导入/导出往返回归。再串行加载Git导入来源修复、验证真实历史恢复；全部新包验收通过后安全保存bak独有存档/资源再处理清理。

## 2026-10-08 22:13:33 · 第二轮独立录入与WK2分支

用户要求第二轮问题替换当前实施目标并独立成文档，已建立DEV_2610-WK2，未提交状态一致；新增8项并优先性能。150MB目录与全量DOM已确认，修复仍在验证。旧目标工具不能替换未完成目标，没有虚假完成。上一轮未完成项保留。

详见 `docs/active/issues/workbench-iteration-2026-10-08-wk2.md`。

## 2026-10-08 23:56:19 · WK2首批性能修复与真实包验证

WK2-P01：首批修复已加载：可视范围物品网格、折叠区按需创建及60条分页、速览每方向20条、配方视图缓存256条、工作台投影与过期请求取消、单物品语言详情按需读取。真实新包保留38235物品和43216配方，响应由150224646降至53682440字节。完整Go测试、go vet、前端构建及27项回归通过；真实末行99个格子、竹门R查询、铁锭40行速览与用途方向、折叠卸载与60条分页通过。初始响应两次仍约11秒，超过前端8秒超时；浏览器内存和交互延迟未定量验收，性能项未完成。

继续WK2-P01：拆分首屏目录与配方详情、缩小初始请求，处理两次约11秒响应与8秒前端超时的冲突；用真实新包验证重载、滚动及R/U延迟后再处理其余7项。上一轮377文件构建遗漏、Git历史恢复及bak保留事项继续跟踪。

分支DEV_2610-WK2；未提交推送；文档时间使用本机年月日时分秒。应用目标当前仍为旧未完成目标active；项目队列已切换。
