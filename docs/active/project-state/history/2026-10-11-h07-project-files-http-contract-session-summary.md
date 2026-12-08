# H07 项目文件 HTTP 契约阶段报告 · 2026-10-11 04:57:21

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。工作树 `git status --porcelain -uall` 在门禁跑完时 3091 条、staged 0；随后的文档刷新与收尾验证各自再写文件，精确条数以 `../../issues/backend-project-filesystem-progress.md` 与 `../../tests/evidence/resourcefs-2026-10-10/h07e-contract-post-checkpoint-verification.json` 自己记录的为准（后者的数更大，差额由该文件自己写明，不悄悄改状态记录）。

这一段是 H07 的第五段，也是**纯文档段**：它交付的是 `docs/active/api/project-files.md`——把完整方案里属于项目文件的那几条候选路径定成正式 HTTP 契约，并在 `docs/active/api/contract.md` 顶部指针段落登记（standards §8.1）。没有 migration，`CurrentSchemaVersion` 仍是 42；没有 service 方法；没有 HTTP 端点；`apps/web3` 一行未动。契约写下的八个端点名字，按 `contract-absent` 那道门禁的实测：本包 httpapi 现有 137 条已注册路由里指向项目文件的 **0 条**，`routes_project_files.go` 与 `src/api/projectFiles.ts` 都不存在。

## 目标与进展

为什么要先定契约：目录、移动与删除三段落地之后，主机侧对它们**一个调用者都没有**（`apps/server` 下 `CreateDirectory`/`ListDirectory` 零命中），前端接不上的直接原因就是端点名字未定。按本项目既有纪律「端点名字先定正式契约再写调用者」，这一段必须先做完，实现段才允许存在；反过来先写 handler 会造出第二个要改的调用面。

寻址规则是这段最要紧的决定，而且它建立在「今天做不到」的事实上：`project_file_entries` 的主键是 `PRIMARY KEY(pack_id,root_id,path)`，表里没有任何 ID 列，`file_id` 又是 `NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT`——每条条目行都必须指向一份真实字节，而目录没有字节可指。于是契约定为：**文件条目 ID 与目录条目 ID 各归各的载体**，`entryId = NewScopedID("pfile", …)` 在首次登记时铸造一次、存进行里、此后永不重算（移动改 `path` 不改 `entryId`，删除后重建得到新 ID、旧 ID 永不复用），目录另立新表而不是给 `file_id` 放开非空约束——那个约束是 blob 回收与完整性判定依赖的不变量。同时契约拒绝那条容易的错路：草案里的 `rootId=` 入参取消，因为一个包只有一个已绑定的根、`openBoundProject` 每次都用当前实例目录重新登记绑定，多收一个参数只是给调用方一个指向别处的机会。

`revision` 的传输形式同样从事实来：项目文件没有任何整数修订号——`file_objects` 只有 `sha256`（长度 64 的 UNIQUE 列），意图侧把它钉成 64 位小写，模块把 `expected` 当不透明字符串比较。所以契约定为**带引号的 64 位小写十六进制内容指纹**做 `ETag`/`If-Match` 的值，并明确声明它与 standards §3.5 示例（`If-Match: "3"`）的差异，而不是留到实现时临时决定；既有的整数版 `parseIfMatch` 不改宽，另加一个十六进制版，两套语义都留着。

幂等键不新建通用表：`Idempotency-Key` 就是意图行主键，而 §3.4 要的「同键同载荷重放返回原结果」正是 `Save`/`Rename`/`Delete` 已经写好的那段逐字段比对；目录创建刻意不写恢复意图，所以它的重放凭证落在目录表自己的 `origin_key` + `payload_sha256` 上。把同步写入塞进 `task_idem_keys`（一张键→`task_id` 的异步表）只会让重放多一次跨表推断。`reused` 由宿主在调模块之前读意图记录得出，不靠模块回传标志。

四种磁盘形状的分工是契约里唯一必须靠「调用位置」而不是错误对象来区分的地方：模块把「名字不合语法」「父目录不存在」「那是个文件」「路径上有链接」压成同一个 `ErrPath` 哨兵，而 standards §5.1 要 400 与 422 分开。取的办法是 service 在进模块之前先用**同一个**导出函数 `resourcefs.ValidatePath` 自判一次：它报错的走 400，它通过而模块仍 `ErrPath` 的走 422 并带 `parent_missing`/`not_a_directory`/`symlink_in_path`。这不是两套规则，是同一条规则的两个调用时刻。写策略拒绝排在父目录存在性之前（沿用上一段已落地的次序），412 与「外部写者已改盘」的 409 也各自独立成码。

`outbox_events` 从「待查的开放问题」被核成**残留**，数字写进文档：表由 `0002_v7_core.sql:298-312` 创建，本领域三个写入点全部经 `Repository.AddOutbox` 落表；生产代码里没有任何一处 SELECT/UPDATE/DELETE 它——`FROM outbox_events` 在 Go 中出现 7 次且全部在 5 份测试文件中，`delivered_at` 在 Go 中出现 **0** 次，只存在于列定义与那条索引里，因此从未被写过也从未被读过。契约既不删掉分布在 9 个生产文件里的 17 处写入，也不补投递器：那个决定同时牵动这张表、5 份测试的 7 条读取和一份仍在描述理想 dispatcher 的架构文档，不该在一份写入端点契约里顺手做掉，登记为 FS-07 收尾项。对外的「谁需要知道」因此只由 `GET …/changes` 的 `sequence` 游标承载，不承诺推送、不承诺投递次数。

契约同时把自己**不能**成立的部分列成 7 条前置改动与 7 条已知缺口，而不是写得像已经能用：最关键的一条是既有文件与既有目录今天没有 ID——列表来自磁盘真相所以能列出，但按 ID 保存/移动/删除都需要行，补齐要一次「读磁盘、铸 ID、落两张表、不动字节、不宣称已解析」的登记扫描。这条缺口不接受「改成按路径写」的临时绕法。另外登记了一处文档相互矛盾并取其一：`errors.md` 把 `idempotency_conflict` 放在 409，而 standards §3.4/§6.2 与既有实现都是 422——本文按 422 定契约，把 `errors.md` 那一行记为待纠正文本，不在别人的文档里擅自改结论。

## 验证

25 道门禁全部 `exit=0`，单次顺序执行、汇总最后一次性落盘（窗口 2026-10-11 04:53:49 → 04:57:21，Asia/Hong_Kong）。四道本轮自写的文档门禁承担这一段真正的验收：`contract-citations` 把 `project-files.md` 里 **138** 条 `path:line` 引用逐条落到树上（48 个不同文件、573 个行号全部在范围内，越界 0，除白名单里那 6 个「本文自己声明的前向引用」外无未解析项，且单独验那两份真实文件仍在册不存在）；`contract-facts` 断言 **156** 条承重主张（每条都是文档对树说过的一句话，含 outbox 结论赖以成立的那些计数）；`contract-absent` 把前向声明单独打出来（8 条端点声明、0 条已注册、现有 137 条路由、`routes_project_files.go` 与 `projectFiles.ts` 皆不存在、主机侧目录原语调用者 0、无迁移定义 `project_file_directories` 或 `entry_id`、schema 仍 42）；`contract-links` 走完 `docs/active` 全部 153 个 markdown 的 646 条相对链接，要求本轮所触三文件的未解析数为 **0**。

其余 21 道是**未改动代码的全量回归**，跑的理由是一条纪律：一份禁止实现的契约必须证明自己确实没实现。独立模块 `GOWORK=off` 测试/vet、目录定向 15 项、`Rename` 14 项、`Recover` 13 项（前三段回归未被改掉，0 SKIP）、固定原生匹配器测试/vet、本轮与既有读取链路共 46 个 Go 文件的 `gofmt`（日志为空即零未格式化）、后端无缓存完整 `go test -count=1 -p 1 ./...`（13 个包 ok，service 69.9s／store 35.9s／httpapi 21.6s）、`go vet ./...`、store 移动 8／删除 10／恢复 4／项目文件日志 34（日志内 `--- PASS` 36 含子测试）／升级 13 项、service 恢复 5／项目文件 11（日志内 18 含子测试）、`go mod verify`（all modules verified）、两个契约测试文件 14/14、前端 26 个测试文件 130/130、生产构建（`tsc -b && vite build`，3687 个模块转换成功、含类型检查）。定向门禁的「项」一律按顶层测试函数计，两种口径的差异在文档里写明而不是靠读者猜。

源码指纹给出的才是「代码零改动」的证据：后端 **2384** 个文件相对上一段 `h07d-directory` 快照改动 0、新增 0、移除 0，2384 个逐字节相同；相对 H02 第四段基线 2367 仍显示改动 9＋新增 17，那 26 个文件全部按前几段自己记录的 `this_round_files` 归入 `changed_by_prior_round`/`added_by_prior_round`，`changed_by_others` 与 `added_by_others` 皆空，`this_round_files` 为空数组。前端 **233** 个文件相对两份基线的改动/新增/移除全为 0。`-race` 在本机不可用（cgo 需要 gcc，未安装），因此没有并发竞态证据。

四道文档门禁的脚本被逐字节复制进证据目录（`gate_scripts_sha256` 记了四份哈希），这样证据目录里那四份日志可以从仓库自身重跑，而不依赖会话里的临时文件。

一处方法上的教训值得留下：只验「行号在文件范围内」的门禁放过了 **5 条错但仍在范围内的引用**（例如 `0035:11-21` 应为 11-23、`project.go:209-216` 应为 208-216、`directory.go:139-144` 应为 141-145、`pack_repo.go:444-449` 应为 444-451、`routes_catalog.go:65-85` 应为 65-84）。因此 facts 门禁改成对承重主张**钉住那一行的原文**，并加两条契约自校验（不得出现已被推翻的旧引用、必须出现改正后的引用），使未来的「修正」不能悄悄把错误放回来。它同时也拦下了一次自我伤害：本轮在「修」`httpapi.go` 的 408 映射时把它从正确的 285-286 改成了 286-287，门禁据原文断言判 FAIL，文档因此回滚——一个只读不判的门禁不会发现这件事。playbook 里另有三条早于测量写下的过期引用（`0035:16-28`、`project.go:209-216`、`pack_repo.go:444-449`）同样被改正并纳入断言。

本轮另两处手误照实写下来：facts 脚本初版有 12 处**期望本身**是错的（把 200 MiB 预算写成裸字面量、把 11 个被拒前缀的所在行写散、`pdir-` 前缀长度写成 30 而实为 29、把 `Idempotency-Key` 读取点按错的条数断言（实测四处）、把「八个 service 方法不存在」那条断言指错了查询对象），全部按实测改正而不是把断言放松；门禁脚本一次编辑把撇号写进单引号字符串，导致 `node --check` 之前整个文件语法失败、25 道一道没跑，发现后先语法检查再重跑。文档链上 `contract.md` 里有一条指向 `implementation-audit-2026-08-30.md` 的死链接，第一次补成 `../backup/...` 短了一层、被 links 门禁拒绝，改成 `../../backup/api/...` 才成立。剩下 22 条继承自更早文档的未解析链接（9 条在 `architecture/整合包与模组相关-表结构设计.md`，其 `../../apps/server/...` 指针都短一层；另有 design/HANDOFF 里指向 2026-10-08 证据的两条）本轮只登记、不顺手改，因为它们不属于这一段的责任面。

本轮没有运行时证据：八个端点还不存在，没有任何请求打过它们。文档链的落点是 `docs/active/api/project-files.md`（新建）、`docs/active/api/contract.md`（指针段落＋一条死链修复）、`docs/active/architecture/resourcefs-agent-playbook.md`（H07 第五段与三处过期引用）、`docs/active/issues/backend-project-filesystem-progress.md`、本文件与 `../project-state/HANDOFF.md`。

证据目录：`../../tests/evidence/resourcefs-2026-10-10/h07e-contract-backend-verification.json`、`h07e-contract-frontend-verification.json`、`h07e-contract-gates-summary.txt`、25 份 `h07e-contract-*.txt` 门禁日志、4 份 `h07e-contract-contract-*.mjs` 门禁脚本与 `h07e-contract-post-checkpoint-verification.json`。

## 剩余范围

契约的实现段才是下一个切入点，且必须按它自己给的依赖顺序：新迁移（目录表 + `project_file_entries.entry_id` 与不可变触发器）→ 模块给 `DirectoryPage` 带出整层计数 → store 的 pending 计数查询 → service 八个方法（全部经 `openBoundProject`，用 `DomainError` 翻译哨兵）→ `routes_project_files.go` 与十六进制版 `parseIfMatch` → web3 的 `projectFiles.ts` zod schema、夹具与一条契约测试。迁移编号在实施时读目录后再定，本文不预占。

契约明写不提供、因此仍欠的：既有文件与既有目录的 ID 登记扫描（不补则真实包里的既有文件只能列出、不能按 ID 写）；递归（须先有规模预算与中断中段恢复）；超过 8 MiB 正文的分片或直传（不为它留占位端点）；恢复判定的可重复收敛（今天 `RecoverProjectFiles` 只有进程启动一个调用点，409 `project_file_recovery_required` 对调用方是死路）；已 `indexed` 文件移动/删除后的再索引队列；目录的非空删除与目录级批次意图；`errors.md` 那一行 409 与 standards 422 的矛盾按本文结论纠正；`outbox_events` 那 17 处无读者写入的清理责任（FS-07）。

平台边界与本段结论的关系要说清：契约里凡依赖跨平台语义的条款（大小写折叠、`CON` 一类保留名、链接位置）此刻只有 Windows/NTFS 侧的实测背景，Linux/macOS 仍标待验收；本段自己没有在任何平台上新跑测试。共享运行库仍是 schema 版本 39，0040/0041/0042 尚未在那里应用；本轮未起停 `scripts/dev.ps1`/`dev-stop.ps1`、未触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由文档门禁与未改动的全量回归证明，而不是由任何运行时行为证明。

H07 第五段不等于 FS-02 完成，更不等于 FS-00 至 FS-07 或 WK2-P01 完成；H01、H02 四段、H03 与 H07 前四段各自的验收仍 pending，H04 需要用户当轮明示才开工。本轮无提交或推送、未编辑任何已应用迁移（0035—0042 原样）、未新增依赖、未 reset/clean 或广泛 stage 他人既有改动，`pack-44a01868d84cd1248352802b` 与原导入备份保留。
