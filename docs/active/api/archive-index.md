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
| GET | `/archive/recipe-relations` | `item`、`role=input\|output`、`limit=1..100`、`poll=1`、`cursor`；按物品查看归档静态配方 |
| GET | `/archive/search` | `source`、`q`、`kind`、`limit=1..100`；已就绪结果及 ready/pending/failed/complete |

目录响应是 `{items:[{path,name,directory,ambiguous}],next_cursor,total,revision}`。后续页必须携带初页 revision。搜索每条结果包含稳定来源 ID、原始路径和归档 revision；用它读取字节，不使用解析行 ID。指定来源搜索的 complete 只描述该来源。

## 单模组静态配方

`modId` 是当前整合包的成员 ID。此查询读取选中 JAR 中 `data/<namespace>/recipe/` 或 `data/<namespace>/recipes/` 的唯一 JSON 路径。禁用及移除的成员返回 `404 archive_not_found`。Minecraft 使用本地对应版本的客户端 JAR。该接口无需打开 `main.midx`、提交解析任务或等待目录发布。返回的是所选来源的静态定义，覆盖优先级、加载条件和运行时生成配方由整合包目录另行处理。

`q` 忽略大小写并支持子串，最多 512 字节。空查询或精确的成员 ID、模组 ID、平台项目 ID、显示名列出该来源的配方。精确配方 ID、源内相对配方键或完整 JAR 路径先返回，后续页可继续查看其余 ID/路径以及配方类型、已识别材料/产物 ID 的匹配。自定义或部分识别的定义也允许匹配原文中的带命名空间 ID；原文提及本身没有槽位关系含义。

响应为 `{source,revision,items,next_cursor}`。每条结果为 `{source,id,kind:"recipe",path,nameEn,nameZh,revision,type,parseStatus}`。名称字段预留为字符串，目前使用 ID 展示，`parseStatus` 取 `parsed`、`partial`、`unsupported` 或 `invalid`。打开结果时用返回的 `source`、`path`、`revision` 请求原始文件预览。续页保持相同 `q` 并携带返回的 `next_cursor` 与 `revision`，此处 revision 是 JAR 的 SHA-256。`next_cursor:null` 表示扫描到末尾；分页没有总数。

每个请求最多处理 4,000 个配方正文或 64 MiB 的解压字节。到达分页预算时，`items` 即使为空仍可携带有效续页游标。超出单文件 16 MiB 或解析限制返回 `422 archive_unavailable`。服务最多同时执行两个单模组扫描，繁忙时返回 `503 archive_busy`。已失效的归档版本返回 `409 archive_changed`。

[真实 Go 响应 fixture](../../../apps/web3/src/api/fixtures/archiveRecipes.json)

## 整包物品配方关系

`item` 接受最多 512 字节的精确 `namespace:id`。`role=output` 查询静态产出，`role=input` 查询静态用途。输入也能用 URL 编码的 `#namespace:id` 查询显式标签引用。普通物品用途先返回直接引用。所有来源就绪后，补充由当前选中归档的静态物品标签能够解析到的标签用途，包括可解析的嵌套标签。遇到覆盖、移除和无法确定的标签定义时保留直接结果。结果反映原包定义中的静态声明，加载条件、游戏内覆盖和运行时生成需要在游戏内确认。未支持布局和无效定义没有可查询的槽位。AE2 石英切割的已知材料列表及产出字段同样可查。

响应沿用 `{revision,complete,ready,pending,failed,items,total}`。原始定位保留 `source`、`path` 及该 JAR 的 SHA-256 `revision`，同一个配方文件的多槽命中合并。来源正在补齐时，`total` 统计此时可显示的结果，可能继续变化。来源失败时，`failed` 报告对应来源，其他已读取来源继续可查。全部来源就绪时 `complete=true`。`poll=1` 获取新结果且不延长后台等待窗口。

结果按来源 ID、归档路径排序，每页默认 30 条。没有待处理来源且存在后续结果时返回 `next_cursor`。续页带相同 `item`、`role` 和返回的 `cursor`，`total` 保持全结果计数。游标绑定当前来源选择及验证过的归档修订。查询或来源改变后旧游标返回 `409 archive_changed`，格式有误返回 400。

首次主动查询产出时，如果对应命名空间的分段还未就绪，会在该选中 JAR 内核对同名路径 `data/<namespace>/recipe/<id>.json` 和 `data/<namespace>/recipes/<id>.json`。每份正文最多读取 1 MiB，只有解析出的实际产出 ID 相符才立即返回。这个来源仍显示待准备，轮询会保留已验证的原文定位，再以完成后去重的结果为准。其他路径及跨来源命中由空闲索引继续找全。

关系索引只在请求该入口时启动。它在空闲时优先准备对应命名空间的来源，并为每个来源在 `main.midx` 保存可复用的版本化分段。对应命名空间存在已选摘要匹配的分段时，重开后首个请求可先校验并立即使用该分段。普通原文件路径搜索不会发起关系构建。关系分段保留原文件定位和关系，按原始路径预览时仍核对选中归档修订。每来源最多读取 128 MiB 的配方正文，单正文不超过 16 MiB，保存最多 250,000 条去重后的关系。预算超限、归档校验失败或配方路径重复时，该来源报告失败。轮询可在失败来源的文件出现或改变后重新准备该来源。

[真实 Go 关系响应 fixture](../../../apps/web3/src/api/fixtures/archiveRecipeRelations.json)

## 渐进归档索引

索引覆盖原归档所有唯一的普通文件，包括 assets/data、模组元数据、class、许可证与二进制。资源正文仍留在 JAR；仅名称辅助信息读取常规语言 JSON。非 JSON 或未知格式不妨碍原字节访问。索引目录段、按需单文件段及全来源段共用一个 main.midx；已完成单文件段直接被主段引用。

搜索索引延迟加载：列目录和读原文件不等待索引加载、恢复或构建；搜索索引损坏不能阻断原文件访问。原文读取不使用编辑缓冲或 SQL 正文副本。

错误：非法路径/limit/无 revision 的后续页 400；来源或条目不存在 404；revision 不匹配、观察到输入替换为 `409 archive_changed`；重复路径精确读取为 `409 archive_ambiguous_path`；资源预算或归档无效为 `422 archive_unavailable`；所有驻留包均被使用时为 `503 archive_busy`。响应不泄漏磁盘绝对路径。

最多同时驻留两个包，前台原文件访问和后台补索引使用独立的归档会话池，每池最多八个会话。索引单段上限为 128 MiB，容器和累计解压数据上限均为 512 MiB，单文件读取上限为 32 MiB。写入新段时会压缩可节省空间的内容，已有段继续复用。进程总堆预算仍待完成。来源变化后，旧定位失效，读取新文件需要与已选来源的摘要一致。[压缩与重开实测](../tests/archive-index-and-recipe-overrides-2026-12-08.md)

空闲时确认全部选中来源的摘要后，若过期段达到 16 个或解压后达到 16 MiB，保留当前来源及其依赖，按原顺序复制已校验的分段并原子替换容器。普通回收不会为尚未访问的来源强制读包。达到硬上限时使用独立的归档会话补核摘要，尝试回收后重试一次写入。前台访问可以打断后台复制。发现文件变动、校验失败或中断时不发布半成品。损坏数据和仍然超限的输入继续按原规则报错。

验证：[正式接入报告](../tests/archive-index-production-2026-10-27.md)、[真实 Go 响应 fixture](../../../apps/web3/src/api/fixtures/archive.json)。

## 前台活动与整包索引

- `POST /api/index-activity` 无请求体，返回 `204`。页面可在输入尚未发出查询时通知服务端。原文件目录、读取和实际查询也会记录前台活动。
- 整包 `GET /archive/search` 返回当前可用的索引命中及覆盖状态，并安排尚未索引的来源在后台继续。使用 `poll=1` 查询渐进结果时不延长空闲窗口。没有搜索词的状态读取同样不延长窗口。
- 前台访问结束后满四秒才开始或继续全包原文件索引。完成的来源继续复用，轮询不重试失败来源。显式 `POST /archive/index` 可重试失败来源。

指定来源且对应分段尚未就绪时，GET 先按原 JAR 文件路径、资源 ID 和种类返回结果，`complete=false` 表示名称和拼音命中仍可能补齐。返回的来源修订可立即按路径读取原文。已存分段经单来源校验后直接使用。
