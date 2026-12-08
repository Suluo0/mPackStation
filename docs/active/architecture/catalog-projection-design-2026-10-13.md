> 当前范围（2026-10-13）：主Agent审查已交付，以[最终审查](architecture-root-audit-2026-10-13.md)及当前台账为准。后续修复暂不进行；下方实施授权/下一批安排及旧现状是历史或候选设计，不构成继续修复授权。

# 资源贡献、统一投影与 generation 读边界设计

日期：2026-10-13（Asia/Hong_Kong）  
状态：设计已由主 Agent 审阅批准；下一依赖批次已授权 F11/F04/B09 生产实施。本文件不代表实现已经完成或验收。

依据：[架构判定](architecture-judgments-2026-10-13.md)、[架构缺陷台账](../issues/architecture-defects-2026-10-13.md)、`modules/resourcefs` 当前只读 View、`catalog_generations` 及其 generation-scoped 投影表、迁移 50 的 parser/source expectation 字段，以及生产服务与前端调用点。目标是逐步让解析贡献经资源专属 resolver/projector 发布为唯一 generation，再由 generation reader 服务所有当前/兼容读取。

## 设计边界

```text
pack/source host（当前选择、配置、输入清单与可证明的事实）
  → immutable Contributions（解析事实，不带包内 winner）
  → resource-specific Resolver（普通覆盖、language、tag、runtime 各自规则）
  → pure Projector（稳定摘要、关系、正文定位、IconPlan）
  → renderer/blob adapter（受预算处理 PNG，返回不可变字节引用）
  → 唯一 generation publisher（lease、输入重核、原子 current 指针）
  → resourcefs.View / generation reader
```

`Contribution` 不能表达“它在这个 pack 中当前生效”。解析层只说它从哪个不可变输入得到了什么。包选择、来源激活、条件事实和顺序证据由 host/source adapter 在某个 generation InputSet 中绑定。resolver 不读目录、不查 SQL、不渲染图片；projector 不发布、不拥有任务执行权。publisher 是唯一能让 prepared generation 可见的边界。

纯领域输入/输出分两层。可共享的不可变 artifact 只记录解析事实；绑定到 pack 的来源身份和生效证据由外层 `BoundContribution` 提供，避免把包来源/解析执行标识塞进跨包缓存键：

```go
type ArtifactIdentity struct {
    ContentSHA256 string
    ParserVersion, ParserEnvironmentSHA256 string // 环境未声明时为空，不伪造验证
    ExtractorVersion string
    Kind, Registry, ResourceID, Qualifier string
    SemanticKey string
}

type Evidence[T any] struct {
    Value T // 只有 Proven 时 Value 才可用于作确定结论
    State EvidenceState // proven | false | unknown
    Basis []EvidenceRef
}

type ConditionParseFact struct {
    Expression json.RawMessage // 语法树/有界原文及 parser rule version
    ParseState EvidenceState   // parsed | unsupported | invalid
}

type ArtifactContribution struct {
    Identity ArtifactIdentity
    Condition ConditionParseFact // expression parsing does not evaluate it
    Payload ParsedResource
}

type BoundContribution struct {
    Artifact ArtifactIdentity
    PackID, PackSourceID, ParseRunID string // pack provenance, never part of artifact cache key
    InputNo int
    LogicalPath, FileRevision string
    Activation Evidence[bool]
    ConditionEvaluation Evidence[bool] // evaluated separately against an explicit context
    Order OrderEvidence // rank 可空；不能从 ID、时间或 enum 位置推导
    SourceRulesVersion, ConditionRulesVersion string
}

type ResolvedView struct {
    Resources []ResolvedResource
    Decisions []ContributionDecision
    Relations []ResolvedRelation
    Text []ResolvedText
    TagMembership []ResolvedMembership
    IconPlans []IconPlan
    Diagnostics []ProjectionDiagnostic
    Completeness Completeness
}
```

每个结论至少带 `provenance + completeness`。结果需要区分 absent、known false、unknown、unsupported、invalid 与已确认存在；“目前没有查到”不等于不存在。贡献 identity 的 parser environment 仅描述静态解析输入；迁移 50 的 `expected_environment_sha256` 是该来源静态解析 expectation，不是游戏 runtime 全环境 hash。

InputSet 必须声明预期 parser/environment、source/condition rule 版本，并绑定 `pack/configRevision`、完整 source manifest fingerprint 和每个 source 的输入 fingerprint。source host 提供带证据的 enabled/condition/order；store 核对 pack 当前选择/安装事实、配置和输入再发布。`parse_runs` 是不可变执行事实；旧 run 不回写 expectation，环境或解析版本变化时创建新 run。sourceRules/conditionRules 是实现版本，不充当 source order evidence。Artifact cache key 仅取实际字节摘要、实际 parser/environment、extractor/rules 与贡献语义身份；不得包含 `packSourceID`、`parseRunID`、UUID 或执行时间。即使 artifact 被复用，新的 pack 仍生成自己的 `BoundContribution` 与激活/顺序/条件证据。

## Resolver 规则

### 普通覆盖资源

普通 `item_model`、recipe、model/resource 定义等采用覆盖 resolver，但“唯一候选”与“竞争候选”需分开：

- 唯一候选若为当前选择且激活/必要条件有正面证据，可直接选定，无需比较来源顺序。目录不能因默认 rank 未知而整体变空。
- 多个有效候选只有在来源顺序有可信证据时才做覆盖比较。若其中决定结果的相对顺序无法证明，则该资源 key 标记 ambiguous/unresolved，不任意挑时间较新的 parser 结果，也不伪造 confirmed winner。
- 已证明未启用或条件为 false 的候选可排除；unknown 候选保留为不确定性。如果它可能覆盖已知候选，则该 key completeness 降为 partial/unknown；不影响与它无关的 key。
- `selected`、`overridden`、`excluded`、`unresolved` 决策为每个输入贡献保留依据。UUID、parse timestamp、完成顺序、SQL enum ordinal 不得作为 precedence。

### Language 资源

lang 不走普通单文件 winner。按 locale 文件与 translation key 收集真实贡献，合并为 `(locale, translationKey)` 的映射；每个值保留 language contribution identity、来源以及覆盖证据。资源包间同 key 冲突按适配器提供且版本化的 MC/loader 顺序覆盖；不知道顺序时，该 key 的最终文本为 unknown，但其他不冲突 key 仍可展示。展示 locale、`en_us` 回退、ID fallback 保留现有 API/service 契约，不声称它们等于游戏此刻选择的 language/当前语言 fallback。中文名称、英文名称、别名、拼音/首字母检索词从同一最终 text projection 计算，并保留语言来源证据；pinyin 算法/字典版本进入 projection version。

### Tags

tag resolver 独立执行顺序化操作流，而不是从 parser 文件任意选一个 winner：

- 每个 tag definition 的 `replace`、`add`、`remove`、`required` 与 entry 条件都作为独立操作/证据保留。默认语义是否合并、replace 的重置边界、entry 顺序和来源先后来自具体 MC/loader adapter 及其规则版本。
- 只有有证据的 source order 才能决定跨来源 replace/add/remove 的执行次序。没有竞争且唯一定义已证明有效时可读；未知来源可能改变成员时，相应 tag completeness 是 partial/unknown。
- `required:false` 的缺项保留非致命 issue；`required:true` 的缺项记 issue 并按对应版本规则影响 tag completeness。不能把缺目标跳过后仍标记完整。
- 条件三态保留。false 操作可排除；unknown 操作如果可能增删成员，则该成员关系不得标 `confirmed`，并标明 uncertain basis。某些已知纯加法 contribution 可以并集展示其**已知贡献**，但只要 unknown/replace/remove 可能改变集合完整性，整体 tag 不能宣称完整，不能把可能的成员关系伪装成 confirmed。
- 嵌套 tag 递归需检测循环、保留 nested path 和原始证据；循环/未知 target 产生 tag issue 与局部 completeness，不静默截断成确定集合。

### 条件与 runtime

当前 `ModContentEnvironment`（MC/loader）仅代表静态 parser 能解释的输入维度。它不能证明 selected mods、feature flags、配置文件、游戏启动参数或 runtime 注册结果。来源 enabled 与数据定义 condition 也是两套事实；条件表达式的 parse fact（parsed/unsupported/invalid + 原文/AST）与条件 evaluator 对某个 context 的 Evidence 必须分开存放。host 为每项提供 `true/false/unknown + evidence`，resolver 不将无法解释的条件默认为 true。未知 codec、条件方言或脚本保持 unknown。

未来做条件求值必须有另一个 versioned `EvaluationContext`：目标 MC/loader、当前 selected/installed mod 集合、feature/config snapshot、必要 runtime registry snapshot 和 evaluator 版本，绑定明确输入 generation。静态 parser environment hash 不可代替这个 context；没有 runtime 事实时动态资源仅能是 `dynamic/unknown`，不能推导实际游戏注册物品。

## Projector 与图标边界

纯 projector 按确定输入及版本输出：

- 资源摘要：稳定 key、展示名称/locale、类型、可用性、来源和 completeness；
- 关系：recipe R/U、tag membership、item/block linkage 等，保留槽位/候选/count、certainty 和 evidence；
- 正文引用：generation 中确切 definition/input/revision/path 的受控引用；正文由 definition reader 按需读取；
- 搜索投影：规范化 ID、名称、别名、中文词项、拼音/首字母及算法版本；
- `IconPlan`：key、视图类型、模型/父模型/纹理依赖引用、依赖内容 digest、renderer policy/version、诊断和预计预算。不返回或缓存 PNG 字节。

PNG 解码/合成仍属于受预算的 renderer/file adapter。adapter 读取每个依赖的受控 reader，限制单对象/累计字节、递归深度、纹理像素和并行度，将结果写入 content-addressed blob 并返回 digest/file reference；publisher 只登记已经 durable 的引用。renderer 失败保留状态和原因，不能让 JSON 投影丢失。现有 `catalog_icons`/`catalog_icon_inputs` 已是 generation-scoped 的结果形状，generation icon reader 已独立按 generation 验 digest；未来需要增强时沿用该边界。纯 DTO 和普通 catalog query 绝不内嵌 PNG。

## Generation reader 与真实消费方

### 当前 builder 的 kind 覆盖审计（2026-10-13）

下表描述当前生产发布链路 `GetItemCatalog → parseAndPersistModContent → CatalogHostSnapshot/InputSet → CatalogContributions → ProjectContributions / language-tag special handling → catalogBuilder.add/finish → PublishCatalogGenerationWithInputSet`。`ProjectContributions` 已被 builder 主路径调用，普通候选按 raw path/component identity 解析，输出 selected summary/body refs 与局部 diagnostics；这只是首个纯 projector slice，完整 relation/text/IconPlan projector 仍未完成。`lang` 与 `tag` 必须走资源专属语义，当前仍有未解决的 legacy builder 逻辑，详见表。

| parser kind | 当前 resolver 路径 | builder/projector 实际作用 | 当前 generation view 与缺口 |
|---|---|---|---|
| `item_model` | `ProjectContributions` 普通覆盖 resolver，按 `kind+registry+raw archive path+qualifier` 分组 | item 模型交给旧 builder 计算 view/icon inputs；block component 仍无专属 summary projector | 已避免按 collapsed view id 二次挑 winner；model/blockstate→view identity link 与完整 IconPlan 仍待投影实现 |
| `recipe` | `ProjectContributions` 普通覆盖 resolver | `catalogrecipe.Parse` 由旧 builder 生成 recipe/body/refs，引用还可产生 item/tag 占位 | 普通 recipe winner已接纯 resolver；body/ref输出尚未全部来自 ResolvedView，需继续收敛 |
| `lang` | condition/activation unknown 的文件会 pending；已证明 active 的文件仍进入旧 builder | `catalogBuilder.add` 对重复 `(locale,key)` 直接后写覆盖，未按来源 evidence解析 | locale/name/search projection存在，但竞争来源顺序未知时仍可能伪造 winner；须改为 key级language resolver |
| `tag` | condition/activation unknown 的文件会 pending；已证明 active 的定义仍全部进入旧 builder | `finish` 顺序应用 definitions 的 replace/add/remove；多定义 replace/remove 只写 warning，仍按稳定输入顺序得出成员 | tag member仍可能伪装 confirmed；未解决 D1 缺口，必须改成操作级 evidence/completeness |
| `texture` | `ProjectContributions` 普通覆盖 resolver | 被选定的 body交给 icon resource renderer | 当前仍经 payload slice进入renderer；需从 ResolvedView IconPlan 通过有预算 reader按需取texture |
| `worldgen` | `ProjectContributions` 会解析 activation/condition/order；唯一候选可选，竞争未知变 unresolved | 暂无 view projector，selected 输入也不喂旧 builder | unresolved 或当前 selected 但未落视图的资源以 pending key/diagnostic保留；无完整 resource view |
| `structure` | 同 `ProjectContributions` 普通候选规则 | builder 暂无 view分支 | 以 pending/diagnostic暴露，不可声称已有视图 |
| `loot_table` | 同 `ProjectContributions` 普通候选规则 | builder 暂无 view分支 | 以 pending/diagnostic暴露，不可声称已有视图 |
| `advancement` | 同 `ProjectContributions` 普通候选规则 | builder 暂无 view分支 | 以 pending/diagnostic暴露，不可声称已有视图 |
| `ammo_definition` | 同 `ProjectContributions` 普通候选规则 | builder 暂无 view分支 | 以 pending/diagnostic暴露，不可声称已有视图 |
| `metadata` / `item_icon` | 不来自此 InputSet resource resolver 的常规候选路径 | archive metadata/icon 的其他旧流程 | 不可据此计为完整资源投影 |

因此，当前 generation publisher/readers 已统一部分旧读取，但不能据此宣布 F11 或 B09 全量完成。`ProjectContributions` 是纯、同算法可复用的第一步；尚未把全部 summary、recipe/tag relations、text, body refs 与 IconPlan 收敛到它的 `ResolvedView` 中。F11 后续须完成语言 translation-key resolver、tag ordered-operation resolver、texture dependency IconPlan，以及 worldgen/loot/advancement/ammo/structure 的资源 view projector；未知资源必须带局部 diagnostics/completeness，禁止被 builder no-op 静默丢失。

### 已核对的 raw path 与 projected registry 分叉

当前有一个可执行 fixture `TestWorldgenParsersExposeRegistryIdentitySplitForSamePath`，输入原始路径 `data/demo/worldgen/biome/a.json`，直接比较 `projectResourceIdentity`、`deriveKey` 与 `scopedDefinitions`。该测试必须在稳定 Go 编译窗口实际运行后，才将输出作为实证记录。设计要求保留原始 component identity（canonical archive path、component subtype、qualifier 等）用于 resolver，projected view identity（kind/registry/resource key）单独用于最终视图。不能把 parser adapter 的 registry 归一化当作覆盖身份，也不能在后续 publisher 再以 collapsed view key 选择一次 winner。若改变 mapping，需提升 parser/adapter version，使旧 parse run 失效并允许旧 generation 按原投影继续读取；旧不可变 run 不回写。

另需实际用 worldgen 子类型 fixture 核对 `projectResourceIdentity` 与 `scopedDefinitions` 的 registry 输出。对照仅是证实两个 adapter 的 identity 差异；不能按未经执行的假设扩大身份映射或 schema 变更。

现有 `modules/resourcefs.View` 是应用层 query/view 边界，`store.CatalogIndexReader` 适配其 `IndexReader`/`DefinitionReader`，后端 reader 从明确 generation 查询。应保持此端口，逐步把旧服务入口做 DTO adapter，而不是新建第二套查表逻辑。当前已经接 generation reader 的生产能力有：

| 消费/能力 | 当前路径 | 目标迁移 |
|---|---|---|
| 有界资源列表、搜索/过滤/分页 | `QueryCatalogResources` → `resourcefs.NewView` → `CatalogIndexReader` → `QueryCatalogResources` SQL；资源页包含 generation/completeness/relations | 保持；投影字段只能来自同代 `ResolvedView` |
| 原始 definition | `GetCatalogDefinition` → `View.ReadDefinition` → `ReadCatalogDefinition` | 保持精确 generation 与 input revision，按需加载正文 |
| 新资源详情与关系 | `GetCatalogResourceDetail`/新 route → `ReadCatalogResourceDetail` | 保持与列表同源；扩展 provenance/completeness 不换成旧 item reader |
| 名称批量解析、tag member/suggestion、annotations、stats、namespaces/filter counts | 各 `catalog_*` generation reader/service | 核对每个查询均接收 generation，并使用相同投影；游标固定 generation |
| generation icon bytes | `ReadCatalogIconBytes` → `ReadCatalogIconFile(pack,generation,key)` → verified blob | 保持。generation 已钉住时可 immutable cache；latest 未钉版本 no-store |
| GET `/catalog`、workbench、workbench-compact | `GetItemCatalog`/`GetWorkbenchCatalog` → `ReadCatalogGeneration`，同一个 read transaction pin generation 后组装 compatibility DTO；compact 编码该 DTO | 已迁离 `pack_catalog_*` reader；仍是完整 compatibility response，不应替代分页主路径 |
| GET `/catalog/items/{id}` | `GetCatalogItem` → `ResolveCatalogResourceRef` + `ReadCatalogResourceDetail`，按当前 pinned generation 读一个 key 的摘要/name/tag refs/icon | 已迁 generation reader；需维持 not-built/stale/missing 区别与 locale/pinyin 契约 |
| GET `/catalog/tags/{id}` | `GetCatalogTag` → generation-pinned tag page/detail/member adapters，不再调用完整 `GetItemCatalog` | 已迁 generation reader；HTTP 保持旧响应形状，验证一页成员与同 pin |
| GET `/catalog/icon?itemId=` | `GetCatalogIcon` → `GetCatalogIconAt(pack,"",item)` pin current 后读 generation icon file | service 已支持显式 generation pin；HTTP/前端可选 generation URL 由 backend 适配，旧无参契约继续 latest |
| GET `/catalog/status` | `ReadCatalogState` 与 publication atomic 更新的 compatibility status 边界 | 状态写入已与 generation publish 同事务；仍需端到端确认 status、唯一 pointer、lease/input gate 同一提交语义 |

生产前端现状也需逐个收敛：`PagedItemList`、RecipeCard 主关系视图、新 item quick view、`PublishedItemIcon` 和其他 `Published*` 组件已用 generation-bound `/catalog/resources`、names/detail/tag APIs 与图标 URL；`RecipeCard` 在无 published context 的旧 fallback 仍调用 `recipeUtils.iconUrl`，`ModeQuest` 自己拼旧 icon URL；两者改为携带当前 catalog generation 的 `PublishedItemIcon`/版本图标地址。`app/ItemIcon.tsx`、`editor/ItemGrid.tsx` 是兼容组件并直接旧 URL；architecture judgment 将 ItemGrid 判为主要由测试使用，迁移时需搜实际 import/route 保持此结论可证。不能因组件文件存在就说主页面全量消费它，也不能遗漏仍有生产调用的 RecipeCard/ModeQuest fallback。`CatalogResourceClient`/`PublishedItemIcon` 是前端目标适配入口。

生产迁移按消费者逐个完成并用调用清点复核：先把旧 JSON endpoints 变成 generation reader adapter，再把旧图标 endpoint 变成 generation icon adapter；前端把当前消费者统一切换到响应携带的 generation。新增一项 legacy route 契约回归：同一 pin 的 summary、detail、tag page 和 icon 必须是同代；重建前后旧 generation 仍可完整读。清点确认没有生产调用后，compatibility projection 才能退出主读写流程；删除 route/table 属于后续兼容版本决策，不在本设计稿自动授权。

## Publisher 与最小持久化建议

首批已经建立 InputSet/expected parser-environment/source/condition rule 及显式 publication authority 的事实边界。下一步统一 projector 的最终 publish 仍须达成架构 D2 的一个提交点：准备 generation 行和所有 generation scoped 投影（entries、decisions、relations/query terms、tag members/issues、text resolutions、recipe bodies/presentations、icon refs），确保 referenced blob 在提交前 durable；单个短事务重新核对 owner/epoch/expiry、当前 config revision、pack 的 source selection/installed 状态、完整 source manifest、所有 input fingerprint、精确 parse run expectations 和 generation completeness 政策；然后在该事务内更新唯一 `packs.current_generation_id`/状态和必要 outbox。失败只标记自己拥有的 build attempt，不能让旧任务覆盖 published success。生产调用路径不得先 Replace compatibility tables 再 Publish generation；compatibility tables 如必须暂留，应为 reader adapter/异步派生视图，不构成第二次提交点。

**不建议在当前设计阶段新增 migration。** schema 50 已给 `catalog_generation_sources` 增加 expected parser version、expected static environment sha256、source rules version、condition rules version；source order `priority` 可空并有 evidence。已有 `content_definitions`、`parse_run_inputs`、tag/language normalized facts 与 generation scoped projection 表是可复用基础。完整 projector 后续 schema gap 应在审计现有所有者列/约束后最小补齐，候选缺口而非 DDL 承诺：

1. **Contribution artifact**：内容可复用缓存的身份必须含实际内容摘要、parser version、实际已声明的 parser environment hash、extractor/rules version 与 contribution kind；artifact 不含 `pack_id` activation、order、selection。可以先复用现有 `content_definitions` + `parse_run_inputs` 做 pack 内事实，不为“缓存”匆忙造跨库/全局表。
2. **Generation source binding**：现有 `catalog_generation_sources` 是 pack view 的来源成员证据位置。后续若把共享 artifact 引入，新增 link 只引用 artifact identity，同时在每代保留 source activation/order/condition evidence、selected/installed membership snapshot 与完整输入身份；不能将 artifact cache hit 当作该 pack 生效证明。
3. **Resolver decisions/completeness**：`catalog_definition_decisions`、`catalog_entries`、tag issues/member evidence 已覆盖部分判定。审计是否需对 per-resource resolution status 增加约束值和 reason/evidence，不改变既有 confirmed/possible 含义；unknown operation 必须阻止投影宣称完整。
4. **Icon plan references**：若希望缓存未渲染 plan，另建计划 identity/依赖 digest 与 renderer version 的轻量引用；已有 `catalog_icons` 记录的是 generation 结果和实际 blob refs，不应把模型依赖列表编码进 PNG/查询 JSON。

每项未来 DDL 要写 PK/FK/unique/CHECK/index、旧代 null/unknown 兼容、保留和 GC 次序、恢复机制及 checksum/升级/回滚验证，再由主 Agent分配 migration。source contribution reuse 和 pack view reference 是两个不同数据层：相同内容可共享 parse artifact，但每个 pack/generation 必须独立证明 selection、activation、order、condition、关系与当前图标计划。缓存命中不代表两包的资源结果相同。

## 同一算法的全量与增量路径

全量和增量必须调用同一个纯入口。全量只负责生成全 key 集，增量负责求影响闭包，不另写一套 winner/project logic：

```text
full:       keys = all affected contribution keys; return Project(keys, currentContributions)
incremental: keys = DependencyClosure(changedContributionKeys, old+new graph)
             return Project(keys, currentContributions)
```

例如全量输入有 `minecraft:oak_planks` vanilla definition 与 pack 内更高优先级、order evidence 可验证的 override，再有 recipe 输入/输出引用该 item；另有 lang 文件提供中英文名称。`Project({item,recipe,lang})` 选择有证据的 override，输出名称/拼音、recipe relation、definition ref 和 icon dependency plan。后来只修改 lang 的 `zh_cn` 文件，增量闭包包含该 locale 的 translation keys、对应名称/拼音查询词和其被显示的摘要；它用与全量相同的 resolver/projector 重算这些 key，其余 recipe relations 与 icon plan identity 保持不变。对比同一输入集合下全量结果与“旧结果去掉受影响 keys + 增量结果”应逐字段相同；不能使用新的独立增量规则来替代全量预期。

tag 的 replace/add/remove 或来源顺序改变时，闭包扩展到受影响 tag、嵌套祖先/后代及引用该 tag 的 recipe；模型/纹理变化沿资源依赖图扩展到 IconPlan 与 renderer output。依赖图若不完整或影响无法界定则扩大到对应 kind/global projection，并将原因写入 generation diagnostics。第一期可以完整重建投影，但输入/贡献识别与影响范围仍要可解释，不能将“只解析一个文件”说成“只重写一行”。

## 首个可独立验收的端到端 slice

建议评审后第一片落在**普通资源覆盖 + recipe 投影 + generation reader**，暂不把标签条件/runtimes 伪装成熟：

1. fixture source host 为两个静态来源提供完整 manifest、parser expectation、input hash、enabled evidence 和明确 order evidence；无条件声明必须由 parser evidence 证明。纯 parser fixture产出一个 item/model 贡献、一个 recipe 贡献、一个 lang 贡献，并保留原始中文/拼音索引期望。
2. 纯 resolver 证明唯一候选即使没有相互 rank 也能被选；两个候选只有 order evidence 才按覆盖选择。用同一候选输入再加 competing candidate 且顺序 unknown，断言只将冲突 key 标 unresolved，而其他目录项照常可见。
3. projector 断言 resource summary、recipe R/U 边（slot/count/certainty）、原始正文引用、语言结果/拼音词项、IconPlan dependencies 与 completeness 都来自同一 ResolvedView；PNG 不出现在 DTO/快照中。
4. renderer fixture 通过受限 reader 消费一个 IconPlan，存入 fixture blob 并核 SHA/长度；store publication 将引用绑定 generation，reader 从相同 pin 读取列表、detail、recipe body ref 与 icon。没有启动游戏或共享服务。
5. 全量构建与变更 lang、再变更模型依赖的增量路径均执行同一 `Project(keys, contributions)`；对最终完整 projection 做结构化相等比对，且对旧 generation pin 的翻页/definition/icon 继续读作回归。

slice 验收限于 fixture 与 SQLite repository 自动测试：resolver 纯测试、projector 纯测试、store事务/外键/lease/输入重核测试、service publish+reader 集成；Go 全仓 tests/vet、前端 build 由主 Agent 汇总门禁。该 slice 通过不能关闭整个 F10：来源顺序 adapter 覆盖面、tag 条件/递归、语言真实 loader 回退、动态 runtime 仍待各自验证；也不能关闭 F16 的配置变化触发重新解析调度，或 F05 的跨包完整热贡献缓存。

## 未完成与主审需要决定

- 旧 full/workbench/item/tag/icon service readers 已切至 generation adapter；仍需全仓调用清点和端到端验证，避免任何 route/service fallback 绕回 compatibility projection。
- F10 尚缺可信 source adapter 的普遍 order evidence、真实 language overlay rules、tag add/replace/remove/conditions、runtime 事实；unknown 与 per-key completeness 语义需要纯测试锁定。
- F16 parser expectation 变化目前还要有调度器主动创建新 run；旧 run 不改写。`ModContentEnvironment` 仅是静态 parser 环境。
- F19 generation publish 仍需把 compatibility table replacement 与 generation pointer 收敛到唯一事务/读权威；主链路需要再次调用清点，保证无绕行。
- F04 需旧读路径统一到 generation reader，并继续保留完整列表/查询语义、中文/pinyin 搜索、定义/recipe/tag provenance、图标按需加载。
- F05 跨包 immutable contribution 缓存和 pack-scoped 引用需独立 identity、GC/引用设计；本轮只把边界分开，没有实现或关闭该缺陷。
- 下一轮 migration 若新增，应基于真实表审计产生最小 DDL，经主 Agent 审查编号与升级/恢复理由；本文没有添加迁移或公共 API 契约。

## 本稿核查路径

- `modules/resourcefs`：`View` 与 `IndexReader`/`DefinitionReader` 端口。
- `apps/server/internal/store/catalog_query_read.go`、`catalog_query_tag_members.go`、`catalog_query_icon_file.go`、`catalog_resource_annotations.go`：已存在 generation read adapters。
- `apps/server/internal/service/catalog_query.go`、`catalog_resource_detail.go`、`catalog_tag_members.go`、`catalog_icon_bytes.go`：当前 generation service boundary。
- `apps/server/internal/service/item_catalog.go`、`catalog_wire.go` 与 `apps/server/internal/store/catalog_repo.go`、`catalog_item_read.go`：旧 compatibility readers/writers。
- `apps/server/internal/httpapi/routes_catalog.go`：旧与新 catalog route 并存的真实调用入口。
- `apps/web3/src/editor/RecipeCard.tsx`、`ModeQuest.tsx`、`recipeUtils.ts`、`ItemGrid.tsx`、`apps/web3/src/app/ItemIcon.tsx`、`PublishedItemIcon.tsx`：图标消费现状；实际引入关系在实施迁移时再复核。
- `apps/server/internal/store/migrations/0015_pack_scoped_mod_identity.sql`、`0050_catalog_source_expectations.sql`：当前 parsing 和 generation schema 事实。

