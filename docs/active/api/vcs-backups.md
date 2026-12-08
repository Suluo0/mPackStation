# 内容备份检索、预览与恢复（V01）

备份由已提交的包作用域审计记录授权：内容／任务书删除、文件冲突处理、历史重建时的备份，以及备份恢复前的工作台内容。仅有私有文件而没有成功事务记录的孤立备份不列出，不接受调用者指定文件路径或原始哈希。旧记录没有名称时显示相对路径；同一字节对应的不同记录与工作台／外部两侧保持独立。

| 方法与路径 | 请求 | 响应 |
|---|---|---|
| GET `/api/packs/{packId}/vcs/backups` | `q` 名称／路径包含匹配；`limit` 默认 30，1–100；`cursor` 不透明游标 | `{items:VCSBackup[],next_cursor:string|null}` |
| GET `/api/packs/{packId}/vcs/backups/{backupId}` | `revision=latest`（默认）或 `applied` | `VCSBackupPreview` |
| GET `/api/packs/{packId}/vcs/backups/{backupId}/download` | 无 | 原始精确字节，attachment `snapshot-backup.bin` |
| POST `/api/packs/{packId}/vcs/backups/{backupId}/restore` | `{revision:"latest"|"applied",currentHash:string}` | `{restoredPath:string,exportPending:true}` |

`VCSBackup`：`{id,path,label,side,origin,createdAt}`，side 为 workspace／external，createdAt 为 ISO 时间。id 是不透明记录身份，path 为原相对路径，不返回私有目录。列表按时间＋记录 ID 逆序键集分页，同毫秒及相同字节不漏项。q 最多 256 字节，cursor 最多 4096 字节；当前按 SQLite lower 后包含匹配，不承诺拼音或 Unicode 完整大小写折叠。

`VCSBackupPreview`：`{backup,file,revision,activeAvailable,currentHash,raw}`。file 复用 [Git 恢复预览](vcs.md) 的单文件格式，before／after 为当前与所选正文，recreate 表示工作台对象缺失；raw 始终是原备份全文。applied 选择原快照的 activeRevision，而不是最新 draft；没有该修订或不支持的旧格式返回 supported=false 和可见原因，仍可下载。正文路径、包身份、格式、文档 ID／kind／slug、任务书身份及任务图按当前规则校验；现有内容的标题由所选快照恢复。单文档支持 1 MiB、任务书 8 MiB，原始下载最多 32 MiB；超过整体预览 8 MiB 时返回预览超限错误，下载入口仍可用。

预览在同一只读 DB 事务读取当前内容，不写审计、文件、Git。currentHash 是当前绑定目录、路径、完整导出字节的 SHA-256 见证，包含物理修订身份和已应用指针，不只是修订号。确认前、确认事务内重新核对；预览后保存／应用／删除／同 ID 重建／更换绑定都拒绝陈旧见证。现有对象恢复为新 draft，保留当前 activeRevision；缺失对象检查 ID／slug 空位后用原对象 ID 重建新修订，active=null。恢复前工作台完整快照先备份，草稿及来源／备份审计原子提交，失败不留下半份恢复。

不要求 Git 初始化或已有提交，不执行 checkout／reset，不改变 HEAD、暂存区，不自动应用或提交。成功仅代表 DB 新草稿已保存，后续普通 status 导出。备份恢复不会批准未预览的磁盘修改；外部编辑仍走普通冲突比较与显式选择。恢复触发包作用域事件：列表刷新，干净编辑器读取新草稿，未保存编辑保留原文字与旧修订并提示核对，后续保存继续受修订冲突约束。

读取前确认记录属于当前包；私有文件必须为普通文件且哈希一致，缺失／损坏／链接／超限拒绝。删除时除最新＋已应用工作台快照外，也备份显式绑定目录中该路径的现有磁盘字节并记录 external_backup；无显式绑定不额外读取目录。清理时后来出现的外部修改由冲突决策另行备份。旧删除记录未保存外部引用、孤立文件不在本入口的检索范围。

| HTTP | code | 意义 |
|---|---|---|
| 400 | invalid_argument | 非法分页、记录 ID、修订选择或见证长度 |
| 404 | vcs_backup_not_found | 记录不存在／不属于当前包 |
| 409 | vcs_backup_unavailable | 文件缺失、损坏或读取被拒绝 |
| 409 | vcs_backup_preview_limit | 整体预览超限，可下载 |
| 400 | vcs_backup_unsupported | 所选备份不能恢复，未写 DB |
| 409 | vcs_backup_stale | 当前内容／绑定／空位变化，需要重新预览 |
| 409 | vcs_backup_failed | 恢复前备份失败，未恢复草稿 |

验证：store 同毫秒 122 侧记录分页、跨包及回滚隔离；service 删除后的最新／应用选择、原身份重建、陈旧确认、精确下载、损坏拒绝、冲突导入撤回保持应用及 HEAD、API 重建导出、任务书与旧格式原文；HTTP 列表／预览／精确下载／确认／重复确认／异源拒绝。实际前端夹具验证不写共享后端，详见 [本轮报告](../tests/workbench-iteration-2026-10-07.md#v01-备份检索与重导入)。依赖清单恢复和旧历史转换仍待处理。
