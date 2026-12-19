> **2026-12-19 挂载版本**　成员与反查由同一个内存快照解析。只返回可确认成员。图标的三态及按需处理见[资源详情](catalog-resource-detail.md)。历史 SQL 发布和行存储说明只适用于旧版本。

# 固定版本的标签成员分页与匹配证据契约

2026-12-12 补充。已验证 Minecraft 1.21.1、NeoForge 和启用的 KubeJS 2101 时，工程内 `kubejs/data/<命名空间>/tags/item/` 的生效顺序晚于模组内的标签。并列层级只有纯追加可以合并。同层替换、删除、未确认的加载顺序及未知条件继续保留不确定性。定义查询仍返回工程中的实际路径。[实机对照](../tests/workbench-local-2026-12-12.md)

记录时间：2026-10-10 20:31:40；修订 2026-10-10 21:04：补齐成员行的定义身份字段、写清游标的绑定范围与不静默跨版本的规则，并把 service 层契约测试列入回归入口；修订 2026-10-10 22:45：成员图标随 `/catalog/names` 扩为三态（`ready`/`missing`/`none`，见[固定版本的资源摘要、批量名称与图标状态契约](catalog-resource-detail.md)「图标状态的真实含义」），本端点依旧一条都不写，失败行由发布器在新 generation 里写入。本机时区：Asia/Hong_Kong。分支：`DEV_2610-WK2`。核对 HEAD：`e683b07db64bce838964451e31f8267a0db4f3db`。

关联：[固定版本的资源摘要、批量名称与图标状态契约](catalog-resource-detail.md)、[分页查询契约](catalog-resources.md)、[统计与搜索辅助契约](catalog-metadata.md)、[完整方案](../architecture/backend-project-filesystem.md)、[接力手册 H02](../architecture/resourcefs-agent-playbook.md)。本文是 H02 的第二段（标签替代成员的有界读取与 `viaTag` 匹配证据），交付不等于 H02 验收通过。

## 调用边界

一个只读端点走 `httpapi → service → store`，数据源是已发布查询投影与 `catalog_tag_members`/`catalog_tag_member_evidence`（migration 0015），成员行的显示名/图标沿用与列表页、详情页同一份 SQL 列与 JOIN（`catalogQueryDisplayColumns()/catalogQueryDisplayFrom()`）。本轮不新增 migration、不改 `catalog_generations.query_version` 取值、不加依赖、不扩展 `modules/resourcefs` 公开契约，也不写任何表。

不读定义正文、不下载全目录、不把标签的全部成员装进 Go 内存：成员先按完整集合计数（仅当请求 `total=1`）再分页，证据只为**本页成员**读取。

`/catalog/tag-suggestions` 给的是标签 key 与其成员数量；本端点回答「这个版本这个标签里具体是哪些成员、凭什么算成员」。预览与配方视图需要成员名称与图标状态时读这里，不得为便利重建全量 `tagById`/`itemById` Maps。

## GET /api/packs/{packId}/catalog/tag-members

| 参数 | 语义与限制 |
|---|---|
| tagKeyId | 必填；标签在该 generation 内的 key ID（来自 `/catalog/tag-suggestions` 的 `keyId`）。1—256 字符、不含 NUL |
| generation | 可省略；省略取当前版本。指定版本必须已发布且查询投影就绪 |
| locale | 与 `/catalog/resources` 同一规则：格式 `[a-z]{2,3}_[a-z0-9]{2,8}`，省略取 `zh_cn` |
| limit | 1—200，默认 50 |
| cursor | 不透明游标，绑定 pack、tagKeyId、limit 与 generation；条件变了必须重新取第一页 |
| total | `0`（默认）或 `1`；`1` 时在同一事务内统计完整成员数 |

```typescript
type CatalogTagMemberEvidence = {
  definitionId: string;      // 产生这条成员关系的定义行
  definitionPath: string;    // 该定义在来源归档中的路径，可能为空串
  sourceId: string;
  sourceName: string;
  entryOrdinal: number;      // 定义内条目序号
  nestedPath: string;        // JSON 数组路径，当前发布器恒写 '[]'
};

type CatalogTagMember = {
  keyId: string;             // 成员自己的 key
  id: string;                // MC 资源 ID
  kind: string;
  registry: string;
  displayName: string;
  resolvedLocale: string;    // '' 表示按 ID 显示
  type: string;
  availability: string;
  sourceId: string;
  sourceName: string;
  definitionId: string;      // 成员自己的定义身份，与列表页同一份投影
  definitionPath: string;
  certainty: 'confirmed' | 'possible';
  icon: CatalogIconStatus;   // 与 /catalog/names 同一语义：ready / missing（带发布器记录的原因）/ none
  evidence: CatalogTagMemberEvidence[];
  evidenceTruncated: boolean;
};

type CatalogTagMemberPage = {
  generation: string;
  stale: boolean;
  completeness: 'complete' | 'partial' | 'unresolved';
  locale: string;
  tagKeyId: string;
  tagId: string;
  kind: string;
  registry: string;
  limit: number;
  nextCursor: string;        // '' 表示没有下一页
  total?: number;            // 仅 total=1 时出现
  members: CatalogTagMember[];
};
```

成员行有意**不带 `relations` 字段**：列表页的 `relations` 是该 key 自己的关系证据，本读取端口从不加载它。若这里返回一个恒为空数组的同名字段，前端会把它读成「这个成员没有关系」，而真实语义是「本次没有问」。要成员的关系证据就按成员的 `keyId` 走 `/catalog/resources/{keyId}`。除这一个差别外，显示字段与 `/catalog/resources` 的摘要行、`/catalog/resources/{keyId}` 的详情行逐字段相等，这一条由三层测试共同锁住（同一份 SQL 投影、service 层比对 DTO key 集、HTTP 层比对 live 响应）。

`keyId` 与资源 ID 再次分开：请求参数只接受 `tagKeyId`，**不按标签 ID 猜最新 key**，也不在本 generation 找不到时改查别的版本或最新目录。

排序为成员行的 `sort_key` 升序、`key_id` 升序，与 `/catalog/resources` 默认排序同一套发布期排序键，因此同一标签的成员顺序与目录列表一致、不随 SQLite 计划漂移。游标携带上一页最后一行的 `(sort_key, key_id)`，用行构造比较翻页，不用 `OFFSET`，也不逐页拉取后丢弃。

游标的范围指纹是 `sha256(pack, tagKeyId, limit)`，因此**别的包发来的游标、换 `limit` 或换标签后的游标都是 400 `invalid_argument`**（这是坏输入，不是版本冲突）。generation 走另一条路：游标里带着签发它的版本，若该版本已不是当前版本，即使请求方省掉 `generation` 参数也返回 409 `catalog_cursor_conflict`——旧游标不得在对新目录的翻页里被静默接受，否则调用方会把两个版本的行为拼成一页。要继续翻页必须显式带上旧 `generation`（响应里 `stale` 为 `true`），或者重新取第一页。

## 匹配证据的真实含义

`catalog_tag_member_evidence` 由发布器在标签定义解析阶段写入：一条成员关系一行，`INSERT OR IGNORE`，`definition_id` 是产生该成员的标签定义，`entry_ordinal` 恒写 0、`nested_path` 保持默认 `'[]'`（`store/catalog_generation_repo.go:191-196`）。只有当标签来自真实定义文件时才写证据行，所以：

- **有证据**：能指出「哪个来源的哪个定义文件、哪个条目」把该成员放进该标签，调用方可直接展示并可继续用 `/catalog/definition` 读那份原文。
- **无证据（`evidence` 为空数组）**：该 generation 记录了成员关系但没有对应定义证据，典型来源是发布器为标签成员补建的引用条目（`ensureEntry`）。这是事实，不是失败，也不是「还没加载」。

本轮**不伪造**嵌套路径或多条目证据：`nestedPath` 与 `entryOrdinal` 原样转发发布器写入的值，当前生产写入恒为 `'[]'`/`0`，因此不能声称支持 `values[*].items` 这类深层标签。深层嵌套证据需要解析器与发布器一并补，属已知缺口。

每个成员最多返回 4 条证据，被丢弃的第 5 条起才置 `evidenceTruncated=true`；恰好 4 条且没有更多时该标记为 `false`，那是完整列表而不是被裁剪的结果，调用方不得据此显示「证据不全」。一次请求的证据行总量受 1000 行上限，超限整次返回 413 `catalog_query_too_large`，不返回部分结果，也不返回一份「有些成员有证据、有些看着没有」的页。

`certainty` 由 `catalog_tag_members` 的 CHECK 允许 `confirmed`/`possible`，而当前发布器只写 `confirmed`（同文件 188 行）。本端点按行原样转发该值，**不提供 `certainty` 过滤参数**：一个只能返回空页或全页的开关不是能力。将来发布器若写出 `possible`，读取端口无需改动即可转发，前端 zod 会拒绝未知取值而不是改名重标。

## 一致性与预算

端点在**一个 WAL 读事务**内解析 generation、读完成员页与本页证据，因此 `generation/stale/completeness`、显示名、图标状态与证据来自同一快照。跨请求不保证同版本：调用方必须显式带上上一页响应里的 `generation` 才能把翻页钉在同一版本，这是 H03 缓存键的前提（键至少包含 pack、generation、locale、tagKeyId 与 limit）。

输入校验在读库之前完成，坏参数返回 400 而不是 409：`tagKeyId` 非空且 ≤256 字符、不含 NUL、是合法 UTF-8；`limit` 在 1—200；`cursor` ≤65536 字符且能解码、版本与绑定条件相符；`total` 只能是 0 或 1。空成员集合返回正常 200 与空数组，`nextCursor` 为 `''`。所有 JSON 响应带 `Cache-Control: private, no-store`。

## 错误语义

复用项目错误信封与 request-id，取值与相邻契约相同：

| HTTP | error_code | 条件 |
|---|---|---|
| 400 | invalid_argument | 非法 `tagKeyId`/locale/`limit`/`total`，或游标无法解码、超过 65536 字符、来自别的包/别的标签/别的 `limit` |
| 404 | pack_not_found | 包不存在 |
| 404 | catalog_key_not_found | 该 generation 没有这个标签 keyId，或该 key 不是标签行 |
| 409 | catalog_not_built | 没有已发布目录 |
| 409 | catalog_query_not_built | 该 generation 缺少当前查询投影 |
| 409 | catalog_cursor_conflict | 指定版本不存在/未就绪，或游标签发自另一个 generation（含省略 `generation` 的读取） |
| 413 | catalog_query_too_large | 本页证据行总数超预算 |

「该 key 不是标签」与「该 key 不存在」都返回 404 `catalog_key_not_found`：读取端口不通过错误码泄露其它 kind 的存在性，调用方应从 `/catalog/tag-suggestions` 拿 `keyId`。

## 已知缺口（不在本轮）

1. 深层嵌套标签的逐成员证据（`nested_path` 真实路径与多条目 `entry_ordinal`）需要解析器与发布器改造，读取端口只转发已有事实。
2. 标签成员的计数与成员集合目前分属两个端点（`/catalog/tag-suggestions` 的 `members` 与本端点的 `total`）。前者的 SQL 带 `tm.certainty='confirmed'`，后者统计该标签在本 generation 的**全部**成员行，因此两个数字今天必然相等（发布器只写 `confirmed`），但语义不同：将来若发布器写出 `possible` 行，`members` 不含它们而本端点含。这是有意保留的差异并已在此写明，调用方若要「与标签建议一致的数」必须自行按 `certainty` 过滤返回行，而不是假定两个端点口径永久相同。
3. 「某成员属于哪些标签」的反向分页在查询侧已有 `relation` 统计入口，但未与本端点共用游标格式，属 H03 统一缓存/请求层时一并整理。

## 证据与回归入口

| 层 | 位置 |
|---|---|
| store | `apps/server/internal/store/catalog_query_tag_members.go`、`catalog_query_tag_members_test.go` |
| service | `apps/server/internal/service/catalog_tag_members.go`、`catalog_tag_members_test.go` |
| HTTP | `apps/server/internal/httpapi/routes_catalog.go`、`catalog_tag_members_test.go` |
| 前端边界 | `apps/web3/src/api/catalogTagMembers.ts`、`apps/web3/tests/catalog-tag-members-contract.test.mjs` |
| HTTP 夹具 | `apps/web3/src/api/fixtures/catalog-tag-members.json`（由 `apps/server/internal/httpapi/catalog_tag_members_test.go` 的 `recordWeb3Fixture` 在 `MPACK_RECORD_WEB3_FIXTURES=1` 下重写，其余运行逐字段比对） |

夹具由 HTTP 层测试从 live 响应逐字段录制（仅代换 generation 与游标），所以 `apps/web3/tests/catalog-tag-members-contract.test.mjs` 判的是真实服务端响应体，不是手写样例。该夹具里两条标签都是目录侧标签，本 generation 没有定义证据行，因此录制体的 `evidence` 恒为 `[]`；由发布器真正写入的证据行（定义路径、来源名、条目序号、嵌套路径的原样转发）在 store 层用真实解析链路（`PublishFile` 写出 `Kind:'tag'` 定义 → `winners` → `catalog_tag_member_evidence`）读回并断言，前端对有证据的行按其字段契约校验。
