# resourcefs 持久文件操作接入契约

记录时间：2026-10-10 00:40:29。本机时区：Asia/Hong_Kong。

关联方案：`backend-project-filesystem.md`；实施进度：`../issues/backend-project-filesystem-progress.md`。这是 FS-02 的保存/恢复实现契约，不代表整个文件系统已完成。

## 调用与职责

`modules/resourcefs` 的 `Journal` 表达文件操作持久性，`ParseStore` 接受单文件解析批次，`IndexStore` 再增加已发布视图的查询，完整 `Store` 组合 Journal/IndexStore。`NewFileProject` 只要求持久 Journal；它支持 Read、Inspect、List、Save、Recover 和 Close，Query/IndexFile 明确返回 ErrNotReady。`NewParsingProject` 接入持久日志及解析 sink，但 Query 仍不可用；`NewProject` 接收完整 Store，不提供生产内存回退。

后端 `service.API.OpenProjectFiles` 只打开包的显式 instance_dir，通过 blobstore 封装取得根句柄，注册不可变项目根，注入 store.ProjectFileJournal。句柄由调用方复用并关闭；打开本身不进行扫描、恢复、索引或任务提交。进程装配已增加持久文件事件消费者与 KindIndex handler，接入单文件候选解析；自动启动文件恢复、完整目录发布、HTTP 文件端点及前端接入仍未完成，详见 `resourcefs-indexing.md`。代码装配不是共享运行服务已升级的证据。

通用根支持可写路径策略；当前宿主禁止直接修改 mods、libraries、versions、natives、.git 及运行产物目录 logs、crash-reports、cache/caches、saves、screenshots。模组变更仍通过现有依赖选择流程，Git 文件仍通过 Git 接入；明确地图模板等未来来源策略另行接入。

## migration 0035

只增加项目根、当前文件条目、操作日志和变更序列，复用既有 file_objects、pack_content_sources、source_inputs 及 outbox_events；不增加另一份资源目录。未按包名或旧文件名猜测回填来源。

| 表 | 用途与约束 |
|---|---|
| project_roots | pack/root 作用域、后端目录、读写权限；绑定不可静默修改 |
| project_file_entries | 路径映射当前不可变文件及来源；保留原始路径，宿主以 Unicode 小写路径键拒绝大小写别名，避免 Windows 同一文件生成两份记录 |
| project_file_operations | prepared/complete、不可变序列化意图、幂等键；同根同路径键仅允许一条 prepared |
| project_file_changes | 单调 sequence、前后文件版本、pending/indexed/superseded；0036 增加已接受 parse_run_id。单文件解析不将状态置 indexed，旧版本事件可置 superseded |

未完成操作阻止删包、删除项目根及切换 instance_dir。仓储入口返回稳定冲突，SQL trigger 同时保护直接 SQL 删除与重绑。完成记录不能回退为 prepared，意图及作用域字段不能改写。

## 保存事务与恢复

1. 在根内校验路径、读写策略、预算和期望内容指纹；准备并同步新字节以及旧字节恢复副本。
2. Journal.Prepare 持久化意图，校验幂等键与已知文件版本，拒绝同路径的另一条未完成修改。
3. 核对原内容，替换文件并验证结果。保留不可变 staged 内容至事务确认，支持已替换但未确认的恢复。
4. Journal.Complete 在一个短事务中登记 file_objects、当前条目、来源输入、变更序列、outbox 并确认操作；事务内不做文件读取、哈希或解析。
5. 确认后删除本次临时/备份内容。清理失败不把已完成保存变成失败；持续清理与未引用临时文件核对仍是后续工作。

已有导入来源按逻辑路径复用，存在多份候选时返回冲突。相同 SHA-256 的文件对象复用既有 ID并核对大小。编辑后的新内容将已有导入文件变成本地覆盖，清除描述旧字节的 download_url 和 SHA-512，保留原导入证据。source_inputs 指向新文件，现有资产/构建读取不会继续使用旧内容地址。

旧导入来源尚无统一 Unicode 路径键，当前保存前及确认时流式核对包内非模组来源的路径元数据，以拒绝大小写别名和重复来源；不读取资源正文。此核对仍按来源数量增长，FS-01 需要将既有来源接入统一路径映射与索引，不能把本阶段当作文件访问性能已经达标。

已登记且内容不变的保存只确认操作，不增加索引事件或配置修订。幂等重试返回原完成结果，不重复事件；相同键的不同路径/内容被拒绝。重建前保留最后发布 generation 指针并增加 config_revision，旧目录的 HTTP stale 表达与新查询接口仍待 FS-03/04 接入。

恢复使用真实持久意图，不假定文件一定处于旧状态：旧内容仍匹配则应用；新内容已匹配则补登记；外部内容与两者均不同则报告恢复冲突，保留外部文件、新 staged 字节及旧备份，禁止自动覆盖。OS 文件替换与 SQLite 不构成跨系统原子事务；不承诺消除最终替换瞬间的外部写入竞争，后续监听/核对必须负责发现变化。

## 验证范围

测试用临时文件夹和真实 SQLite 关闭/重新打开，验证 prepared 恢复、替换后 outbox 失败导致全事务回滚及恢复、外部冲突保留三份内容、幂等、同内容不重建、已导入来源/文件身份复用、大小写别名、只读和作用域、未完成操作的删包/重绑保护。另验证 schema34 升级、旧来源与文件保留、重复打开和完整性。

独立模块与宿主全量门禁证据位于 `../tests/evidence/resourcefs-2026-10-10/`。单元夹具不是共享项目迁移、实际新包回归、应用启动恢复或性能验收的替代证据。
