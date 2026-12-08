当前发布与执行隔离（2026-10-12 21:21:51）：发布写入改为数量/字节/时间分批；精确输出及输入不变时复用当前版本；连接替换保留配置。发现并修复同一worker重跑租约编号复用，schema49持久序号保护文件解析接受。源码检查通过，真实加载待标准脚本完成；完整FS-00至FS-07未完成。 [报告](../project-state/history/2026-10-12-resourcefs-publisher-lease.md)。后面的48/待回归等描述为对应历史时点。

当前真实回归（2026-10-12 20:29:40）：共享库45→48升级、13次真实文件接口、改后整包构建及竹门图标/R/U页面回归通过；反向关系接口约109–110ms。全量构建17m23.787s，最近启动完整检查12m44.542s，性能与完整FS-00至FS-07仍未完成。 [报告](../project-state/history/2026-10-12-resourcefs-runtime.md)。

# resourcefs 单文件候选解析接入契约

记录时间：2026-10-10 01:29:20。接力核对更新时间：2026-10-10 12:33:25。本机时区：Asia/Hong_Kong。

后续按[接力开发执行手册](resourcefs-agent-playbook.md)推进；以下当前状态已按最新查询阶段校正，历史测试仍保留其对应阶段。

关联：`backend-project-filesystem.md`、`resourcefs-persistence.md` 与 `../issues/backend-project-filesystem-progress.md`。这是 FS-03 的候选解析实现；完整目标未完成，当前系统状态为 paused。

## 独立模块与分工

`modules/resourcefs` 是可独立引入的 Go module，通过宿主注入能力，在进程内调用。模块提供受约束的文件/归档访问、保存/恢复编排、可注册解析器和索引访问契约；宿主负责现有 SQL、任务执行权和 MC 来源语义。当前模块不依赖 MC、SQL、HTTP 或宿主 task，也不偷偷建立另一份资源目录。

| 调用形式 | 所需能力 | 可用操作 |
|---|---|---|
| NewFileProject | 持久 Journal | 文件访问、保存、恢复；无解析或查询 |
| NewParsingProject | Journal + ParseStore + Parser | 增加单文件解析接受；Query 返回 ErrNotReady |
| NewProject | Journal + IndexStore + Parser | 增加已发布视图查询；生产目录查询由宿主 CatalogIndexReader 提供 |
| NewView | IndexReader，可选 DefinitionReader | 只读已发布索引与显式版本单条定义；无文件根/Journal/解析器、无扫描或隐式构建 |

查询实现与 HTTP/前端 API 适配见 [资源查询契约](../api/catalog-resources.md)。宿主已有 generation 的 SQL 投影、中文短词与全拼/首字母/混合拼音索引、固定版本分页与反向关系查询已接入；有界正则、排序、双向/末尾定位与完整总数也已实现；更多别名、实际工作台页面和完整来源/增量 generation 仍需继续实现。拼音由宿主 catalogtext 适配器在发布阶段准备，不在交互查询中执行转换，也不增加 resourcefs 核心依赖。

现有标签概念、命名空间前缀与 AND/OR 条件已接入完整索引查询，复用原有标签成员、摘要及文字/拼音投影。MC 概念表只在 service，resourcefs.Filter 是宿主定义的条件；store 只执行已解释的条件。没有新 migration、额外 worker 或第二份目录，条件进入固定版本游标指纹。有界正则与发布时排序已接入；更多别名与实际前端按需读取仍待实施，详见查询契约及[接力手册](resourcefs-agent-playbook.md)。此前筛选阶段规则见 [筛选阶段 ADR](../decisions/ADR-2026-10-10-catalog-query-filters.md)。

`Resource` 只表示摘要。`ParsedResource` 另带原始 Definition 和解析/运行状态；原始定义不会因为解析 API 而混入摘要分页返回。Parser.Version 随规则变更，宿主解析器也将 MC/loader/version 环境纳入指纹。所有公开接口属于同仓 v0.0.0 初期契约，尚未承诺发布版本的兼容性。

## 加载与版本核对

Root.Inspect 与 Revision 使用流式 SHA-256，不保留整个文件正文。ReadBounded 在分配正文前核对较小的调用方预算；可选 ParserBudget 让每个解析器规定加载上限。IndexFile 先校验路径并选择解析器，不支持的文件不会先加载正文；重叠解析器返回冲突。

当前 MC JSON 解析上限 16 MiB。任务在初始 Inspect 也使用相同预算，避免先散列超预算 JSON。未知普通文件只做预算内的流式元数据解析，不创建猜测资源和输入/输出关系。目录单层读取、归档/二进制预算、共享缓存及其它历史读取入口仍需继续统一。

## 已实现的持久链路

1. Project.Save 与 Journal.Complete 原子登记当前文件、来源输入、pending 文件事件和保存 outbox。
2. Dispatcher 每页最多 40 个持久未解析事件，保留 sequence 游标以越过失败任务；空页后回到起点。任务幂等键包含事件 sequence 和解析器版本，同一事件不会重复建任务。重复失败不会自动新建无限重试任务，复用原任务并遵守已有重试入口。
3. KindIndex handler 校验持久事件与任务 payload，核对根绑定，处理已被新文件版本淘汰的事件，通过 blobstore 打开只读根。
4. MC 适配器识别 data/assets、kubejs/data/assets、datapacks/<目录>/data 下受支持的 JSON。当前支持已有分类的配方、模型、语言、物品/方块标签、进度、世界生成等 JSON；脚本、纹理、NBT 不在此解析器范围。识别物理路径不等于判定游戏已加载。
5. IndexFile 解析后再核对物理版本；ProjectParseStore 在同一短事务验证任务 running/owner/epoch/到期时间、捕获的 config_revision、当前条目和 source_input 的文件/路径/指纹/大小。
6. 接受结果复用 parse_runs、parse_run_inputs、content_keys/content_definitions 及配方/tag/lang 子表，登记 project_file_parses 缓存与原子 project_file_parsed outbox，并为对应 pending 事件关联 parse_run_id。

失败或失效任务不能留下半个批次；已成功批次按文件字节与解析器版本复用。旧定义可保留为历史证据，新字节解析失败不会伪装成成功。任务成功只意味着本文件解析被接受，文件事件仍 pending，未发布全包 generation，不将项目 Query 标成 ready。

## migration0036

新增 project_file_parses 与 project_file_changes.parse_run_id，复用既有权威解析表。缓存关联受输入/路径/解析器/成功运行校验 trigger 保护，缓存身份不可更新，事件不能关联其他文件或作用域的缓存；删除历史运行时清除相应事件关联。既有定义对运行输入的 RESTRICT 引用仍有效，清理必须遵循原有子表删除顺序。

增加 recipe_terms 反向查询索引和输入核对索引。未执行共享运行库迁移；测试中的空库/35升级/重复打开与完整性不是运行环境升级证明。

## 目录输入的正确性

catalogGenerationInputs 现在将已登记、已解析的项目 document 候选与当前所选模组纳入输入核对。有效成功批次必须完整匹配当前声明的文件、路径、实际 SHA-256 与输入集合，拒绝缺失、多余、未绑定和重复输入；不能仅取最近一次成功。即使没有可用成功批次，声明的输入变更也改变发布签名。

项目候选的 resource_enabled 未明确时 condition 为 unknown，不进入有效赢家；明确禁用的候选保持 excluded，包括没有成功批次的情况。此内部字段不是供用户手填的加载开关，实际 MC/loader/数据包启用与优先级判断仍待来源适配。legacy catalog builder、全量 generation 的增量合成、版本失效传播及实际前端按需查询接入尚未完成。

## 内部任务 payload 与错误

KindIndex 沿用现有任务枚举，无新增 HTTP 端点。payload 由 service 构造并回查持久事件，不以客户端字段作为执行权。

```json
{"rootId":"宿主生成的根标识","path":"data/demo/recipes/test.json","revision":"文件SHA-256","parserVersion":"project-json-v1:环境指纹","sequence":1}
```

稳定错误为 project_parser_changed、project_resource_invalid、project_resource_too_large、project_input_changed。失去租约映射到现有 task.ErrLeaseLost；输入冲突可按已有有限任务重试，格式/预算错误不会无限自动重试。用户任务标题显示实际文件路径。

## 已验证与后续

测试覆盖真实队列派发/执行、保存后解析、重复派发、数据库重开后的待处理事件、旧事件淘汰、格式失败保留历史、普通文件不造资源、owner/epoch/取消/过期/config/input fencing、事务失败回滚、解析版本复用、作用域与 SQL guards、schema35升级与完整性、当前输入精确匹配，以及未判定项目候选不冒充有效游戏来源。

尚需来源发现/监听与核对、外部修改登记、来源启用和优先级、跨文件失效、增量 generation、全局统计/辅助查询、前端按需加载（已有 SQL 分页、中文/拼音/筛选/正则/排序、R/U 与单条定义 API）、真实文件魔改/Git/固定构建快照和新包导入回归。阶段门禁见 `../tests/evidence/resourcefs-2026-10-10/native-index-verification.json`，实际共享服务和性能验收另行记录。
