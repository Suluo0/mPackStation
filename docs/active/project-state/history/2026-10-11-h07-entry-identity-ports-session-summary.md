# H07 条目身份铸造与寻址端口阶段报告 · 2026-10-11 07:33:50

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。
本轮是 [文件与资源模块执行手册](../../architecture/resourcefs-agent-playbook.md) 的 **H07 第七段·上**，对应 [项目文件读写与变更序列契约](../../api/project-files.md)「实现本契约所需的改动」那 7 条编号项里第 **1 条剩下的另一半**（铸造）＋契约 §「ID 寻址」所需的全部 store 端口；第 5—7 条（service、路由、web3）一条没动。进度表见 [后端独立文件与资源模块实施进度](../../issues/backend-project-filesystem-progress.md)，接力现场见 [HANDOFF](../HANDOFF.md)。

## 目标与进展

判据仍然很窄：0043 已经把 `project_file_directories` 和可空 `entry_id` 摆好了，缺的不是 schema 而是**把 ID 真写进去的人**。所以这一段只写 store，不新增 migration，`CurrentSchemaVersion` 仍是 43（`store.go:41`），八个端点、service 方法、前端调用者一个都不多。

改动是 4 个 Go 文件：新增 `apps/server/internal/store/project_file_identity.go`（335 行）与 `project_file_identity_test.go`，修改 `project_file_journal.go` 与 `project_file_rename.go`；文档改 3 份（契约、playbook、进度记录）。

铸造点在写入完成那句 upsert 里（`project_file_journal.go:236`），冲突分支写 `entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`。这一句同时给到三件事：改写只换内容版本不换身份；不违反 `0043:54` 那条 `WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id` 的「铸过就不许改写」触发器（它只放行「空值填一次」这一步）；一次登记扫描还没触及的 `NULL` 行会在它下次被写入时自愈。移动那句（`project_file_rename.go:210`）**不**铸造，只把 `:58` 从原行读到的 ID（`IFNULL(e.entry_id,'')`）带到新路径，原行没有就仍写 `NULL`（`nilIfEmpty`）——一次移动顺手造身份，等于让「未登记」这个事实悄悄变成「已登记」。

ID 规则就此定稿并写回契约：文件侧掺入**首次登记那一刻**的 `revision`（`project_file_identity.go:56`），理由只有一个——同位置删掉再用不同字节重建必须拿到新 ID，不该让客户端握着一个指向已消失字节的旧 ID；目录侧只掺 `root+path`（`:62`，导出为 `NewProjectFileDirectoryID`），目录没有字节也就没有版本可掺，同时让 `POST` 与将来的登记扫描共用一个函数而不留两套口径。端口五个：`ProjectFileEntryByID`（`:87`）、`ProjectFileDirectoryByID`（`:116`）、`ProjectFileDirectoryByPath`（`:127`，按折叠过的 `path_key` 命中并报回存储拼写）、`RegisterProjectFileDirectory`（`:140`，同键同载荷重放返回原行、同键异载荷冲突、一键指两行按歧义拒绝、路径被文件占位映射成 `ErrProjectFileDirectoryConflict` 而不是把驱动消息透出去）、`ProjectFileIdentitiesByPaths`（`:237`，一页两条查询、上限 500 条路径、按请求拼写作键）。四个哨兵把 `ErrNotFound`/`ErrConflict` 分包成 service 将来能直接翻成 404/409/410 的形状。

本段测出四条事实，都留了痕。一，`indexed` 不能用手工插入的解析行证明：0036 的 `project_file_parse_input_guard` 会连 `parse_run_inputs` 与那条 `succeeded` 的 `parse_runs` 一起查，手造的假权威被直接拒（红是 `constraint failed: project parse input mismatch (1811)`），测试因此改用真实发布器 `newProjectParseFixture`＋`PublishFile`——教训是不在身份测试里造第二套解析台账。二，移动只把 `status='pending'` 的变更行改到新路径（`project_file_rename.go:200`），所以 `operationId` 的准确含义是「本路径最新那条变更行背后的意图」，早已作废的行不会冒充新位置上的写入意图；这条是在给 `ProjectFileEntryRecord.OperationID` 写注释时读代码读出来的，注释与契约都按实测改过。三，`project_file_directories` 在生产里唯一的 INSERT 就是 `RegisterProjectFileDirectory` 内部那条（`:183`），而这方法零调用者，表仍是 0 行——登记端口不等于登记已发生。四，删除会把携带 ID 的条目行一起删掉（`project_file_delete.go:147`），而 0041 的删除意图按 `path`/`path_key` 记账、不认 ID，于是契约承诺的 410 `project_file_gone` 今天**不可达**；这一条作为契约「已知缺口」第 8 条登记，并写明必须在写 service 之前定夺（补一份 ID 备忘，或把 410 并进 404），不许在实现段用「按路径查 tombstone」硬凑，因为 service 手里只有 ID。

顺带更正两处文档欠账：`outbox_events` 在本领域的写入点是**四处**不是三处（漏了 `project_file_parse.go:129` 那条 `project_file_parsed`；`store` 包生产 Go 里 `AddOutbox` 共 6 行＝本领域 4 处＋`mod_repo.go:355` 的 pack_lock＋`pack_repo.go:444` 的方法定义），以及 `ProjectFileDirectoryByPath` 原本自加的长度上限已去掉——0043 对目录路径只要求 `length(path)>0`，登记得了却查不回是一个假约束，测试里补了一条 154 字符深路径。

## 验证

**门禁不是一份电池一次跑完**，而是一道一道命令分开执行、日志由 `h07g7a-gates-summary.mjs` 从盘上重读再汇编，因此台账每行的 `detail` 是解析出来的而不是手抄的：25 行＝22 行命令（**16 道 pass/fail 门禁全部 `exit=0`**、2 行快照、4 行保留下来的脚本自身失败）＋3 行按已落盘记录求值的断言。命令日志的采集时刻实测 `07:35:34 → 08:26:09`：`07:46:06` 之前是第一批命令，`08:11:40` 与 `08:12:01` 是文档门禁在收尾重测里的一红一绿，`08:26:09` 是收尾脚本第一次崩溃的 console 被归档的时刻。台账按每一行自己的落盘时刻登记而不把它们并成一个窗口；盘上没有更早起始时刻的产物，本段因此不宣称任何更早的窗口。

- 定向：store 身份 12 条逐个 `--- PASS`／0 FAIL／0 SKIP（`h07g7a-store-focus.txt` 实测 `--- PASS=12`）；独立模块 `GOWORK=off` 测试 2 个包 ok、`vet` 无输出；vendored 匹配器测试 4 个包 ok／1 个无测试文件、`GOWORK=off go vet` 无输出。
- 全量回归：`go build ./...` 与 `go vet ./...` 无输出；无缓存 `go test -count=1 -p 1 ./...` 13 个包 ok（`internal/store` 38.212s、`internal/service` 67.104s、`internal/httpapi` 20.490s）、FAIL 0；两个 Go 模块 `go mod verify` 皆 `all modules verified`；4 个改动文件 `gofmt -l` 无输出；`apps/web3` 契约测试 130/130（`node --test tests/*.test.mjs`）、`tsc --noEmit` 通过、生产构建成功（第一次 7.38s、带退出标记的重跑 7.06s，留盘的是后一份）。
- 说法与形状：迁移连续性（`migration_files=43`、0001—0043 无缺号、`store.go:41` 常量 43、**本轮新增 0 条**）；`h07g7a-doc-anchors.mjs` 的 **43 条锚点全部命中**（43/43/0，检查的文件从 3 份增到 5 份），它把身份文件 11 处、journal 2 处、rename 4 处、delete 3 处、parse 与 `pack_scoped_repo.go`、两份 migration 的原文逐个重读而不是引用；同一段还断言了「不存在的东西确实不存在」——`routes_project_files.go` 与 `apps/web3/src/api/projectFiles.ts` 不在树上、`apps/server/internal/httpapi` 下的 `.go` 里把 `project-files` 字面量写出来的为 0 个文件、六个新端口的生产调用者 0 处、目录表 INSERT 1 处、条目行写入点 2 处、`'indexed'` 的生产写入点 0 处、身份测试文件 12 条用例。
- 纪律：staged 0、HEAD 与分支未变、`git status --porcelain -uall` 在 07:35 那次快照 3123 行（相对上一段登记的 3121 多出的两行逐一点名就是本轮新增的两个 Go 文件）；收尾之后最终行数以 `h07g7a-post-checkpoint-verification.json` 为准。

测试先行有两轮可复现的红：首红是 `TestWriteCompletionMintsTheEntryIDOnce` 读到 `entry_id` 为空（当时两条写入路径都还没有这一列），次红是上述 0036 守卫；另有 `Save` 不创建父目录导致的 `openat …tmp: system cannot find the path`。**这一轮的red日志没有像第六段那样逐份留档**，只留下后果与结论，按疏失登记而不是补写。

门禁脚本自己的毛病照实留着，一共四处，修的都是脚本不是断言。`gofmt` 那道沿用第六段那个把仓库相对路径拼进 `cd apps/server` 之后子目录的老 bug，第一次报回 4 条 `GetFileAttributesEx … cannot find the path`（`h07g7a-gofmt-broken-first-attempt.txt`，`exit=2`）。文档门禁跑了六遍，红的三遍各有各的原因：第一次红在它把 `AddOutbox` 按整个 store 包数却要求 4（实测 6 行），改脚本后绿，**但那一份红的日志被后一遍覆盖了、没能留下**，按疏失登记；第二次红是它把裸串 `07:21` 整体禁止，而契约有权在记录「`2026-10-11 07:21` 是个错宣称」时留下这个串（41 条断言里 1 条 FAIL），红原件留在 `h07g7a-doc-anchors-red-timestamp-assertion.txt`；第三次红是收尾重测才抓到的——改成「禁止完整日期形态」仍然过宽，因为它照样拒绝那些记录这次更正本身的句子（同一遍里 2 条 FAIL、原件 `h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt`），断言于是从「这个串不许出现」收紧成「每一处出现都必须在那一行里被推翻」，并把检查的文件从 3 份增到 5 份。第四处不在门禁里而在收尾脚本自己：它把 `state.json` 里的字符串状态 `task.verification` 当成数组来 push，在两处 HANDOFF 措辞纠正落盘之后、写 `state.json` 之前抛异常而死，整份 trace 留在 `h07g7a-close-first-attempt-crashed.txt`——那一跑没碰 `state.json`、没碰两份指纹记录、也没碰台账。改法是删掉那次 push（每一段的验收结论本来就走 `task.evidence` 四条），把两句纠正按原锚点还原之后重跑，所以本段的收尾记录是第二次运行的产物，而载体任务的验收状态照旧是 `partial`。四处共同点：脚本自身也是会被测出毛病的东西，而留证要留失败的那一份；被保留的绿 `h07g7a-doc-anchors-green-before-the-close-rerun.txt` 只证明它修好后的内容，它的采集时刻是复制时刻而不是运行时刻，台账那一行的 `detail` 里写明了这一点。

本段还抓出并更正了**自己写下的一处不实**：契约与 playbook 里那句落地时刻「2026-10-11 07:21」既不是任何文件的 mtime 也不是任何一道门禁的时刻。按 mtime 实测，铸造落进 `project_file_journal.go` 是 07:14:21、`project_file_rename.go` 是 07:14:42，`project_file_identity.go` 最后定稿 07:29:49（那次改动是一处注释更正），进度条目戳 07:33:50——所有引用已改成本来就存在的 07:14。同一处自审也把源码指纹记录里那句 `gate_window`（原本写 07:20:53→07:35:48，是上一段的窗口）换成了盘上可辩护的采集窗口，记录器随后重跑一遍，**2389＋233 个源码哈希与第一份记录差异 0**，这也是「五道门禁在 07:42—07:45 为重补退出标记而重跑期间代码树逐字节不变」的证据。

源码指纹后端 **2389** 个文件：相对上一段 `h07f-storage`（2387）改动 2（`project_file_journal.go`/`project_file_rename.go`）＋新增 2（`project_file_identity.go` 与它的测试）＋移除 0＝**恰好本轮声明的那 4 个文件**，`not_declared_by_this_round` 与 `declared_not_in_delta` 皆空；相对长程基线 `h02d-icon-bytes`（2367）改动 9＋新增 22、其余 2358 逐字节未变，剩下 27 个文件逐一按各段自己声明的 `this_round_files` 回落进 H07 第一至六段，**归属实测 27/27 命中、归属不了 0 条**。前端 **233** 个文件相对两份基线的改动／新增／移除全为 0。两份记录字段口径与上一段一致：仓库根相对、反斜杠键、大写 64 位 hex。

## 收尾（第二遍跑通，37 条断言 0 条失败）

`h07g7a-close.mjs` 对代码树只读，写出的只有 `state.json`、`h07g7a-post-checkpoint-verification.json`，以及对 `HANDOFF.md` 两处措辞的一次性纠正（锚点必须恰好命中一次，否则拒绝写入）。它**逐项重测而不是继承台账结论**：两份源码指纹记录里的 2389＋233 个路径逐个重新打开求哈希（缺失 0、哈希不一致 0，且按记录自己声明的选取规则当场重算得到的文件数与记录相等）；台账 25 行重新分类仍是 22 命令行／3 断言行，22 行里 16 行 `exit=0`、2 行快照、4 行保留失败，每条命令行点名的日志都在盘上、盘上的文本日志没有无人认领者；定向计数从日志本身重数（store `--- PASS` 12／FAIL 0／SKIP 0，后端 `ok` 13 个包／FAIL 0，模块 2 个包 ok，web3 pass 130／fail 0）；文档门禁在收尾里重新执行一遍（`exit=0`、43 条锚点全命中）而不是引用它的日志；`routes_project_files.go` 与 `apps/web3/src/api/projectFiles.ts` 此刻仍不存在、`httpapi` 的 41 份 `.go` 里 `project-files` 字面量命中 0 个文件（这三条是此刻重测）；八份已应用迁移（0035—0042）相对上一段记录哈希漂移 0 个且 mtime 全部早于 0043（按 epoch 比较，不按 ISO 字符串比较——上一段就栽在后者上）；本轮声明的 4 个代码文件没有一个在第一道命令门禁落盘（07:35:34）之后被改；共享开发库 `%TEMP%\mpack-data\mpackstation.db` 此刻 size `9453961216`、mtime `2026-10-08T11:08:05.468Z` 与上一段记录一致（仍然只 `stat`、没有打开、没有迁移、没有写）；七份产物扫描那个被推翻的落地分钟，它若还出现则所在那一行必定同时把它否定掉（未否定的行数 0）。

`state.json` 按原格式回写（CRLF、两空格缩进、逐字节往返一致，530926 字符），回写前断言**旧的工作树指纹确实等于** `sha256:`＋对旧 `status_porcelain` 按 `\n` 连接求出的哈希——能复现，才说明随后写入的新指纹是同一函数作用于同一数据而不是抄来的数。checkpoint 换成 `cp-2026-10-11-h07-entry-identity-ports`（落盘 2026-10-11 08:33:20），`repository.structure` 里那句 schema 描述从「本轮新增migration 0043」改口为「0043为上一段新增，实测0001—0043连续无缺号；H07第七段·上未新增任何migration」，`next_session.read_first` 在进度记录之后插入本段报告与台账 JSON。载体任务 `task-9e6b402b` 的 `evidence` 61→65（后端门禁／前端证据／代码产出／收尾核验四条）、`related_files` 184→195、`updated_at` 同步；**`verification` 仍是字符串 `partial`**——收尾新增一条断言盯住这件事，本段不提升任何任务的验收状态（前一遍脚本正是因为把这一栏当数组 `push` 而崩溃）。工作树：staged 0、HEAD `e683b07` 与分支 `DEV_2610-WK2` 未变，`git status --porcelain -uall` 在收尾写下任何新文件之前实测 **3156** 行＝登记的 3121＋新增 35，逐条都能归属本段、解释不了 0 条、消失 0 条；新登记的指纹同样当场复现。

两处一次性纠正落盘之后，本段又验证了「这段收尾不会被重复执行而悄悄追加四条 evidence」：把 `fs.writeFileSync` 打桩、让脚本照原样再跑一遍（因此它自己也不写任何文件），第一条失败断言是 `repository.structure` 那句已经被改口（`hits=0`），脚本按设计打印拒绝写 `state.json` 并以非零退出；`state.json` 与 `HANDOFF.md` 的 MD5 在这次打桩跑前后逐字节相同，证据目录的 `.json` 计数也没变。还有一处要按事实登记的弱点：两处 HANDOFF 改口之后文档门禁又跑了一遍、仍是 43/43/0，但**那一遍只输出到控制台、没有落盘**（改口写进去的数字本来就是收尾从盘上算出来的），所以盘上最新的绿色门禁日志仍是 08:12:01 那份，收尾记录里的 `doc_gate_rerun` 是它在收尾内部的重执行。

证据落在 `../../tests/evidence/resourcefs-2026-10-11/`，本轮前缀 `h07g7a`：`.txt` 24 份（16 道通过的命令门禁日志、2 份快照、4 份保留下来的脚本失败原件、1 份台账、1 份指纹记录器自己的 console），`.mjs` 4 份（`h07g7a-source-fingerprint.mjs`＋`h07g7a-doc-anchors.mjs`＋`h07g7a-gates-summary.mjs`＋`h07g7a-close.mjs`，前三份都可从仓库重跑），`.json` 3 份（两份指纹记录＋台账汇总）。收尾自己的产物不在上面这组数字里：`h07g7a-close-console.txt` 与 `h07g7a-post-checkpoint-verification.json` 由收尾记录自己逐项点名，而 `close.mjs` 数的盘面是它启动那一刻的（25 份 `.txt`／4 份 `.mjs`／3 份 `.json`，比上面多出的那一份 `.txt` 正是它自己第一次崩溃的 console——它被改名归档为第四份保留失败）。

## 剩余范围

登记扫描仍不存在。`project_file_entries` 里 07:14 之前登记的行 `entry_id` 仍是 `NULL`，`project_file_directories` 仍是空表且登记端口零调用者，因此**已导入包里的既有文件与既有目录照旧只能列出、不能按 ID 保存/移动/删除**；此后经写入链路新建或保存的文件才有可用 ID。契约覆盖真实包的必经下一步是那次扫描，而契约不接受「改成按路径写」这种把路径塞进路由的绕法。

写 service 之前必须先定夺契约「已知缺口」第 8 条（410 `project_file_gone` 今天不可达）：要么补一份按 ID 记账的删除备忘，要么把 410 并进 404 并改契约。之后的顺序照契约自己给的依赖顺序：service 八个方法（每个都经 `openBoundProject` 取得并关闭项目，用 `DomainError` 翻译哨兵而不是往 `writeHTTPError` 的大 switch 里加 case）→`routes_project_files.go` 注册八条并新增十六进制指纹版 `parseIfMatch`→web3 的 `src/api/projectFiles.ts` 补 zod schema、夹具与一条 `*-contract.test.mjs`；每条端点的验收以契约错误表为准，包括「同键不同载荷」与「名字已占用 vs 在途意图」这两组极易混为一谈的情形。137 条已注册路由里指向项目文件的仍为 0 条。

再往后：目录递归（单层 `CreateDirectory` 刻意一次一级，递归须先定规模预算与中断恢复；`Save` 今天仍不创建父目录）、目录级批次意图（空目录按事实不落意图，若要支持「删除一个非空目录」这类可恢复操作得先设计它）、启动恢复的可重复收敛（`RecoverProjectFiles` 仍只有进程启动一个调用点）、`outbox_events` 这张只写不读表的归宿（FS-07，含它两种并存的命名风格）、认识移动/删除的再索引队列、暂存残留与孤立 blob 回收，以及把 `../../api/errors.md` 里 `idempotency_conflict` 那一行从 409 纠正到 standards 既有的 422。

`-race` 本机不可用（cgo 需 gcc），本段不声称竞态证据。共享运行库仍是 schema 版本 39，0040／0041／0042／0043 都没有在那里应用；本段未起停 `scripts/dev.ps1`/`dev-stop.ps1`、未触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储回归与文档门禁证明，而不是由任何运行时行为证明；凡依赖跨平台语义的条款（大小写折叠、`CON` 一类保留名、链接位置）此刻只有 Windows/NTFS 的实测背景，Linux/macOS 仍标待验收。

H07 第七段·上不等于 FS-02 完成，更不等于 FS-00 至 FS-07 或 WK2-P01 完成；H01、H02 四段、H03 与 H07 前五段各自验收仍 pending，H04 需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移、未新增依赖、未 reset/clean 或广泛 stage 他人既有改动，`pack-44a01868d84cd1248352802b` 与原导入备份保留。
