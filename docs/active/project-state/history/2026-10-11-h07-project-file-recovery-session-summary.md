# H07 启动恢复与宿主生命周期入口阶段报告 · 2026-10-11 02:44:10

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。工作树 `git status --porcelain -uall` 本段交接写下时 3027 条，staged 0；随后的状态刷新与收尾验证各自再写文件，精确条数以 `../../issues/backend-project-filesystem-progress.md` 与 `../../tests/evidence/resourcefs-2026-10-10/h07c-recovery-post-checkpoint-verification.json` 自己记录的为准（后者的数会更大，这条差额由该文件自己写明，不悄悄改状态记录）。

## 目标与进展

本轮交付 H07 第三段，把 FS-02 里那段「意图已经落盘，但没有人负责结算」的窗口接上了 owner。主机侧新增 `apps/server/internal/store/project_file_recovery.go` 与 migration `0042_project_file_recovery.sql`（`CurrentSchemaVersion` 41→42），每个项目根一行持久判定；新增 `apps/server/internal/service/project_recovery.go` 提供手册要求的生命周期入口 `(*API).RecoverProjectFiles`，并由 `apps/server/cmd/server/main.go` 第 182 行在 `queue.Recover`（175）之后、`task.NewWorker`（194）与 `http.Server{`（220）之前调用。本轮**没有**新增 HTTP 端点、**没有**为 FS-02 定任何端点名字、**没有**改动 `apps/web3` 的任何文件。

判定为什么必须是数据库里的一行：`httpapi.NewRouterWithProviders` 自己调用 `service.New(db, readers...)`，进程内的布尔量换一个 API 实例就绕开了，而意图本来就写在这座库里，门与意图必须在同一层事实之上。表用一行一个根（`PRIMARY KEY(pack_id,root_id)`，判定被替换而不是堆叠）、三态 `reconciling`/`clear`/`blocked`、blocked 必须带 `external_conflict` 或 `infrastructure_error` 与一段不超过 512 runes 的 detail、三类意图非负计数、`applied` 不得超过本次找到的意图总数且在 reconciling 期间恒为 0、FK 到 `project_roots` 级联删除；两条触发器 `project_file_recovery_blocked_row_retained`（任一张意图表仍有 `prepared` 行时不许抹掉 blocked 判定——判定消失等于让那个目录重新接受新工作，而磁盘仍是上一次解释不了的样子）与 `project_file_recovery_scope_immutable`（不许改写作用域）。**「没有该行即放行」是刻意的**：版本 41 的库升到 42 时这张表是空的，若把缺失当可疑，每个既有包都会在第一次启动后被停在一次从未运行过的恢复之后。

门的装配位置与它的不对称同样值得记：判定只在 `Prepare`/`PrepareRename`/`PrepareDelete` 三处读取，位置在 `authorize` 之后、`unfinishedPaths` 之前，于是「这个根能否接新工作」先于「这条路径能否接新工作」被回答；`reconciling` 回 `store.ErrProjectFileRecoveryRequired`、`blocked` 回 `resourcefs.ErrRecoveryConflict`、`clear` 与无行放行。读路径、`Complete`/`CompleteRename`/`CompleteDelete` 与 `Project.Recover` 一律不查门——门若挡住重放，被 blocked 的根就永远修不好。`TestProjectFileRecoveryStatusGatesEveryPrepareKind` 把整条不对称钉住（三种 Prepare 都拒、三个 Pending 仍可读、`Project.Recover` 在那行还在时成功、blocked 按冲突拒、clear 后放行而判定行留着）。

入口的语义有四处是本轮想清楚而不是照抄手册的。**枚举范围是「仍持有未确认意图的根」∪「上一次判定仍未结算的根」**：判定可以活得比它的意图久（最后那次判定写失败，或者运维在文件系统之外把冲突修好），只按意图枚举就会留下一行 blocked 再没人回访，而它一直拒着这个目录的新写入。**合并时以意图枚举的实测计数为准**，旧判定带零值——先前版本让旧判定的零盖掉实测计数，报告于是对没有可重放之物的根宣称重放过东西，被 `TestRecoverProjectFilesRevisitsRootsStillUnderAVerdict` 对报告计数的断言抓了出来。**先落 `reconciling` 再碰磁盘**：一次在途中提交的 `Save` 因此撞上恢复原因，而不是与它即将失去的那次重放赛跑；`applied` 用「找到的减去结算后仍剩的」实测而不是假设。**只有一轮失败的重放才会把根判成 blocked**（`resourcefs.IsConflict` 判 `external_conflict`，否则 `infrastructure_error`），`p.Close()` 的失败与测量失败被刻意排除在判定之外，否则一次健康的根会因一个非失败被停住；一个打不开的目录是状态不是错误，本轮继续扫下一个根，只有枚举或落判定失败才是错误，而报告在被拒绝持久化时会被改写成实际存下来的那个状态。失败策略随之分两级：blocked 逐条 `log.Printf` 后继续（外部冲突要人解决，无限 retry 只会把它盖住），枚举或判定落盘失败 `log.Fatalf`——写不下自己判定的服务不该开始对外服务。

重放走 `openBoundProject`：`service.OpenProjectFiles` 与本趟现在共用同一条打开路径，它会重新登记本次要用的绑定，所以恢复绝不会作用在包早已不再选择的目录上；`Project.Recover` 按前两段定下的「暂存写入→未确认移动→未确认移除」顺序结算。

## 验证

测试先行在两层各先见过一次真实失败再实现（日志 `/tmp/h07c-store-testfirst.txt`、`/tmp/h07c-service-testfirst.txt`，均为 build 失败：store 层 `undefined: ErrProjectFileRecoveryRequired`/`ProjectFileRecoveryRecord` 与 `has no field or method SetProjectFileRecovery`/`UnfinishedProjectFileRoots`；service 层 `a.RecoverProjectFiles undefined`/`ProjectFileRecoveryReport undefined`/`undefined: projectRootID`/`a.openBoundProject undefined`）。

store 新增 6 个用例：CHECK/触发器矩阵（含三个计数各自的列级约束名）、门对三种 Prepare 与两种状态各自的错、blocked 判定在意图未确认时无法消失而结算后可随根回收、每根一行与逐类计数、未结算判定列表排除 clear 历史并按包序返回、版本 41 升级不写判定行且随后仍可 `Save`。service 新增 5 个用例：一次崩溃的写＋移动＋移除被同一趟重放（clear、1/1/1、applied 3、磁盘形状、判定留着、之后 `Save` 放行）；外来文件造成 blocked/external_conflict/detail 有界/applied 0 且外来字节未动、意图仍 `prepared`、新写入按冲突被拒，移走外来文件后重跑得 clear/applied 1 且放行；只有旧判定的两个根被回访结算为 clear/applied 0 之后可写；没有意图也没有判定的静默根一个判定行都不写；目录已被移除的根报 `infrastructure_error` 而隔壁根同一趟仍 clear。

一处 DDL 缺陷由约束本身逼出：三个计数的非负最初写成一条表级 CHECK 且排在 `applied` 列之后，而 SQLite 按列顺序求值列级约束，负数于是报的是 `applied` 那条名字。现拆成 `project_file_recovery_writes`/`_renames`/`_deletes` 三条列级 CHECK 并逐名断言——不是放宽约束，是把已经存在的约束挪到能报告它的位置。

18 道门禁全部 `exit=0`（窗口 2026-10-11 02:29:49 → 02:33:09，单次顺序执行、汇总最后一次性落盘）：独立模块 `GOWORK=off` 测试/vet 与 `Recover` 定向 13 项、固定原生匹配器测试/vet、本轮与既有读取链路共 42 个 Go 文件的 `gofmt` 收窄检查、后端无缓存完整 `go test -count=1 -p 1 ./...`（13 个包 ok，service 71s/store 34s/httpapi 20s）、`go vet ./...`、store 恢复定向 4 项与扫范围 2 项、store 项目文件日志定向 34 项、schema 升级与迁移定向、service 恢复定向 5 项与项目文件定向 11 项、`go mod verify`、两个契约测试文件 14 项、前端 26 个测试文件 130 项、生产构建（`tsc -b && vite build`，3687 模块 7.71s）。源码指纹后端 2382：相对 H02 第四段基线 2367 改动 7（本轮 4＋H07 前两段的 `pack_repo.go`/`project_file_parse_test.go`/`modules/resourcefs/project.go`）、新增 15（本轮 7＋前两段的 8 个 rename/delete 文件与两份 migration）、移除 0、其余 2360 逐字节未变；相对上一段快照 2377 改动 6＋新增 5＝恰好本轮声明的 11 个文件。前端 233 个文件相对两份基线改动/新增/移除全为 0。

归属记录在本轮内部修正过一次，值得照实写下来：第一次落账把前两段留下的三个文件算进了 `changed_by_others`，读起来像别人改过这棵树。修正走归类而不是证据——门禁脚本现在去读 `h07a-rename-backend-verification.json`/`h07b-delete-backend-verification.json` 自己记录的 `this_round_files`，把那一轮已认领的增量归到 `changed_by_prior_round`/`added_by_prior_round`，剩下的才是真外因，两份记录里 `changed_by_others` 与 `added_by_others` 现均为空。重出用 `node h07c-gates.mjs --reemit` 完成：18 道退出码、参数与时间戳从那一次已经跑完的汇总里重读、每份日志重新验在、指纹重新计算，**没有任何门禁被重新运行**，JSON 里 `gates_replayed_for_this_record=false` 并留下 `record_reemit_note` 与门禁窗口。`-race` 在本机不可用（cgo 需要 gcc，未安装），因此没有并发竞态证据。

证据目录：`../../tests/evidence/resourcefs-2026-10-10/h07c-recovery-backend-verification.json`、`h07c-recovery-frontend-verification.json`、`h07c-recovery-gates-summary.txt` 与 18 份 `h07c-recovery-*.txt` 门禁日志、`h07c-recovery-post-checkpoint-verification.json`。

## 剩余范围

平台边界是本轮自己的验收边界：**只有 Windows 证据**。用例跑在 NTFS 上，Linux/macOS（区分大小写）未运行，手册验收条「Windows/Linux/macOS 语义分别有证据」仍标待验收，不得由「测试通过」外推。

共享运行库仍是 schema 版本 39、跑着旧 binary，0040/0041/0042 都尚未在那里应用：本轮未起停 `scripts/dev.ps1`/`dev-stop.ps1`、未触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这个生命周期入口由上述套件与 `main.go` 的调用点证明，而不是由一次真实重启证明。入口目前只有进程启动这一个调用点：与在途写入并发重跑同一根会交错判定行的写入（本轮没有再加锁），把它做成可反复调用的收敛过程是后续工作；判定只拒新意图，不阻止已经打开的 `Project` 在恢复期间继续被读。

H07 之内仍未做：`Save` 不创建父目录、没有递归删除与目录批次；暂存副本与孤立 blob 的持续清理（FS-07）；已 `indexed` 文件被移动或删除后的再索引队列（引用方的解析要到各自下次重解析才改口）；`outbox_events` 仍无消费者，这些趟次写的事件继续只是与 Save 对称的残留。FS-02 对外服务仍要先写正式 HTTP 契约（架构文档第 332 行的 `DELETE /api/packs/{packId}/project-files/{entryId}` 带期望 revision 只是草图）。H04 把物品列表与搜索接到 H03 请求存储、H05—H07 的迁移与真实包回归都未开始。

H07 第三段不等于 FS-02 完成，更不等于 FS-00 至 FS-07 或 WK2-P01 完成；H01、H02 四段、H03 与 H07 前三段各自的验收都仍是 pending。本轮无提交或推送、未编辑任何已应用迁移（0035—0041 原样）、未新增依赖、未 reset/clean 或广泛 stage 他人既有改动，`pack-44a01868d84cd1248352802b` 与原导入备份保留。
