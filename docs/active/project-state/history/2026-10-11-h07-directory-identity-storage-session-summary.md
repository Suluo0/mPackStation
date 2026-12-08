# H07 目录与条目身份存储阶段报告 · 2026-10-11 06:20:53

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。
本轮是 [文件与资源模块执行手册](../../architecture/resourcefs-agent-playbook.md) 的 **H07 第六段**，对应 [项目文件读写与变更序列契约](../../api/project-files.md)「实现本契约所需的改动」那 7 条编号项的第 **1、2、4** 条。进度表见 [后端独立文件与资源模块实施进度](../../issues/backend-project-filesystem-progress.md)，接力现场见 [HANDOFF](../HANDOFF.md)。

## 目标与进展

本轮的判据很窄：契约已经发布，但它自己列出的前置改动没落地之前，实现段无论怎么写都只能在错误的 schema 形状上猜测。所以这一段只做存储，不碰传输层——`CurrentSchemaVersion` 从 42 推到 43，八个端点仍然一个都不存在。

新增 `apps/server/internal/store/migrations/0043_project_file_directory_identity.sql`（55 行）给「目录」和「条目身份」各补一处存储事实：

- `project_file_directories`（`:7-21`）八列，主键 `(pack_id,root_id,id)`、`UNIQUE(pack_id,root_id,path_key)`、外键指向 `project_roots` 并 `ON DELETE CASCADE`；可空 `origin_key` 与 64 位小写 `payload_sha256` 是目录创建的重放凭证，因为目录刻意不落恢复意图，`Idempotency-Key` 没有别的行可以挂靠。
- 路径互斥写成**双向四个触发器**（`:26-37`）：目录插入与目录改路径各撞一次文件条目表，文件插入与文件改路径各撞一次目录表。`UPDATE OF path,path_key` 必须纳入，因为移动就是一次路径变更；只挡 INSERT 等于给移动留了一条绕过同一条规则的缝。
- 目录身份不可变只冻 `id`/`root_id`/`pack_id`（`:40-41`），`path`/`path_key` 仍可改——这是「ID 稳定、路径可变」的存储表达，也是移动之后旧 ID 仍然指向同一个目录的唯一依据。
- `BEFORE DELETE`（`:44-46`）在 `status='prepared'` 意图在场时不许删掉对应目录行，实现契约第 1 条末句的保留策略。
- `project_file_entries` 新增**可空** `entry_id`（`:48`）＋部分唯一索引（`:49`）＋「铸过就不许改写」的触发器（`:53-55`）。

模块侧 `DirectoryPage` 增加 `Total`（`modules/resourcefs/directory.go:30-35`、赋值点 `:166`），store 侧新增 `CountPendingProjectFileChanges`（`apps/server/internal/store/project_file_journal.go:382-391`）。

两处**有意偏离契约措辞**，都先写回契约再落地：`0035:63` 那条参照触发器是无条件的，实现加了 `WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`——SQLite 在迁移里算不出 sha256，既有行只能带 `NULL` 升级，照抄无条件形态会让未来那次「把 `NULL` 填成正式 ID」的登记扫描被这条约束自己拒绝；表级 `UNIQUE(pack_id,root_id,entry_id)` 改成可空列＋`WHERE entry_id IS NOT NULL` 的部分唯一索引，因为 `ALTER TABLE ADD COLUMN` 加不了表级唯一约束，而 `0015:14` 已是同一先例。对外语义一个字没变：铸过的 ID 永不改写。

本轮测出四条此前没核过的存储事实，它们决定了措辞能说什么：`RegisterProjectRoot`（`project_file_journal.go:38`）拒绝任何不等于该包已绑定 `instance_dir` 的目录，且 `project_roots` 带 `UNIQUE(pack_id,directory)`，所以「一个包多个可写根」今天在 store API 上写不出来，夹具里的第二个根只能直接 `INSERT INTO project_roots`；`file_objects.sha256` 是 `NOT NULL UNIQUE`；`mode` 有 `CHECK(mode BETWEEN 0 AND 511)`，POSIX 权限得存 420（0o644）而不是十进制 644；**生产代码里没有任何一处把 `project_file_changes.status` 写成 `indexed`**（`'indexed'` 在非测试 Go 里出现 0 次），改判 `superseded` 只有 `project_file_delete.go:139` 与 `project_file_parse.go:184` 两处，而 `project_file_parse.go:133` 会把 `parse_run_id` 挂在一条仍是 `pending` 的行上——所以 `pending` 的准确含义是「这条变更还没被同路径的更新版本取代」，不是「还没被解析」，契约里 `total` 的说法、代码注释与测试头部都按这个含义重写而没有夸大。

## 验证

33 道门禁全部 `exit=0`，单次顺序执行、汇总最后一次性落盘，窗口 2026-10-11 06:17:45 → 06:20:53。台账里 **13 行是各自带日志的执行命令、20 行是电池内按已落盘数据与树本身求值的断言**（断言行没有自己的日志，它的 `detail` 就是实测值）。

- 定向：store 12 项 PASS／0 FAIL／**0 SKIP**（`project_file_directory_identity_test.go` 的 11 条，含把 `CurrentSchemaVersion` 与 `MAX(version)`/`COUNT(*)` 一起对上 43、以及升级后既有行逐字节不变且目录表必须为空的保行测试；加 `TestCountPendingProjectFileChangesCountsOnePacksPendingRows`）；模块 `TestListDirectory*` 6 项。
- 全量回归：后端无缓存 `go test -count=1 -p 1 ./...` 13 个包 ok、`go build`/`go vet`、独立模块 `GOWORK=off go test -count=1 -p 1 ./...` 与 vet、固定原生匹配器测试/vet、`go mod verify`（all modules verified）、本轮 6 个 Go 文件 `gofmt`（日志为空）、前端 130/130 与生产构建。
- 形状与说法：迁移连续性（43 个文件、无缺号、常量 43）、0043 形状 17 条原文断言全部命中、契约与 playbook 与 `contract.md` 的「说的必须是现在的真话」门禁（stale 0／missing 0）、`docs/active` 相对链接。
- 纪律：staged 0、porcelain `-uall` 3116 行、HEAD 与分支未变；共享开发库 `%TEMP%\mpack-data\mpackstation.db` 只 `stat`（size 9453961216、mtime 2026-10-08T11:08:05Z、WAL 486460792／2026-10-08T18:15:09Z），没有打开、没有迁移、没有写。

测试先行仍是可复现的红：新 store 用例先败在 `no such table: project_file_directories`，`Total` 那条先败在 `first.Total undefined`。

电池自己的毛病照实留着。`gofmt` 那道把仓库相对路径拼进了 `cd apps/server` 之后的子目录，第一次报回 11 条 `GetFileAttributesEx … cannot find the path` 而不是任何真实格式问题——失败原件保留为 `h07f-storage-gofmt-broken-first-attempt.txt`，**修的是脚本不是断言**，整份电池随后重跑一遍；同一次自审里 `go mod verify` 与 web3 通过数两条断言补实、`encoding` 那处无意义三元式改掉、共享库文件名从 `mpack.db` 纠正为 `mpackstation.db`。「未编辑任何已应用迁移」在共享脏树里不能靠 git 读出来——0035—0042 本就是未跟踪状态，`git status` 对它们永远只有 `??`——本轮改为两件事：这八份文件的 mtime 必须都早于 0043 的写入时刻，且逐文件 SHA-256 记进账本供后续比对。

源码指纹后端 2387 个文件：相对上一段 `h07e-contract`（2384）改动 4＋新增 3＋移除 0＝恰好本轮声明的 7 个文件，`this_round_files_not_in_prior_delta` 与 `added_since_prior_round_by_others` 皆空；相对长程基线 `h02d-icon-bytes`（2367）改动 9＋新增 20、其余 2358 逐字节未变，属本轮的是 2 改动＋5 新增，其余 7 改动＋15 新增逐一回落进 H07 第一至四段自己声明的 `this_round_files`，故 `changed_by_others` 与 `added_by_others` 皆空。两套基线的字段口径写在记录的 `field_semantics` 里。前端 233 个文件相对两份基线的改动／新增／移除全为 0。指纹记录在电池之后重算过一次（记录时刻 06:28:38，`gates_replayed_for_this_record: false`，引用的窗口与台账数字仍是电池那一次）。

收尾核验由 `h07f-storage-close.mjs` 在 06:47:19 完成，它对代码树只读（不构建、不测试、不开库、不 staged），写出的只有 `state.json`、经记录器重跑的两份指纹记录、记录器自己的 console 日志和它自己的记录。这一道的价值在于**重测而不是继承**：`state.json` 回写前先确认旧的工作树指纹确实等于「对旧 `status_porcelain` 那 3093 行按 `\n` 连接求出的 `sha256:`＋小写 hex」，回写后从磁盘重读确认逐字节格式仍往返一致、本轮三条证据条目在册；两份记录里的 2387＋233 个源码路径逐个重新打开求哈希，与记录相符且一个不缺；台账 33 行重新分类仍是 13 命令行／20 断言行、逐条 `exit=0`、末行 `DONE`，13 份命令日志逐条在盘且没有无人认领的日志；定向计数从日志本身重数（store 顶层 12 项／`--- PASS` 12 行／FAIL 0／SKIP 0，模块 6 项，web3 `pass 130`／`fail 0`）；因为电池之后还改了文档链，读契约与 playbook 的断言在这里重跑——契约陈旧 0 条／缺失 0 条且其 SHA-256 与电池记录一致（文档链改的不是契约本身），playbook 四条字面量与 `contract.md` 指针全在，六份文档里本轮写下的未解析链接 0 条（唯一那条 `HANDOFF.md` → `../tests/evidence/workbench-2026-10-08/` 属继承，只登记不顺手改）；八份已应用迁移的 SHA-256 与 mtime 相对电池记录漂移 0 个，且没有一条 mtime 不早于 0043（0043 为 `2026-10-10T21:34:17.607Z`，已应用里最新的是 0042 的 `2026-10-10T18:14:40.375Z`）；本轮声明的 7 个代码文件没有一个在第一道门禁（06:17:45）之后被改；`routes_project_files.go` 与 `apps/web3/src/api/projectFiles.ts` 仍不存在，且 `apps/server/internal/httpapi` 下所有 `.go` 里把 `project-files` 字面量写出来的文件为 0 个——这条是此刻重测，不是继承台账那个「137 条路由、指向项目文件 0 条」；共享开发库此刻的 size 与 mtime 与电池记录一致（仍然只 `stat`）；八处时间戳对齐全为真。工作树：staged **0**、porcelain `-uall` **3121** 行，比电池的 3116 多 5 行，多的 5 行按创建时刻逐一点名就是本轮阶段报告、记录器 console 日志、第一次失败的收尾记录、收尾脚本本身与这次成功的记录；相对上一段 `state` 登记的 3093 行新增 28 条，其中本轮解释不了的 **0** 条、消失 0 条。

收尾脚本自己也被它自己的断言抓到两处毛病，两处都改脚本而不放松断言。一是把工作树指纹写成 `'sha256:'`＋**大写** hex、还多切了 7 个字符，而 `state.json` 里存的形态是小写 hex——「先验再写」的 bail 就放在写 `state.json` 之前，所以状态文件没有被写坏，本轮是从写入前的副本还原后一次重跑成功的。二是「0043 是最新的 migration 写入」这条用 `Math.max` 去比一串 ISO 字符串，JS 里这给出 `NaN`，而任何与 Invalid Date 的比较都是 false，于是一棵本来合格的树被判 FAIL；改成按 epoch 数字比较，电池一直是这么比的、它自己没写错。第一次失败的记录保留为 `h07f-storage-post-checkpoint-verification-broken-first-attempt.json` 而没有删掉。轮次戳仍是电池窗口末的 **06:20:53**——它标识这一段验收对应的是哪一次电池；收尾产物带自己更晚的 06:47:19，两者标识的不是同一件事。`state.json` 的证据条目从 58 增至 61（后端、前端、收尾各一条）、`related_files` 增至 184、checkpoint 换成 `cp-2026-10-11-h07-directory-identity-storage`、`repository.structure` 的 schema 改为 43，并写下「两处文档留下 33 与 39 两个陈旧数字」这一冲突而没有擅自挑一个数。收尾脚本因此是一次性的：它每一处文档替换都要求锚点恰好命中一次，此刻再跑会在写 `state.json` 之前就 bail，而不是把已改过的句子改第二遍。

那句被推翻的推定当时也在 `checkpoint.note` 里（脚本把它连同整段一起写的），06:59:43 用一条格式保持的写入就地更正：写之前断言整文件逐字节往返一致、且旧指纹仍等于对在册 `status_porcelain` 清单求出的 `sha256:`＋小写 hex，两项都过才落盘，再从磁盘重读复验（`note` 现为 5059 字符、证据 61 条与 `related_files` 184 条不变、porcelain 仍 3121 行、没有新增或删除任何路径）。`h07f-storage-close.mjs` 里那句原话按原样留着没改——它是 06:47:19 那份 `state.json` 的产出物，改脚本会让它与它实际写下的内容不再一致；这份取舍要读到这里才作数，脚本自身仍是跑第二次就在锚点上拒绝写入的一次性产物。

证据目录：`../../tests/evidence/resourcefs-2026-10-11/`（本轮起按日期分目录，前五段在 `../../tests/evidence/resourcefs-2026-10-10/`）。含 3 份 `.mjs`（`h07f-storage-gates.mjs`＋`h07f-storage-source-fingerprint.mjs`＋`h07f-storage-close.mjs`）、16 份 `.txt`（13 命令日志＋1 汇总＋1 保留的红＋1 指纹记录器的 console 输出）与 5 份 `.json`（`h07f-storage-gates-summary.json`、`h07f-storage-backend-verification.json`、`h07f-storage-frontend-verification.json`、收尾的 `h07f-storage-post-checkpoint-verification.json` 与保留的第一次失败版）。

一处继承快照被本轮作废：`directory.go` 因新增注释与字段整体下移 6 行，本轮把契约与 playbook 里全部 `directory.go:` 引用按原文重新对齐，而第五段的文档门禁 `h07e-contract-contract-facts.mjs` 把旧行号 `directory.go:141-145` 钉成必须出现的字面量、把 `directory.go:129` 列为禁止出现，重跑必然 FAIL。本轮声明该快照作废，行号以对齐后的引用为准——这是「文档门禁钉原文」这一设计的代价：它防住了漂移，也要求在合法改动时由改动的那一轮把话说清楚。

## 剩余范围

`project_file_directories` 今天是一张**空表**，既有 `project_file_entries` 行的 `entry_id` 全是 `NULL`：表和列已经在，但还没被填。因此既有文件与既有目录仍然没有可用 ID——今天**新建的文件同样拿到 `NULL`**——`apps/server/internal/store` 与 `modules/resourcefs` 的非测试 Go 里 `entry_id` 命中 0 处，条目行只有两个写入点（`project_file_journal.go:232` 的 upsert 与 `project_file_rename.go:208` 的重插），列清单里都没有这一列——所以既有与新建的文件此刻都只能列出、不能按 ID 保存/移动/删除。这里原本写「新建的文件会在创建路径上拿到 ID」，06:56 按实测更正：那是没核对创建路径实际写哪些列的推定，ID 不会自己出现，要么在写入路径上显式铸造，要么靠那次登记扫描补齐。契约覆盖真实包的必经下一步是一次登记扫描，而契约不接受「改成按路径写」这种把路径塞进路由的绕法。

契约第 5—7 条未动：service 八个方法（每个都经 `openBoundProject` 取得并关闭项目，用 `DomainError` 翻译哨兵）、`routes_project_files.go` 加十六进制指纹版 `parseIfMatch`、web3 的 `src/api/projectFiles.ts` zod 与契约测试。137 条已注册路由里指向项目文件的仍为 0 条。再往后：目录递归（先定规模预算与中断恢复）、目录 journal 半部与目录级批次意图、启动恢复的可重复收敛、暂存残留与孤立 blob 回收、`outbox_events` 那 17 处无读者写入的归宿（FS-07）、认识移动/删除的再索引队列、超过 8 MiB 的正文通道，以及把 `../../api/errors.md` 里 `idempotency_conflict` 那一行从 409 纠正到 standards 既有的 422。

`-race` 本机不可用（cgo 需 gcc），本轮不声称竞态证据。共享运行库仍是 schema 版本 39，0040／0041／0042／0043 四条迁移都没有在那里应用；本轮未起停 `scripts/dev.ps1`/`dev-stop.ps1`、未触碰 `%TEMP%\mpack-data`（重启、迁移或目录重建须取得用户当轮明示），所以这一段由存储回归与文档门禁证明，而不是由任何运行时行为证明。凡依赖跨平台语义的条款（大小写折叠、`CON` 一类保留名、链接位置）此刻只有 Windows/NTFS 的实测背景，Linux/macOS 仍标待验收。

H07 第六段不等于 FS-02 完成，更不等于 FS-00 至 FS-07 或 WK2-P01 完成；H01、H02 四段、H03 与 H07 前五段各自验收仍 pending，H04 需用户当轮明示才开工。无提交或推送、未编辑任何已应用迁移、未新增依赖、未 reset/clean 或广泛 stage 他人既有改动，`pack-44a01868d84cd1248352802b` 与原导入备份保留。
