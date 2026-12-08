# 原包目录、原始字节与渐进搜索索引

状态：2026-10-27 已接入正式 service/httpapi 和 web3；不要求语义解析完成。

这里的来源是当前整合包选中的模组与 Minecraft JAR。项目覆盖文件继续使用 project-files 契约。文件访问不隐式下载、不修改原 JAR、不创建解析记录，不把路径或模型解释成已注册游戏物品。

| 方法 | 路径（均以 `/api/packs/{packId}` 开头） | 语义 |
|---|---|---|
| GET | `/mods/{modId}/archive` | 单层原始目录；`path`、`limit=1..100`、`cursor`、`revision` |
| GET | `/mods/{modId}/archive/file` | `path` 指定的原始字节；可传 `revision`，返回 ETag、附件下载与 no-store |
| GET | `/mods/{modId}/archive/preview` | 原文件预览；文本原样保留，支持常见光栅图；超过 1MiB 提示下载 |
| POST | `/archive/index` | JSON `{source:"",path:""}`：全包后台索引，或指定来源/文件优先索引；202 |
| GET | `/archive/search` | `source`、`q`、`kind`、`limit=1..100`；已就绪结果及 ready/pending/failed/complete |

目录响应是 `{items:[{path,name,directory,ambiguous}],next_cursor,total,revision}`。后续页必须携带初页 revision。搜索每条结果包含稳定来源 ID、原始路径和归档 revision；用它读取字节，不使用解析行 ID。指定来源搜索的 complete 只描述该来源。

索引覆盖原归档所有唯一的普通文件，包括 assets/data、模组元数据、class、许可证与二进制。资源正文仍留在 JAR；仅名称辅助信息读取常规语言 JSON。非 JSON 或未知格式不妨碍原字节访问。索引目录段、按需单文件段及全来源段共用一个 main.midx；已完成单文件段直接被主段引用。

搜索索引延迟加载：列目录和读原文件不等待索引加载、恢复或构建；搜索索引损坏不能阻断原文件访问。原文读取不使用编辑缓冲或 SQL 正文副本。

错误：非法路径/limit/无 revision 的后续页 400；来源或条目不存在 404；revision 不匹配、观察到输入替换为 `409 archive_changed`；重复路径精确读取为 `409 archive_ambiguous_path`；资源预算或归档无效为 `422 archive_unavailable`；所有驻留包均被使用时为 `503 archive_busy`。响应不泄漏磁盘绝对路径。

最多同时驻留两个包，每包最多八个归档会话。索引单段上限为 128 MiB，容器和累计解压数据上限均为 512 MiB，单文件读取上限为 32 MiB。写入新段时会压缩可节省空间的内容，已有段继续复用。过期段回收和进程总堆预算仍待完成。来源变化后，旧定位失效，读取新文件需要与已选来源的摘要一致。[压缩与重开实测](../tests/archive-index-and-recipe-overrides-2026-12-08.md)

验证：[正式接入报告](../tests/archive-index-production-2026-10-27.md)、[真实 Go 响应 fixture](../../../apps/web3/src/api/fixtures/archive.json)。
