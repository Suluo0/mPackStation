# 原包目录、原始字节与渐进搜索索引

状态：2026-10-27 已接入正式 service/httpapi 和 web3；不要求语义解析完成。

这里的来源是当前整合包选中的模组与 Minecraft JAR。项目覆盖文件继续使用 project-files 契约。文件访问不隐式下载、不修改原 JAR、不创建解析记录，不把路径或模型解释成已注册游戏物品。

| 方法 | 路径（均以 `/api/packs/{packId}` 开头） | 语义 |
|---|---|---|
| GET | `/mods/{modId}/archive` | 单层原始目录；`path`、`limit=1..100`、`cursor`、`revision` |
| GET | `/mods/{modId}/archive/file` | `path` 指定的原始字节；可传 `revision`，返回 ETag、附件下载与 no-store |
| GET | `/mods/{modId}/archive/preview` | 原文件预览；文本原样保留，支持常见光栅图；超过 1MiB 提示下载 |
| GET | `/mods/{modId}/archive/recipes` | 单一来源的静态配方查询；`q`、`limit=1..100`、`cursor`、`revision` |
| POST | `/archive/index` | JSON `{source:"",path:""}`：全包后台索引、空闲时优先补齐指定来源，或指定文件索引；202 |
| GET | `/archive/search` | `source`、`q`、`kind`、`limit=1..100`；已就绪结果及 ready/pending/failed/complete |

目录响应是 `{items:[{path,name,directory,ambiguous}],next_cursor,total,revision}`。后续页必须携带初页 revision。搜索每条结果包含稳定来源 ID、原始路径和归档 revision；用它读取字节，不使用解析行 ID。指定来源搜索的 complete 只描述该来源。

## 单模组静态配方

`modId` 是当前整合包的成员 ID。此查询读取选中 JAR 中 `data/<namespace>/recipe/` 或 `data/<namespace>/recipes/` 的唯一 JSON 路径。禁用及移除的成员返回 `404 archive_not_found`。Minecraft 使用本地对应版本的客户端 JAR。该接口无需打开 `main.midx`、提交解析任务或等待目录发布。返回的是所选来源的静态定义，覆盖优先级、加载条件和运行时生成配方由整合包目录另行处理。

`q` 忽略大小写并支持子串，最多 512 字节。空查询或精确的成员 ID、模组 ID、平台项目 ID、显示名列出该来源的配方。精确配方 ID、源内相对配方键或完整 JAR 路径先返回，后续页可继续查看其余 ID/路径以及配方类型、已识别材料/产物 ID 的匹配。自定义或部分识别的定义也允许匹配原文中的带命名空间 ID；原文提及本身没有槽位关系含义。

响应为 `{source,revision,items,next_cursor}`。每条结果为 `{source,id,kind:"recipe",path,nameEn,nameZh,revision,type,parseStatus}`。名称字段预留为字符串，目前使用 ID 展示，`parseStatus` 取 `parsed`、`partial`、`unsupported` 或 `invalid`。打开结果时用返回的 `source`、`path`、`revision` 请求原始文件预览。续页保持相同 `q` 并携带返回的 `next_cursor` 与 `revision`，此处 revision 是 JAR 的 SHA-256。`next_cursor:null` 表示扫描到末尾；分页没有总数。

每个请求最多处理 4,000 个配方正文或 64 MiB 的解压字节。到达分页预算时，`items` 即使为空仍可携带有效续页游标。超出单文件 16 MiB 或解析限制返回 `422 archive_unavailable`。服务最多同时执行两个单模组扫描，繁忙时返回 `503 archive_busy`。已失效的归档版本返回 `409 archive_changed`。

[真实 Go 响应 fixture](../../../apps/web3/src/api/fixtures/archiveRecipes.json)

## 渐进归档索引

索引覆盖原归档所有唯一的普通文件，包括 assets/data、模组元数据、class、许可证与二进制。资源正文仍留在 JAR；仅名称辅助信息读取常规语言 JSON。非 JSON 或未知格式不妨碍原字节访问。索引目录段、按需单文件段及全来源段共用一个 main.midx；已完成单文件段直接被主段引用。

搜索索引延迟加载：列目录和读原文件不等待索引加载、恢复或构建；搜索索引损坏不能阻断原文件访问。原文读取不使用编辑缓冲或 SQL 正文副本。

错误：非法路径/limit/无 revision 的后续页 400；来源或条目不存在 404；revision 不匹配、观察到输入替换为 `409 archive_changed`；重复路径精确读取为 `409 archive_ambiguous_path`；资源预算或归档无效为 `422 archive_unavailable`；所有驻留包均被使用时为 `503 archive_busy`。响应不泄漏磁盘绝对路径。

最多同时驻留两个包，前台原文件访问和后台补索引使用独立的归档会话池，每池最多八个会话。索引单段上限为 128 MiB，容器和累计解压数据上限均为 512 MiB，单文件读取上限为 32 MiB。写入新段时会压缩可节省空间的内容，已有段继续复用。过期段回收和进程总堆预算仍待完成。来源变化后，旧定位失效，读取新文件需要与已选来源的摘要一致。[压缩与重开实测](../tests/archive-index-and-recipe-overrides-2026-12-08.md)

验证：[正式接入报告](../tests/archive-index-production-2026-10-27.md)、[真实 Go 响应 fixture](../../../apps/web3/src/api/fixtures/archive.json)。

## 前台活动与整包索引

- `POST /api/index-activity` 无请求体，返回 `204`。页面可在输入尚未发出查询时通知服务端。原文件目录、读取和实际查询也会记录前台活动。
- 整包 `GET /archive/search` 返回当前可用的索引命中及覆盖状态，并安排尚未索引的来源在后台继续。使用 `poll=1` 查询渐进结果时不延长空闲窗口。没有搜索词的状态读取同样不延长窗口。
- 前台访问结束后满四秒才开始或继续全包原文件索引。完成的来源继续复用，轮询不重试失败来源。显式 `POST /archive/index` 可重试失败来源。

指定来源且对应分段尚未就绪时，GET 先按原 JAR 文件路径、资源 ID 和种类返回结果，`complete=false` 表示名称和拼音命中仍可能补齐。返回的来源修订可立即按路径读取原文。已存分段经单来源校验后直接使用。
