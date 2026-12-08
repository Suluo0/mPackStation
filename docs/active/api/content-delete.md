# 内容与任务书删除

删除属于 V01 Git 开发流程和 P01 对象操作，代码 schema 32，无新 migration。仅操作工作台内容和已登记的开发快照；不删除游戏存档、模组 JAR、实例目录或已构建产物。

| 方法 | 路径 | 请求 |
|---|---|---|
| DELETE | `/api/packs/{packId}/content/{documentId}?revisionId={latestRevisionId}` | `If-Match: "{latestRevisionNumber}"` |
| DELETE | `/api/packs/{packId}/quests/{bookId}?revisionId={latestRevisionId}` | 同上 |

无请求正文。必须提供正整数修订号和非空最新修订 ID；整本任务书还要求原 bookId。成功 200：`{deletedId:string,exportPending:true}`，不是 204。响应须经前端 zod 校验。错误沿用 request_id、Host／Origin 写保护；跨包 ID 不可删除。

删除前读取最新及当前已应用的完整快照，将精确正文备份到私有 `vcs-backups/<SHA-256>.bin`。备份失败拒绝删除。在短 SQLite 事务中再次核对绑定目录及完整快照，删除对象和级联工作台修订，并在同一事务记录 activity／outbox／audit；audit detail 含对象 ID、修订号、backup 地址。事务内不执行磁盘 I/O 或 Git。任何写证据失败整体回滚，预先写出的无引用备份可能保留，不会使对象被删除。

修订号和物理修订 ID 一起保护过期确认：保存后、删除后从历史重建的同 ID 第 1 版、任务书被替换等情况，都拒绝旧弹窗接管。删除已应用内容后，该对象不再进入新构建；既有构建产物保留。快照保存最新与已应用两版，不等于保留每一条未提交的工作台历史修订。已提交内容可通过 Git 历史重建；未提交快照可通过 [内容备份检索与重导入](vcs-backups.md) 预览、下载，并选择最新／已应用内容恢复为草稿。显式绑定目录中该路径的现有磁盘字节也在删除前备份，audit 记录 external_backup 与内容名称；无绑定不额外读目录。

文件同步由后续普通 VCS status／commit 完成。仅清理当前实例私有基线登记过、在工作台已缺失的 `content/<id>.json` 和 `quests/book.json`；保留未登记文件、用户 ignore、包清单及其他目录。清理前全批预检并备份每个待删文件，先记删除意图再逐个移除。中断后可继续；若 DB 中对象已重新创建，可重新导出自己的中断删除。默认通用 SyncSnapshots 仍不删除文件，VCS 使用独立 managed 版本。

外部修改的旧文件会返回 `409 vcs_external_changes`，DB 的成功删除不会被误报为回滚。冲突预览用 `workspaceHash=""`、`workspace=""` 表示工作台对象缺失；客户端显示“工作台内容已删除”。此时 workspace 决策明确显示“确认删除文件”，external 导入暂不可用，仍可从 Git 历史恢复。确认删除须保持磁盘及工作台双见证，保存外部精确字节后由普通 status 重放批准、清理。尚未选择的冲突阻止批次同步。

| 状态 | code | 意义 |
|---|---|---|
| 400 | invalid_argument | 缺失／非法修订号、修订 ID 或对象 ID |
| 404 | content_not_found / quest_book_not_found | 对象不存在或不属于当前包 |
| 409 | content_delete_stale | 修订号、修订 ID、身份、绑定或正文已经变化 |
| 409 | content_backup_failed | 删除前备份失败，DB 内容仍在 |

文件操作仍是逐文件、可恢复的同步，不是跨 DB／Git／文件系统事务；外部进程不参加应用目录锁，最终检查与移除间的竞争不能宣称完全消除。损坏基线、特殊文件和超限内容拒绝处理。

前端：自建列表与魔改列表共用“删除文档…”右键；任务书标题栏提供“删除整本任务书”。确认前重新读取对象，默认不执行删除；忙时禁用关闭和重复提交；失败保留说明、错误和重新查看按钮；成功广播包作用域的内容变化，刷新列表、编辑区与项目摘要。桌面及 390 px 实际面板隔离验证见[本轮报告](../tests/workbench-iteration-2026-10-07.md#v01-实际删除与安全清理)。共享旧后端尚未加载新接口，不能以 fixture 代替现场验收。
