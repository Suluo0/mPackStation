> **2026-12-19 挂载版本**　新建目录按[挂载目录决策](../decisions/ADR-2026-12-19-mounted-catalog.md)执行。先用 [stats](catalog-metadata.md) 选语言，再用同一个 generation 读取分页、名称、图标和定义。切语言或编辑后，过期的游标与版本返回 409，客户端重新取得版本并从第一页开始。无选中定义的条件配方只保留待确认键。新版本单条配方的 revision 为实际返回字节的 SHA-256。下文涉及整代 SQL 投影持久化、历史代读取及图标预生成的描述仅适用于旧回执。

发布复用补充（2026-10-12 21:21:51）：发布写入改为数量/字节/时间分批；精确输出及输入不变时复用当前版本；连接替换保留配置。发现并修复同一worker重跑租约编号复用，schema49持久序号保护文件解析接受。源码检查通过，真实加载待标准脚本完成；完整FS-00至FS-07未完成。 [报告](../project-state/history/2026-10-12-resourcefs-publisher-lease.md)。后面的48/待回归等描述为对应历史时点。

# 已发布资源的分页查询与单条定义契约

## 2026-12-19 固定代次与增量查询

第 60 号迁移保留原有完整代次。新发布为同包的每个资源登记本代可见性、选中定义和来源。若资源键和名称的完整输入匹配，可从同版本的一份独立代次读取名称、检索、拼音和排序。配方还核对原始正文字节、状态、诊断和关系，匹配后共享展示与关系。正文与选中定义仍按本代绑定。标签按本代展开后核对完整成员列表、状态、成员确定性、名称和选中定义，全部匹配时共享成员及其定义证据。成员的图标、显示名称和分页始终按请求代次读取。反查成员、用途及标签过滤先核对本代标签归属，移除或改名的键不会把旧命中带回本代。检索使用单字和相邻两字缩小候选，仍按完整查询串或正则复核。旧索引也含这些候选，查询协议和现有游标格式保持不变。

新发布使用 `resource-query-v4`，版本仍绑定拼音和排序规则。检索词只对 ASCII 的标点、大写和转义字符编码，保留合法的非 ASCII 字符。FTS 作用域用 12 字节摘要筛选候选，SQL 仍逐条核对完整包 ID、代次和键归属。现有 v3 目录与游标继续使用原十六进制编码和完整作用域查询。不同版本之间不借用检索记录。

按需配方查询独立于完整目录。切换来源时关闭旧读写句柄和任务，仅在同一个包的同一索引文件下复用已经验证的静态关系。选择、命名空间、路径、摘要、文件身份、大小或修改时间有变即重新验证。翻页范围包含全部来源修订，标签展开按新来源集合重算。未变化的来源可立即查询。

新代进入构建时先在提交事务内保护所用的独立代次，禁止多级转借。旧代被取代满七天后，维护任务可回收无引用的旧投影。回收从同一事务内标记退役和清理首批派生记录开始。已打开的读事务保持原快照。退役后重新请求该代次或游标会得到 HTTP 409，调用方应重新读取当前代次。未被回收的旧代仍可显式读取。迁移前已被取代的代次从迁移时开始计时。详见[验收](../tests/wk3-integration-2026-12-19.md)。

实际调用与排序存储更新（2026-10-12 18:20:00，Asia/Hong_Kong）：主物品网格/表格、快捷搜索、R/U、配方侧栏及链路已使用固定版本的按需读取。名称排序保存一份en_us/ID默认键，仅额外保存不同的实际翻译；读取将两个有索引的排序流合并，分页/回退/旧密集投影游标语义不变。显式启用的当前项目配方现在可以新增/覆盖发布查询项，正文、展示和关系来自同一选中定义；来源启用/游戏顺序、其他原生资源及自动发布尚未闭环。真实文件接口已通过，改后整包与页面性能正在验证，详见[本轮报告](../project-state/history/2026-10-12-resourcefs-runtime.md)。下方“页面尚未切换”等句子为相应历史阶段记录。

配方完整定义扩展（2026-10-12 09:36:01）：definition响应新增`origin`，值为`selected_definition`或`published_recipe`。前者为选中源定义及既有输入文件revision；后者为无选中源定义时持久发布的配方正文绑定，definitionId为真实绑定ID、sourceId为空、revision为正文SHA-256。读取后者会复验长度/摘要，损坏返回500/catalog_definition_integrity_failed；同样遵守16MiB预算。历史版本未保留正文时仍返回catalog_definition_unavailable，不从可变目录补齐。两种定义均固定generation，列表不携带正文；来源语义及孤立正文回收边界见[决定](../decisions/ADR-2026-10-12-published-recipe-definition.md)。下方历史DTO尚未包含新增origin字段。

创建时间：2026-10-10 02:07:33。本机时区：Asia/Hong_Kong。

拼音扩展记录时间：2026-10-10 07:16:28，详见 [索引决定](../decisions/ADR-2026-10-10-catalog-pinyin-index.md)。

正则扩展记录时间：2026-10-10 08:16:21，详见 [正则决定](../decisions/ADR-2026-10-10-catalog-regex-query.md)。

排序与导航扩展记录时间：2026-10-10 12:20:57，详见[排序决定](../decisions/ADR-2026-10-10-catalog-ordering.md)。

关联：[独立文件模块方案](../architecture/backend-project-filesystem.md)、[候选解析契约](../architecture/resourcefs-indexing.md)。这是 FS-04 的后端查询与前端 API 适配部分。现有工作台页面尚未切换到这些接口，不能据此认定常规全目录读取、内存或 R/U 卡顿已解决。

## 调用边界

`service → resourcefs.NewView(scope, IndexReader) → store.CatalogIndexReader`。View 不需要文件根、Journal 或解析器，构造和查询不启动后台任务、不扫描磁盘。SQL、MC 来源与关系语义仍由宿主负责；通用模块不依赖 HTTP、MC、SQL 或宿主 task。

接口只读已发布且保留的 ready/superseded generation。不存在隐式构建、重新解析或全目录兼容回退。来源规则和增量 generation 的完整接入仍待完成。

## GET /api/packs/{packId}/catalog/resources

| 参数 | 语义与限制 |
|---|---|
| kind | 可省略；item_model、recipe、tag、advancement、worldgen、structure、loot_table、lang |
| registry | 可省略；按资源所在 registry 筛选，不与 kind 混用 |
| q | ID/名称及拼音搜索；以 # 开头筛标签成员、以 @ 开头筛命名空间前缀、以 / 开头执行正则；有效 UTF-8，最多 160 字符，拒绝 NUL；规则见下文 |
| ns | 可省略；完整命名空间，例如 ae2；与其它条件同时满足；最多 160 字符 |
| f | 可省略；工作台现有逗号分隔 value:on 格式，例如 %23tools:1,%40minecraft:1；最多 4096 UTF-8 字节、16 个启用条件 |
| fmode | f 内条件的 and/or 组合方式，默认 and；q、ns、资源类型等仍与整个条件组同时满足 |
| locale | 默认 zh_cn；只影响显示名称与排序优先级，不限制可搜索语言 |
| sourceId | 可省略；选定定义所属来源 ID；没有赢家的引用资源不匹配来源 |
| generation | 可省略；首次读取固定当前版本；指定版本必须仍被保留且可查询 |
| cursor | 可省略；使用 nextCursor/previousCursor，视为不透明字符串，最多 65536 字节 |
| sort | 可省略；省略时保留搜索相关性排名；def=目录原始ID顺序，id=ID语言排序，name=中文显示名称排序，type=刷怪蛋优先、再按ID排序 |
| dir | asc/desc，默认 asc；desc 同时反转相等排序值的稳定次序 |
| seek | 可省略；last 从末尾取至多 limit 条，按 dir 顺序返回；不能同时传 cursor；首页使用空 cursor/seek |
| total | 0/1，默认0；1返回整个筛选结果总数，与资源页在同一WAL快照读取，不是当前页长度 |
| limit | 正整数；普通查询默认 60、最大 200；关系查询默认 30、最大 100 |
| relatedTo | 可省略；完整物品 ID，例如 minecraft:bamboo_door |
| relatedRegistry | 关系查询默认 item，当前只支持 item |
| parseState | 可省略；unparsed仅用于recipe/recipe，筛此次发布状态不为parsed的配方；总数、排序与游标同属该筛选，历史缺少展示索引时明确返回catalog_query_not_built |
| outputText | 可省略；仅用于recipe/recipe，按输出物品/标签的已有名称、ID及拼音匹配；以/开头为有预算的正则。有效UTF-8、最多160字符、拒绝NUL。只匹配output关系，支持无名称行的原始产物ID。与其它条件同时满足，总数和游标绑定该产物筛选 |
| role | 关系查询必须 input、output、mention 或 all；all合并全部相关关系，在服务端去重后计数和分页；普通查询不能单独指定 |

关系查询默认 kind=recipe、registry=recipe。合成（R）使用 role=output，用途（U）使用 role=input；不把原文提及某个 ID 当作输入或输出。

扩展记录（2026-10-11 23:46:16）：role=mention 单独分页查询提及当前物品或其已确认标签的配方，始终保留 certainty=mentioned。发布时仅从未结构化配方的 JSON 字符串值建立完整资源 ID 的提及索引，不检查原文子串，不补输入/输出边。新 generation 记录 recipe_presentation_version=recipe-display-v1；没有此标记的历史 generation 对 mention 查询返回 catalog_query_not_built，不能把未建立索引伪装成零结果。普通分页与原有输入/输出读取继续按原固定版本规则工作。

响应结构：

```typescript
type CatalogResourcePage = {
  generation: string;
  stale: boolean;
  completeness: 'complete' | 'partial' | 'unresolved';
  locale: string;
  nextCursor: string; // 空字符串表示当前筛选下没有后续页
  previousCursor: string; // 空字符串表示没有前页
  total?: number; // 仅 total=1 返回，空集合为0；与分页位置无关
  resources: CatalogResourceSummary[];
};
type CatalogResourceSummary = {
  keyId: string; id: string; kind: string; registry: string;
  displayName: string; resolvedLocale: string;
  type: string; availability: string;
  sourceId: string; sourceName: string;
  definitionId: string; definitionPath: string;
  relations: {
    role: 'input' | 'output' | 'mention'; kind: string; id: string;
    slot: number; alternative: number; count: number;
    certainty: 'confirmed' | 'conditional' | 'mentioned';
  }[];
};
```

名称按请求语言 → en_us → ID 回退，resolvedLocale 为实际语言；ID 回退时为空字符串。定义路径只暴露受约束的相对资源位置，旧绝对路径返回空字符串。不存在赢家时 definitionId/sourceId 可以为空；这不是可修改性证明。列表不含原始定义、全部语言、完整标签成员或图标正文。可选 total 只统计当前完整筛选集合，不代表全局可合成物品数或配方数。

分页采用已发布排序值/稳定ID/keyId游标；省略sort的搜索另包含相关性排序值，不使用OFFSET。游标绑定pack、generation、规范化筛选、语言、sort、dir和limit；更改这些条件必须重新开始。total不绑定游标，可在翻页时开启或关闭。上一页从首项反向seek再反转返回；last直接从末尾seek，不遍历前页。末页至多limit项，可以与从首页分段得到的最后一页重叠。发布新版本后，已保留的旧页仍可继续，stale=true，不混入新页；旧版本被移除/失败或显式generation与游标不同，返回冲突。stale也覆盖配置或兼容来源版本变化，不能解读为完整的外部文件监听状态。

搜索覆盖整个指定版本的 ID 与已有多语言名称，不只搜索前端已加载页。省略sort时排名依次为完整ID、完整名称、ID前缀、当前语言前缀、其它语言前缀、ID子串、名称子串、拼音，随后按ID/keyId稳定排序。显式sort使用同样完整匹配集合，再按指定字段排序；物品网格应显式传sort=def，搜索预览可省略sort保留排名。

语言排序键在发布阶段生成，查询不做全目录排序或名称转换。固定x/text v0.43.0的CLDR23/Unicode6.2.0数据与中文汉字/拉丁脚本顺序适配；名称始终按zh规则，locale只选择显示名称及相同回退值。57个中英文/重音/大小写/空白/同名/补充汉字样本的8种排序已与生产前端对照；这不是所有浏览器ICU版本和所有Unicode字符的等价证明。详见[排序决定](../decisions/ADR-2026-10-10-catalog-ordering.md)。

中文单字/双字与标点通过归一化字符 gram 索引匹配，SQLite FTS5 只处理编码后的 ASCII token，候选再次核对完整子串。每条索引词含 pack/generation 范围 token；不把 FTS 默认分词视为中文语义理解。纯 ASCII 字母查询另支持全拼子串、首字母子串与逐音节完整/首字母混合匹配，可从中间音节开始但不能跳字。转换只在发布阶段做，查询使用已保存的形态与音节索引。

### 标签、命名空间与组合筛选

`q=#tools` 返回工具标签的成员资源，概念表与当前前端一致：tools/工具、swords/剑、axes/斧、pickaxes/镐、armor/盔甲。先做概念精确匹配；至少三个字符才按固定表顺序尝试编辑距离最多 1 的概念。概念由 service 解释，通用 resourcefs 不包含这张 MC 表。原始标签 ID 也继续参与：完整路径段相等、路径段前缀、完整 ID 子串；概念成员排名 0，三种原始命中依次排名 1、2、3，再按 ID/keyId 排序。确认成员去重，registry 不混用；物品筛选不会把方块标签成员作为物品返回。

`q=@ae` 只匹配命名空间前缀，如 ae2；不匹配资源路径中出现 ae 的内容。工作台称它为“来源”，实际上不是文件来源 ID：文件来源仍使用 sourceId。`ns=ae2` 则只匹配完整 ae2 命名空间。@ 条件保留前缀之后的空白语义，`@ ae` 不会变成 `@ae`。单独的 # 或 @ 按当前物品列表谓词视为未完成输入，不追加过滤；搜索预览可等到输入值非空才请求。

`f` 使用最后一个冒号拆分启用位，因此 `#c:ingots:1` 是有效的标签条件。只有位值 1 且内容非空的条件启用；关闭、空值或没有启用位的片段忽略，沿用当前工作台解析。普通文本条件搜索 ID/所有名称及拼音；# 和 @ 分别沿用上述规则。示例 `f=#tools:1,@minecraft:1&fmode=and` 表示 Minecraft 命名空间中的工具；改成 or 表示满足其中任一条件。每个有效条件最多 160 字符。参数应通过 URL 编码传递，裸 # 不能出现在请求 URL 中。

所有条件参与同一 generation 的完整索引查询，再做游标分页；不先截取候选或只筛选第一页。游标同时绑定 ns、有效 f 条件、组合模式及 service 展开的概念别名；条件变化必须清空旧游标。新增字段使旧查询形状的游标明确冲突，不混用。

### 正则查询

顶层 q 或 f 内的文本条件以 / 开头时，余下内容按当前工作台 `new RegExp(q.trim().toLowerCase().slice(1), 'i')` 的规则匹配 ID 与已有多语言名称。UTF-16、无 u/g 标记；不采用 `/expression/flags` 字面量格式，末尾斜线属于表达式。查询小写转换包含上下文 sigma 与 dotted-I，匹配原始名称，保留首尾空白。支持反向引用、前后向断言以及 i/m/s 局部修饰；非法表达式沿用前端规则返回 200 空集合，启用的其它 OR 条件仍独立生效。

正则执行完整指定 generation 的索引词，不读取定义正文。能证明必含至少三个 ASCII 字符的表达式先走现有 FTS 候选，再核对完整正则；无法证明时遍历该包/版本的索引词。没有候选截断或整份目录下载回退；结果仍按固定 ID/keyId 顺序分页，表达式与执行版本进入游标指纹。

每次正则请求共用 500ms 上下文预算（包含排队、编译和 SQL）、最多 250000 次词匹配；全进程最多两个并发正则查询。单次匹配配置 8192 个回溯栈槽位、10ms 近似超时和 2048 个可缓存输入单元。上游超时钟约每 100ms 更新，10ms 与总预算均不能作为严格实时截止保证；下次回调/SQL 上下文会检查取消。超过时间、词数或回溯限制明确返回 422/catalog_search_budget_exceeded，整页作废，不把超限当作没有命中。调用方取消保留原取消语义，结束时释放会话与并发槽位。

固定组件、有限兼容修补及跨语言验证见 [正则 ADR](../decisions/ADR-2026-10-10-catalog-regex-query.md)。更多别名、排序选项、列表总数/末尾导航和实际页面接入仍待实现；现有前端搜索不能无条件替换。标签筛选阶段决定见 [ADR](../decisions/ADR-2026-10-10-catalog-query-filters.md)。

配方关联保留槽位、备选和数量。直接物品边与已确认物品标签成员反查合并并去重配方；原始 refs 不去重或压扁。混合资源页也返回其中配方的关系。conditional/mentioned 是解析证据，不代表游戏运行验证；部分标签与运行条件的完整表达仍需领域适配。当前每页最多 10000 条关系，超过预算明确失败，不截断。

## GET /api/packs/{packId}/catalog/definition

generation 与 keyId 都必须指定。keyId 来自该版本的摘要，不由前端按 ID 自行生成。generation/keyId 最多各 256 字节。

```typescript
type CatalogResourceDefinition = {
  generation: string; stale: boolean; keyId: string;
  id: string; kind: string; registry: string;
  definitionId: string; definitionPath: string; sourceId: string;
  revision: string; // 所属不可变输入文件的 SHA-256
  rawText: string;
};
```

只读取指定版本的赢家定义与输入版本，正文上限 16 MiB（UTF-8 字节）。rawText 保留完整原始文本及未知字段，响应序列化不要求其为有效 JSON；不回退到当前可变目录 Payload。只有引用资源、没有赢家或只有外置正文且尚无读取适配时，返回 catalog_definition_not_found。该只读接口不赋予对依赖归档的修改权限。

两个成功响应均带 `Cache-Control: private, no-store`。客户端每次只取一页或一条正文，取消请求不得自动取下一页。

## 错误语义

复用项目错误信封与 request-id。

| HTTP | error_code | 条件 |
|---|---|---|
| 400 | invalid_argument | 非法或超限参数、坏游标、缺少 generation/keyId、关系条件错误 |
| 422 | catalog_search_budget_exceeded | 正则搜索超过时间、词匹配数或回溯预算；需更具体的条件 |
| 404 | pack_not_found | 包不存在 |
| 409 | catalog_not_built | 没有已发布目录 |
| 409 | catalog_query_not_built | 目录缺少当前版本查询投影，需显式重建 |
| 409 | catalog_cursor_conflict | 游标范围/筛选/版本冲突或版本不可查询 |
| 404 | catalog_definition_not_found | 指定版本没有可读取的赢家原文 |
| 413 | catalog_query_too_large | 单条原文或当前页关系超过预算 |

## 持久化与升级

migration0037 增加 catalog_generations.query_version、摘要投影、多语言检索词、FTS5 外部内容索引和配方反向索引，均属于已有 generation，不建立第二份目录权威。catalog_query_terms 的增删改触发器同步 FTS；删除所属目录/包时级联清理。后台 publisher 按既有有界批次生成投影，全部成功后才标记查询版本并切换当前目录。

旧 generation 不在 migration 中自动重建；老接口仍能读兼容目录，新接口返回 catalog_query_not_built。显式重建复用历史语义 keyId，不能因新算法改变既有资源身份。空库、36 升级、重复打开、FTS 外部内容一致性、外键与删除级联由真实 SQLite 测试覆盖。

migration0038 增加已有 name term 的拼音形态、音节、FTS 与作用域 guard；query_version 随转换规则更新。37升级同样保留旧数据并要求显式重建，不用旧拼音或普通投影假装新语义就绪。共享运行库尚未加载 migration0037/0038。

标签/命名空间/组合筛选复用现有摘要、标签成员和文字/拼音索引，无新 migration、依赖或查询投影版本变化。它不会在构造/查询时重建目录。

正则执行新增宿主固定依赖和兼容适配，仍复用 schema38 的原始索引词，无新 migration 或持久投影版本变化。正则游标另绑定执行版本；以后改变匹配规则时提升 RegexVersion，旧游标明确冲突。通用 resourcefs 的依赖与 MC 无关边界保持。

migration0039增加ID/type排序键和分语言名称排序投影及作用域guard，属于同一个generation。query_version提升为resource-query-v3并绑定固定拼音/排序规则。38升级保留旧数据且要求显式重建，不使用空排序键冒充就绪；只有全部有界批次成功后切换当前目录。每批64资源、名称元数据最多8MiB、最多256种非空语言、单条原始ID/名称最多1024字符，超限明确失败且保留此前已发布版本。空库/38升级/重开/约束/级联/SQL排序seek计划均有临时SQLite验证；共享库没有加载schema39。

真实 HTTP 夹具：[分页摘要](../../../apps/web3/src/api/fixtures/catalog-query-page.json)、[单条定义](../../../apps/web3/src/api/fixtures/catalog-query-definition.json)。测试使用 httptest recorder 与临时测试数据库，不启动额外应用服务。最终门禁与源码摘要见 [实施进度](../issues/backend-project-filesystem-progress.md)。

### 配方关系定位

配方关系分页接受同一目录 generation 下的 `position`（从 0 开始）或 `atKey`（稳定配方 keyId）。每次只返回包含目标的一页及 `start`、`selectionIndex`。目标从该方向消失时返回 `catalog_key_not_found`，不会用相邻配方替代。返回值内的前后游标可用于普通关系分页。R/U 新链接使用 `rkey` 保持配方身份，已有 `r` 数字链接仍可定位。
