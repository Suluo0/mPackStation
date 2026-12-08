# H07 文件移动/重命名阶段报告 · 2026-10-11 00:47:10

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。工作树 `git status --porcelain -uall` 本轮结束时 2971 条，staged 0。

## 目标与进展

本轮交付 H07 第一段，把 FS-02 里「移动/重命名」这一类操作从「不能做」变成「做了也 recover 得回来」，并且第一次让 `modules/resourcefs` 的日志契约在不破坏既有格式的前提下长出一半新能力。模块侧 `modules/resourcefs/rename.go` 新增**可选**接口 `RenameJournal`（`Rename/PrepareRename/CompleteRename/PendingRenames`）与 `RenameOperation{ID,From,To,Revision,Size}` / `RenameRecord{Operation,Complete}`；`Project.Recover` 在重放暂存写入之后按创建顺序重放未确认的移动；宿主没有实现这半部时 `Project.Rename` 返回 `ErrUnsupported`，一次磁盘改动都不会发生。主机侧新增 `apps/server/internal/store/project_file_rename.go` 与 migration `0040_project_file_renames.sql`（`CurrentSchemaVersion` 39→40），`ProjectFileJournal` 从此同时是写日志和移动日志；`pack_repo.go` 的两处 pending 计数（删包、重绑实例目录）改为同时数两张表，未确认的移动像未确认的写入一样阻止这两件事。本轮**没有**新增 HTTP 端点、**没有**为 FS-02 定任何端点名字、**没有**改动 `apps/web3` 的任何文件。

移动**有意不携带可恢复字节**，这是对上文手册「每类操作都要操作ID、期望版本、持久意图、可恢复字节与一次变更摄取」的一处公开偏离：`RenameOperation` 只记 `Revision`（内容 SHA-256）与 `Size`，恢复时把磁盘上看到的那份与意图里的那份比对，而不是先复制一份备用。理由是移动从不修改内容，staging 副本只会造出第二个可以各自演化的事实，还要额外回答「副本什么时候删」。

四种磁盘状态各自定论，而不是折叠成一个「失败」：两端都在 → `ErrConflict` 且两份都不动（选其一等于销毁意图从未命名过的内容）；两端都不在 → `ErrConflict`，恢复不得凭空造出内容；只在目标 → 已完成，核对 `Revision` 与 `Size` 后直接确认，所以丢了应答的调用者可以安全重试；只在源 → 执行移动，移动之后仍要求源已消失且目标内容相符（移动后仍留着副本意味着它其实复制了一份而不是移动）。目标的父目录在写意图**之前**就用 `renameTargetParent` 核对：缺失或不是目录一律拒，否则每次恢复都会重放一个永不能完成的操作。

大小写别名分两层，因为两层的权限不同。模块只看得见文件系统：`Root.PrepareRename` 拒绝把文件移向任何已存在的条目，在不区分大小写的文件系统上那正是源自己，什么都没移动，于是记录下的移动永远无法被验证为一次。主机只看得见自己的表：`project_file_entries UNIQUE(pack_id,root_id,path_key)` 使一个路径只允许一种拼写，所以 `PrepareRename` 拒绝 `path_key` 相同而 `path` 不同且并非同一行的意图。而**纯改拼写**（`from_key == to_key` 且条目 `path == op.From`）两层都放行——那是区分大小写平台上一次真实移动的形状，也是本轮唯一还没有跑过的分支。

完成时一个事务做五件事，全部可重放：`project_file_entries` 按新路径重键并保留 `file_id/source_id/mode/modified_at`；`source_inputs.logical_path` 跟着改，否则 `PublishFile` 那条 `i.logical_path=e.path` 的连接再也找不到这个文件；旧位置上已被接受的 `project_file_parses` 行随外键级联退出（它们描述的是「从别处读到的文件」，0036 的 `project_file_parse_immutable` 也禁止原地改），`parse_runs` 与 `parse_run_inputs` 作为历史保留；仍为 `pending` 的 `project_file_changes.path` 跟着改，让现有轮询调度器（它拒绝 `event.Path != input.Path`）继续跟得上这个文件；`config_revision+1` 并写一条 `project.file.moved` outbox 事件与 Save 对称。`file_objects` 与它的字节一概不动——删除才需要为恢复保留字节，移动本就不产生新内容版本。

为什么必须是一张新表：0035 要求每条日志意图满足 `json_extract(intent,'$.Path')=path`，即一条意图只说一个路径，而移动天生说两个；同一个 CHECK 也使 `project_file_changes` 无法引用一个移动意图。所以既不能原地扩展 `project_file_operations` 的序列化格式（手册明令不许），也不能给移动编一条 change 行。

## 验证

两层都先见过失败再实现，失败日志留在 `/tmp/h07a-store-testfirst.txt`（先是 `PrepareRename/PendingRenames/Rename undefined` 的编译失败，模块层先是 `resourcefs.RenameRecord/RenameOperation undefined`、`p.Rename undefined`）。模块 14 个 `Rename` 用例钉住：移动保住内容版本且 `Revision` 不变、同请求重试只应用一次、陈旧期望版本与缺失源被拒、目标冲突与自我移动被拒、目标目录消失时 `Recover` 报 `ErrRecoveryConflict` 而源保留、意图先落盘后重开由 `Recover` 完成、盘已被外部改名时恢复一次完成而不再第二次移动、目标被外部占用时拒绝覆盖、prepare 应答丢失仍留意图、commit 失败保住已移动的盘可恢复、只读根与写策略两端都查、宿主无 `RenameJournal` 时 `ErrUnsupported`、关闭的 Project 与畸形参数被拒、伪造意图在 `ValidateRenameOperation` 处即拒。主机 8 个 `TestProjectFileRename*` 用例钉住：一次真实移动重键 entry、`source_inputs` 与解析缓存并让**新的解析租约**能在新路径发布；注入 `reject_move_event` 触发器使提交失败后 entry 仍在旧路径、意图仍在、盘已移动，重开 `Recover` 两次得到一次完成且事件计数对上；prepared 意图无需调用者即可重放；陈旧 revision、未入日志的源、被占的目标、`A.JSON` 别名、size 不符、越界路径、外部 scope、自我移动、未入日志的完成、以及暂存写入的两端，全部拒绝；只读根拒绝写意图；pending 索引工作跟着走；pending 意图阻止删包/删根/重绑且意图不可改、完成后不可重开；从版本 39 升级保住既有日志并立即可用移动。

16 道门禁全部 `exit=0`，单次顺序执行、汇总在全部完成后一次性落盘：独立模块 `GOWORK=off` 测试/vet 与 `Rename` 定向 14 项、固定原生匹配器测试/vet、本轮与既有读取链路共 31 个 Go 文件的 `gofmt` 收窄检查、后端无缓存完整 `go test -count=1 -p 1 ./...`（13 个包 ok）、`go vet ./...`、store 移动定向 8 项、store 项目文件日志定向、schema 升级与迁移定向 11 项、删包保护定向 3 项、`go mod verify`、两个契约测试文件 14 项、前端 26 个测试文件 130 项、生产构建（`tsc -b && vite build`，含类型检查，5.70s）。源码指纹后端 2372 个文件相对 H02 第四段基线 2367 改动恰为 4 个（`modules/resourcefs/project.go`、`store/pack_repo.go`、`store/store.go`、`store/project_file_parse_test.go`）、新增恰为 5 个（`rename.go`、`rename_test.go`、`0040_project_file_renames.sql`、`project_file_rename.go`、`project_file_rename_test.go`）、移除 0，本轮声明的 9 个文件与实际改动 4＋新增 5 完全一致（`this_round_files_not_actual` 为空），`changed_by_others` 为空；前端 233 个文件改动、新增、移除全为 0——本轮前端一行未动，三道前端门禁因此只证明「后端加了一张表和一半日志实现之后，未改动的 apps/web3 仍全部通过、夹具仍逐字段匹配 live 响应、生产构建仍成功」。

一处真实回归由完整套件抓到而不是人眼：`TestProjectParseUpgradeFrom35PreservesPendingEvents` 在全新 schema 上失败于 `no such table: project_file_renames`，因为该用例故意把库建到版本 35、再模拟旧二进制调用 `SetPackInstanceDir`，而本轮给它的 pending 计数加了第二张表。修法是让测试写旧二进制真正执行的那条 `UPDATE packs SET instance_dir=?`，而不是让新二进制去读一张自己尚未迁移的表——生产里 `Open()` 永远先迁移再构造 `Repository`，不存在这条路径；同一形状的问题早前也出现在版本 39 的用例上，两次都由完整套件而非定向用例抓到，这本身说明「先跑定向再跑整体」的顺序不能省。

## 剩余范围

**本段只有 Windows 证据**，这是本轮自己的验收边界而非措辞谨慎：用例跑在 NTFS 上，`a.json`→`A.json` 按别名被拒；在 Linux/macOS 上同一请求是一次真移动，走的是本轮放行的「纯改拼写」分支，那两个平台尚未运行过，手册验收条「Windows/Linux/macOS 语义分别有证据」因此仍标**待验收**，不得由「测试通过」外推。**已经 `indexed` 的文件被移动后不会触发重解析**：需要一张认识移动的重解析队列（新 migration 加调度器改造）才算补齐手册第 3 条「更新来源/事件与正文一致」。`outbox_events` 今天没有任何消费者（`delivered_at` 从未被写入），`project.file.moved` 只是与 Save 对称的残留而不是驱动。H07 其余切片：删除及其恢复字节与索引 tombstone（不能只 remove 磁盘）、目录创建与递归（先定规模预算与中断恢复）、启动恢复的宿主生命周期入口（打开项目不自动扫描，恢复完成后才放行相关写入，外部冲突提供状态而不是无限 retry）、孤立 blob 的 GC（FS-07）。FS-02 要对外服务时先写正式契约再写调用者。

本轮未起停两端 dev 服务、未触碰 `%TEMP%\mpack-data`：**共享库仍是 schema 版本 39，0040 尚未在那里应用，运行中的服务也还是旧 binary**，本轮的移动实现只在临时目录里的真实 SQLite 库上被验证过；重启、迁移或目录重建按约定须取得用户当轮明示。未重启或迁移共享服务、未另起实例、未加载新 schema、未导入新包、无浏览器回归、无真实包性能证据、无游戏/GPU 压力/分析器/强制 GC、未编辑任何已应用迁移（0035—0039 原样）、未新增依赖、无提交或推送，`pack-44a01868d84cd1248352802b` 与原导入备份保留，未 reset/clean 或广泛 stage 他人既有改动。H07 第一段不等于 FS-02 完成，也不等于 FS-00 至 FS-07 或 WK2-P01 完成；H01/H02 四段与 H03 存储层的验收都仍是 pending。

证据：`h07a-rename-backend-verification.json`、`h07a-rename-frontend-verification.json`、`h07a-rename-gates-summary.txt` 与 16 份门禁日志、`h07a-rename-post-checkpoint-verification.json`，见[证据目录](../../tests/evidence/resourcefs-2026-10-10/)。收尾验证据此重算了那两份指纹记录的 2372＋233 个源码哈希（0 处不一致、0 个缺失）、把 16 道门禁的退出码与日志逐条对上汇总台账、确认没有任何门禁日志比它声称覆盖的源码更旧、状态检查全真、本轮文档无新增断链；它还独立确认了两件本轮自己容易说错的事：移动的重放在 `Recover` 里排在写操作之后，以及 HTTP 层里唯一含 "rename" 的既有路由是 `RenameWorkbenchFolder`（改的是工作台目录的一行记录，不是磁盘移动），因此「本轮没有新增对外端点」是可证的而不是自述。该脚本第一版有三条断言写错（`git grep` 无匹配即退出 1 会让「没有调用者」这个正确答案变成抛错、引用了不存在的 `routes_project_files.go`、按 `PendingWrites` 找写的 pending 方法而模块里叫 `Journal.Pending`），改的都是检查自身，没有为了让检查通过而改动源码、日志、文档或状态字段，经过记在该文件的 `check_history` 里。手册状态见 [resourcefs-agent-playbook](../../architecture/resourcefs-agent-playbook.md) 的 H07 小节，进度台账见 [backend-project-filesystem-progress](../../issues/backend-project-filesystem-progress.md)。
