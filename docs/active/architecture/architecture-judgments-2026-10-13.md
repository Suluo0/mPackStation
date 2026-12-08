> 当前范围（2026-10-13）：主Agent审查已交付，以[最终审查](architecture-root-audit-2026-10-13.md)及当前台账为准。后续修复暂不进行；下方实施授权/下一批安排及旧现状是历史或候选设计，不构成继续修复授权。

# 五组架构判定：数据权威、发布、文件、启动器、后端边界

日期：2026-10-13（Asia/Hong_Kong）。状态：架构行为契约第一版；已据此启动GPT-6 Luna分模块实施，40项缺陷整体尚未验收。技术格式/数值参数按真实证据落实，不视为已达性能目标。

依据：[缺陷台账](../issues/architecture-defects-2026-10-13.md)、[第一轮审查](architecture-review-2026-10-13.md)、AGENTS及现有用户业务要求。当前单机/回环/无写令牌及不做本地账号/tenant的边界优先于旧规范。Minecraft登录账号和本地工作台权限账号是两种不同职责，前者已有启动器设计，不能借此引入后者。

## D1：包资源权威

### 判断

当前实现把四件事混在“最近的定义”中：文件存在、解析成功、来源在游戏里生效、同名资源的覆盖/合并。这是最先要处理的根问题。解析时间只是执行证据，不能决定游戏内容；未启用来源和旧parser结果即使解析成功，也没有资格进入当前可读视图。

唯一允许成为当前目录权威的是**一次确定输入集合下，经过来源适配与领域合成的已发布包视图**。mod_content、parse_runs、项目文件登记、兼容pack_catalog表各自只证明一部分事实。

### 必须统一的身份

| 对象 | 身份/版本 | 谁负责 |
|---|---|---|
| 项目文件条目 | 包/根/稳定entryId；路径可移动 | projectfiles领域与Journal |
| 实际字节 | 内容摘要、尺寸、受控位置；文件名不是内容身份 | 文件/对象适配器 |
| 来源选择 | 包的精确selection、输入集合、启用状态、可证实顺序与环境 | 包/来源适配器 |
| 来源解析结果 | 内容摘要+所需parser版本+影响解析的环境；不可变贡献 | parser与解析结果存储 |
| 资源键 | kind/registry/resource ID/qualifier，跨文件与版本稳定 | catalog领域 |
| 生效资源视图 | 来源/条件/合并结果及完整性，绑定generation | catalog resolver/projector |
| 文件/游戏任务执行权 | task/owner/epoch/expiry，和上述内容身份分开 | task与提交边界 |

源码现状：`catalogGenerationInputs`核对输入但未筛预期parser/environment；`catalogDefinitionWinners`按时间选定义；只有projectRecipeProjection从获选项目正文重新产生派生结果。project候选resource_enabled的读取存在，生产来源适配尚未写入该字段，不能把文件登记默认为游戏启用。

### 冻结的行为契约

1. 来源适配器提供可追溯的启用/顺序/环境事实；未知不假定为true。不得用UUID排序、解析完成先后或某个文件恰好出现代替实际来源优先级。
2. “选出一个winner”不是所有资源的统一算法。普通覆盖资源选择生效定义；标签按来源贡献合成，支持replace/remove、required、嵌套与循环；名称按语言键合成并保留来源；模型/纹理按资源包来源组织依赖。NeoForge 1.21.1明确说明标签通常合并而其他文件通常替换。[标签规则](https://docs.neoforged.net/docs/1.21.1/resources/server/tags/)
3. 条件评价与来源启用分开。NeoForge数据加载条件在加载前评价，无法证明的条件保持未知，不生成确定有效的关系；不同资源类型还可能有不同结果，不能一概“条件false就删文件”。[条件规则](https://docs.neoforged.net/docs/1.21.1/resources/server/conditions/)
4. 同一视图的摘要、名称、拼音、R/U、标签成员、图标引用和正文定位来自同一确定输入集合。允许原始定义详情展示单个来源，但不得把它说成全部贡献合成后的结果。
5. runtime快照是带包输入指纹和环境的独立来源。静态推断不能将模型资产等同实际注册物品，也不能执行任意模组Java代码来维持“无需启动游戏”。
6. 改parser、环境或来源顺序即使字节不变也改变所需视图；允许保留旧版本供明确的历史读取，不能标为最新。

不在此判定中臆造所有loader相同的加载顺序。各适配器需要版本化的规则和证据；无法解析的来源必须显式保留诊断。

### 来源适配与资源身份的补充判定

第二批真实函数fixture确认，项目解析器和模组解析器对worldgen使用不同registry口径：同一`data/demo/worldgen/biome/a.json`的kind和ID均为`worldgen`/`demo:a`，项目registry为`worldgen/biome`，模组registry为`worldgen`。证据见[原始输出](../tests/evidence/architecture-review-2026-10-13/resource-second-batch/resource-focused-go-test.log)。此问题归入F-11，不能只在publisher补一个字符串转换，也不能以未经验证的同key碰撞为理由改全部身份。

- 完整磁盘路径、归档路径、source/run ID是来源定位和执行证据，不直接决定游戏中的覆盖身份。来源adapter先将其映射到受版本规则约束的逻辑资源位置。
- 原始组件身份包含namespace、资源类别/子类型、类别内路径和qualifier。只有同一组件的贡献才进行覆盖比较；同一个展示物品涉及的模型、blockstate、纹理等组件分别解析，再由projector显式组合。
- 投影视图身份使用kind/registry/resource ID/qualifier。多个组件可以共同支持一个视图，但必须保留全部必要依赖和各自的选择/完整性；publisher不能按折叠后的视图键再选择一次赢家。
- 同一逻辑资源通过模组、资源包或项目文件进入时，adapter必须给出一致组件身份；不同worldgen子类型或registry不能仅因basename相同而合并。无法解释的类别保留unknown/unsupported诊断。
- 身份解释变更提升parser/adapter或extractor版本，并进入InputSet/cache身份；不得改写旧不可变parse run。旧generation按原投影读取，新解析通过新版本产生新视图。
- 验收使用真实adapter函数和来源fixture：相同组件跨来源相等、不同组件不混同、项目覆盖与模组覆盖一致、qualified资源不别名到默认资源、旧代仍可读。不能用重复实现一遍字符串规则的测试自证。

## D2：发布、持有与回收

### 判断

现有两次发布和多种“当前”状态破坏了一次一致性提交的边界。任务表有fencing不代表业务发布已fenced，ctx取消也不是事务内执行权检查。generation不可见时可以失败，但不能已经改旧表/状态后再期待第二次发布修补一致性。

### 冻结的行为契约

```text
确定输入/执行身份
 → 复用或准备来源贡献
 → 合成一个不可见视图
 → 检查视图完整性和预算
 → 同一短事务核对执行权、配置、输入、所需parser/environment和来源选择
 → 原子提交一个当前指针及可用状态
 → 读者绑定版本；回收只处理无引用且到期的数据
```

- 已解析、已合成、已发布、已完成任务是不同状态。任务失败/取消后的诊断只能改变该execution拥有的构建记录，不用Background随意覆盖包的更新构建状态。
- final transaction核对owner/epoch/expiry；直接同步重建需要自己的明确调用能力，不能只解析requestID字符串假充lease身份。
- 所有旧API最终读取同一generation；不能继续以“当前generation存在”校验后从另一套pack_catalog表取当下字节。迁移期间的对照结果必须注明版本，不成为永久双权威。
- 固定版本的summary/关系/正文/图标/游标共同持有可读引用；缓存和构建也属于读者。新请求读取latest时若新输入尚未发布，返回可理解的准备/过期状态，不能拼旧新数据。
- 版本保留有明确期限和过期错误。回收先释放版本/来源/正文/图标引用，再经宽限移除对象；不得只按创建时间删除正在读取的文件。
- 来源贡献支持共享和增量替换；不变输入不重新渲染或重写全文词项。增量影响覆盖标签/名称/模型/来源条件，无法证明局部正确时扩大重算范围并留下原因。
- 普通启动、迁移校验、损坏恢复区分开。权威库的强制完整性检查当前不能直接跳过；再生成数据的布局/恢复边界改造必须有规范/迁移/恢复证据。

### 兼容消费者核对

| 当前入口 | 当前读法 | 架构处理要求 |
|---|---|---|
| GET catalog及workbench/workbench-compact | service.GetItemCatalog/GetWorkbenchCatalog/GetCompactWorkbenchCatalog → pack_catalog集合 | 明确弃用/迁移消费者；旧响应adapter从同一版本转换，不能重建第二套权威 |
| GET catalog/items/{id} | GetCatalogItem → ReadCatalogItem | 精确资源身份/版本定位，不读全目录 |
| GET catalog/tags/{id} | GetCatalogTag先GetItemCatalog再找单标签 | 单标签摘要/贡献与成员分页；不因adapter而恢复全量集合 |
| GET catalog/icon?itemId | ReadCatalogIcon先校验当前generation，随后读取pack_catalog_item_icons | 当前RecipeCard、ItemIcon、ModeQuest仍有此URL；必须迁到版本图标引用 |
| 新resources/详情/关系/图标字节 | 已绑定generation的resourcefs View/SQL reader | 保留已有版本语义，后端换索引不能缩水 |

旧ItemGrid整体主要被测试使用，主索引页使用PagedItemList；不能依据旧文件存在断言主页面全量下载。RecipeCard等生产消费者的旧图标入口则有实际调用。

## D3：文件、副作用和预算

### 判断

受控Root和Journal底座合理，宿主未形成统一的对象访问、目录操作、构建与Git输入协议。单对象大小、响应页数、单图标缓存只限制局部，无法约束整任务或整个进程。

### 冻结的行为契约

- 所有业务文件访问经过同一根/对象策略。可变外部文件以实际内容验证；可信不可变对象以摘要定位和引用保留。mtime/size是快速线索，不替代最终身份。
- 大对象用ReaderAt/流式暂存与校验，接口传递对象句柄/引用。PNG/归档与正文/检索摘要分开；共享解析贡献不能误共享包的启用/覆盖状态。
- 目录创建也有操作身份与提交/恢复规则。空目录没有正文不代表没有副作用；mkdir已完成但数据库未登记必须可恢复，而且不能通过自动认领任意已存在目录实现幂等。
- 构建与Git接受固定输入清单，包含每项逻辑路径、所选内容身份、来源/配置/修订和必要的解释版本。文件名搜索不能替代选中字节；本地模组和平台下载模组遵守同一输入身份原则。
- 全局资源账户至少包括active查询视图、构建scratch、旧新代并存、正文缓存、解码纹理、归档句柄、任务和扫描队列。每个分支都有预留、记账、取消释放和超限行为。
- 首屏/查询只读摘要，正文/图标按需；热索引可在后端内存，不等于浏览器加载全包或全部字节常驻。现有37k/33MB实验不足以决定完整预算，数值必须实测而不是从单项外推。
- 目录观察允许全层核对，但不能每一页重做无预算全扫描。分页是一个明确观察版本还是可变目录游标必须写入契约，目录变化不悄悄制造缺项/重复。
- 外部通知只作线索，核对/事件/解析/发布各自持久化。不可访问和未完成写入不能伪装成删除；监听溢出、休眠、同大小同mtime替换和删除/移动必须覆盖。

第二批对预算与恢复的补充判定：预算属于application持有的根/进程owner，同一根的各消费者共享账户；普通构造不能扫描并删除可能仍有owner的暂存。启动回收由已持有单实例锁的宿主显式调用，无法证明无owner时保留。资源账户还必须保证可推进：禁止先持有全部句柄，再无限等待提交所需的额外句柄；采用峰值预留或明确的预算不足返回及上层排队/重试。队列消息数量不是字节预算，网络producer持有的上游帧和提交复制缓冲也须记录；尚无硬上界时只能声明已证实的局部上界。

## D4：启动器能力与生命周期

### 判断

Rust进程边界可保留，当前实现是有用的Minecraft库包装与部分流程编排，尚不是一个可靠、可恢复、能力声明一致的启动器。不能因为库里有OAuth或四个loader文件就说完整满足需求；也不能因为短命进程模式合理就忽略长期游戏会话的所有权。

| 责任 | 唯一所有者与提交点 |
|---|---|
| 包/构建产物选择、任务状态、实例绑定 | Go application/service；任务execution校验，合法产物绑定 |
| 安装计划与实例写入 | Rust install coordinator，整个计划持实例锁，持久安装记录与校验后的提交点 |
| 下载子任务、partial、校验 | Rust download执行器，结构化取消/join及目标身份锁 |
| loader installer/Java子进程 | Rust coordinator，启动至回收期间有handle、deadline及进程树策略 |
| 启动前准备 | Go短期task + Rust启动请求；未started时服从请求取消 |
| 已started的游戏 | 显式长生命周期session owner；任务结束不杀游戏；stop/崩溃/服务器退出或重启有独立政策 |
| Minecraft账号与refresh | Rust auth，账号profile与凭据存储分开，秘密只进入必要调用 |

冻结规则：

1. 成功结果分为installed（已校验提交）、started（进程已起）、exited（实际退出）。PID不是加载模组/进入游戏完成，version JSON存在不是installed。
2. 单次CLI command终态必须明确。auth device code是action-required中间事件，managed launch后续是session事件；Go消费者按命令协议处理，不拿第一条success结束认证。
3. taskCtx、requestCtx和session lifetime分开。现有LaunchManaged刻意不绑定已完成taskCtx有合理目的，但不能因此连启动前取消/timeout都无人回收。
4. Java选择以版本/loader可信元数据与要求为输入，自动和显式Java同样校验。无合格项不能偷偷选不合格fallback再让后续游戏秒退。
5. 下载metadata/auth/content使用不同但明确的deadline、重试与网络信任政策；坏摘要、Range不符、目标已存在或取消不能发布无效文件。先取消/join再清理，竞争源按验证完成顺序选择。
6. mrpack导入是受预算的计划预检和应用，不是一串直接覆盖。无关原实例字节、外部改变和已有链接得到保护；半成品不成为可用安装记录。
7. 能力矩阵按OS/MC/loader/Java/账号模式划分。当前仅声明有对应证据的组合；新测试必须覆盖真实模组加载、退出/取消与恢复。主Agent持有此矩阵，不由代理用小协议桩宣布完整可用。

## D5：后端层次和协作边界

### 判断

后端主要问题是职责逐步堆进同一个service/API和store投影流程。HTTP不直接写业务SQL这条底线大体保留，但HTTP构造器承担进程装配、业务文件副作用分散、存储夹带领域投影，规范又与实际产品边界有旧冲突。文件重新分目录不能单独关闭这些缺陷。

```text
cmd / application（装配与进程生命周期）
    → httpapi（HTTP解码/编码/错误）
    → catalog / projectfiles / build / launcher等实际用例
    → 明确的读取、事务提交、任务提交和文件/Provider端口
    → store / resourcefs宿主适配 / blobstore / provider / platform

task → 队列状态、lease和handler registry；不做领域选择
纯resolver/projector → 输入贡献到领域结果；不自行写SQL/文件/网络
```

- application显式组装DB/readers/providers/services/queue/handlers，注册失败不得吞掉。HTTP不接受基础设施句柄作为运行依赖。
- service.API可以在迁移期间作兼容facade，实际规则进入明确用例；不预造一堆空接口，也不把所有方法机械一类一文件。
- store唯一执行SQL，负责原子性/约束/版本/fencing门禁；纯MC条件、配方、名称/拼音、排序等逻辑有同一版本化投影实现供全量和增量调用。
- 文件适配器负责路径、字节、暂存、提交和恢复；系统探测、Git执行、Rust桥接是显式适配器，不能用“service允许调用platform”绕回直接os执行。
- 长期会话广播/日志有串行所有权和背压/保留策略；磁盘、内存和SQL状态的可恢复关系明确，不能靠共享map解锁后广播维持一致。
- 规范整理只修正冲突和当前边界，不顺便引入账号/tenant、恢复已移除token、改端口或扩大网络监听。
- 代理边界沿领域而不是任意文件夹：catalog/projectfiles和Rust/Go launcher bridge分别由各模块代理负责；共享契约/migration与最终application装配由主Agent协调。

## 后续派工准入

当前40项缺陷及上述行为契约已能作为模块工作包输入。修复代理只能在明确的缺陷/契约/允许路径内工作，不能自行决定来源真相、降低完整性规则或缩减查询语义。数据格式和数值预算的实验是实施中的验收任务，不能在未验证时宣布方案完成。

尚需主Agent继续审核的技术决定：不可变来源分片的具体持久格式、SQL或内存完整查询对照、旧API迁移完整清单、引用保留与规范化schema变更。需要这些决定的工作按依赖推进。当前已进入[第一依赖批次](architecture-implementation-workpackages-2026-10-13.md)，三个GPT-6 Luna模块代理实施资源身份/发布门禁、启动器生命周期和后端装配；本文件的规则是验收输入，不是通过结论。
