# 工作台迭代验证记录 · 2026-10-07

本记录只证明已检查的范围，不代表 18 项问题全部完成。用户尚未验收，代码未提交、未推送。

## 环境与第一阶段门禁（历史记录）

- 工作区：`D:/workIn/mPackStation`；分支 `DEV_2610-WK1`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`。
- Windows；Go `go1.27.0 windows/amd64`，Node `v24.19.0`，npm `12.0.2`。
- 唯一开发服务：`127.0.0.1:18872` 与 `127.0.0.1:5271`；沿用 `%TEMP%/mpack-data`。未启动其他实例，未重启、迁移或清空共享目录。
- 前一阶段全量门禁源文件指纹：`sha256:71ed1bf813104bb3362c7f3603e0d39b50848ed9b8a08a0359574ef23dbd370d`。计算覆盖后端 Go／模块文件、web3 源码与构建配置，排除文档、截图、生成物和依赖目录。下方原 Go 全量测试／vet 对应此阶段；本阶段只改前端，后端源码未改变。
- 后端最终 `go test ./...`：退出 0；HTTP 包 10.214 s，service 23.536 s、task 0.988 s；其余未变包使用测试缓存。
- 最终 `go vet ./...`：退出 0。
- 最终 web3 `npm run build`：退出 0，TypeScript 与 Vite 均通过；JS 1,334.37 kB。现有大分块、混用动态／静态导入和第三方注释警告仍存在，不将它们当作本轮已优化。
- `git diff --check`：退出 0。
- 单独执行归档安全用例：离线本地归档、哈希变化与路径穿越通过；文件符号链接逃逸用例在本机因缺少创建符号链接权限而 **SKIP**。不宣称本机已实测该分支。

## S01

- 代码将 Provider 组件与 hook／context 导出拆开，减少不兼容热更新边界导致整页重载的风险；目录和包摘要请求带作用域与请求序号，旧请求不得覆盖新包／新语言。
- 增加服务就绪探测、断开反馈与重连刷新；刷新数据不触发整页导航。展开模组后的解析轮询也改为绑定任务 ID，终态及卸载后结束，避免旧 run 被误认为本次结果。
- 浏览器日志观察到 SourcesPanel、PackMenu、NavTree、OnboardingChecklist 的 `hot updated`，没有新增错误或对应的重新 connecting；折叠状态与正在查看的任务保持。
- 当前空闲浏览未复现用户所说的自动整页刷新，不能仅据此归因。**后端退出／重连路径尚未实测**，也没有证据证明先前后端被终止的原因。

## M01-A

已定位：真实包绑定实例中存在 JAR，但解析取归档路径之前没有优先读取该实例；大量导入的本地成员也缺少平台身份。新增绑定实例 `mods/` 读取，保留真实文件大小与实测哈希约束，再尝试既有来源。

同时修复并通过回归用例：

| 行为 | 用例与结果 |
|---|---|
| 无 Provider 时读取绑定实例真实归档并提取非空内容 | `TestParseModContentUsesBoundInstanceArchiveOffline`，PASS |
| 更改字节／非法文件名不被接受 | `TestInstanceArchiveRejectsChangedBytesAndUnsafeName`，PASS |
| 整包所有成员失败不显示成功 | `TestBatchParseFailureIsNotSuccessful`，PASS |
| 一个成员失败后仍处理并保存其他成员 | `TestBatchParseContinuesAfterFailure`，PASS |
| 相同在途请求复用，完成后再次提交得到新任务 | `TestBatchParseCanSubmitAgainAfterCompletion`，PASS |
| force 真正重新读取归档 | `TestBatchForceActuallyReparsesCurrentArchive`／`TestSingleForceActuallyReparsesCurrentArchive`，PASS；断言 Provider 被实际调用 |
| queued／leased／running／paused 去重；终态、不同包和不同选项分开 | `TestActiveSubmissionLifecycleAndCanonicalPayload`，PASS |
| 单模组和整包 HTTP 提交后任务详情保留包作用域及唯一 Task DTO | `TestParseTaskDetailsStayPackScoped`，两个子例 PASS；同步 HTTP 任务 fixture |

成功终态由队列 runner 写入，解析 handler 不再重复完成而触发 lease lost。批次含失败时返回 `pack_content_parse_failed`，保留成功成员、失败计数和日志。契约已同步到 [contract.md](../api/contract.md#61-内容解析与任务重跑2026-10-07)。

前端实测旧失败模组展开后显示“上次解析失败／重新解析”，不再把失败说成“模组没有内容”。**本轮未点击旧后端重新解析来冒充新实现验收**。

当前后端 PID 48244，启动于 02:36:23，早于新归档读取与任务修复。真实包 `Project Kindling bak` 的 190 个模组尚未用新后端验收。AGENTS.md 要求：“对它做重启、迁移、目录重建之前，必须获得用户当轮明示。”已有重启询问尚未收到授权；取得授权后只使用指定开发脚本和原数据目录，先单模组再整包验证。

## C01 / C02

- 根因包含目录已过期，以及把按类型的原始解析行用于物品表格；后者缺少目录的名称／图标信息。
- 保留后端目录一致性检查；页面提供直接“更新物品目录”，目录状态失败时仍能获取任务状态，完成后重新读取。
- 真实目录初始化任务 `t-1791312749550165700-1`：02:52:30.895 → 02:52:35.481，成功 100%。日志索引 1,330 个物品、1,062 个方块、342 个标签和 1,290 个配方。
- 浏览器当前原版目录显示 **1,330 / 1,330 物品、837 可合成、1,290 配方**；首屏表格中文名称、ID、来源和图标正常，抽查前五张图片均 complete 且 naturalWidth > 0。
- “我的世界 → 物品模型”返回丰富物品目录，入口计数同步为 1,330，不再误用 4,953 个模型资源的计数。表格分批显示前 200 条，并保留“显示更多”。
- 尚未完成模组解析，因此不把上述原版证据扩张为 190 个模组内容都已完整。既有不支持的静态物品渲染种类仍保留缺失提示。

## P02/P03

标题和操作栏放在独立 header，内容树在独立滚动区；提供按钮的模组面板保持挂载，折叠只隐藏内容。实测收起“模组管理”及父级“内容管理”后，分类、依赖解析、内容解析和搜索按钮仍在；搜索输入与下拉仍可打开。模组／物品／配方归于内容管理，任务书与自建内容另列。

## M01-B

- 底边栏最小高度 220 px：折叠详情时日志高度约 75.09 px，约四行；任务状态、百分比和进度条独立显示。
- 失败任务展开错误详情时日志仍有 52 px，底边位于 690 px、父容器底边 696 px，完整留在可视范围。修正了详情展开后把日志推到容器外的 flex 约束。
- 成功目录任务与失败归档任务均验证；失败任务九条事件能回看开头。滚动到开头后跨过轮询，scrollTop 保持 0，不强制拉回末尾。
- 上手提示在底边栏展开时隐藏，收起后恢复，避免遮住日志末尾。

## U01

- 主左栏 320 px、底边栏 220 px 为最小值；复用指针捕获分隔条，支持键盘、双击重置和视口边界。
- 实际指针拖动左栏从 330 到 400 px，底栏此前从 230 到 350 px；重新加载后左栏 400、底栏 230 保留。Home 能复原最小值；ArrowRight／ArrowUp 能按步幅调整。
- 内部任务列表分隔条已接入同一组件，默认 240 px 为最小值。
- 上述记录是第一批主边栏证据。现已补齐原未完成范围，以下为本阶段实际验证。

| 区域 | 最小尺寸／保存 | 浏览器验证 |
|---|---|---|
| 主左栏、底边栏 | 320／220 px；原保存键保持 | 键盘调到 330／230，重新加载仍为 330／230；Home 恢复 320／220 |
| 任务列表 | 240 px；独立保存 | Shift+ArrowRight 调到 280，重新加载为 280；窄窗口暂限为 240，回到桌面恢复 280 |
| 魔改文档列表 | 200 px；独立保存 | 实际指针拖动 200 → 260；重新加载保留；窄窗口限为 200，桌面恢复 260 |
| 魔改 Code／Design 分隔 | 两侧至少 120 px；保留初始 55% 的分配，首次调整后保存像素宽度 | Home／方向键／Shift 方向键可调；160 px 刷新保留；最终恢复到约原分配 380 px。以真实宿主宽度约束，主侧栏调整也会更新边界 |
| 任务书检查器 | 288 px；独立保存，向左拖为增宽 | 实际 ModeQuest 组件隔离夹具中，键盘 288 → 328，指针 328 → 388；刷新保留 388。390 px 窄窗口限为 288，重新扩宽恢复 388；最终 Home 恢复 288 |

- 旧魔改全局 mousemove／mouseup 监听已移除，全部分隔条统一指针捕获、取消、键盘与焦点行为；内部宽度由 ResizeObserver 观察实际宿主，不只依赖浏览器宽度。
- 魔改窄窗口：实际工作台工作区宽 346 px、内容最小 470 px，可横向滚到 scrollLeft 124；列表和两块编辑区域可访问，大小不被强行压小。
- 任务书窄窗口：检查器覆盖画布显示，关闭按钮始终可见；宿主 clientWidth 与 scrollWidth 均为 390，无检查器截断到窗口外的问题。
- 任务书验证入口 `/tests/pane-layout.html` 只渲染实际编辑器；GET 夹具经真实 QuestBook schema 校验，所有写请求拒绝，不创建／修改共享数据。这个证据证明布局与交互，不证明实际任务书保存／应用能力。
- 桌面原样保留纸色、紧凑工具条、独立内滚、字段与画布关系、日志可读区域；窄窗口检查标题换行、控件可见、尺寸边界、滚动与关闭行为。新增浏览器错误为 0。
- 证据：[实际魔改桌面](evidence/workbench-2026-10-07/edit-panes-desktop.jpg)、[实际魔改窄窗口](evidence/workbench-2026-10-07/edit-panes-narrow.jpg)、[检查器桌面夹具](evidence/workbench-2026-10-07/quest-inspector-desktop.jpg)、[检查器窄窗口夹具](evidence/workbench-2026-10-07/quest-inspector-narrow.jpg)。U01 对应范围已验证，用户验收仍待确认。

## P01

- 项目根节点、顶栏标题、包选择列表已使用同一包对象菜单。真实右键不落入通用菜单。
- 复制当前包后，实际搜索输入框 Ctrl+V 得到 `Project Kindling bak`；复制列表中的非当前包后粘贴得到 `__a3probe`，URL 的 pack 仍为 Project Kindling bak。浏览器工具自身的剪贴板读接口为空，因此采用真实粘贴确认，没有仅据菜单显示宣称复制成功。
- 修正搜索浮层 Escape 冒泡到全局返回；复测输入框消失而 URL 仍为 `mode=edit`，未切到 chain。
- 复制失败反馈已接入，权限拒绝用例尚未主动注入。系统目录打开、其他对象菜单、键盘导航及统一错误反馈仍待补齐，详见[覆盖矩阵](../issues/workbench-context-menu-2026-10-07.md)。P01 仍为部分实现。
- 截图：[包根右键菜单](evidence/workbench-2026-10-07/pack-context-menu.jpg)。

## 本阶段门禁 · U01 / P01

- 源文件指纹：`sha256:9967bd794ccf8dfa22f4dc501c75d5ff0353a993adc096cd18a67066e198a65c`；保留前一阶段指纹，不将旧 Go 门禁或浏览器范围重标为本阶段全量验收。
- 最新 web3 `npm run build` 退出 0；TypeScript 与 Vite 均通过，JS 1,336.23 kB。夹具 TypeScript 一同检查，生产入口不导入测试组件。既有分块和第三方注释警告仍存在。
- 后端源码未变，本阶段未重复 Go 测试；原进程 PID 48244，02:36:23 启动，前端 PID 52484。共享服务没有重启。
- `git diff --check` 退出 0；项目状态校验 `valid=true`、无错误，交接摘要已渲染检查。当前台账状态为 10 项 verified、3 项 partially_implemented、5 项 planned；用户验收均为 pending。

## 入口调整

| 编号 | 浏览器观察 |
|---|---|
| P04 | 左侧独立“版本管理”按钮存在，项目树不再包含该分组；未操作 Git 提交，Git 能力另由 V01 验证 |
| P05 | 图标轨无独立任务书按钮；项目内“任务书管理”能展开，显示真实的空任务书状态及创建入口 |
| T01 | 包菜单列出两个实际包，以及新建／导入、设置；没有“只看待处理”勾选框 |
| T02 | 左侧点击“构建”打开真实构建面板；顶栏仅保留运行等现有操作 |
| L01 | 状态条“运行栏”直接打开运行页签，显示真实 NeoForge 历史会话 1,585 行；原筛选控件位置保留，L02/L03 仍未实现 |

## 可视证据与检查

桌面 1280×720 与窄窗口 390×844 均检查；窄窗口可收起覆盖式侧栏，主编辑区和表格仍可读、横向滚动可访问长 ID。检查了标题与按钮不重叠、物品名称和图标、分组层级、独立滚动区、日志空间、操作栏可见性及窄窗口主内容。验证后恢复桌面视口。

![桌面物品目录与任务日志](evidence/workbench-2026-10-07/desktop.jpg)

![失败任务展开详情与回看过程](evidence/workbench-2026-10-07/failed-task.jpg)

[窄窗口截图](evidence/workbench-2026-10-07/narrow.jpg)。

## 未完成范围

S01、M01-A 保留真实环境验证缺口；U01 对应范围已验证。P01、L02/L03、M02、M03、V01、M04 尚未进入完成状态。V01 当前代码存在需进一步核查的物化、状态解析和提交选择风险，完成修复前不对真实用户实例执行初始化或提交。

下一步继续 P01 矩阵剩余范围与右键解析任务跟踪；取得共享服务重启授权后，优先回到 S01、M01-A 及目录打开实机验证。后续日志、搜索、Git、简介范围保持。

## P01 目录与对象菜单扩展

此节是后续阶段的新证据，不将上方历史验证覆盖扩大。P01 仍为部分实现。

- 后端目录规则：只打开所选包的真实绝对目录；显式绑定缺失不回落到另一个目录；不创建目录、不改绑定、不物化内容。Windows 使用 ShellExecute 系统接口；系统派发结果为 requested，不声称窗口已显示。客户端不提供目标路径。
- service 用例通过：非当前包与中文／空格／& 目录正确；空 ID、缺包、缺目录、相对路径拒绝；绑定死目录时即使另有 fallback 仍拒绝；未绑定的已有默认目录可以打开且不写绑定；打开失败保留原因。
- HTTP 用例通过：POST fixture 形状及正确 packId；请求体路径不能覆盖包目录；跨站 Origin／非法 Host 拒绝、GET 不打开；缺包／缺目录／系统失败错误码稳定且响应不泄露绝对路径。平台预检验证文件、相对路径、URL、缺目录及取消请求；成功派发在测试中注入，未实际启动文件浏览器。
- 实际工作台：SecurityCraft 文件名通过 Enter 复制、输入框实际粘贴为 `[1.21.1] SecurityCraft v1.10.2.1.jar`；原版 ID 实际为 minecraft；空模组 ID 禁用，ArrowDown 跳过。原版不提供停用／删除。
- 分组右键收起模组后，标题与搜索按钮仍存在。失败任务菜单仅提供重试；查看日志实际为 queued → leased → running → fetching verified content archive → 重试／最终失败 9 行。未执行共享任务控制动作。
- 物品侧栏、网格、表格共用 hook；真实金合欢木船合成显示作为产物 1／原料 1；速览同样可见。表格复制 ID 实际粘贴为 minecraft:acacia_boat。配方侧栏可复制配方／产物 ID、查看产物配方。未创建共享魔改文档或任务节点，写入失败反馈只经代码与构建核查。
- 文档菜单共用打开／名称／ID／标识复制。真实包为空文档态，使用 `/tests/context-menu.html` 验证生产 hook 与 API 适配：非当前包请求为 `POST /api/packs/pack-other/directory/open`；目录失效错误可见，重试成功清除旧错；文档打开目标为 doc-menu-fixture；主动模拟剪贴板拒绝后显示明确错误。全部请求被夹具截获，不打开系统窗口、不访问实际 API。
- 键盘：初始焦点、上下键、Home、Enter、左右子菜单、Esc／Tab 退出、焦点回到包按钮。菜单内右键不再叠出空白菜单。390×844 子菜单 x=8、right≈173，主菜单 right≈275，均在窗口内；文字、图标、焦点、分隔和错误状态可读，保留原纸色紧凑样式。
- 实际 ModeQuest 夹具：节点右键有标题／ID 复制，按 Delete 后节点仍为 1、菜单仍打开，Esc 关闭；不把只读交互扩大为任务书保存已验收。章节复制与排序禁用仅经静态核查和构建，待夹具补验。
- 开发热更新在自定义 hook 增加状态／依赖时出现状态不兼容与依赖数组警告；最终重新加载新源码后无应用错误、未新增控制台错误。这是开发更新过程的证据，不能归因于用户静置页面自动刷新。S01 仍待实际断开／重连验证。

本阶段门禁：`go test ./...` 退出 0（HTTP 12.374 s、service 25.126 s、platform 1.062 s），`go vet ./...` 退出 0，最终 web3 构建退出 0（TypeScript／Vite；JS 1,343.56 kB、CSS 53.55 kB）。Go 门禁后仅继续修改前端，后端源码未再修改。既有大分块与依赖注释警告未处理。

最终代码指纹：`sha256:869aa9dc24a99f1a7f37d1bc3b6cd35a97a1d7f0a82fd0382d27009b5a0a3a67`；后端指纹：`sha256:9c2c5c92806e04c361fe83c5939ee29292d8acae15d52e3211c60259f5f2150c`。共享后端 PID 48244／前端 PID 52484，均仍为原进程；目录实际系统窗口、190 模组解析与断开重连仍未验收。`git diff --check` 退出 0；用户验收 pending，未提交／推送。

证据：[桌面包目录菜单](evidence/workbench-2026-10-07/pack-directory-menu-desktop.jpg)、[窄窗口子菜单](evidence/workbench-2026-10-07/context-submenu-narrow.jpg)、[隔离夹具错误](evidence/workbench-2026-10-07/context-menu-fixture-errors.jpg)。剩余范围以[覆盖矩阵](../issues/workbench-context-menu-2026-10-07.md)为准。


## P01 解析任务跟踪与剩余对象菜单

- 模组右键解析与展开区使用同一任务跟踪；跟踪位于来源树，收起单行不会停止轮询。提交中同步去重，暂停／取消／失败状态可见，失败与取消可重试；完成后重新读取解析结果和模组内容计数。包作用域与代际隔离防止延迟提交在 A → B → A 后污染新状态；模组列表刷新也丢弃过期响应。
- `/tests/object-panels.html` 使用实际 SourcesPanel 与 API 适配。右键 force=true 提交后展开区立即显示解析中，右键重复提交禁用；收起再展开仍收到真实任务响应中的失败信息；展开区重试生成 fixture-task-2，成功后配方计数变为 1。延迟 fixture-task-3 返回时切换两次包，旧响应未进入新包任务跟踪。此为浏览器夹具验证，不替代新后端真实归档解析。
- 商店结果提供查看版本、名称／平台 ID／标识／简介复制；不兼容结果禁用版本操作，缺失字段禁用复制。版本与推荐均有对象菜单。实际版本适配请求使用 search-project，复制版本 ID 实际粘贴为 search-version；包版本空更新说明禁用。
- Git 文件菜单选择／取消选择及路径／状态复制，提交记录提供哈希／说明／作者复制。实际 VcsPanel 夹具右键选择中文路径后显示已选 1 个文件；历史菜单条目正常。未初始化／提交实际用户实例，不代表 V01 工作流正确。
- 运行会话与日志行可复制元信息、行文本及当前筛选结果；会话 ID 实际粘贴为 fixture-session。每次操作绑定对应对象，未实现假打开目录或假差异查看。
- 实际 QuestPanel 夹具第一章上移禁用、最后一章下移禁用；模拟写入 409 后错误明确、章节顺序保持。章节 ID 复制按钮已接入，但原生粘贴复核未确认目标值，保留 P01 待定位项，不宣称该复制分支已验收。无真实任务书写入。
- P01 整项仍部分实现。剩余包括真实系统目录窗口、项目树内新增模组浮层结果菜单一致性、章节复制复核、长菜单及嵌套边界；共享新后端解析实测仍属于 M01-A。

## L02-L03 运行日志级别与搜索

结论：本项对应范围已验证，用户验收仍 pending；整套 18 项目标尚未完成。

- TRACE／DEBUG／INFO／WARN／ERROR／FATAL／RAW 独立开关，默认全部启用；未知等级同样默认显示并增加开关。文本搜索忽略大小写，与级别排除组合。无匹配反馈保留；运行状态、退出错误及全量警告计数独立于筛选。
- 级别与搜索留在底边栏运行页签，固定工具区，只有日志正文滚动。220 px 底栏真实会话仍保留约 72 px 正文；390×844 下七个常规级别都在一行内，RAW 右边界约 354 px，无横向越界。键盘 Home／End 可滚动日志，工具区坐标不变。
- 读取层依照 `RunSessionHub.ReadLines` 的“最后 N 行”口径：满窗口时从同一 since 扩大 limit，直到完整区间；不直接用尾部最后 seq 跳过早期数据。历史与实时按 seq 合并去重，实时先到不会被回放覆盖；不再因 4000 行裁掉历史。实时连接重开和运行期间增量回放补订阅交接空隙。
- 历史读取错误、实时断线与不符合 schema 的消息明确反馈；会话列表成功不清除日志读取错误。SSE line／end 使用已有 zod schema，网络端点与 DTO 形状没有改动。结束会话不继续订阅实时流；切换包／会话丢弃旧响应。
- 原生 Node 测试：`cd apps/web3; node --test tests/run-log.test.mjs`，6 项通过、0 失败。覆盖 5005 行末尾窗口、整窗口边界、增量读取、实时先到及去重、切换后的迟到响应、读取失败／不推进，以及大小写／未知等级／RAW／组合筛选。使用当前 Node 24 的 TypeScript 读取支持，无新增依赖。
- 实际组件夹具复验 2505 行：请求 since=0, limit=2000 后仍从 since=0 扩到 4000，早期 NEEDLE 错误可搜索；关闭 ERROR 后结果为 0，重新开启恢复。未知 CUSTOM 默认启用。延迟历史期间实时日志先到，回放后共 2506 行且该行仍可搜索。历史 500、断开、恢复／重连和无效实时消息均有可见反馈，原日志保持。
- 真实工作台读取现存 1585 行，mixin + 排除 INFO 为 132 行，WARN 237／ERROR 43 总计不受筛选影响；Home 后 scrollTop=0，固定工具区和正常滚动区均可用。桌面与窄窗口截图已保存；最后重新加载最终代码后控制台无 error。开发夹具在 HMR 中出现的 createRoot 提示不作为产品运行错误归因。
- 长会话当前仍在内存保留加载的全部行、渲染命中行；百万行性能未验收。后端读取会扫描归档文件，未在本项中重写存储／分页语义。

门禁：最终 `npm run build` 退出 0（3650 modules，JS 1,350.21 kB、CSS 54.06 kB）；既有分块／注释／动态静态混用警告仍在。`git diff --check` 通过。本阶段未修改后端，未重复标记旧 Go 门禁为新全量代码测试。源码指纹：`sha256:51fbdf45e4fc3be52dd2ea8be545958d7da299c7de25d03d1bac43c145d0b92e`；后端仍为 `sha256:9c2c5c92806e04c361fe83c5939ee29292d8acae15d52e3211c60259f5f2150c`。

共享服务仍为 PID 48244／52484、启动时间 02:36:23，未重启；真实目录窗口、190 模组解析、后端断开重连仍待当轮明示后的复测。当前 11 项已验证、3 项部分实现、4 项待处理。全部用户验收 pending，未提交／推送。

证据：[真实运行栏桌面](evidence/workbench-2026-10-07/run-search-desktop.png)、[真实运行栏窄窗口](evidence/workbench-2026-10-07/run-search-narrow.png)、[历史实时合并夹具](evidence/workbench-2026-10-07/run-replay-fixture.png)、[章节冲突夹具](evidence/workbench-2026-10-07/chapter-menu-conflict-fixture.png)。


## P01 递归菜单与项目切换

- 清理 SourcesPanel 的不可达新增模组浮层：代码中只会设置 search/null，新增模组始终 patch tool=store；移除旧网络搜索及版本选择分支，不新增第二套商店。真实工作台 acacia 搜索为 19 项，Esc 关闭浮层后 mode=edit 保持；左侧新增模组正常进入商店。
- 确认并修复条件 Hook：原先 parsingAll、pendingCats、categories 和废弃搜索 effect 位于 `if (!packId) return null` 之后。有项目 → 清除项目时出现 Rendered fewer hooks、整个 root 变空。现在固定所有 Hook 调用顺序；新夹具页面有项目 → 无项目 → 恢复项目均保持 main，来源区域按预期空／恢复，控制台无 error/warn。该原因只覆盖项目切换白屏，不能直接认定是 S01 自动刷新的根因。
- 通用菜单改为每层独立定位、展开与键盘返回，支持任意深度。实际生产组件夹具验证三层左右键、禁用项跳过、最末第 80 项滚动及执行；父菜单滚动关闭子层。390×300 下三层全部在视口内，最长第三层到 x=382，长标签换行。
- 最终实际 ModeQuest 夹具重新验证：节点本体菜单打开，Delete 后节点仍为 1，Esc 只关闭菜单。章节生产 hook 的 writeText 参数确认为 first；主动拒绝显示明确权限错误。浏览器会话剪贴板仍读到旧 fixture-session，无法确认系统原生剪贴板，不能把调用目标验证描述为原生复制验收。
- 窄窗口证据：[三级菜单](evidence/workbench-2026-10-07/menu-nested-narrow.png)；其他：[项目恢复](evidence/workbench-2026-10-07/project-switch-hooks.png)、[复制调用目标](evidence/workbench-2026-10-07/chapter-copy-target-fixture.png)、[拒绝反馈](evidence/workbench-2026-10-07/chapter-copy-refusal-fixture.png)。P01 仍部分实现。

## M02-M03 搜索执行机制与修复

### 真实问题定位

- 共享旧后端 GET 当前包 mod-search：q=通用 返回 total=27；前两项是 Mekanical Create | 通用动力 和 Universal Darkness│通用黑暗。Bookshelf 在聚合响应第五位，provider=curseforge、id=228525、slug=bookshelf、summary=An open source library for other mods!，名称／slug／摘要均无“通用”。保存[完整旧响应](evidence/workbench-2026-10-07/mod-search-before.json)及[真实界面](evidence/workbench-2026-10-07/search-tongyong-before.png)。
- q=通用机／通用机械 都返回 total=35，第一位为 Mekanism。旧 expandModSearchAlias 精确或至少三个 rune、编辑距离 ≤1；“通用”只有两个字，既未精确命中也未触发容错，而“通用机”与“通用机械”差一个字符，转成 mekanism。
- 平台层实际参数：CF searchFilter + gameVersion + modLoaderType，排序 downloads desc；MR query + versions/categories facets，使用平台默认相关度。合并之后 service 对原文及扩展词打分：无任何字段依据仍为 10 分，旧代码只排序不剔除，于是热门噪音留下。平台内部为何给中文返回这些结果尚未确认，不能据此声称 CF 完全忽略中文。
- StorePanel 不按本地模组描述另行召回；只将聚合命中的 provider:id 与包内 source/projectId、mirror 对照，再把已有项移到前段。因此 Bookshelf 因外部低相关召回进入结果，又因已经安装而排进“本机已有”；不是本地简介含“通用”。

### 实现与验证边界

- 别名扩展先精确；至少两字的唯一中文前缀可展开。“通用”→mekanism，“精致”同时可能对应存储／背包时不猜测。原容错也要求目标唯一，消除遍历 Go map 导致多目标随机选择的风险。
- 现有 10 个中文种子增加完整全拼与首字母（tongyongjixie／tyjx、jixiedongli／jxdl 等）；拼写用本地已安装 pinyin-pro 逐项核对。无新依赖，未改数据库。这只覆盖现有人工别名，不声称任意平台英文名称自动获得中文或拼音检索。物品目录原有 pinyin-pro 动态检索仍保留。
- service 在跨平台合并前移除所有评分仅为 10 的无依据候选，避免无关热门主卡覆盖另一侧相关字段。摘要命中、旧容错和空查询发现列表保留；之后仍允许精确项目 ID／slug 直取。API 结构未变，契约补充语义与覆盖边界。
- 新 service 夹具向平台结果强塞高下载 Bookshelf，验证五种查询全部发出 mekanism 并带当前 MC/loader；正主虽下载数更低仍在附属项之前，Bookshelf 消失，total=2。其他回归验证无关查询为空、摘要命中保留、空查询发现列表和精确项目 ID 直取不丢。既有其他加载器降级测试继续通过。
- 门禁：Go `test ./...`、`vet ./...` 均退出 0；前端 build 退出 0（3650 modules，JS 1345.10 kB、CSS 54.06 kB）；6 项运行日志 Node 测试通过；git diff --check 通过。既有 chunk／zod 注释／动态静态混用警告仍在。
- 当前源码指纹 `sha256:4fbe81775c2bb4a9e16b1a14cc13d74672b0e05d9d815d49c8258d784515c699`，后端 `sha256:5b926b634f4c1ab986dd231348e3735b254a5dec2c41d122129706ca2e947cc1`。共享后端仍是启动于 02:36:23 的 PID 48244，前端 PID 52484；未重启。上面的真实响应是旧机制复现，修复证据来自当前代码测试；M02/M03 不标整项已验证，待共享服务明确重启后的实际查询和界面复验。
- 调研来源：[pinyin-pro 作者文档](https://pinyin-pro.cn/use/match.html)提供文字／全拼／首字母匹配；[Modrinth 官方搜索参数](https://docs.modrinth.com/api/operations/searchprojects/)说明 query、facets 与 relevance 排序。结论：有中文名字才能转换拼音，英文平台元数据本身不能推导玩家使用的中文别名；长期覆盖需要可靠的中文名称数据。

当前完整 18 行分布：11 项对应范围已验证、5 项部分实现、2 项待处理；用户验收全部 pending，代码未提交／推送。下一步 V01 Git 范围、选择提交与可恢复内容；M04 简介随后处理。取得当轮明确重启授权时优先补 S01／M01-A／目录及搜索真实闭环。


## V01 Git 跟踪与选择提交第一阶段

范围来自原 V01：先核查现有 Git，再形成图形化选择文件、说明、提交、历史，以及开发内容可跟踪恢复。**当前保持部分完成，未缩减恢复要求。**

### 确认的缺口及实现

- 原 MaterializePack 只把 ContentDocumentRecord 头字段写出，revision.payload 完全遗漏；任务书没有文件。现导出 content/<id>.json 的 document／最新 revision.payload／可选 activeRevision，quests/book.json 包含章节、节点、边及可选活动修订。pack-log.json format=2 包含版本身份、启用状态与分类，不再写每次刷新的 generatedAt。
- 相同字节不写文件，刷新不改 mtime；同目录临时写入后替换，拒绝导出路径中的非普通文件／非真实子目录；数据库和文件错误不再静默继续。用户 .gitignore 保留，新默认忽略表不排除 config/。显式实例目录失效返回 vcs_instance_missing，不自动建替代目录。
- 原空勾选会 git add -A，提交还会带上已暂存但未勾选的文件。现在必须明确选择，匹配当前改动列表，使用 literal pathspec 与 --；commit --only 只提交选中文件，未选择暂存保持。重命名选择旧／新路径；已暂存删除的旧名不再错误地要求 git add 查找。初始化只提交应用生成文件，避免扫入未选择的其他实例文件。
- status 使用 porcelain v1 -z，保留中文、空格及两字符状态，重命名带 oldPath。Git 历史原先用文字 \x1f 而非 Git %x1f，改为真实分隔符，完整哈希及 NUL 文件计数；读取失败不再假装空历史。平台层负责限时 30 秒、无 shell、无凭据交互的 Git CLI；目录内应用物化／提交串行，不改变仓库全局配置。
- 前端契约移入 api/vcs.ts。未选择文件禁用提交；提交／旧 200 error 响应都保留说明与勾选；状态、历史、操作错误各自显示。A→B→A 延迟提交不污染新作用域，提交期间控件禁用。历史读取中／失败不误称“还没有提交记录”；哈希短显示、完整复制。

### 验证证据

- service/vcs_test.go 使用真实系统 Git + t.TempDir，仅在测试目录创建提交：配方正文、任务书 2 节点／1 边入库；初始化只跟踪 4 个生成文件，private.txt 未被提交；将清单 mtime 固定后刷新仍保持，改动只剩 private.txt。
- 勾选中文带空格的文件提交，未选 already-staged.txt 仍在原暂存区、该提交只含中文文件；-dash 与 [literal] 文件正确提交。空选择／越界／路径语法／陈旧选择拒绝；重命名状态准确，旧／新原子提交，再删除可提交；自定义忽略表原样保留。显式缺失目录不创建，父仓库不是本实例根时拒绝提交；不完整 NUL 记录拒绝；content 路径被普通文件占据时物化及状态读取均失败可见。
- HTTP vcs_contract_test.go：init 返回完整 VCSStatus；空选择 400 vcs_paths_required；中文文件提交 200 后工作区干净；history 返回两条实际记录，最新 changedFiles=1、说明正确。没有启动其他开发服务。
- 实际 VcsPanel 全拦截夹具：说明已写而未选文件时禁用；HTTP 409 与旧 200 error 均保留说明、1 个勾选及错误，正常刷新不能抹掉提交错误。成功仅发送 content/中文配方.json，剩 pack-log.json；历史失败提示并保留已读记录，恢复后正常。延迟提交期间 A→B→A，再释放旧失败，当前面板无旧错误、说明与选择已重置。桌面／390 px 通过，最终 fresh reload 控制台无 error/warn。截图：[提交失败保留内容](evidence/workbench-2026-10-07/vcs-selection-failure.png)、[历史错误窄窗口](evidence/workbench-2026-10-07/vcs-history-error-narrow.png)。前端 fixture POST 全部拦截，不触及共享实例。
- 门禁：最终 Go test ./...、Go vet ./...、前端 build 均退出 0；最终构建 3651 modules，JS 1346.84 kB／CSS 54.06 kB；git diff --check 通过。既有分块、zod 注释与动态静态混用警告保留。当前源码 `sha256:760dff02b548e8fc9985bdcbe9231c0a6fd0be94ab3c55d49e4bef716c535c60`；后端 `sha256:630013ecafeec55d44d98400b5267285756821cbd3a17be0355e4583024453dc`。本阶段 Go 全测不是借用上一阶段的结果。

### 未完成范围与下一步

- Git 文件已有可读正文，**尚没有历史恢复到 SQLite 的入口**。状态同步仍以 DB 为源，外部 checkout／编辑的快照可能被覆盖；外部编辑与 DB 改动冲突保护必须补齐。删除文档同步、恢复后的活动／草稿规则和完整开发内容范围继续验收，不能当完整恢复闭环已达成。
- 新导出格式需要旧快照升级处理，不能未经校验把用户外部编辑覆盖成新格式；下一阶段一起落实。Git 部分失败可能留下所选文件已暂存，界面保留操作上下文并明确失败；未选暂存不被清理。外部 Git 进程同时操作的竞态未完成全面验收。
- 共享后端／前端仍为 PID 48244／52484、启动时间 02:36:23，未重启，没有初始化或提交用户整合包仓库。新后端真实生效等待当轮明示；不把临时仓库与组件夹具说成共享项目验收。
- 当前完整 18 行：11 verified／6 partial／1 planned；用户验收全部 pending，开发工作树未提交／推送。下一步先补 V01 恢复与冲突，再 M04 简介。共享真实解析、目录、断开重连与搜索待授权后补。

契约：[Git API](../api/vcs.md)，新增字段 oldPath 与“必须明确选择”语义已同步前端和 HTTP／service 测试。


## V01 外部修改保护与导出恢复

本阶段解决上一阶段确认的“刷新覆盖外部文件”及“提交可能遗漏刷新后的保存”，V01 仍为部分完成。前一阶段记录的覆盖风险是修复前事实，以本段及 [Git 契约](../api/vcs.md) 为当前状态。

- 文件读写移入 blobstore/snapshots.go，service 只组装领域快照、选择私有同步键与映射错误。同步基线位于服务数据目录 vcs-export/，按包及绑定目录隔离，不在用户 Git 树里；无数据库 schema／migration 变化。
- 写任一导出前核对全部目标：已知文件只允许上次同步字节，或中断日志中的待写字节；与当前目标字节相同可直接采用。外部编辑／删除、首次接入时不同的既有文件（含旧版快照）拒绝覆盖。全量预检拒绝时，不改变任何导出，不创建默认 .gitignore。
- 写入前持久记录原哈希／待写哈希，逐文件临时写入、Sync、替换，结束后清理 pending；中断批次可继续完成或同步到更晚的 DB 保存。损坏／未知格式的基线不丢弃重建，返回稳定拒绝。未出现在 DB 的旧导出与用户其他文件暂保留，删除同步另行实现。
- status、init、commit 都保持外部冲突可见。commit 在暂存前同步最新保存，再校验选择；发生冲突时 HEAD 和原暂存区保持。vcs_external_changes／vcs_sync_state_invalid／vcs_export_failed 使用标准错误信封，路径提示只有相对文件名；请求取消／期限错误向上传递。

验证：

- 4 个 blobstore 回归：全部预检后写、保留外部编辑／删除、首次未知内容不覆盖、相同字节建基线、未变文件 mtime 保持；旧文件与 foreign.json 不删。模拟持久日志加第一文件已替换的中断状态，再读取日志恢复到最新正文、清理 pending；之后的外部修改仍被拒绝。损坏状态、越界／绝对／Windows 路径语法、占据子目录的普通文件及预先取消请求拒绝；没有导出半写。此处中断验证是磁盘日志状态夹具，未声称真实 kill 进程或磁盘掉电测试。
- 3 个 service 回归用真实临时 Git：编辑／删除 pack-log.json 后 status 与 commit 均 409，外部字节保留，HEAD 与 unrelated.txt 原暂存保持；恢复原同步字节后正常，私有 metadata 不进入 Git。先保存第 2 版并刷新，再保存第 3 版，提交记录实际含第 3 版 count=3 与 revision ID。git checkout HEAD~1 后重建 API，刷新拒绝覆盖，磁盘旧文件、HEAD 与 DB 最新修订保持。首次既有旧快照不替换，预检失败不生成 .gitignore。
- HTTP 契约新增 status／init／commit 三条外部冲突：均 409 vcs_external_changes，提示 pack-log.json、无实例绝对路径，原文件字节保持。继续覆盖原中文选择提交和真实历史契约；所有写入只在测试目录，无另开开发服务。
- 本阶段前端组件未修改，继续使用第一阶段验证过的通用错误保留链路；未借此新增浏览器或共享实例验证结论。
- 当前代码 Go test ./...、Go vet ./...、npm run build、git diff --check 全部退出 0。service 38.849s、HTTP 16.258s；前端 3651 modules，JS 1346.84 kB／CSS 54.06 kB，既有警告保持。源码 `sha256:5650e0347c663b6b1992fd809825e2fb73350feaa5321fa6f5517c343a2fbc04`；后端 `sha256:2d4ad265824f2d887719fc759f9d49d88ee7a1bd828c570b5d7bc411e4e6f95f`。

仍需完成：历史恢复到 SQLite 的预览、明确选择与事务；活动／草稿修订规则；外部冲突决策；旧格式安全升级与已删除文档同步；多文件／DB 恢复一致性。导出采用可恢复日志，不是整批原子事务；应用目录锁不涵盖外部 Git／编辑器，最后核对与替换间的外部竞争未全面验证。符号链接／junction 拒绝有代码，当前新增测试未用 Windows 真链接证明，不声称完整链接覆盖。已有用户 .gitignore 保留，无删除用户内容。

18 项状态仍为 11 verified／6 partial／1 planned；所有用户验收 pending，未提交／推送，共享服务未重启。已单独请求当轮重启授权，尚未收到答复，不能把这些测试当作旧后端已生效。


## V01 历史内容恢复为草稿

当前进展继承原 V01 的完整恢复范围。前两阶段“历史恢复回 DB 未实现”为当时状态，本段证明**既有内容及任务书**已经接入，未把依赖清单、旧版／已删除对象与冲突决策从范围中删除。完整 18 项仍 11 verified／6 partial／1 planned，V01 保持部分实现。

### 实现

- POST restore/preview 只读当前 Git 提交与 DB 草稿，提供路径、名称、kind、是否支持、当前修订、是否变化、不可恢复原因及 before／after JSON。源 pack-log format=2、packId 匹配，内容 format=1 的 ID／kind／slug 与任务书 ID 必须匹配当前对象；未知／不支持对象明确显示，不自动勾选。完整提交哈希校验，拒绝 refs、路径语法、缺失提交、tree／blob 对象、跨包／旧版快照。git tree 模式拒绝链接／特殊文件。
- platform.ReadGit 传递 context 与 30 秒期限，stdout 单文档 1 MiB／任务书 8 MiB，总开发快照 32 MiB、文件最多 1000；stderr 单独限 64 KiB，不混入 JSON。超限立即取消子进程。新增边界回归捕获 bytes.Buffer 的 ReaderFrom 快路绕过 Write 上限，已改为私有 buffer、只暴露受限 Writer，实测超限拒绝与取消通过；不是只验证常规小 JSON。
- POST restore 要求明确路径及 expectedRevisions，预先物化最新保存并检测外部冲突，所选文件有未提交改动时拒绝。未选 Git 改动／暂存保留。在一个 SQLite 事务中追加新 draft、恢复文档标题，并记录源 commit／paths 的 audit／outbox／activity；保留旧修订与当前 activeRevision，不 checkout／reset、不自动提交或应用到游戏。任一修订过期或保存失败整批回滚。
- repository.WithTx 新增嵌套 savepoint：子操作失败即使被外层处理也不会漏出部分写入；外层回滚仍撤销成功子操作。无 schema／migration 改动。成功结果 restoredPaths 与 exportPending=true 表示 DB 草稿已恢复，文件由后续普通 status 同步；中途退出后可继续，无文件 I/O 放在数据库事务内。
- 实际 VcsPanel 的历史行与右键菜单都有“预览恢复”，VcsRestoreDialog 显示紧凑文件行、当前草稿／所选提交对照、明确选择与固定操作区。默认零选择禁用确认，不支持项禁用且显示原因。失败保留选择／比较，支持重新预览／取消；成功显示“恢复 N 份草稿，请在编辑器检查并应用”并读取状态。弹窗绑定打开时的 packId；卸载后旧响应忽略，不在切换项目时误用旧提交。请求期间禁止重复提交、查看／选择／重新预览／关闭，Esc 同样保留忙状态；键盘焦点循环、取消后回到原入口。

### 验证

- service 的真实临时 Git：创建配方与任务书并提交第一版；修改配方 count=2、任务节点标题后应用并提交第二版，再保留 unrelated.txt 的现有暂存。预览第一版可比较正文且 pack-log 显示暂不可恢复；文件、HEAD 与暂存完全保持。第二个文件 expectedRevision=0 失败时，第一文件的新修订与 audit 都回滚，当前仍是第 2 版。两个 expected=2 成功后，各追加第 3 版 draft，正文 count=1、历史节点标题，活动指针仍为第 2 版应用修订；HEAD 和无关暂存保持。DB 成功后先重建 API，再 status，实际导出第 3 版正文并形成两份开发改动，既有暂存不变。
- 拒绝回归：HEAD／--help／越界／不存在全哈希／tree 哈希，空恢复选择、pack-log 未支持项、非法路径、缺少 revision；所选配方有未提交第 2 版时返回 vcs_restore_dirty，DB 不增修订。没有对用户实例 checkout／init／commit。
- store savepoint：内层插入后错误被外层捕获，外层继续插入成功，内层行不存在；内层成功而外层失败时，成功内层行也不存在。平台真实 Git blob 7 万字节用 128 字节上限读取确实拒绝，充足上限准确读出，预先取消拒绝。HTTP 预览完整 DTO、空选择 400、确认恢复 200／exportPending／实际第 3 版正文，以及 refs 400 vcs_invalid_commit；均在测试 DB／目录，没有另开开发服务。
- 浏览器 `http://127.0.0.1:5271/tests/object-panels.html` 用实际生产面板、全拦截 transport：未选禁用、pack-log 不支持禁用、count=2／1 比较；409 保留 1 个勾选与错误；成功只发送所勾选的配方／任务书及 revision=2，关闭弹窗、显示 2 份草稿结果。历史内容读取失败可见，重新预览确实发新读取；关闭后恢复 transport 再进入可读，未伪造成功。反向 Tab 从容器到末按钮，Tab 从末按钮回首勾选，焦点保持在弹窗。
- 独立夹具控制：实际恢复请求挂起，选择／查看／确认／取消／重新预览禁用，Esc 不关闭，记录只有一次 POST restore。A→B→A 再释放旧 409：弹窗数 0、alert 数 0、无旧成功通知；没有误发 B 的旧提交 preview。此处夹具操作写入只发生在内存，不代表共享实例恢复成功。
- 桌面与 390×844：对照窄窗口变上下两列，操作区在滚动区之外；dialog x=24.67、right=365.33、y=90.21、bottom=753.78，actions bottom=753.78，pageWidth=390，无横向越界。[桌面失败保留](evidence/workbench-2026-10-07/vcs-restore-error-desktop.png)、[窄窗口](evidence/workbench-2026-10-07/vcs-restore-error-narrow.png)。最终 fresh 新页面 console error/warn=[]；测试入口补 HMR dispose 卸载 root，历史 HMR 提示不当作产品自动刷新成因。测试页已关闭，viewport 已复位，真实工作台保留。
- 最终 Go test ./... 退出 0（service 45.205s、HTTP 24.269s），Go vet ./... 退出 0；最终前端 build 3652 modules，JS 1351.83 kB／CSS 55.16 kB，退出 0，既有警告保留；git diff --check 退出 0。源码 `sha256:271d101d8026786aefec6f48413ca3b87160b59879ee2a25b06441eb82d25685`，后端 `sha256:b56f60e7803ea4c806f8b7e5fb6e69d04176f1f577a449e62f3b4f38d66ecaa7`。不是用前一阶段门禁替代当前代码验证。

### 仍需完成

依赖清单的选择与恢复、外部冲突的显式决策、旧快照安全转换、重新创建已删除内容／任务书、删除导出同步，以及这些路径的持久恢复与使用验收。当前成功恢复到新草稿，用户仍需在编辑器检查并应用，不能误称已切换游戏中的活动版本；也不能把两个对象回归扩大为所有恢复类型已验证。多文件导出仍采用前一阶段的可恢复日志，非跨 DB／文件的整批原子替换；Windows 链接／实际进程 kill／掉电未新增实测。

共享后端仍未加载本轮源码，未重启共享服务、未改变共享 Git 项目，重启授权请求未收到答复。未提交、未推送、用户验收 pending。当前范围与错误语义已同步 [Git 契约](../api/vcs.md) 和总契约入口。


## V01 外部冲突决策与恢复

本阶段推进原 V01 的完整开发内容恢复范围；前文“外部冲突决策未实现”为前阶段快照，现由本段取代。18 行仍 **11 verified／6 partial／1 planned**，V01 保持 partial、用户验收 pending、delivery=working_tree，未提交或推送。

### 实现与限制

- GET conflicts 只读比较当前工作台完整导出与外部文件，返回路径、名称、kind、两边 SHA-256、外部是否存在、能否导入及原因、两边完整文本。没有导出、写 DB／私有同步基线或更改 Git。缺失文件的空见证与存在的空文件区分。限定普通文件、相对路径、单文件 32 MiB、两边累计 32 MiB、最多 1000；拒绝链接／特殊／越界。内容导入最多 1 MiB，任务书 8 MiB，并验证格式／所属包／当前对象身份、正文与任务书结构。
- POST conflicts/resolve 明确选择 workspace 或 external，无默认覆盖，拒绝空／重复／未知／不支持的决定。确认核对两边见证；备份精确 DB 快照与外部字节到私有 vcs-backups 的内容地址，再复查外部见证。短 SQL 事务核对包绑定、所选工作台完整快照，external 追加新 draft、保留 active／旧修订；workspace 不增修订。导入与批准 audit／outbox／activity 同事务，任一 SQL 失败全部回滚。备份失败不批准、不授权覆盖。源码仍 schema 32，无 migration。
- 已批准决策以现有 append-only audit 流形成恢复日志，按 pack／目录隔离。普通 status 在导出前重放批准：磁盘仍等于批准字节或当前工作台字节才更新私有基线，后续普通同步完成导出。DB 成功、导出前退出后，重建 API 可继续；重复确认待导出的同路径拒绝，不能重复加草稿。确认后再次外部编辑：结束过期批准，保留新文件与先前已落库草稿，返回 vcs_external_changes，要求重新决定。临时失败保留未完成批准。更换绑定目录不重放旧实例批准；仅处理部分冲突时，其余仍阻止全量导出。
- 外部删除可明确选择工作台重新生成，旧格式或元数据无正文不能导入；可明确以当前完整快照替换并保留旧字节备份，此举**不等于恢复旧历史正文**。模组依赖清单暂不能导入。当前没有备份浏览／重导入界面；批准、备份、单文件替换可恢复，但不等于全部文件系统原子事务，外部进程不参与应用目录锁，最后检查与替换间的竞争未全部消除。
- 实际 VcsPanel 新增“检查文件冲突”，初始 status 因冲突失败时仍可打开。沿用纸色紧凑文件列表／两栏比较，390 px 两栏变上下；固定操作区独立于滚动。每个文件默认“暂不处理”，独立选择保留工作台／导入草稿；不支持项禁用且显示原因，未选禁用确认。失败保留选择与正文，重新检查发新读取。成功仅提示已保存处理方式／导入 N 份草稿，然后读 status，剩余冲突独立可见。忙状态禁用更改／重复提交／关闭、Esc 不关闭；焦点循环及打开项目绑定，卸载后忽略迟到响应。

### 自动化验证

- blobstore：只读预览不创建私有目录；同时外部编辑／删除返回两项，精确外部备份可读取；第二次外部编辑使批准全量预检拒绝，未对另一目标局部授权。复原批准字节后可更新基线而不提前导出，Sync 重建已明确批准的删除；已导出的批准再重放幂等。拒绝未知／越界／深路径、32 MiB 以上文件、取消；内容地址已有文件被篡改时拒绝复用。
- service，真实临时 Git／DB：外部配方 count=3 导入新第 2 版 draft，active 仍为原已应用第 1 版；两边备份逐字节核对；批准未导出前重复确认拒绝。重新创建 API 后 status 完成导出并结束批准，多次 status 不加修订，Git HEAD 与 unrelated.txt 暂存保持。工作台保存或磁盘修改发生在预览后均拒绝过期确认；批准后再次外部 count=4 被保留，先前 count=3 草稿仍在，重新显式选择后才可同步。
- 强制第二文档 INSERT 失败：第一文档修订、批准与 audit 整体回滚；后续 status 仍拒绝覆盖外部文件。完整任务书外部剧情节点导入为新 draft，跨包文件明确不支持。旧 manifest 导入被拒、明确 workspace 才升级；外部删除明确批准后才重建。两冲突仅批准 manifest，换绑定不改旧实例；绑定回原目录重放批准，其余正文冲突保留，预览仅列余项，完成第二次选择才导出。
- HTTP：GET DTO 包含外部精确文本且无绝对路径；空决定 400 vcs_decisions_required、陈旧见证 409 vcs_resolution_stale；成功 200、路径数组／importedPaths 空数组／exportPending=true 完整；后续 status 200 且 conflicts 空数组。新真实临时测试目录是 Go 测试夹具，无新开发端口／服务／共享数据目录。
- store：101 条未完成批准仍可完整读取，不能因任意行数门槛永久阻止恢复；排除其他包／绑定目录，applied／superseded 两种终态均退出待恢复集合，事务回滚不泄漏批准，事务外批准被拒绝。

### 浏览器验证

`http://127.0.0.1:5271/tests/object-panels.html`，实际生产 VcsPanel／VcsConflictDialog，transport 完全拦截，不向共享后端写入。

- status 409 时检查入口可用，默认两项暂不处理且确认禁用；配方 count=2／3 完整对照，依赖清单外部删除不能导入。只选配方 external 后 409 显示错误、保留该选择与比较；请求精确包含该路径及两边 64 位见证，不包含未选文件。
- 忙状态 controls／radios／确认／取消／重新检查禁用，Esc 保留弹窗，该次确认仅一个 POST。请求挂起后 A→B→A，再释放旧 409：弹窗数 0，无旧错误／成功提示；当前 status 冲突告警仍是新读取结果。成功只处理所选配方并显示草稿提示，剩余 manifest 冲突仍可查看；明确选 workspace 后再 status，列表恢复，重新检查显示没有冲突且确认禁用。读取失败有真实错误，重新检查确实再次请求；恢复 transport 后再打开显示真实空状态。
- Shift+Tab 从容器到末确认，Tab 从末确认回首比较按钮，焦点在弹窗内。桌面 1280×900 两栏、390×844 上下对照，操作区与取消／确认在可视范围，字长换行、无弹窗横溢、默认禁用和错误／选择反馈清楚；五项视觉检查覆盖布局、换行、对照、固定操作区、焦点与语义状态。最终 fresh tab warn/error=[]，两幅最终截图已保存并本地 view_image 检查。
- 证据：[桌面](evidence/workbench-2026-10-07/vcs-conflict-error-desktop.png)、[390 px](evidence/workbench-2026-10-07/vcs-conflict-error-narrow.png)。截图注明夹具，未以它声称新共享后端已上线。

### 门禁、指纹与下一步

全量 `.tools/go/bin/go.exe test ./...`、`go vet ./...`、`apps/web3 npm run build` 与 diff 检查通过。构建 3653 modules、JS 1357.08 kB／CSS 55.40 kB，现有 zod 注释、mod API 混合导入及 chunk 大小警告仍在，无新编译错误。

- 源码指纹：`sha256:a3350f066129a349849b023a215dff5e40463ac6ee7d258629f7df82a08dc672`；后端指纹：`sha256:026a739c9d2fc271742edda1c9464453e9d463717207126ad449136bb59c72dc`；HEAD `e683b07db64bce838964451e31f8267a0db4f3db`。
- 实测共享 PID 后端 48244／前端 52484，启动均 2026-10-07 02:36:23，端口仅 127.0.0.1:18872／5271。未重启／迁移／重建，共享后端未加载新接口；共享现场验证仍待当轮明示。没有初始化、提交、checkout 用户项目实例。
- 剩余 V01：已删除对象重建与删除导出同步、旧历史正文安全转换、模组依赖清单恢复、备份可检索／重导入及完整使用验收；再 M04。系统目录原生打开、解析／连接／搜索的新共享进程复验仍保留，不标目标完成。


## V01 缺失对象历史重建

本阶段完成原 V01 恢复范围中的缺失文档／任务书重建；前段“重新创建已删除对象未实现”为当时快照，已由本段取代。完整 18 行仍 **11 verified／6 partial／1 planned**，V01 partial、acceptance pending、delivery working_tree，未提交／推送。另确认实际产品还没有文档／整本任务书删除接口，文件同步只写不删，不能把下述恢复测试当作完整删除流程。

### 实现

- 历史预览保留 Git format=2 清单的包作用域、format=1 内容／任务书、完整提交哈希、有限普通 blob 读取。缺失内容或任务书现在逐项展示 supported=true／recreate=true、changed=true、currentRevision=0、before=null、历史正文 after；缺失任务书不再让整个 preview 404。文档 slug 非空、规范边界、长度最多 128；任务书 ID 非空且是简单标识。元数据无正文、跨包、不完整快照仍拒绝。
- 仓储空位检查：内容 ID 全局、包内 kind+slug 唯一；任务书 ID 全局且每包一本。已占用时预览显示原因，确认无法接管其他对象。确认以 expectedRevisions=0 重建，保存原文档 ID／kind／slug／标题、原任务书 ID 和完整正文／任务图；生成新的第 1 版 draft、新修订 ID 和时间，activeRevision 为空，不复活旧物理修订／应用状态。
- 重建加入原一次 SQL 批次事务，复查空位与包绑定；任何后项过期／保存错误回滚先前新建对象及 activity／audit／outbox。普通任务图保存仍经过既有业务校验，没有在事务内做 Git 或文件 I/O。源码仍 schema 32，无 migration。
- 已提交 Git 删除后的路径仍有旧同步基线；只重建 DB 会导致普通导出被误判为外部删除。因此重建前读取并备份路径当前磁盘字节，记录精确见证，重建／导出批准一起提交。普通 status 才重放批准并导出，API 重建后可继续；磁盘后续变化仍保护、不默认覆盖。Git HEAD 和未选暂存不变，不 checkout／reset／自动提交；所选路径有未提交删除或修改仍需先提交。
- 实际 VcsRestoreDialog 在候选旁标“将重新创建”，补恢复后检查／应用的决定说明；当前比较显示“内容已删除”，历史正文仍可查看，原文件选择和失败保留机制继续生效。API 增加 recreate 布尔字段；zod 对旧响应缺少字段默认 false，不强迫旧接口伪造新能力。

### 自动化验证

- service 真实临时 Git／DB：创建配方 count=2、完整任务书并各自应用，初始化 Git。仅在临时 DB 删除两类记录，再用真实 Git rm 删除导出，并通过实际 VCSCommitAll 提交该删除；保留 unrelated.txt 暂存。预览旧源提交，两类候选都 supported／recreate、revision=0、before=null。第二项发送 expected=1，第一份新建配方与本次 audit 都回滚；两个 expected=0 成功后配方／任务书保持原对象 ID，新 revision ID／第 1 版 draft、应用指针为空、完整节点保留，确认阶段还没写文件。
- 重新创建 API 后 status 成功恢复两份导出，产生两份未跟踪恢复内容加已有 unrelated.txt 共 3 项；导出包含新修订 ID，HEAD 和未选暂存字节保持。重复旧 expected=0 确认被拒，不能再添草稿。没有操作用户实例 Git。
- 占位拒绝：旧文档删除后同 kind+slug 已被新配方使用，新正文 count=3 保持；原任务书 ID 已在其他包占用，预览对应两项均禁用并显示原因，无法确认接管。跨包空位查询与原 Git 清单归属检查都保留。
- HTTP 扩充实际恢复契约：既有草稿恢复完成、提交结果后，在临时 DB 删除文档；preview 200 recreate=true／revision=0／before=null；旧 expected=3 返回 409 vcs_restore_stale；expected=0 返回 200／exportPending，DB 新第 1 版 draft、应用指针空，后续 status 完成导出。
- 注意：以上缺失状态来自测试 DB 直接 SQL 删除和临时真实 Git rm；生产文档／任务书删除接口与自动文件清理尚未实现，不能声称用户已能在工作台完整执行删除→提交→恢复。

### 浏览器验证

`http://127.0.0.1:5271/tests/object-panels.html`，实际 VcsPanel／VcsRestoreDialog、全拦截 transport，未写共享后端。

- 默认零选择，包清单仍禁用；两份缺失内容标“将重新创建”，当前区“内容已删除”与历史 count=1／历史任务节点可比较。选择配方与任务书后，请求只包含这两路径、完整 commit 和两个 expectedRevisions=0。409 保留两勾选、正文与可见错误；切回成功 fixture 再确认，关闭弹窗，显示已恢复 2 份草稿，读取 status／history。
- 桌面 1280×900 两栏、390×844 上下比较，新增说明可完整换行，路径不横溢，复选和禁用状态清晰，取消／确认保持可见；检查布局、换行、比较、操作区、错误与选择五类视觉反馈。warn/error=[]。截图已保存并逐个 view_image 检查：[桌面](evidence/workbench-2026-10-07/vcs-recreate-desktop.png)、[390 px](evidence/workbench-2026-10-07/vcs-recreate-narrow.png)。截图是隔离验收，并非共享新后端现场使用证明。

### 门禁与指纹

- 全量 Go test／vet、前端 npm run build、git diff --check 通过；3653 modules、JS 1357.34 kB／CSS 55.40 kB，现有 zod 注释、混合导入、chunk 大小警告保留。
- 源码 `sha256:aa300ca5c988291a3c9841da5c91b10a0392c127a304eec60f208edef89894c1`；后端 `sha256:1f820f59b96c0fd9e8cc2fbb122de05bdb131f1664da486080b3691c00597d71`；HEAD e683b07db64bce838964451e31f8267a0db4f3db。
- 实测服务仍仅 127.0.0.1:18872／5271，后端 PID 48244／前端 52484 未变；没有重启、迁移、重建共享目录，新共享后端现场验证待当轮明示。未提交／推送。
- 下一步：文档／整本任务书删除入口与安全文件清理，旧历史正文转换、模组依赖清单恢复、备份检索／重导入，再 M04；全目标仍 active。


## V01 实际删除与安全清理

### 本轮行为与边界

- 新增 DELETE 文档及指定 bookId 的整本任务书接口：正整数 If-Match 加最新物理 revisionId，成功 200 deletedId／exportPending；同 ID 历史重建回第 1 版也不能被旧弹窗删除。删除前完整最新／已应用快照备份，短 SQL 事务重查绑定与完整正文，删除级联修订、activity／outbox／audit 一起提交。备份失败拒绝删除，证据写入失败整批回滚。未保存修订不会自动变成 Git 历史；私有备份保留最新／应用两版，不冒充保存每条历史。
- VCS 改用 managed 同步：只清理当前包＋目录基线登记过且工作台已缺失的 content/<id>.json／quests/book.json。默认 SyncSnapshots 继续只写不删；未登记 content/foreign.json、包清单、用户 ignore 与其他目录保留。全批预检后、任何写入／删除之前备份待删精确字节，先记 deleting 意图、逐个移除，可恢复中断；不使用递归删除。
- 外部修改旧文件保留，status 返回 vcs_external_changes；预览 workspaceHash 空表示对象缺失，实际冲突弹窗显示“工作台内容已删除”／“确认删除文件”。explicit workspace 决策备份外部字节，原子批准，API 重建后的 status 完成清理；此类 external 导入暂不支持，可从提交历史恢复。单文件可恢复同步不等于整个文件批次原子事务，外部进程的最终检查竞争仍有边界。
- 自建／魔改列表共用“删除文档…”右键；任务书标题栏增加整本删除入口。新确认弹窗先读最新对象，明确范围、已应用影响与未保存编辑；忙时禁用重复提交／关闭，过期错误保留内容并禁用确认，可重新查看。成功以包作用域事件刷新内容列表、编辑区和项目摘要，请求有序号保护，避免旧读响应盖回新状态。保持纸色、紧凑布局与现有样式 token。
- 无 schema／migration 变动，无共享后端重启，无用户内容删除、Git 初始化／提交／checkout 操作。原进程仍 PID 48244／52484，仅监听 127.0.0.1:18872／5271，新后端未现场生效。V01 继续 partial；备份检索／重导入、依赖清单和旧历史转换待补，18 项仍 11 verified／6 partial／1 planned。

### 自动化证据

- service vcs_recreate_test 改为真实 DeleteContent／DeleteQuest→VCSStatus 两个 Git D→实际选文件提交删除→源历史重建，不再用 SQL 删除＋Git rm 模拟该主流程。保留未选暂存与 HEAD，第二项过期整批回滚、全对象 draft／原 ID／新 revisionId／active=null、API 重建后重新导出；旧的文档及任务书 revisionId 确认再删都拒绝。
- content_delete_test：过期、跨包、已应用＋最新草稿双快照、备份失败保留内容、outbox trigger 拒绝后的对象／audit 回滚、重复删除；外部 count=9 文件在 DB 删除后保护，预览缺失 workspace，显式批准删除后 New(db).VCSStatus 完成并保持 HEAD，外部原字节备份可读。
- blobstore snapshot_prune_test：默认不删、managed 仅登记内容文件、备份精确字节及幂等；外部旧文件变化阻止全批写／删除、空 workspace 见证批准；中断删除可继续／已恢复 DB 内容可重新导出；首次导出只写 pending 的所有权仍可批准，未知文件不接管；旧文件被替换成目录时拒绝清理，另一包清单写入也未发生。
- HTTP content_delete_test：缺失／0／非法 If-Match、缺 revisionId 为 400，过期 409，异源 DELETE 403，成功 200 与 zod 对齐，GET 文档及任务书变 404。vcs_restore_test 改走真实 API 删除且提交删除后再历史恢复，保留原脏文件拒绝语义。
- 全量门禁发现日志测试将记录时间断言写死为前一天。该可复现测试缺陷修为固定 slog.Record 时间，并校验 RFC3339Nano 与精确时间，轮转日期保持另一日，验证两时钟独立；生产日志行为未改。

### 浏览器证据

`http://127.0.0.1:5271/tests/object-panels.html`，实际 ContentPanel／QuestPanel／ContentDeleteDialog，全拦截 transport，不写共享后端。

- 文档右键确认前 GET 最新内容，DELETE 只携带该文档，If-Match="2"／fixture-content-latest。取消不 DELETE；过期 409 保留正文、可见 alert、重新查看和禁用确认，重读后恢复可确认。成功后弹窗关闭、列表归零并显示创建空态。
- 延迟 DELETE 时取消／确认均禁用，Escape 后仍可见且只提交一次；释放响应后正常关闭，重新 GET 内容列表，移除已删对象。任务书标题栏入口明确为“删除整本任务书”，请求含原 bookId、If-Match="1"／fixture-revision；成功后章节归零，创建任务书按钮可用、删除按钮禁用。
- 1280×900 及 390×844 截图保存并 view_image 检查；文字、长名称换行、操作区、错误与禁用反馈、边界尺寸五类检查通过。390 px dialog x=32.67／right=357.33、底部553.08，scrollWidth=clientWidth=325，没有横向溢出；warn/error=[]。实际 ModeEdit／ModeQuest／项目摘要的事件接线通过构建，隔离点击验证以 ContentPanel／QuestPanel 为准，不冒称完整工作台现场验证。
- [桌面截图](evidence/workbench-2026-10-07/content-delete-desktop.png)、[窄屏截图](evidence/workbench-2026-10-07/content-delete-narrow.png) 为隔离验收。

### 门禁、指纹与下一步

- 最终全量 go test ./... -count=1 全部通过（HTTP 25.673 s、service 60.520 s、store 6.311 s）；go vet ./... 通过。npm run build 通过，3655 modules、JS1363.45 kB／CSS55.83 kB；现有注释、混合导入和 chunk 大小警告保留。git diff --check 和状态 validate／render 随本次 checkpoint 核验。
- 源码 sha256:ec7451ec7c615c410e3105bb2f52d58eec7d14cc4d3cab6efd266042ca3cd93b；后端 sha256:24d7cc1d625e9a8d5875748a7715d9d9bcb0122ea09ec1da69e97e52137777cb；HEAD e683b07db64bce838964451e31f8267a0db4f3db。
- 下一步备份检索／重导入、依赖清单与旧历史安全转换，再 M04；全目标 active。共享新后端现场验证待当轮明示，未提交／推送。


## V01 备份检索与重导入

### 本轮行为与边界

- 从当前包已提交的 audit 记录列出备份，兼容旧删除／冲突／历史重建记录；同哈希不同操作／两侧分别呈现。新记录补名称；旧记录无名称以相对路径显示。按时间＋记录 ID 键集分页，搜索名称／路径包含，默认 30、最大 100。失败事务写出的孤立私有文件、旧清理备份未关联审计的不列出，不开放任意哈希或绝对路径读取。
- 预览当前草稿和所选最新／已应用正文，已删除内容提示原身份重建；不支持的旧格式保留可读原文与下载入口。原始下载校验包作用域记录、文件类型、32 MiB 大小及哈希一致性。预览共享既有完整快照校验，单文档支持 1 MiB、任务书 8 MiB；整体超过预览 8 MiB 返回可下载错误。
- 确认携带当前绑定、路径及完整导出字节见证，包含最新物理修订和 active 指针；确认前与 SQL 事务内重查。既有内容追加新 draft、保留 active，缺失内容检查占位后原 ID 重建、active=null。不要求 Git 初始化／已有提交，HEAD／暂存区不动；恢复前工作台字节备份，新草稿和源记录／先前备份证据原子提交。普通 status 后续导出，未预览的外部文件修改仍按冲突保护，不自动批准。
- 删除前除了 DB 最新／已应用快照，新实现还保存显式绑定路径的精确磁盘字节并在同一删除审计记录 external_backup，避免随后安全清理的旧文件无法检索。无显式绑定不额外读取目录；删除后外部再变化由冲突决策另行备份。快照仍不等于保存全部未提交历史修订。
- 实际 Git 面板新增“内容备份”，默认不选／禁止确认，搜索、分页、最新／应用切换、原文下载、两边比较、错误保留／重新预览、忙时重复／Escape 阻止、焦点保护和包作用域迟到响应防护。备份／Git 历史／冲突导入成功广播内容事件，列表及摘要刷新，干净编辑器重读，未保存编辑保留旧文字及修订并提示核对。
- 实际 ModeEdit 截图暴露代码高亮容器高度塌陷：code-shell 的 flex:1 处于非 flex 父容器，内部两绝对层没有内容高度。改为 height:100%，实际高亮与 textarea 高度 130.3125 px，中文与 JSON 正常可读。未改后端编辑保存规则；未保存旧修订后续保存仍会受冲突保护。
- 无 schema／migration、共享重启、用户 Git／内容写入、提交或推送。共享 PID 48244／52484 仍只监听 127.0.0.1:18872／5271；新后端未现场加载。18 行仍 11 verified／6 partial／1 planned，V01 partial，用户验收 pending。

### 自动化证据

- service vcs_backups_test：实际删除 headless 文档后按名称检索，最新／应用选择原文不同；只读预览 audit 不增长，跨包拒绝、原 ID 重建新物理修订／active=null、旧见证重复确认拒绝、恢复前备份可检索、再保存后过期拒绝；下载保持源最新／active 精确字节，损坏文件拒绝。
- 真实临时 Git 的外部冲突导入→工作台源备份恢复为新 draft，当前 applied／HEAD 保留，New(db) 重放已批准冲突并导出恢复内容；随后恢复前备份可检索。任务书实际删除后重建保留身份／节点、使用新修订；旧原文不支持自动恢复但可读及精确下载。
- store vcs_backup_test：61 操作 × 2 侧＝122 条，同毫秒、同哈希，13 条一页全部唯一可读；另一包同字节不串，回滚 backup_restore 记录不出现。
- HTTP vcs_backups_test：真实删除→列表→预览→精确原文下载→恢复 200；非法 limit／cursor 400，异源 POST 403，重复旧见证 409。旧 Git 恢复／删除／冲突测试继续通过。

### 实际浏览器证据

`http://127.0.0.1:5271/tests/object-panels.html`，实际 VcsPanel／VcsBackupDialog／ModeEdit，所有业务请求在页内拦截，不接触共享 DB。

- 默认无选择、恢复禁用；最新 count=1／应用 count=2 与当前 count=3 可见。应用选择 POST 精确 revision=applied＋当前见证；409 保留比较正文与错误，恢复再次禁用，重新预览可用。
- 加载更多追加旧清单且不重复；不支持文件展示原文及原因、恢复禁用，下载 href 对应该记录。中文名称搜索和 Enter 提交通过，搜索无匹配显示空态且不保留旧选择。未点击 native 下载链接（其不经过页内 fetch）；下载精确字节以 HTTP 测试为证。
- 已删除提示重建；延迟恢复时取消／确认／修订选择禁用，Escape 仍保留弹窗且只新增一次 POST；释放后关闭、显示新草稿成功、刷新 status。
- 1280×900 桌面与 390×844 保存截图并 view_image 检查：纸色紧凑布局、长名称换行、搜索／操作区、错误／禁用反馈、当前与备份窄屏改为上下排列，无横溢。390 px dialog x=24.667／right=365.333／bottom=652.302，scrollWidth=clientWidth=341。warn/error=[]。
- 实际 ModeEdit 输入未保存 count=777 后恢复，textarea 仍是原文字、r2 和未保存标识保留、提示核对；修复高度后截图显示语法高亮。无未保存编辑时恢复会 GET 新正文，显示 r3/count=1。ModeQuest 的未保存保护与摘要事件接线通过构建，本轮未冒称实际点击验证它们。
- [桌面](evidence/workbench-2026-10-07/vcs-backup-desktop.png)、[窄屏](evidence/workbench-2026-10-07/vcs-backup-narrow.png)、[未保存编辑保护及高亮](evidence/workbench-2026-10-07/vcs-backup-unsaved-editor.png)。

### 门禁与下一步

- 最终 go test ./... -count=1 通过：HTTP 30.700 s、service 63.791 s、store 7.042 s；go vet ./... 通过。最终前端 build（含高亮高度修复）通过，3656 modules、JS1370.82 kB／CSS56.37 kB；现有 zod 注释、混合导入、chunk 大小警告保留。git diff --check 通过。状态 validate／render 在本次 checkpoint 核验。
- 源码 sha256:4c77d76dd3c78a99440be0b921f80fe59279afdda05ed080ebae229b2447d5a8；后端 sha256:35fb2d49ad81eb4c222a34f3cb84e7eac7d7976566a6526a4ded7bf4f99c39d8；HEAD e683b07db64bce838964451e31f8267a0db4f3db。
- [接口契约](../api/vcs-backups.md)。下一步依赖清单恢复／旧历史转换，再 M04；全目标 active。

## 恢复推进与时间记录

记录时间：2026-10-07 22:45:47 +08:00。

- 当前 source：sha256:27213e7df3f76249903c1854af4320670728f0df78e399ee4d12f57d45b126d7；backend：sha256:9e631fe5036d1c6a2249acc3dcf024a509cf533de3123cee99287f96cb2298d9。
- 找回 `.tmp/vcs-manifest-targeted.log`：service 13.112 s、store 0.341 s、httpapi 4.455 s，各有 ok 输出。日志修改时间 22:03:25 只是文件时间；执行句柄已在重启后丢失，不将该时间视为测试结束时刻，也不将定向通过扩展为全量通过。
- 本轮清单恢复尚缺完整 go test/vet、前端构建与浏览器证据。之前备份阶段的全量通过绑定其原指纹，不覆盖当前变更。
- 用户明确授权原共享服务手工启动。启动前监听 18872/5271 的进程为 server 16448（22:08:04 创建）、Vite 20648（22:08:00 创建），对应 PID 文件的父进程 19620/20384；这不是本次手工启动证据。

## 共享服务与真实解析复验

记录时间：2026-10-08 01:03:27（本机时间）。

- 指定脚本手工停启原共享实例，18872／5271 健康与页面可用；实际 PID 26732／29288。2026-10-08 00:59:55 观察到开机时间仍为 2026-10-07 22:06:51，不能据此证明死机原因已解决。
- 真实包 `Project Kindling bak`，190 模组。AppleSkin 单模组任务 success、run succeeded、parsedCount=24；Ars Nouveau 的旧 archive fetch failed 记录保留，新的 UI 重新解析任务 success，页面自动显示配方 708、标签 215、资源 1214。持久 [接口证据](evidence/workbench-2026-10-08/real-parsing.json) 含任务、运行、内容样本和整包进度。
- 故障复现：AppleSkin 成功任务详情时间 `2026-10-08T00:31:52.452+08:00`；展开区仍显示“正在解析…”，错误 `Invalid ISO datetime` 两次。修复 taskSchema 的有效 offset 支持，共用列表／详情／控制适配器。没有将日期校验改为任意字符串。
- 回归：`node --test tests/task-contract.test.mjs` 修复前 2 fail，修复后 2 pass；真实响应及 UTC／正负偏移／null 接受，无时区／非法时分拒绝。`npm run build` 通过（既有 zod 注释、混合导入、大 chunk 警告）。此轮尚未重跑清单恢复代码的完整 Go test/vet。
- 本次明确手动刷新加载新校验，再操作 Ars 重新解析，确认状态自动消失、内容新增。整包增量任务 01:00:22 开始，最终计数及终态待下一条登记，M01-A 保持 partial。

## 真实整包解析、搜索与目录缺陷

记录时间：2026-10-08 01:50:00（本机时间）。

- [初次整包日志](evidence/workbench-2026-10-08/batch-task-events.ndjson)：01:00:22开始，Chipped后01:05:36出现recovered，最终165跳过/25失败。165成功解析可再利用，不把恢复后0新解析写成全部未解析。
- [失败文件定位](evidence/workbench-2026-10-08/failed-archives.json)：25个不同对象中23文件不存在，未找到.disabled替代；仅相似文件名用于诊断，不替换任何选择。Cobblemon 128748941字节，解析器上限100MiB；Kotlin 7279264字节/15项无Forge/NeoForge普通声明。本轮没有删除清单或安装替代模组。
- 真实Ars强制重解析任务t-1791393961158983000-57已succeeded；随后目录任务在新续租下明确失败于recipe_refs唯一约束，没有误报成功。[真实配方](evidence/workbench-2026-10-08/recipe-slot-collisions.json)使用∴/•，Go range字符串返回字节列导致槽位碰撞；改按字符列。实际目录最终验收仍待下面任务终态。
- 大目录源定义选择原实现每entry做联表和临时排序；SQLite已有idx_content_definitions_key_run，不是无索引全表扫描。批量读入匹配当前选择的run，沿用created_at降序/id降序，标签/图标复用结果；跨包、未选run、invalid、partial及同毫秒排序回归与原SQL一致。没有schema/migration变化。
- 新回归：任务静默超过租约仍成功及用户暂停保留；证据批次失败零泄漏且可重试；单/整包force不仅取字节也更新时间；Unicode真实9格；来源排序与原SQL一致。最终全量go test -p1 ./...全部通过（service43.118s/httpapi17.148s/store3.261s/task3.916s），[日志](evidence/workbench-2026-10-08/go-test-generation.txt)；vet通过，[日志](evidence/workbench-2026-10-08/go-vet-generation.txt)。前端2项契约回归及生产构建通过，[构建](evidence/workbench-2026-10-08/frontend-build.txt)。
- [中文API](evidence/workbench-2026-10-08/search-tongyong.json)、[完整拼音API](evidence/workbench-2026-10-08/search-pinyin-full.json)、[短拼音空结果](evidence/workbench-2026-10-08/search-pinyin.json)、[中文页面](evidence/workbench-2026-10-08/search-tongyong.png)、[首字母页面](evidence/workbench-2026-10-08/search-tyjx.png)：Mekanism首项、Bookshelf未命中；范围只覆盖人工核对的10个名称种子。
- 手工stop时明确显示“本地服务连接中断·重试连接”；重启后URL包/视图保留。开发Vite重启会重载，不能据此证明非预期刷新根因已解决。长写事务读超时会使连接提示失真，S01继续与M01核查。
- [当前源码内容指纹及内部任务快照](evidence/workbench-2026-10-08/current-validation.json)：backend sha256:027bfe4fae836da9499babea880ea161b819fbfff52d17844ee7c5d16136a445；frontend sha256:9099fdedc6252941427e6cfe35d4c7709d76702495375fbc3ac96d7922707a3b。最新目录t-1791394470484617100-1：当前记录running，最终现场证据尚待。

## 目录分批构建与阶段定位

记录时间：2026-10-08 09:20:08。

- 保持原18项，13verified/4partial/1planned，用户验收pending。已补分批构建/原子发布、一次读取输入、同名item/block标签诊断与证据标识、阶段进度与事务内语句重用；完整Go test/vet及web3构建通过。最新实际目录任务成功，无恢复重跑；兼容目录事务占连接、23绑定缺文件、Cobblemon大包及Kotlin库声明支持仍待处理，M01-A/S01保持partial。
- 旧任务t-1791394470484617100-1最终恢复预算耗尽；t-1791419714751852700-1最终为同名标签诊断唯一约束冲突，均已确认终态，不再当作仍在运行。
- 新任务t-1791421583085631200-1，状态success。实际输入快照约1.3秒、图标约9.6秒；之前兼容发布约26秒，不能把分批方案单测通过等同于整个工作台无阻塞。最新时长见[阶段日志](../tests/evidence/workbench-2026-10-08/catalog-final-stages.txt)。
- 固定服务18872/5271均回环；通过指定脚本停启，未清空数据、未迁移、未启动Minecraft或压力测试。系统死机原因仍未建立。
- 下一步：兼容目录发布对单连接的占用；解析缺文件/大包/库声明；S01/P01/V01/M04剩余验收。未提交或推送。

门禁：[Go全测](evidence/workbench-2026-10-08/go-test-catalog-prepared.txt)、[vet](evidence/workbench-2026-10-08/go-vet-catalog-prepared.txt)、[web3构建](evidence/workbench-2026-10-08/frontend-build-final.txt)。现场：[结果](evidence/workbench-2026-10-08/catalog-final-observation.json)、[阶段](evidence/workbench-2026-10-08/catalog-final-stages.txt)。

### 2026-10-08 09:21:08 · 完成现场结果与列表恢复补充

最新目录任务09:06:25开始、09:08:56成功，150.7秒、recover_count=0；发布32,502物品、25,215方块、5,503标签和33,787配方。阶段耗时输入1347ms、整理2749ms、图标10043ms、兼容发布26693ms、规范化分批发布109824ms。分批发布期间实际任务读取192ms；兼容发布期间3秒读取超时，因此兼容阶段仍待优化。事务内语句重用未显示兼容阶段的明显改善。

SourcesPanel补SERVICE_RECONNECTED重新读取及失败重试按钮；在HMR重新读取后真实模组列表恢复，旧HTTP500消失，包/物品表格/成功日志保留。此证据不代替下一轮断开重连全路径验证。最新web3构建通过，原有大包体提示保留。

现场截图：[恢复后工作台](evidence/workbench-2026-10-08/catalog-publish-success-final.png)。最终任务/当前ready generation及计数已存catalog-final-observation.json；保持13verified/4partial/1planned，尚未完成整个目标。

## 兼容目录分批准备的现场复验

记录时间：2026-10-08 09:43:47。

### 2026-10-08 09:43:47 · 兼容目录分批准备的现场复验

- 兼容目录13张投影分批准备并原子切换，650条及取消/来源变化/重复/缺引用/跨包/清理/外键回归通过；真实任务t-1791423127171093400-1成功且recover_count=0，数量保持32,502物品/33,787配方。70次读取中最终切换仍有2次5秒超时，未解决长写事务期间的可读性。完整Go test/vet及web3构建通过，S01/M01-A继续partial。
- TEMP表只在当前唯一数据库连接中分批准备；最终切换仍在事务中执行正式FK/UNIQUE/CHECK，没有schema迁移、放宽约束或修改用户内容。准备期间旧目录可读；失败/取消保留完整旧投影。
- 实际阶段compatibility_publish为29,973ms（包含准备与切换），总任务150.3秒；任务终态success，未恢复重跑。70次两秒间隔读取有2次5秒超时，80%阶段成功采样最大3491ms，90%阶段早期采样最大382ms。不能据此宣称页面全程无等待。
- 固定验证：[Go全测](evidence/workbench-2026-10-08/go-test-compatibility-stage.txt)、[vet](evidence/workbench-2026-10-08/go-vet-compatibility-stage.txt)、[web3构建](evidence/workbench-2026-10-08/frontend-build-compatibility-stage.txt)。现场：[任务与读取结果](evidence/workbench-2026-10-08/compatibility-stage-observation.json)、[阶段计时](evidence/workbench-2026-10-08/compatibility-stage-phases.txt)。
- 仍为13verified/4partial/1planned，用户验收pending；保留完整18项和先后顺序。未提交推送，标准服务运行。
- 下一步：先保持当前18872/5271服务与共享数据，确认无活动任务。检查SQLite WAL下读取与写入的连接安排：现有单连接使最终批量切换仍阻塞API读取，不以本轮任务成功结案；再继续M01-A的23缺文件、Cobblemon大包及Kotlin运行库声明，按原台账收口P01/V01/M04。

本轮页面证据：[目录成功与表格](evidence/workbench-2026-10-08/compatibility-stage-success.png)。剩余单连接阻塞必须继续验证，任务成功不代替全程交互验收。

## WAL读取隔离的现场复验

记录时间：2026-10-08 10:28:09。

### 2026-10-08 10:28:09 · WAL读取隔离的现场复验

- WAL只读连接与唯一写入连接分离；真实任务t-1791425043963701800-1成功，recover_count=0，总耗时140.1秒，目录数量保持32,502物品/25,215方块/5,503标签/33,787配方。68次任务读取全部成功、最大15ms，另42次就绪/目录状态/模组列表读取无超时。完整Go test/vet及web3构建通过；目录切换期间的读取阻塞分项已验证，S01自动刷新原因和M01-A剩余解析缺口仍未结案。
- 只读池最多2连接，mode=ro/query_only；写入仍只有1连接。事务内部保持同一连接以读到自己的修改；跨表目录读取使用一致快照。真实WAL与HTTP回归验证写事务未提交时能读完整旧数据，提交后读新数据，拒绝只读写入且不创建缺失数据库。
- compatibility_publish仍耗时23,000ms（含准备与切换），本轮没有用降低写入约束换取读取成功，也不宣称CPU/写盘已优化。任务续租与状态写入仍走写池，recover_count现场为0。
- 固定验证：[Go全测](evidence/workbench-2026-10-08/go-test-wal-readers.txt)、[vet](evidence/workbench-2026-10-08/go-vet-wal-readers.txt)、[web3构建](evidence/workbench-2026-10-08/frontend-build-wal-readers.txt)。现场：[任务和全部采样](evidence/workbench-2026-10-08/wal-readers-observation.json)、[阶段计时](evidence/workbench-2026-10-08/wal-readers-phases.txt)、[成功任务与物品表格](evidence/workbench-2026-10-08/wal-readers-success.png)。截图已检查，名称/ID/图标可见，成功任务100%。
- 原18项仍为13verified/4partial/1planned，用户验收pending；未提交、未推送、未重置数据。没有新死机证据，不能据此推断此前死机根因。
- 下一步：保持18872/5271标准服务与共享数据；无需重复目录重建。继续M01-A：检查Cobblemon大归档的有界读取支持、Kotlin运行库真实声明，以及23个缺失文件的精确缓存/来源；随后按原台账收口P01/V01/M04。

## 大包与库包解析现场复验

记录时间：2026-10-08 11:23:05。

### 2026-10-08 11:23:05 · 大包／库包解析与失败后的目录可用性

- Cobblemon大包与Kotlin库包已实际解析成功：10,666/2条、错误0；增量批次新解析2/跳过165/失败23。目录成功更新为33,241物品/25,706方块/5,784标签/34,647配方。页面任务终态更新来源与目录数据，补齐旧计数和误报空内容的关联缺陷。migration0033排除未曾成功的失败诊断失效；最新代码再次增量解析0/跳过167/失败23，目录版本不变、stale=false、HTTP200；相关任务recover_count=0。剩余22缺模组文件+1资源包误登记，M01-A仍partial。
- 实际整包批次：t-1791427419605215200-1；新代码Kotlin声明复验及恢复目录见[最终目录任务](evidence/workbench-2026-10-08/failed-run-final-catalog.json)，再次失败增量批次：t-1791429671686132200-22。[完整现场结果](evidence/workbench-2026-10-08/failed-run-final-observation.json)。
- 大包统一200 MiB，复用随机读取字节、单次分配本地读取；保留条目/单条/总量限制，合计超限明确失败不保存截断结果。声明型库包仅支持一层显式清单和唯一真实游戏声明；保留哈希/选中身份与完整证据路径，不猜文件名，拒绝歧义与需要独立来源的内嵌游戏内容。
- 前端原本只重载单模组本地跟踪的任务，整包或其他入口完成后仍显示旧来源计数和旧目录。现在消费共享任务轮询终态，包含部分失败、取消及两次轮询之间结束的任务；历史任务只作为基线，其他包与无关任务不触发刷新。5项回归通过；实际页面Cobblemon配方860、进度777、战利品482、结构48可见。[页面证据](evidence/workbench-2026-10-08/failed-run-final-page.png)。
- migration0033只修改目录失效触发条件，不改变数据/约束；未成功的失败与运行中诊断保持现有目录，成功证据变动/撤回/删除及真实内容行变化仍触发失效。真实失败批次曾使目录409，修复后同类批次保持版本与HTTP200，未以改版本号伪装一致。
- 23条剩余失败中，22条缺mods文件且没有平台身份/登记下载地址/本机已知同包文件；Better GUI哈希一致文件在resourcepacks，pack.mcmeta且无模组声明，属于误归类。[缺文件定位](evidence/workbench-2026-10-08/missing-archive-locations.json)、[资源包证据](evidence/workbench-2026-10-08/resourcepack-misclassification.json)。未复制到mods、删除成员或替换其他版本。
- 固定门禁：[Go全测](evidence/workbench-2026-10-08/go-test-failed-run-revision.txt)、[vet](evidence/workbench-2026-10-08/go-vet-failed-run-revision.txt)、[web3构建](evidence/workbench-2026-10-08/frontend-build-failed-run-revision.txt)，[任务刷新5项](evidence/workbench-2026-10-08/content-task-refresh-tests.txt)通过。现有构建体积提示保留。
- 目录切换读取隔离已现场验证（68+42采样无超时）；本轮补齐相关任务终态的数据刷新，当前页不导航，实际Cobblemon内容分类与新目录计数可见。排除失败诊断导致目录过期的关联缺陷并复验HTTP200。原反复整页刷新的原因及长时间交互仍待确认，S01保持partial。
- 原18项保持13verified/4partial/1planned，验收pending；标准服务运行，schema33；未清空、提交或推送。下一步：保持标准18872/5271服务及共享数据；不要重复重建已验证目录。优先实现按实测SHA-1反查精确来源/校验恢复22缺文件，核查资源包误登记的导入与现有成员修正入口；然后按原报告收口P01原生动作、V01真实Git工作流和M04简介。自动整页刷新原因继续保留。

## 缺失模组精确恢复现场验证

记录时间：2026-10-08 13:42:49。

### 2026-10-08 13:42:49 · 缺失模组精确恢复

- 22个缺失JAR已按原SHA-1恢复并实际解析成功，原167项成功结果跳过；逐个实测哈希与原记录一致，精确平台项目/版本钉选和地址已保存。批次新解析22/跳过167/失败1，唯一失败是资源包误登记，未写入mods。新目录38,235物品/29,613方块/6,823标签/43,216配方，source=built=341706、stale=false；实际任务recover_count=0。M01-A保持partial，下一步修复资源包导入分类及现有误登记。
- 读取顺序补齐SHA-1精确反查，不凭名称、primary文件或新版替代；下载后校验实测哈希、平台哈希与大小，解析确认归档声明。只填没有平台身份的local成员；已有钉版保留，下载期间选择改变拒绝，分类和描述保留。
- 文件由blobstore打开目录句柄、同步临时文件并原子创建缺失目标，不覆盖已有文件；读取/Git预览仍只读。针对性测试覆盖竞争、不覆盖、取消、坏哈希、错误声明、版本冲突和恢复后离线重读；全量[Go测试](evidence/workbench-2026-10-08/go-test-archive-recovery.txt)、[vet](evidence/workbench-2026-10-08/go-vet-archive-recovery.txt)、[前端构建](evidence/workbench-2026-10-08/frontend-build-archive-recovery.txt)通过。现有前端体积提示保留。
- 实际增量任务`t-1791431619742317500-1`，11:53:41至11:55:12；目录任务`t-1791431712396797800-29`于11:58:08成功。原始API时间保留偏移。[现场结果](evidence/workbench-2026-10-08/archive-recovery-observation.json)、[22文件/精确钉版实证](evidence/workbench-2026-10-08/archive-recovery-file-proof.json)、[任务日志](evidence/workbench-2026-10-08/archive-recovery-task-log.json)、[页面](evidence/workbench-2026-10-08/archive-recovery-page.png)。服务按标准脚本串行检查后启动，当前运行；schema33，无清空、提交或推送。
- 资源包失败码为mod_identity_mismatch；验证未把资源包恢复成模组。已定位导入流程把mft.Files全部登记为pack_mods，尚未修改该导入/构建链路或现有成员，不能靠删除文件或忽略失败宣称完成。
- 原18项仍13verified/4partial/1planned，用户验收pending；原自动整页刷新原因及死机根因仍未确认。下一步：保持18872/5271标准服务与共享数据；22缺文件已恢复验证，不重复强制整包解析。优先修复资源包误登记：按清单路径区分文件，保留资源包来源/本机文件并覆盖构建，再通过受验证的业务入口修正现有成员；之后收口P01原生动作、V01实际Git工作流、M04简介与S01长期交互/原刷新原因。

## 资源文件分类与Windows启动锁现场验收

记录时间：2026-10-08 14:36:23。

### 2026-10-08 14:36:23 · 资源文件分类闭环与Windows启动锁修复

- 状态：M01-A已验证；原18项14verified/3partial/1planned，用户验收pending，源码仍working_tree。
- 进展：资源包误登记已修正：原文件留在resourcepacks、实测SHA-1与原记录一致、旧成员软移除并保留来源历史。导入按完整路径区分模组/资源包/数据包/项目文件；构建保留原路径，缺失或改动文件明确失败。最终真实增量批次新解析0/跳过189/失败0，目录38,235物品/29,613方块/6,823标签/43,216配方，source=built=341707、stale=false，两任务recover_count=0；M01-A转verified。
- 资源文件独立分组“资源包与项目文件”可见，右键名称和相对路径复制已现场执行。重归类操作只接本包、本地且无模组身份的原SHA-1文件，拒绝模组声明、篡改、越界和跨包；事务保留历史并登记资源来源。资源转类后的目录更新入队失败明确反馈已保存，前端仍刷新；最终现场接口地址遗漏已修正，精确API地址回归通过。
- 验证：完整Go test/vet通过；最终前端构建及4项接口适配测试通过。实际ImportService队列夹具包含1模组、资源包、配置和空文件，验证实例绑定/元数据分类；真实BuildPack夹具ZIP逐字节核对资源包位于原overrides路径，远程清单和修改文件拒绝亦有测试。当前190成员含Minecraft原版，最终189个有效模组增量跳过、失败0。未执行当前整个大包构建，构建证据是实际业务夹具，不能当成现场整包产物。
- 现场：目录任务`t-1791441029018923600-1`成功，增量任务`t-1791441213770290500-13`成功；[原始任务日志](evidence/workbench-2026-10-08/resourcepack-final-task-log.ndjson)、[结果](evidence/workbench-2026-10-08/resourcepack-final-observation.json)、[文件/来源/任务实证](evidence/workbench-2026-10-08/resourcepack-final-proof.json)、[页面](evidence/workbench-2026-10-08/resourcepack-final-page.png)。关联`task-5a88dd7f`。
- 启动：已修复Windows单实例锁把退出进程误判为存活的启动故障：保留句柄回归与完整门禁通过，标准启动实际接管锁并就绪。目录读取隔离、任务终态局部刷新已有实证；原反复整页刷新原因及长期交互仍待确认，S01保持partial，不归因于死机。 回归保持一个退出子进程的句柄，证实OpenProcess成功不等于存活，使用零等待判断退出；运行进程仍阻止重复实例。[现场证据](evidence/workbench-2026-10-08/windows-lock-false-alive.json)。标准脚本90秒观察超时后同一进程30196于14:21:10健康ready，不重复实例；前端5271可用。关联`task-5c103e41`。
- 边界：schema33，无迁移、重置、提交或推送。只接入显式导入清单文件，未扩展任意overrides目录扫描；既有metadata.json历史不改写，新资源文件的完整Git跟踪仍由V01处理。死机根因未定，本轮未观察到新的故障，非持续监控结论。下一步：保持18872/5271标准服务与共享数据；M01-A现场解析已零失败，不重复强制整包解析。继续S01原自动刷新与长期交互确认，按原顺序收口P01完整对象菜单/原生动作、V01真实Git工作流和M04本地归档简介。

门禁：[Go测试](evidence/workbench-2026-10-08/go-test-pack-assets.txt)、[vet](evidence/workbench-2026-10-08/go-vet-pack-assets.txt)、[前端构建](evidence/workbench-2026-10-08/frontend-build-pack-assets.txt)、[4项前端接口适配](evidence/workbench-2026-10-08/pack-assets-contract-tests.txt)。

## 刷新来源记录与项目根菜单现场验收

记录时间：2026-10-08 14:58:19。

### 2026-10-08 14:58:19 · 刷新来源记录与项目根菜单

- 状态：原18项14verified/3partial/1planned，用户验收pending，源码working_tree；S01/P01/V01保留partial。
- S01：开发期已加入有限刷新来源记录（40项/32Ki字符），区分Vite重载、模块更新、连接变化与实际新文档；生产构建不含该代码。现场捕获本轮源码更新的请求与新文档，到14:55:29未新增启动；原用户刷新原因仍未确认。单实例锁、读取隔离及恢复局部刷新已有证据，S01保持partial。 开发期记录只存来源/导航信息，无定时器、网络或用户正文；容量/坏数据/禁用存储/监听释放回归通过。[机制](../issues/workbench-refresh-diagnostics.md)、[实际记录](evidence/workbench-2026-10-08/refresh-context-observation.json)。该观察约8分钟，不替代原故障归因或长期验收。
- P01：原对象菜单范围保持；包根新增整树分组展开/收起，实际七组状态及标题按钮常驻均已核对；包名和资源文件名称/路径实际复制正确。已通过根菜单请求打开真实目录，无界面错误，但原生窗口仍待用户观察。其余分类、任务、文档等写动作验收及原生覆盖保留，P01保持partial。 [七组状态/实际复制](evidence/workbench-2026-10-08/context-root-toggle-proof.json)、[菜单](evidence/workbench-2026-10-08/context-root-menu.png)、[标题常驻](evidence/workbench-2026-10-08/context-root-collapsed.png)。目录请求无UI错误不等于已看到正确系统窗口；已向用户请求观察，未用模拟成功代替。
- V01代码核查：原Git选择提交、内容快照及恢复实现保持，完整后端门禁已有证据；当前collectVCSFiles仅导出模组清单、魔改和任务书，尚未纳入新资源文件。旧历史安全转换、真实清单恢复面板及资源文件跟踪/恢复仍待完成，V01保持partial。 此轮仅确认缺口，未初始化或提交真实实例Git。
- 验证：最终[7项前端适配/刷新回归](evidence/workbench-2026-10-08/refresh-context-adapter-tests.txt)通过；[生产构建](evidence/workbench-2026-10-08/frontend-build-refresh-context.txt)通过，构建JS不含refreshTrace标记；既有体积和动态导入提示保留。后端源码指纹与上一轮一致，沿用上一轮Go test/vet，不重复运行。标准18872/5271服务保持ready，schema33，无重启/迁移/重置/提交/推送。
- 下一步：S01记录已启用，原刷新原因待新的实际证据；保持当前服务，不重复大解析。继续P01对象写动作与原生窗口验收，同时推进V01旧历史转换、实际清单恢复和资源文件Git跟踪，随后M04本地归档简介。

## 资源引用历史恢复与简介原因确认

记录时间：2026-10-08 15:52:24。

### 2026-10-08 15:52:24 · 资源引用历史恢复与简介原因确认

- 状态：原18项14verified/3partial/1planned，用户验收pending，源码working_tree。V01保留partial，M04原因确认、修复待处理。
- V01：新清单format3已纳入资源文件的精确引用；历史预览、完整旧清单转换、原子恢复、离线原版本缓存与构建均已实现。完整Go test/vet、前端构建和20项回归通过；实际组件夹具确认勾选清单恢复、资源面板刷新及失败保留选择。真实项目旧format1清单仍有190个模组，工作台现为189模组加1资源包，外部修改保护返回409；已保存对比，等待用户选择备份旧文件后同步或继续保留。未初始化/提交真实项目Git，V01保持partial。 依赖二进制不放进Git，清单记录身份和哈希；恢复只改变工作台选择，实例原文件不覆盖。被明确恢复的引用才可使用旧版本缓存；普通外部修改、缺失或错误输入明确失败。旧format1/2仅转换身份完整且可验证的记录，未记资源的旧历史保留当前资源；不保证身份不完整的旧清单可恢复。
- 验证：[完整Go测试](evidence/workbench-2026-10-08/go-test-vcs-assets.txt)、[Go vet](evidence/workbench-2026-10-08/go-vet-vcs-assets.txt)、[前端构建](evidence/workbench-2026-10-08/frontend-build-vcs-assets.txt)、[20项回归](evidence/workbench-2026-10-08/frontend-contracts-vcs-assets.txt)通过；精确原版本构建、缺失/污染缓存、错误下载、路径越界/身份跨包、过期预览与事务失败回滚均有覆盖。构建保留既有体积/导入提示。
- 浏览器：[实际组件夹具](evidence/workbench-2026-10-08/vcs-assets-ui-proof.json)验证只选清单恢复、资源引用刷新、旧历史转换说明；[失败界面](evidence/workbench-2026-10-08/vcs-assets-failure.png)保留勾选并禁用旧预览重试。[真实冲突对比](evidence/workbench-2026-10-08/vcs-assets-live-conflicts.json)与[真实界面](evidence/workbench-2026-10-08/vcs-assets-live-conflict.png)已保存，未选择覆盖。
- M04：原因已确认、修复待处理：真实本地Mekanism归档含description，但解析元数据仅保留loader/modid/version；列表简介仅使用自定义或平台描述，本地来源未走回退。当前解析已零失败仍可缺简介，不能单独归因于M01。后续补缓存式本地元数据读取，保留用户自定义优先级，避免每次轮询重读全部JAR。 [真实归档与来源观察](evidence/workbench-2026-10-08/mod-description-observation.json)。未实施修复，不以定位结果计完成。
- 运行环境：标准脚本重启后的后端PID20612，15:26:19已返回ready与同一共享数据目录；schema33。启动检查器90秒超时后继续等待原进程，未重复启动。未做迁移、重置、大批解析、Minecraft启动、Git提交或推送。此前目录与解析计数为14:36:23证据，此轮未重跑。
- 下一步：真实Git清单外部修改选择仍待用户回复，未获选择不覆盖；可独立推进M04本地模组简介。S01原自动刷新与P01原生窗口及其余菜单动作继续验收。保持标准共享服务，禁止重置/重复大解析。

## 模组简介读取与真实页面验收

记录时间：2026-10-08 18:46:04。

### 2026-10-08 18:46:04 · 模组简介读取与真实页面验收

- 状态：原18项15verified/3partial/0planned，用户验收pending，源码working_tree。M04转verified；S01/P01/V01继续。另新增用户要求的新包导入回归任务，尚未完成。
- M04：简介链路已修复并验证：仅展开缺简介的成员时读取精确所选本地归档，用户自定义/本体/平台摘要优先；SHA-1校验、256条文字缓存、64KiB流式读取、元数据256KiB上限，无整包重解析或数据库写入。Fabric/Quilt/Forge/NeoForge描述已保留到新解析metadata。真实Mekanism API与页面正常显示，长文在293px侧栏完整换行无横向溢出；夹具覆盖失败重试、无声明、切换丢弃旧响应。Go test/vet、前端构建与22项回归通过，M04转verified；用户验收仍pending。 未猜测或翻译缺失简介；包装库无顶层声明可为空，不递归读取任意内嵌JAR。普通文件改动/错误版本明确失败，读取不覆盖用户描述。
- 验证：[完整Go测试](evidence/workbench-2026-10-08/go-test-mod-description.txt)、[Go vet](evidence/workbench-2026-10-08/go-vet-mod-description.txt)、[前端构建](evidence/workbench-2026-10-08/frontend-build-mod-description.txt)、[22项回归](evidence/workbench-2026-10-08/frontend-contracts-mod-description.txt)通过；构建既有体积/导入提示保留。缓存使用共享指针，事务API副本不复制锁。
- 现场：[API](evidence/workbench-2026-10-08/mod-description-live-proof.json)于18:41:44返回精确SHA-1和archive简介；[布局](evidence/workbench-2026-10-08/mod-description-live-layout.json)宽293px、scrollWidth293、whiteSpace=normal；[截图](evidence/workbench-2026-10-08/mod-description-live.png)。[夹具](evidence/workbench-2026-10-08/mod-description-ui-proof.json)覆盖自定义优先、失败重试、缺失声明与旧响应隔离。
- 运行环境：标准脚本启动后端实际PID11156，18872/5271仅回环、同一共享mpack-data，schema33；当前ready已观察。未迁移/重置/整包重解析/启动Minecraft/提交或推送Git。启动检查器90秒不足，不把该超时当进程退出；未重复启动。
- 新增验收要求：此前回归使用现有bak与独立夹具，未从原始包重新导入。用户要求导入新包做回归和新功能验证，全部通过后bak可清理；已记录独立验收任务，不把现有证据当成重导成功。原bak继续保留。
- 下一步：按用户新增验收要求找到原始整合包，在同一标准共享服务中导入新项目，完成导入回归及本批新功能验证；bak在新项目全部通过前保留。V01真实旧清单选择待用户回复，S01原刷新和P01完整菜单继续验收。

## 新包真实导入与回归推进


### 2026-10-08 19:09:06 · 新包真实导入与回归推进

- 原18项状态仍为15verified/3partial/0planned；新增新包回归in_progress，不能宣称全量验收通过。
- 已从原始all-links.mrpack经实际界面导入新项目pack-c29379abbc4a7914c61475ba；195文件逐一哈希/大小一致，194模组与1资源包分类正确，首次解析194新解析/0跳过/0失败。导入18:51:32、解析19:02:25成功且recover_count=0。物品目录发布仍在途：Git回归安排的临时改名触发目录过期，任务正在重试。项目列表跨盘定位及导入后不刷新已修复；实际界面与失败恢复夹具、构建及22项回归通过。Git新项目初始化和仅勾选清单提交通过；历史恢复未执行。纯改名意外触发目录作废已定位并修复store更新逻辑，针对回归通过，完整后端门禁和运行服务更新待目录终态后执行。
- 原始输入：[源文件与哈希](evidence/workbench-2026-10-08/fresh-import-source.json)。新实例位于Documents/mPackStation Projects/Project Kindling NeoForge All Candidates Test-c61475ba；原bak与__a3probe未改动。使用原有18872/5271共享服务，无额外实例/重置/迁移/游戏启动。
- [文件与分类](evidence/workbench-2026-10-08/fresh-import-files-proof.json)、[解析及目录任务快照](evidence/workbench-2026-10-08/fresh-import-regression-proof.json)、[项目列表现场](evidence/workbench-2026-10-08/fresh-import-menu.png)、[列表失败恢复回归](evidence/workbench-2026-10-08/fresh-import-menu-regression.json)、[前端构建](evidence/workbench-2026-10-08/frontend-build-import-navigation.txt)、[22项回归](evidence/workbench-2026-10-08/frontend-contracts-fresh-import.txt)。新store修复尚未进入运行服务，旧完整Go证据不能冒充当前后端门禁。
- [bak只读审计](evidence/workbench-2026-10-08/fresh-import-bak-audit.json)：新包多7模组，bak独有Bookshelf/Sky Aesthetics；bak还包含441个存档文件约132MB、截图、备份及1364个不同或独有配置/自定义资源文件。数据库自建文档0、尚无任务书，但磁盘内容不能丢弃。新包成功不等于旧数据可删除；未删除、归档或迁移任何bak数据。
- 新测试项目Git已自动初始提交eaeaba328352e115e2ac08708fd547e8848d8c7f，仅含清单与.gitignore；GUI随后仅选择pack-log.json提交临时名称变化，其他配置仍未跟踪。项目代码仓库未提交/推送。
- 下一步：等待新项目目录任务终态；串行完成纯展示更新修复的Go test/vet，再用标准脚本更新现有服务；验证改名不再作废目录、Git历史恢复、原版名字/ID/图标和资源构建。bak保留，旧清单覆盖问题暂不需要用户回答。

## 新包回归结果


### 2026-10-08 19:30:15 · 新包回归结果：导入通过，完整验收未通过

- 原18项仍为15verified/3partial/0planned，用户验收pending；新增重导任务verification_failed，不写成全部通过。
- 真实新包导入与首次解析通过：195个下载文件、377个随包文件均与原始输入逐字节/哈希一致；194新解析/0跳过/0失败，目录38235物品/29621方块/6812标签/43216配方、source=built333849且stale=false，3任务recover_count均0。原版铁锭中文名/ID/32px图标、Mekanism简介与资源分类现场通过。完整新功能验收未通过：真实初始Git清单因origin=import被拒绝；构建产物保留195输入但遗漏全部377配置/项目文件。列表跨盘定位/导入后刷新和纯改名作废目录已修复并现场验证；import来源恢复已修复且完整Go门禁通过，运行服务尚未加载这一处修复。bak含独有数据继续保留。
- 任务时间：导入2026-10-08 18:51:32；解析2026-10-08 19:02:25；目录2026-10-08 19:08:05。[终态及目录证据](evidence/workbench-2026-10-08/fresh-import-regression-proof.json)、[195文件](evidence/workbench-2026-10-08/fresh-import-files-proof.json)、[377随包文件](evidence/workbench-2026-10-08/fresh-import-overrides-proof.json)。新项目名称已普通保存还原为原始名称，目录未失效；这不是一次成功的Git历史恢复。
- 新功能现场：[铁锭名称/ID/加载32px图标](evidence/workbench-2026-10-08/fresh-import-item-table.json)、[简介及标题按钮](evidence/workbench-2026-10-08/fresh-import-panels.json)、[最终工作台](evidence/workbench-2026-10-08/fresh-import-workbench-final.png)、[纯展示保存](evidence/workbench-2026-10-08/fresh-import-display-save.json)。实际新项目Git初始提交与仅选pack-log.json的一文件提交通过；其它配置仍未跟踪，项目代码仓库未提交或推送。
- 阻断A（V01）：[初始历史清单预览](evidence/workbench-2026-10-08/fresh-import-vcs-origin-proof.json)拒绝194个合法import来源成员，旧bak/手工添加夹具未覆盖。源码已允许该精确来源，成员恢复/事务回滚回归加入真实导入来源断言。运行PID30740仅包含纯展示更新修复，import来源修复尚未加载，现场恢复未执行。
- 阻断B（构建/项目文件）：[真实往返比对](evidence/workbench-2026-10-08/fresh-import-build-roundtrip.json)生成90817636字节、18 ZIP条目的产物0.1.0-fa8b71b5492c67b9.mrpack，195个下载或嵌入输入哈希正确，但377个配置/项目文件全缺失。原因：extractOverrides只复制到实例，未纳入权威装配登记，而构建只装配已登记来源；不能把返回201当成功。该产物仅作失败证据，不应交付或当作完整新包使用。
- 当前源码门禁：[完整Go test](evidence/workbench-2026-10-08/go-test-fresh-import.txt)、[Go vet](evidence/workbench-2026-10-08/go-vet-fresh-import.txt)、[前端构建](evidence/workbench-2026-10-08/frontend-build-import-navigation.txt)、[22项回归](evidence/workbench-2026-10-08/frontend-contracts-fresh-import.txt)通过，绑定当前源码指纹；不抵消上面两项现场失败。
- 启动等待：标准脚本19:12:30创建实际后端PID30740，19:18:05仍不可访问，19:18:45首次观察ready；9GB库启动前完整性检查超过脚本90秒。仅一次标准停止/启动，无重置、迁移、新端口或游戏运行。前端恢复连接后重新读到目录。仍不能把该现象当成此前整页刷新/电脑死机的根因。
- bak只读审计有独有Bookshelf/Sky Aesthetics、存档/截图/备份/配置；未覆盖旧pack-log、迁移或删除bak。旧清单覆盖问题暂不需要用户答复。
- 下一步：先补齐导入→登记→构建的377个配置/项目文件保留链路（不能扫描并打包整个实例）；完善有界、路径安全、精确输入与当前编辑语义，并补导入/导出往返回归。再串行加载Git导入来源修复、验证真实历史恢复；全部新包验收通过后安全保存bak独有存档/资源再处理清理。
