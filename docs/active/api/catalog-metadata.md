# 已发布资源的统计、命名空间与搜索辅助契约

记录时间：2026-10-10 18:33:10，2026-10-10 19:30 按实现与夹具逐条复核修订（条件计数形状、命名空间大小写与空串分组、证据入口）。本机时区：Asia/Hong_Kong。分支：`DEV_2610-WK2`。核对 HEAD：`e683b07db64bce838964451e31f8267a0db4f3db`。

关联：[分页查询契约](catalog-resources.md)、[完整方案](../architecture/backend-project-filesystem.md)、[接力手册 H01](../architecture/resourcefs-agent-playbook.md)。本文是 FS-04 的统计与搜索辅助部分，实现手册 H01。本文档交付不等于 H01 验收通过。

## 调用边界

四个只读端点全部走 `service → store`，与 `/catalog/resources` 复用同一套已发布投影表（`catalog_query_entries`、`catalog_query_recipe_refs`、`catalog_query_terms`、`catalog_tag_members`）和同一个 generation 解析函数。

本轮**不扩展 `modules/resourcefs` 的公开契约**：统计、命名空间、建议属于宿主 SQL 适配，通用模块继续保持与 MC/SQL/HTTP 无关。resourcefs 依赖与边界不变。

数据源只有已发布投影：不读取定义正文，不把整个目录加载进 Go 内存，不查询兼容旧表 `pack_catalog_*`，不下载全量快照。计数针对完整指定版本，然后分页；不先截取候选再计数或排序。

MC 语义（物品=哪个 kind/registry、可合成=哪个关系）由 service 解释，store 只提供通用的按 kind/registry 计数、按关系角色去重计数、按命名空间分组计数。

## GET /api/packs/{packId}/catalog/stats

| 参数 | 语义与限制 |
|---|---|
| generation | 可省略；省略取当前版本；指定版本必须已发布且查询投影就绪 |

响应：

```typescript
type CatalogStats = {
  generation: string;
  stale: boolean;
  completeness: 'complete' | 'partial' | 'unresolved';
  items: number;        // kind=item_model, registry=item 的全部 key 数
  recipes: number;      // kind=recipe, registry=recipe 的全部 key 数
  craftableItems: number; // 见下方口径
};
```

计数口径（与旧前端全目录计算的对照）：

| 字段 | 口径 | 与旧行为的关系 |
|---|---|---|
| items | 该 generation 中 `kind=item_model AND registry=item` 的已发布 key 数 | 兼容快照的 `catalog.items.length` 是它的子集：发布器会为标签成员 `ensureEntry` 补出 item_model 行，所以投影计数可以**大于**旧数组长度。本次跨语言夹具里两边都是 13（该夹具的标签成员都在物品表内），store 自己的夹具则是 6 > 4（`reference:only`、`reference:two` 只由标签引用带进来）。差值必须由投影解释，不许反过来把兼容快照当权威 |
| recipes | 该 generation 中 `kind=recipe AND registry=recipe` 的已发布 key 数 | 与旧 `catalog.recipes.length` 相同集合 |
| craftableItems | `catalog_query_recipe_refs` 中 `role='output' AND ref_kind='item'` 的去重 `target_id` 数 | 保留旧 craftable 的两条：包含没有出现在物品列表里的直接输出；不按 certainty 过滤（confirmed/conditional 都算）；`item_tag` 与 `mention` 不算 |

`craftableItems` 与 `items` 不是包含关系：前者按目标 ID 去重、后者按已发布 key。二者不可互相校验，界面比较时要用同一口径说明。0 与不可用必须区分：投影未就绪返回 409，不返回 0。

## GET /api/packs/{packId}/catalog/namespaces

| 参数 | 语义与限制 |
|---|---|
| kind | 可省略，默认 `item_model`；单个资源类型 |
| registry | 可省略，默认 `item`；与 kind 同时生效 |
| prefix | 可省略；对命名空间做**不区分大小写的子串**匹配（旧「交叉来源提示」语义），最多 160 字符，拒绝 NUL |
| limit | 默认 50，最大 200 |
| cursor | 可省略；不透明游标，最多 65536 字节 |
| generation | 同 stats |

命名空间取值：`resource_id` 第一个冒号之前的部分。MC 资源 ID 的兼容发布路径本身要求冒号在 1 号位之后（`CHECK(instr(item_id,':')>1)`），所以物品/配方/标签正常都有命名空间；没有冒号的行只会来自非 MC 的 kind，它们在本端点里归入 `ns=""`（界面自行显示“无命名空间”），在 `prefix` 匹配里按整个 `resource_id` 参与子串匹配。旧实现这两处并不一致：`indexCatalog` 把无冒号 ID 记成 `(无命名空间)`，`matchNamespace` 的 `id.split(':')[0]` 则返回整个 ID —— 这里逐条保持（分组用空串、匹配用全 ID），而不是顺手统一。

`prefix` 与旧「交叉来源提示」的差别只有一处并已记录：本端点对命名空间和 needle **两边都做小写规范化**（`instr(lower(命名空间), 规范化needle)`），旧 `matchNamespace` 只小写 needle。投影的 `resource_id` 没有大小写 CHECK，所以一个含大写的命名空间段在旧浏览器里搜 `Mine` 不命中、在新端点里命中；这是有意的规范化统一，不是等价重构。另有一点必须区分：`prefix` 省略时本端点返回完整列表，而旧提示函数对空/纯空格 needle 返回 `null`（不提示），两者语义不同，界面把「列表」和「提示」分别接在两个调用上。

排序与游标：

```typescript
type CatalogNamespacePage = {
  generation: string; stale: boolean; completeness: string;
  kind: string; registry: string; prefix: string;
  nextCursor: string; // 空字符串表示没有后续页
  namespaces: { ns: string; count: number }[];
};
```

顺序固定为 `count` 降序、`ns` 升序（ASCII 比较），以 `ns` 为唯一 tie 终止。旧实现按数组稳定排序，并列结果取决于物品在旧快照里的出现顺序，跨刷新和跨版本都不保证；这里改成可复现规则，属于**已记录的行为改变**，不是等价重构。游标绑定 pack、generation、kind、registry、规范化 prefix、limit 和最后一行的 `(count, ns)`；改变任何一项必须重新开始。

## GET /api/packs/{packId}/catalog/tag-suggestions

| 参数 | 语义与限制 |
|---|---|
| registry | 可省略，默认 `item`；标签所属 registry |
| needle | 可省略；对标签完整 ID 做不区分大小写子串匹配，最多 160 字符，拒绝 NUL |
| limit | 默认 20，最大 100 |
| generation | 同 stats |

```typescript
type CatalogTagSuggestions = {
  generation: string; stale: boolean; completeness: string; registry: string;
  tags: { keyId: string; id: string; members: number }[];
};
```

`members` 等于该 generation 下 `catalog_tag_members` 的已确认成员数（当前发布器只写 `certainty='confirmed'`，`possible` 形态还没有写入路径，所以计数不区分 certainty 也不虚增）。顺序为 `members` 降序、`id` 升序，`limit` 内返回，不分页。概念词表（`#tools`、`#工具` 等）继续留在 service 与前端，本端点不返回概念。同一标签 ID 在不同 registry 下是两个独立 content key：`registry=item` 的页不会看到 `registry=block` 的成员，`keyId` 也不同，store 用例直接断言两边互不影响。

## 范围参数与隔离

四个端点的可见范围只有 pack + generation + kind/registry，**没有 `sourceId`/`locale` 参数**：命名空间分组本身就是旧 SourcesPanel 用的来源计数（每个模组的物品带自己的命名空间），需要按模组收窄时用 `/catalog/resources?sourceId=…&total=1`。跨包与跨版本隔离用例外加：换 pack 返回 `ErrNotFound`/404，指定历史 generation 返回它自己的数字并 `stale=true`，缺投影的 generation 返回 409 而不是 0。

## GET /api/packs/{packId}/catalog/filter-counts

| 参数 | 语义与限制 |
|---|---|
| kind | 可省略，默认 `item_model` |
| registry | 可省略，默认 `item` |
| f | 与 `/catalog/resources` 同一格式与上限：最多 4096 UTF-8 字节、16 个启用条件、每条最多 160 字符 |
| fmode | `and`/`or`，默认 `and` |
| generation | 同 stats |

```typescript
type CatalogFilterCounts = {
  generation: string; stale: boolean; completeness: string;
  kind: string; registry: string;
  combined: number;               // 全部启用条件按 fmode 组合后的命中数
  conditions: { value: string; count: number }[];
};
```

`conditions` 只包含**启用**的条件，按请求 `f` 的原始顺序逐项返回，每项 `{value,count}`：`value` 是去掉 `#`/`@` 前缀后的查询词（`#tools:1` → `tools`），`count` 是该条件**单独**在同一 kind/registry 全集上的命中数，与其它条件不相交 —— 与旧 `FilterBuilder` 的 `hitCounts` 一致。未启用的条件不出现在响应里，而不是带 `enabled=false` 返回 0：`f` 里全部条件为 `:0`、或 `f` 为空，都是 400 `invalid_argument`，界面不要把「没有该条件」当成「0 命中」。文本、`#`、`@`、`/` 条件与查询端点使用同一套谓词、同一套拼音/正则预算与同一套概念别名（`#tools` 这类概念别名在 service 层展开后进入 store），因此同一条件下两处计数必须相等；store 用例把每个 `conditions[i].count` 与 `/catalog/resources?f=<单条件>&total=1` 的 `total` 逐一比对，跨语言夹具再比一次。本端点没有 `q` 参数：带上 `q` 不会改变任何数字，也不会被静默混入。

## 一致性与预算

四个端点各自在**一个 WAL 读事务**内解析 generation 并完成全部计数，因此同一响应里的 `generation/stale/completeness` 与所有数字来自同一快照；不同请求之间不保证同一版本，调用方要显式传 `generation` 才能与某个页面绑定。

命名空间分组与标签成员计数需要对指定 generation 的投影行做分组扫描，规模随该版本资源数线性增长，成本随包增大而上升；这是完整口径计数的必要代价，不用截断候选来换速度。后续若把聚合移到发布阶段持久化，需要新 migration 且旧 generation 会要求显式重建，届时要提升本文所属的投影版本并另写契约。

响应上限：命名空间页最多 200 行、标签建议最多 100 行、条件计数最多 16 项；超限返回 400。所有响应带 `Cache-Control: private, no-store`。

## 错误语义

复用项目错误信封与 request-id，取值与 [分页查询契约](catalog-resources.md) 相同：

| HTTP | error_code | 条件 |
|---|---|---|
| 400 | invalid_argument | 非法/超限参数、坏游标、游标携带的 prefix 与请求不一致 |
| 404 | pack_not_found | 包不存在 |
| 409 | catalog_not_built | 没有已发布目录 |
| 409 | catalog_query_not_built | 该 generation 缺少当前查询投影，需显式重建 |
| 409 | catalog_cursor_conflict | 指定版本不可查询或游标范围/条件冲突 |
| 422 | catalog_search_budget_exceeded | `f` 内正则条件超过时间、词匹配数或回溯预算，整次请求作废 |

计数失败不返回部分结果，不退回旧全目录。`/catalog/resources` 的 `total=1` 继续负责“当前筛选集合的总数”，它不是全局物品数、配方数或可合成数，两者不能互相替代。

## 持久化

本文全部能力**不新增 migration**，不改 `catalog_generations.query_version` 取值，不新增依赖：计数从 0037/0038/0039 已有投影读取。因此已经发布过的旧 generation 可以直接查询，无需重建目录即可支撑界面迁移。

## 证据与回归入口

| 层 | 位置 | 断言什么 |
|---|---|---|
| store | `apps/server/internal/store/catalog_query_metadata_test.go` | 完整版本计数、0 与 409 分家、命名空间分页/前缀/游标冲突、标签 registry 隔离、条件计数与分页 `total` 逐项相等 |
| 跨语言 oracle | 同文件 `TestCatalogMetadataHelpersMatchGeneratedFrontendOracle` | 上述数字逐一等于旧前端生产函数算出来的值 |
| oracle 生成 | `apps/web3/tests/generate-metadata-contract.mjs` → `apps/server/internal/store/testdata/frontend-metadata.json` | 调用真实 `indexCatalog/craftableItemCount/tagSuggestions/matchNamespace/parseFilterSpec/applyFilter` 生成，不手写期望；改生产函数不重跑生成器会被 Node 用例先发现 |
| HTTP | `apps/server/internal/httpapi/catalog_query_test.go:TestCatalogMetadataHelperEndpoints` | 四个路由、参数与错误矩阵、与 `/catalog/resources` 同版本、以及提交的真实响应夹具 |
| 真实 HTTP 夹具 | `apps/web3/src/api/fixtures/catalog-metadata-helpers.json` | Go 用例把它与线上响应逐字段比对（只替换 per-数据库的 `generation`），Node 用例再拿它过 zod |
| 前端边界 | `apps/web3/tests/catalog-metadata-parity.test.mjs` | oracle 新鲜度、zod 预算（200/100/16、非负、`safe` 整数）、路由与参数编码、409/404 只请求一次不回退全目录、切包取消晚响应、工作台改用共享函数而非第二份算绪 |

夹具覆盖旧口径的边角：引用型物品（只由标签带进来）、重复输出（同 ID 两个槽位）、标签输出（`item_tag` 不算可合成）、未知/部分配方、未进物品列表的直接输出（`demo:ghost_recipe` → `demo:ghost`，旧 craftable 会算，接口必须也算）、并列最大数、空集合、跨页、中文与拼音 needle（`竹`/`zmen`）、概念别名（`#tools`）、大小写混合 needle（`LEGAC`）。

Oracle 的有效性做过反向验证：手工把夹具里的 `stats.craftable`、某个条件计数和某个标签成员数改成别的数字后，Node 与 Go 两侧都用例失败（`generation totals differ from the client computations` 等），恢复夹具后重新通过 —— 说明比较不是空转。

