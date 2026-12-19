# 固定版本的资源摘要、批量名称、图标状态与图标字节契约

> **2026-12-19 挂载版本**　[新目录](../decisions/ADR-2026-12-19-mounted-catalog.md)按请求处理图标。列表无需预渲染。批量名称、标签成员、单项及图标请求会取出所需模型与贴图，返回 ready、missing 或 none。失败原因随当前快照保存。只有成功的 PNG 进入受管磁盘缓存。读取模型不改来源和目录版本。旧 SQL 版本的图标行语义见下文。配置或语言切换后，请用 [stats](catalog-metadata.md) 取得当前版本。

新增配方展示契约（2026-10-11 23:46:16）：详情在既有摘要和 generation 字段之外，增加 `recipe` 和 `definitionState`，两者均为显式 null 或对象。`recipe` 为 `{parseStatus:string, diagnostics:string[], pattern:string[], cookingTime:number|null, experience:number|null}`：来自该 generation 发布时记录的小型展示投影，pattern 最多三行、每行最多三个 UTF-16 单元。原始配方正文仍通过 definition 端点单独读取。`definitionState` 为选中不可变定义的 `{parseStatus, runtimeStatus, diagnostics}`；parseStatus 为 parsed/partial/unsupported/invalid，runtimeStatus 为 static/dynamic/unknown，diagnostics 原样转发存储的 JSON。无赢家时 null，不从可用性或有无边推测解析/运行状态。历史版本没有展示记录时 recipe=null，需显式重建，不能从可变目录补齐。详见[展示投影决定](../decisions/ADR-2026-10-11-catalog-recipe-presentation.md)。下面的历史 DTO 描述仅对应新增字段前。

`definitionState.sourceFile` 可选，取同一个不可变解析输入的文件名。它说明这条目录配方使用了哪个文件。目录里的静态定义并不携带游戏实际加载顺序或生效证明。

记录时间：2026-10-10 19:52:31。本机时区：Asia/Hong_Kong。分支：`DEV_2610-WK2`。核对 HEAD：`e683b07db64bce838964451e31f8267a0db4f3db`。
修订：2026-10-10 20:17:50（批量读取的行上限改为由 schema 论证，见「一致性与预算」）。
修订：2026-10-10 22:44:00（图标状态扩为三态：发布器把渲染失败与原因写成非 `ready` 行，两个读取端口转发 `reason`，见「图标状态的真实含义」）。
修订：2026-10-10 23:35:01（图标字节按 generation 落地：发布前把渲染结果写进内容寻址存储并登记位置，新增只出字节的读取端点，「四种没有字节的事实」互不等价；原缺口第 1 条闭合）。

关联：[分页查询契约](catalog-resources.md)、[统计与搜索辅助契约](catalog-metadata.md)、[完整方案](../architecture/backend-project-filesystem.md)、[接力手册 H02](../architecture/resourcefs-agent-playbook.md)。本文是 H02 的第一段（详情页与预览所需的固定版本读取端口），实现手册第 1、4 条与第 2 条的状态与字节两部分。本文档交付不等于 H02 验收通过。

## 调用边界

本文的 JSON 端点都走 `service → store`，数据源仍是已发布查询投影与同一 generation 解析函数（`catalog_query_entries`、`catalog_query_terms`、`catalog_query_recipe_refs`、`catalog_icons`）。图标字节端点在同一个读事务里取出该代的图标行之后，才经 `internal/blobstore` 打开本机文件。本轮**不扩展 `modules/resourcefs` 的公开契约**：批量名称、图标状态与图标字节都是宿主 SQL 与本机存储的适配，通用模块继续保持与 MC/SQL/HTTP 无关，依赖边界不变。

本轮不新增 migration、不改 `catalog_generations.query_version` 取值、不加依赖：`catalog_icons`（migration 0015）与 `file_objects`/`file_locations` 已存在，读取只查已有行；`reason` 列在 0015 里已经带 `NOT NULL DEFAULT ''`，写失败行不需要改表；图标字节用的 `file_objects.sha1` 与 `file_locations(location,availability,verified_at)` 也在 0015 里，这一轮只是把本来就该填的列填上真值。不读取定义正文、不下载全量快照、不把整个目录加载进 Go 内存，也不查询兼容旧表 `pack_catalog_*`。

**发布侧有两处行为变更**：图标失败行落库（`store/catalog_generation_repo.go:229-241`）与图标字节在发布前写入内容寻址存储并由发布器登记地址（`internal/service/catalog_icon_bytes.go`、`store/catalog_generation_repo.go:215`）。其余发布链路、兼容表与 `query_version` 一字未动。两者都只影响此后新发布的 generation，已发布的旧 generation 不会被回填（见「图标状态的历史不对称」与 `icon_bytes_unrecorded`）。

名称回退链**必须与列表页逐字一致**：请求 locale → `en_us` → 资源 ID，`resolvedLocale` 为 `''` 表示「按 ID 显示」。这条链由同一段 SQL 表达式提供，列表页与本文件端点共用，任何一侧改动都要另一侧回归；测试直接比较同 generation 的页面行与详情/批量响应，不允许两处各自实现回退。

## GET /api/packs/{packId}/catalog/resources/{keyId}

| 参数 | 语义与限制 |
|---|---|
| keyId | 路径段，已发布 key 的 ID。1—256 字符、不含 NUL；`{keyId}` 不匹配斜杠，含斜杠由路由直接 404 |
| generation | 可省略；省略取当前版本。指定版本必须已发布且查询投影就绪 |
| locale | 与 `/catalog/resources` 同一规则：格式 `[a-z]{2,3}_[a-z0-9]{2,8}`，省略取 `zh_cn` |

响应字段与 `/catalog/resources` 的 `resources[]` 元素**同名同语义**，另加版本信封：

```typescript
type CatalogResourceDetail = CatalogResourceSummary & {
  generation: string;
  stale: boolean;
  completeness: 'complete' | 'partial' | 'unresolved';
  locale: string;
};
```

`relations[]` 保留解析器的 `role/kind/id/slot/alternative/count/certainty`，与页面同一预算（单请求关系行上限 10000，超限 413 `catalog_query_too_large`），不做摘要或合并。**不返回正文**：原文仍只在选定 `keyId` + `generation` 后由 `/catalog/definition` 提供。

`keyId` 与资源 ID 是两个东西：`keyId` 是某个 generation 内该内容的行标识，资源 ID 是 MC 命名空间 ID。本端点只按 `keyId` 取，绝不「按 ID 猜最新 key」，也不在一个 generation 里找不到时回退到别的 generation —— 那种回退会把旧页与新详情拼成混合版本。

## GET /api/packs/{packId}/catalog/names

预览、配方图与详情页需要把关系里的目标 ID 换成显示名和图标状态，而这些 ID 不在当前页行里。本端点做一次有界批量解析。

| 参数 | 语义与限制 |
|---|---|
| ids | 必填；逗号分隔的 MC 资源 ID，去重后 1—200 条，每条须匹配 `^[a-z0-9_.-]+:[a-z0-9_./-]+$`，整个参数 ≤ 65536 字节 |
| kind | 可省略，默认 `item_model`；单个资源类型 |
| registry | 可省略，默认 `item`；与 kind 同时生效，同一 ID 在两个 registry 是两个内容 |
| locale | 同上 |
| generation | 同上 |

```typescript
type CatalogIconStatus = {
  status: 'ready' | 'missing' | 'none';   // 见下方「图标状态的真实含义」
  mime: string;                // 只有 ready 非空
  width: number;               // 只有 ready ≥ 1
  height: number;              // 只有 ready ≥ 1
  rendererVersion: string;     // ready 与 missing 记录尝试过的渲染器版本，当前为 item-icon-v3；none 为空串
  inputSha256: string;         // 图标字节的 SHA-256，只有 ready 非空；不返回字节
  reason: string;              // 只有 missing 非空：发布器落行时带的原因；none 与 ready 为空串
};

type CatalogNameResolution = {
  id: string;
  keyId: string;
  displayName: string;
  resolvedLocale: string;      // '' 表示按 ID 显示
  icon: CatalogIconStatus;
};

type CatalogNames = {
  generation: string;
  stale: boolean;
  completeness: string;
  locale: string;
  kind: string;
  registry: string;
  resolved: CatalogNameResolution[];   // 按请求 ids 的首次出现顺序
  missing: string[];                   // 该 generation 没有此 kind/registry/ID 的 ID
};
```

`resolved` 与 `missing` 不重叠、并集等于去重后的请求集。缺失是**该版本的事实**，不是「还没加载」：调用方可以显示 ID 本身，但不能把它当 0 命中或当渲染失败。一个 generation 内同一 `(kind, registry, ID)` 只可能有一个 key：`content_keys` 带 `UNIQUE(pack_id,kind,registry,resource_key,qualifier)`（migration 0015:137），而发布器恒写 `qualifier=''`（`store/catalog_generation_repo.go:103`），`catalog_query_entries` 主键又是 `(pack_id,generation_id,key_id)`。因此批量读取的扫描行数由**请求长度**决定，不是由目录规模决定，本轮不设「行数上限」这类无法用夹具触发的护栏；语句仍按 `sort_key,key_id` 升序取首行，这样将来若发布器写出非空 qualifier，选取结果依旧可复现，而不是随 SQLite 计划漂移。

## 图标状态的真实含义

`catalog_icons` 的主键是 `(pack_id, generation_id, key_id, view_kind)`。发布器只为**真正尝试过渲染**的 key 落行，一种成功一行、一种失败一行：

- 渲染成功写 `view_kind='inventory', status='ready'`，带 `mime/width/height/source_kind/renderer_version/input_sha256` 与 `file_id`（`store/catalog_generation_repo.go:206-228`）。
- 渲染失败写 `status='missing'`，把渲染器当时的原因放进 `reason`，`file_id/width/height/mime/input_sha256` 一律为 NULL（`store/catalog_generation_repo.go:229-241`）。失败行的 `source_kind` 恒为 `model`（失败的正是模型渲染这条路），`renderer_version` 与成功行取自同一个常量 `catalogIconRendererVersion`（`:282`），记录的是**尝试过**的版本，不是产出。

| status | 含义 | 依据 |
|---|---|---|
| `ready` | 该 generation 发布了这个 key 的物品栏图标，字节由 `input_sha256` 唯一确定 | `store/catalog_generation_repo.go:206-228` |
| `missing` | 该 generation 尝试渲染过这个 key 的图标并失败，`reason` 是当时记录的原因 | `store/catalog_generation_repo.go:229-241` |
| `none` | 该 generation 没有这个 key 的任何图标行：从未尝试（最常见是没有可渲染的 item 模型） | 没有行就是没有 |

**`none` 不等于「不支持」也不等于「失败」。** 判定条件是 `IconStatus=='missing' && IconReason!=""`：一个没有原因的 missing 只可能来自手工夹具而不是渲染器，把它写成行只会让「未记录」伪装成「记录了一个没有原因的失败」，所以它继续读作 `none`。旧客户端在兼容表里看到的逐物品标签（`runtime_generated_model`、`dynamic`、`failed`）不经过渲染器判定，**不属于任何 generation 的不可变事实**，不会出现在这个字段里。

`reason` 是**开放字符串而不是枚举**，因为它的取值来自渲染器：今天是 `missing_texture`、`requires_tint`、`unsupported_rotation`、`unsupported_model`（`internal/service/item_icon_render.go:87,96,140,233`、`item_model_resources.go:412,427,430`），渲染器以后新增一种判定就多发一种词，读取端口原样转发，不需要改契约。需要显式改契约的只有 `status`：zod 只允许上面三个值，服务层把意外状态照原样转发（`service/catalog_resource_detail.go`），未知状态会在客户端边界让整个读取失败，而不是被猜成某个接近的值。

`input_sha256` 是有意的：调用方可以把它并进图标 URL 或缓存键，即使将来字节读取换了路径，同一 generation 的同一图标仍然可寻址、可验证。下面那个字节端点兑现了这句话——它的 `ETag` 就是这个值。

## GET /api/packs/{packId}/catalog/resources/{keyId}/icon

把「这个 key 的图标状态」变成「这个 key 在这一代的图标字节」。它是本文唯一返回非 JSON 的端点。

| 参数 | 语义与限制 |
|---|---|
| keyId | 路径段，与详情端点同一套校验：1—256 字符、不含 NUL、合法 UTF-8；`{keyId}` 不匹配斜杠 |
| generation | 可省略；省略取当前版本，指定则钉住该版本 |

响应是图标本体，没有信封：

| 响应头 | 取值 |
|---|---|
| Content-Type | 该 generation 记录的 `catalog_icons.mime`，今天是 `image/png` |
| X-Content-Type-Options | `nosniff`：字节是磁盘上的历史内容，不让浏览器猜类型 |
| ETag | `"<file_objects.sha256>"`，即状态读取里的 `inputSha256` |
| Cache-Control | 带 `generation` 时 `private, max-age=31536000, immutable`；省略时 `private, no-store` |

`immutable` 只在钉版本时给出：一个 generation 的图标行写完就不再改，所以 `keyId + generation` 对应的字节永久不变；省略 `generation` 的请求跟随当前版本，下一次重建就会换内容，不可缓存。本轮**不实现** `If-None-Match`/304 条件请求：命中 `immutable` 的客户端不会再发请求，没命中时重复取 200 的代价是一张固定尺寸的小 PNG，加一层条件请求只会多一条没有测试价值的分支。

### 一个 key 为什么没有字节：四种事实互不等价

| HTTP | error_code | 这一代的真实情况 | 判定依据 |
|---|---|---|---|
| 404 | catalog_key_not_found | 这个 generation 没发布过这个 key | 探测 `catalog_query_entries` 该代行数 |
| 404 | icon_not_recorded | key 在，但没有任何 `catalog_icons` 行（从未尝试渲染） | 行不存在 |
| 404 | icon_failed | 尝试过并失败，行带 `reason`，字节列 NULL | `status<>'ready'` |
| 404 | icon_bytes_unrecorded | 行是 `ready`，但这一代没登记字节的落点 | `sha1` 或 `location` 为空 |
| 409 | icon_blob_unavailable | 登记了落点，本机文件已不在 | `blobstore.Open` 失败 |
| 409 | icon_blob_corrupt | 文件在，但长度或 SHA-256 与记录不符；或记录的落点不是合法地址 | 出图前逐字节校验 |

`icon_bytes_unrecorded` 是**历史事实而不是损坏**：图标字节接进发布流程之前的每一代都是这个形状——它们记录了状态与 `input_sha256`，却没有 `file_locations` 行。客户端必须把它与 `icon_failed` 分开措辞：前者是「这个版本没存字节」，后者是「这个图标渲染失败」，两者都不等于「这个物品没有图标」。同理，`catalog_key_not_found` 说的是版本，不是图标。

### 字节的写入顺序与预算

- `service/catalog_icon_bytes.go` 的 `recordIconBlobs` 在 `rebuildItemCatalog` 里、**发布 generation 之前**运行：把每个渲染结果写进 `<dataDir>/blobs/<sha1[:2]>/<sha1>`，回填 `CatalogIcon.SHA1/Location`，发布器随后经 `registerScopedFile` 落成 `file_objects` 与一条 `availability='available'` 的 `file_locations`（`store/catalog_generation_repo.go:215`）。顺序是刻意的：先有可读副本，后有指向它的行；反过来只会得到无法服务的行。
- 落点的形式由 `blobstore.Store.Location(digest)` 单独提供，调用方不再自己拼路径；`Put/Open/Remove` 与它读同一个形状，且都在拼路径前校验 `^[0-9a-f]{40}$`，所以从库里读出的坏值不会变成越界路径。
- 单个图标超过 1 MiB 时**不登记落点**，只在任务 `warnings` 里说明并继续发布，这一代该 key 读作 `icon_bytes_unrecorded`。渲染器产出固定尺寸的小 PNG，超过上限意味着写入方错了而不是图标大。
- 内容寻址用 SHA-1，完整性判定用 SHA-256：前者只为去重与落点（与 git 同样的理由），后者每次出图前对新算的摘要与 `file_objects.sha256` 比对，不一致就是 `icon_blob_corrupt`。可信指纹只有 SHA-256。
- 字节读取发生在读事务之外（打开的是本机文件），但这不破坏版本一致性：事务内取到的 `sha256/size_bytes` 就是那一代发布的事实，出图的字节必须逐字节等于它，否则宁可 409。
- `file_locations.availability` 只是某一次核验留下的观察值，读取**不信它**：本端点每次都按本代记录的 `sha256` 与长度重算再比对，相符就出图、不符就 409 `icon_blob_corrupt`。所以一个被标成 `missing` 或 `corrupt` 的行既不会让好字节被拒绝，也不会让坏字节被放行；被核验过的事实只有该行记录的指纹配得上文件本身。多落点行按 `available → missing → corrupt` 取第一条，当前一代一个图标只有一个落点。
- 发布失败或换代留下的孤立 blob 不在本轮回收（GC 属 FS-07/H07）：它们不被任何行引用，也不影响读取。

本轮没有调用者。工作台仍用 `GET /api/packs/{packId}/catalog/icon?itemId=`（旧兼容表的 BLOB，按 `(pack_id,item_id)` 取，不带 generation），把它换成本端点属于 H04 的页面接线。

## 一致性与预算

每个端点在**一个 WAL 读事务**内解析 generation 并读完全部行，因此 `generation/stale/completeness` 与名称、关系、图标状态来自同一快照。跨请求不保证同版本：调用方必须显式带上页面响应里的 `generation` 才能把详情页钉在同一版本上，这是 H03 缓存键的前提（键至少包含 pack、generation、locale、keyId 或完整 ID 集合）。

响应上限分两类，触发点不同，不能混为一句「超限返回 400」：

- **输入预算**在读库之前校验，失败返回 400 `invalid_argument`：`ids` 去重后 ≤ 200 条、整个参数 ≤ 65536 字节、每条 ID 匹配 `^[a-z0-9_.-]+:[a-z0-9_./-]+$`、`keyId` ≤ 256 字符、locale 与 `kind/registry` 合法。这些校验在 generation 未建立时同样先执行，所以坏参数不会伪装成 409。
- **扫描行数**不另设阈值：`/catalog/names` 每请求 ID 至多一行（论证见上方 `content_keys` 唯一约束），`/catalog/resources/{keyId}` 按主键取一行；唯一仍可能超出请求长度的输入是详情页的关系行，它沿用列表页的 10000 行预算，超了返回 413 `catalog_query_too_large` 而不是 400。

因此 `resolved` 与 `missing` 合计恒等于去重后的请求数，`/catalog/names` 的响应规模由调用方自己决定。所有 JSON 响应带 `Cache-Control: private, no-store`；图标字节端点是唯一例外，它的缓存随 `generation` 是否钉住而不同，见该小节。

本轮没有页面调用者：`src/api/catalogDetail.ts` 只交付边界与夹具契约测试，工作台仍走原有列表/definition 路径与旧 `/catalog/icon?itemId=` 取图，等 H04/H05 的详情页与预览确定要显示哪些字段后再接入，避免先造出无消费者的调用。

## 错误语义

复用项目错误信封与 request-id，取值与 [统计与搜索辅助契约](catalog-metadata.md) 相同：

| HTTP | error_code | 条件 |
|---|---|---|
| 400 | invalid_argument | 非法 keyId/locale/ID、空 `ids`、超过 200 条、超过字节预算、坏 `kind`/`registry` |
| 404 | pack_not_found | 包不存在 |
| 404 | catalog_key_not_found | 该 generation 没有这个 keyId（不回退到别的 generation，也不改查最新目录） |
| 409 | catalog_not_built | 没有已发布目录 |
| 409 | catalog_query_not_built | 该 generation 缺少当前查询投影，需显式重建 |
| 409 | catalog_cursor_conflict | 指定版本不存在、未就绪或状态不是 ready/superseded |
| 413 | catalog_query_too_large | 关系行数超预算 |

`missing` 里的 ID 不是错误，正常 200 返回。批量解析部分命中不返回部分失败的 5xx，也不退回下载旧全目录。

上表针对 JSON 端点。图标字节端点复用同一个错误信封与 request-id，但多出只有它会给的取值：404 的 `icon_not_recorded`/`icon_failed`/`icon_bytes_unrecorded` 与 409 的 `icon_blob_unavailable`/`icon_blob_corrupt`，逐条含义见该小节表格。它只在 200 时不是 JSON，出错时仍然是信封。

## 已知缺口（H02 剩余部分，不在本轮）

第 1 条已在 2026-10-10 23:35:01 修订中闭合，原文保留在下面，因为它记着这次必须区分哪些事实；编号不重排，其他文档按编号引用。第 2 条仍是缺口。

1. **固定版本的图标字节——已闭合。** 闭合前的记录如下：发布器把渲染结果算出 SHA-256 并登记 `file_objects` 元数据行，但**从不写字节**：`registerScopedFile`（`store/pack_scoped_repo.go:196-213`）只登记 `file_objects`/`file_locations`，调用处不传 `Location`，因此 `catalog_icons.file_id` 目前指向一个没有 `file_locations` 行、也没有内容寻址文件的对象。字节只存在于旧兼容表 `pack_catalog_item_icons` 的 BLOB 列（0013/0025），那张表按 `(pack_id, item_id)` 主键、无 generation。要按 generation 出图，必须让发布器把字节写入内容寻址存储并登记 location；已发布过的旧 generation 之后仍没有字节，读取端口要能区分「这个版本没记录字节」与「这个 key 没有图标」，不能对旧 generation 假装成功——闭合后这两句分别由 `icon_bytes_unrecorded` 与 `icon_not_recorded` 承担，旧 generation 不会因为新代码而假装出图，也不会被说成没有图标。
2. 标签替代成员的有界分页、`viaTag` 匹配证据的显式返回、未结构化提及与确定输入的分开查询：本项目前只落了 `mention` 角色在投影里（`catalog_query_recipe_refs.role` CHECK 含 `mention`），读取端口尚未把它与 `input/output` 分开展示。有界分页与 `viaTag` 证据已在 `/catalog/tag-members` 落地，剩下的只有 mention 与确定输入/输出的分离展示，以及「某个成员被哪些标签包含」的反向游标。

## 图标状态的历史不对称

失败行是这一轮才由发布器写出的，**它不会回填旧 generation**：本轮之前发布的 generation，对渲染失败的 key 没有行，因此仍读作 `none`。这不是缺陷掩盖——`none` 与 `missing` 都告诉调用方「这里没有可显示的图标」，只有措辞不同；而一代一代的图标事实本来就必须重新发布才会变。任何把 `none` 当成「不支持」或「失败」的展示都必须等新的 generation，读取端口不会替旧版本编原因。

字节一侧的不对称更宽：**本轮之前发布的每一代**都有 `ready` 行和 `input_sha256`，却都没有 `file_locations` 行，图标字节端点对它们一律 404 `icon_bytes_unrecorded`。这不是丢数据——那些字节从没被写进内容寻址存储（它们只存在于旧兼容表 `pack_catalog_item_icons` 的 BLOB 列），也不是坏数据——重建一代就会登记落点。因此页面切到本端点之后，旧版本的缩略图要么按「这个版本没存字节」措辞，要么引导重建；不能显示破图，更不能把旧兼容表里按 `(pack_id,item_id)` 存的字节冒充某个 generation 的输出——那正是本端点要避免的混合版本。

## 证据与回归入口

| 层 | 位置 |
|---|---|
| store | `apps/server/internal/store/catalog_query_detail.go`、`catalog_query_detail_test.go`（含 `TestCatalogGenerationRecordsIconFailureReasons`：成功行、失败行、无行三种状态在两个读取端口逐字段一致） |
| 发布器 | `apps/server/internal/store/catalog_generation_repo.go:206-241`、`:215`（图标字节落点）、`:282` |
| 内容寻址存储 | `apps/server/internal/blobstore/blobstore.go`（`Location` 是落点形式的唯一来源，`Put/Open/Remove` 共用同一校验）、`blobstore_test.go` 的 `TestLocationRecordsThePathPutWrites` |
| store 字节读取 | `apps/server/internal/store/catalog_query_icon_file.go`、`catalog_query_icon_file_test.go`（`TestCatalogIconFileReadReportsTheBlobItsOwnGenerationRecorded` 钉住「本代登记的地址不跟随当前版本」；`TestCatalogIconFileReadDistinguishesNoBytesFromNoIcon` 钉住无行与非 ready 行不互换） |
| service 字节 | `apps/server/internal/service/catalog_icon_bytes.go`、`catalog_icon_bytes_test.go`（写入先于发布、超限只警告不登记、四种无字节事实与两种完整性冲突各自独立） |
| service | `apps/server/internal/service/catalog_resource_detail.go`、`catalog_tag_members_test.go`（`TestCatalogIconStatusReportsOnlyPublishedFacts` 锁定 DTO 字段顺序与各状态负载） |
| HTTP | `apps/server/internal/httpapi/routes_catalog.go`、`catalog_query_test.go`、`catalog_resource_detail_test.go`、`catalog_icon_bytes_test.go`（200 的头与字节、钉版本与跟随当前版本的缓存差异、四种 404 与两种 409 的逐条映射） |
| 前端边界 | `apps/web3/src/api/catalogDetail.ts`、`apps/web3/tests/catalog-detail-contract.test.mjs` |
| HTTP 夹具 | `apps/web3/src/api/fixtures/catalog-resource-detail.json`、`catalog-tag-members.json`（由 `catalog_resource_detail_test.go`/`catalog_tag_members_test.go` 的 `recordWeb3Fixture` 在 `MPACK_RECORD_WEB3_FIXTURES=1` 下从实时响应重写；其余运行只做逐字段比对，夹具无法手工编造） |

核心不变量由测试锁定：同一 generation 的页面行与详情响应逐字段相等；批量名称的回退结果与页面结果一致；`none` 状态只由「没有 `catalog_icons` 行」推导，`missing` 只由带原因的行推导，且 `missing` 行不得携带任何字节事实；指定 generation 缺 key 时 404，不读最新目录。图标字节一侧另有三条：字节的写入必须在发布之前完成，出图前必须把长度与 SHA-256 跟本代记录逐字节比对，而「本代没这个 key」「本代没有图标行」「本代渲染失败」「本代没登记落点」四件事必须给出四个不同的码，任何合并都会让客户端说谎。
