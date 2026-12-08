# H07 目录原语阶段报告 · 2026-10-11 03:26:17

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。工作树 `git status --porcelain -uall` 本段交接写下时 3056 条，staged 0；随后的文档刷新与收尾验证各自再写文件，精确条数以 `../../issues/backend-project-filesystem-progress.md` 与 `../../tests/evidence/resourcefs-2026-10-10/h07d-directory-post-checkpoint-verification.json` 自己记录的为准（后者的数更大，这条差额由该文件自己写明，不悄悄改状态记录）。

## 目标与进展

本轮交付 H07 第四段，把 FS-02 里「目录」这件一直只能靠宿主侧 `Mkdir` 或 `Save` 顺带满足的事做成模块层两个可以被命名的入口：`modules/resourcefs/directory.go` 的 `CreateDirectory`（一次一级建真实目录）与 `ListDirectory`/`DirectoryPage`（有界分页读单层），`Project` 各带一个转发方法。本轮**只改 `modules/resourcefs`**：没有 migration，`CurrentSchemaVersion` 仍是 42；没有 service 方法；没有 HTTP 端点；没有为 FS-02 定任何端点名字；`apps/web3` 一行未动。

这一步刻意停在模块层，理由是本项目的既有纪律「端点名字先定正式契约再写调用者」：`backend-project-filesystem.md` 第 329 行的 `POST /api/packs/{packId}/project-files` 与第 332 行的 `DELETE /api/packs/{packId}/project-files/{entryId}` 都还是草图，在名字定下来之前给目录补主机侧实现只会造出第二个要改的调用面。空目录也没有可被日志化的事实：它不带字节，也没有内容版本号可供调用方期望，所以 `CreateDirectory` **不写 journal、不暂存字节**——落一条意图只会声称这次调用已经完成它。这是继移动之后第二次按事实而非措辞偏离手册「每类操作都要…持久意图、可恢复字节」，偏离与理由都写进 playbook 而不是默认成立。

拒绝次序按「谁的事实更属于调用方」排：`ValidatePath` 先答路径本身可否寻址；写策略（`Writable` 与 `WriteAllowed`）排在父目录缺失**之前**，因为「你不许在这里建」是调用方带来的事实，而父不存在是一条可重试的路径状态；然后 `requireDirectory` 要求父是一个已存在的真目录；再对整条名字逐段复验链接（`check`，此前只观察过直接父目录）；已占用按 `ErrConflict`、命中链接按 `ErrPath`——要目录而那里有内容，是调用方要做的决定，不是一次可以白送的「已经完成」；最后恰好一次 `Mkdir`，其 `fs.ErrExist` 也归成同一个 `ErrConflict`，因为只有外部写者能在这中间造出那条路径，那是同一个拒绝而不是另一种结局。**不递归**：`top/deeper/deeperstill` 在 `deeper` 缺失时被拒且不留下半成品，与 `Save` 的父目录规则同源，于是两条写入路径共用一条形状规则。

有界分页要说实话：**有界的是响应而不是扫描**。`os.Root` 没有可 seek 的目录游标，一页仍要把这一层读一遍，买到的保证是「调用方永不一次拿到整层」，不是「宽目录变便宜」。默认 200、上限 500，越界页大小按 `ErrPath` 拒——这与 `Project.Query`（`project.go:391`）既有约定一致，因此本轮**刻意没有**新增 `ErrInvalidArgument`：多一个错名会让「参数越界」在同一个包里有两个答案。游标只能是本层的一个条目名（含 `/` 或未过 `ValidatePath` 一律拒），页窗口被复制出来以免整层的后备数组被留住；`.resourcefs-…deleted` 这类暂存名继续既不出现在页里、也不能当游标或目录名被寻址。跨平台可解释性同样处理过：早先草稿里的 errno 文本匹配（「是不是 not-a-directory」）按设计被换成确定性的 `ErrPath` 规则，因为 errno 文案不是每个平台同一句话。

收敛到一处权威是本轮改动既有文件的全部理由：`Root.Mkdir` 变成 `CreateDirectory` 的包装（此前它自己判一遍策略、自己调一次 `Mkdir`，同一个动作有两套拒绝次序；现在只剩一处，代价是它的错误面从 errno 变成 `ErrPath`/`ErrConflict`），`List` 与 `ListDirectory` 共用同一段 `listLevel`（「跳过暂存名」这条规则不能被写两遍），`Entry` 的构造抽成 `entryOf` 供读取与创建共用，`parentOf` 进 `path.go`。**`requireDirectory` 没有去替换 `rename.go` 的 `renameTargetParent`**——这是本轮差点做错的一处：`ApplyRename`（`rename.go:197-201`）需要原始的 `os.ErrNotExist` 才能把「目标父目录消失」判成 `ErrConflict`，换成返回 `ErrPath` 的谓词会让 `TestRenameRecoveryRefusesADestinationDirectoryThatVanished` 的 `ErrRecoveryConflict` 断言落空；两个谓词形状相似而结论不同，就分开存在并在 `directory.go` 写清为什么。

## 验证

测试先行这次是一条**可复现的门禁**而不是口头声明：脚本把 `modules/resourcefs` 整份复制进 `mktemp -d`、在副本里删掉 `directory.go`、对副本跑 `GOWORK=off go test ./...`，失败恰好停在 `files.go:327:14: r.CreateDirectory undefined`，**仓库本身没有被改动**。第一次复现报的其实是 `undefined: entryOf` 与 `undefined: parentOf`——那说明辅助函数放错了地方；把它们分别移到 `files.go` 与 `path.go` 之后，本轮的新增面才只剩 `directory.go` 一个文件。

13 个新用例钉住的形状：建出的目录是 `Entry{Directory:true,Path:"assets/new"}` 且随后能在其中 `Save`（journal 里仍然只有那一次写入，`prepared==1`）；两级缺失被拒且不造中间层；已占用（文件／目录）按冲突、父是文件按 `ErrPath` 且字节未动；14 个不可用名字（含 `CON`、尾随空格与点、含 `.resourcefs-` 的片段）全拒且磁盘无新增；只读根与被 `WriteAllowed` 排除的名字在「父目录不存在」之前就被拒、且那个名字从未被建出；关闭后的根与 Project 各回 `ErrClosed`；链接父目录对 `CreateDirectory` 与 `ListDirectory` 都回 `ErrPath` 且无字节逃出根；`Mkdir` 与 `CreateDirectory` 对同一形状给出同一个错；分页与 `List(".")` 逐条相等、无空洞无重复，游标越过末尾给出完整空页；越界限制与越界游标各自被拒；父不存在或不是目录被拒而空目录给出完整页。

一处值得单记的修正：链接用例的第一版是 `os.Symlink` 加跳过，实测 `A required privilege is not held by the client`——**被跳过的安全断言不等于断言过**。因此改用包内既有的 `makeDirectoryLink`（普通符号链接失败时退到 junction）并以 `t.Fatal` 收尾，目录定向 15 项因此 0 SKIP；代价照实写：Windows 上验的是 junction，Linux/macOS 的 `os.Symlink` 分支仍未运行。

22 道门禁全部 `exit=0`（窗口 2026-10-11 03:22:45 → 03:26:17，单次顺序执行、汇总最后一次性落盘）：上述测试先行、独立模块 `GOWORK=off` 测试/vet、目录定向 15 项（本轮 13＋两只同名既有约束 `TestDeleteOfADirectoryIsRefused` 与 `TestRenameRecoveryRefusesADestinationDirectoryThatVanished`）、`Rename` 定向 14 项、`Recover` 定向 13 项（前两段回归未被改掉）、固定原生匹配器测试/vet、本轮与既有读取链路共 46 个 Go 文件的 `gofmt` 收窄检查、后端无缓存完整 `go test -count=1 -p 1 ./...`（13 个包 ok，service 69s／store 36s／httpapi 22s）、`go vet ./...`、store 移动 8／删除 10／恢复 4／项目文件日志 34／升级 13 项、service 恢复 5／项目文件 11 项（本报告所有定向门禁的「项」按顶层测试函数计：`-run ProjectFile` 那道另有 2 只子测试、`-run ProjectFiles|ProjectIndex` 那道另有 7 只，两份日志里的 `--- PASS` 行数相应为 36 与 18）、`go mod verify`、两个契约测试文件 14 项、前端 26 个测试文件 130 项、生产构建（`tsc -b && vite build` 含类型检查）。源码指纹后端 2384：相对 H02 第四段基线 2367 改动 9＋新增 17、移除 0、其余 2358 逐字节未变，`changed_by_others` 与 `added_by_others` 为空（前几轮已认领的增量按它们自己记录的 `this_round_files` 归入 `changed_by_prior_round`/`added_by_prior_round`）；相对上一段快照 2382 改动 3（`files.go`/`path.go`/`rename.go`）＋新增 2（`directory.go`/`directory_test.go`）＝恰好本轮声明的 5 个文件，`this_round_files_not_actual` 与 `this_round_files_not_in_prior_delta` 皆空，2379 个文件逐字节未变。前端 233 个文件相对两份基线改动/新增/移除全为 0。`-race` 在本机不可用（cgo 需要 gcc，未安装），因此没有并发竞态证据。

两份记录在初次落账之后用 `node h07d-gates.mjs --reemit` 重出过一次，原因值得留下：初次落账的两份 JSON 里根本没有 `changed_by_others` 这个键（随后按字段核对的记账脚本因此报 `Cannot read properties of undefined`），而读者无法只凭 JSON 本身确认「本轮声明之外、也没被前几段认领过」的那一类改动确实是零。重出只补回这个字段——22 道门禁的退出码、参数与时间戳从那一次已经跑完的台账里重读、每份日志重新验在、源码指纹重新计算，**没有任何门禁被重新运行**，两份 JSON 里 `gates_replayed_for_this_record=false` 并留下 `record_reemit_note` 与门禁窗口。台账里测试先行那一道的参数是一段多行 shell 脚本，重出时把续行折回该道的 `arguments`，而不是把它截成第一行。

文档链本轮也出过一次自己的事故，照实留下：往进度文档 `## 验证记录` 插条时，我用「上一段整条 bullet 的开头」当替换锚点，吃掉了 H07 第三段那条的开头一句、并把新条插在了它之前。修法是重读该段而不是相信 diff——新条被移到末位，上一段那条按长度核对逐字节复原（1107 = 52 字开头＋1055 字残留，全文只剩一处该开头，bullet 次序 00:47→01:46→02:44→03:26），并重新测量 `docs/active` 的行尾（进度文档与 `state.json` 是 CRLF，playbook、HANDOFF 与历史报告是 LF，本轮每处写入都按各自文件的既有行尾落盘）。这次修正没有改动任何门禁结论，也没有借「重排」之名删掉别人的内容。

证据目录：`../../tests/evidence/resourcefs-2026-10-10/h07d-directory-backend-verification.json`、`h07d-directory-frontend-verification.json`、`h07d-directory-gates-summary.txt` 与 22 份 `h07d-directory-*.txt` 门禁日志、`h07d-directory-post-checkpoint-verification.json`。

## 剩余范围

平台边界是本轮自己的验收边界：**只有 Windows 证据**。分页与冲突跑在 NTFS 上，链接父目录验的是 junction，Linux/macOS 未运行，手册验收条「Windows/Linux/macOS 语义分别有证据」在目录这一项同样标待验收，不得由「测试通过」外推。

这一段还没有主机侧：没有 `DirectoryJournal` 半部、没有 migration、没有 service 方法、没有 HTTP 端点，因此目录今天在生产的调用面上等于零，`Save` 也仍不创建父目录。若要做「删除一个非空目录」这类可恢复操作，需要先设计目录级批次意图（一轮影响多少条路径、失败如何逐条定论），而不是给单层 `CreateDirectory` 补一张表。递归同样未做：它需要先有规模预算与中断恢复的设计，否则一次递归删除就是一个无界破坏面。`List` 与 `ListDirectory` 都仍是一次整层扫描（`os.Root` 无可 seek 游标），宽目录的读取成本没有被分页降低。

H07 之内仍未做：暂存副本与孤立 blob 的持续清理（FS-07）；已 `indexed` 文件被移动或删除后的再索引队列（引用方的解析要到各自下次重解析才改口）；`outbox_events` 仍无消费者，前三段写的事件继续只是与 Save 对称的残留；启动恢复的宿主入口仍只有进程启动这一个调用点，与在途写入并发重跑同一根会交错判定行的写入，做成可反复调用的收敛过程需要额外协调。FS-02 对外服务仍要先写正式 HTTP 契约（架构文档第 329/332 行只是草图）。H04 把物品列表与搜索接到 H03 请求存储、H05—H07 的迁移与真实包回归都未开始。

共享运行库仍是 schema 版本 39、跑着旧 binary，0040/0041/0042 都尚未在那里应用：本轮未起停 `scripts/dev.ps1`/`dev-stop.ps1`、未触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由模块层套件证明，而不是由任何运行时行为证明。H07 第四段不等于 FS-02 完成，更不等于 FS-00 至 FS-07 或 WK2-P01 完成；H01、H02 四段、H03 与 H07 前三段各自的验收都仍是 pending。本轮无提交或推送、未编辑任何已应用迁移（0035—0042 原样）、未新增依赖、未 reset/clean 或广泛 stage 他人既有改动，`pack-44a01868d84cd1248352802b` 与原导入备份保留。
