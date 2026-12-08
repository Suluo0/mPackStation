# H02 图标失败原因阶段报告 · 2026-10-10 23:01:38

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。

## 目标与进展

本轮交付H02第三段，把手册第2条剩下的「对缺失/不支持/失败返回真实状态」里能由 generation 真正承载的那部分落成事实：发布器为渲染失败的 key 落一行 `catalog_icons(status='missing', reason=<渲染器当时的原因>, source_kind='model', renderer_version=<尝试版本>)`，文件、宽高、mime 与 `input_sha256` 一律 NULL，也不写 `catalog_icon_inputs`（`apps/server/internal/store/catalog_generation_repo.go:229-241`）。成功行仍在 `:206-228`，两侧引用的渲染器版本取自新常量 `catalogIconRendererVersion`（`:282`），因此「哪个渲染器尝试过这个图标」只在一处拼写。无需新 migration：`reason` 列在 0015 已带 `NOT NULL DEFAULT ''`。

读取端口只多取一列：`/catalog/names` 的批量投影与 `/catalog/tag-members` 的成员投影各在已有的 `catalog_icons` LEFT JOIN 上加 `COALESCE(ic.reason,'')`（`catalog_query_detail.go:145`、`catalog_query_tag_members.go:131`），service 的 `CatalogIconStatus` 追加 `reason`，web3 的 `catalogIconStatusSchema` 从 `ready|none` 扩为 `ready|missing|none`，并按状态约束负载：ready 必须带齐宽高、mime、64位 SHA 与渲染器版本且**不**得带原因；missing 必须带原因与尝试过的版本且不得声称有字节；none 不得携带任何事实。未知状态照旧让整个读取在客户端边界失败而不是被猜成邻近值。`reason` 有意是开放字符串而不是枚举：它的取值来自渲染器（今天 `missing_texture`/`requires_tint`/`unsupported_rotation`/`unsupported_model`，见 `internal/service/item_icon_render.go:87,96,140,233` 与 `item_model_resources.go:412,427,430`），渲染器多一种判定不需改契约。

两处判定按事实而不是便利。落行条件写成 `IconStatus=='missing' && IconReason!=""`：没有原因的 missing 只可能来自手工夹具而不是渲染器，把它写成行等于把「未记录」伪装成「记录了一个没有原因的失败」；从未尝试渲染的 key（没有 item 模型）继续不落行，所以 `none` 仍然只由「本代没有图标行」推导，读取端口不会替未尝试的 key 编造原因。第二个取舍是历史不对称：失败行只由新发布的 generation 写出，**不回填旧 generation**，此前版本对失败 key 仍读作 `none`；这与「同一版本的图标字节本来就只能在该版本发布时确定」是同一件事，已在契约文档里作为独立小节写明而不是藏进缺口清单。

## 验证

测试先行的两处都要求它先失败再实现：store 的 `TestCatalogGenerationRecordsIconFailureReasons` 用一次真实发布（一个成功 key、`missing_texture` 与 `unsupported_model` 各一个、一个从未尝试的 key）断言行形状、外键检查为空、`catalog_icon_inputs` 零行、同一 key 在 `ResolveCatalogNames` 与 `ReadCatalogTagMembers` 逐字段一致，并在第二次发布修复其中一个 key 后证明被钉住的旧 generation 仍保留自己那代的失败事实；service 的 `TestCatalogIconStatusReportsOnlyPublishedFacts` 锁定 DTO 的 JSON 键顺序、ready/missing/none/未知状态四个分支的负载，并用 `reflect.DeepEqual` 要求两个读取端口的图标映射不得各自演化。

14 道门禁全部 `exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块 `GOWORK=off` 测试/vet、固定原生匹配器测试/vet、本轮与既有读取链路共 14 个 Go 文件的 `gofmt` 收窄检查、后端无缓存完整 `go test -count=1 -p 1 ./...`、`go vet ./...`、store 图标定向（2 个顶层测试）、service 图标定向（1 个）、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、两个契约测试文件 14 项、前端 26 个测试文件 130 项、生产构建（`tsc -b && vite build`，含类型检查）。源码指纹后端 2362 个文件相对 H03 基线改动恰为本轮 10 个、新增 0、移除 0，其余 2352 个逐字节未变；前端 233 个改动恰为本轮 5 个、新增 0、移除 0，`changed_by_others` 两侧皆空，说明这轮在共享脏树里只写了它声明碰过的文件。第一次运行时门禁全绿但前端指纹采集把键写成了仓库根相对路径，与基线的 `apps/web3` 相对口径不符（表现为全部文件被判新增），修正口径后 14 道整体重跑，而不是只改证据 JSON。两个 HTTP 夹具由 `recordWeb3Fixture` 在 `MPACK_RECORD_WEB3_FIXTURES=1` 下从 live 响应重录，随后的普通运行逐字段比对通过，因此夹具既不能手工编造也不会因代际漂移而失真。

收尾验证（`h02c-icon-post-checkpoint-verification.json`）把两份证据里记录的 2362+233 个源码哈希全部重算、逐条比对退出码与日志时间，并按状态文件反查检查点、验收与诚实标记，20 项状态检查全真、哈希不一致 0、缺失文件 0、没有任何门禁日志比它声称覆盖的源码文件更旧。这一轮第一次运行报了 2 项失败，查下来都是**校验脚本自身写错**而不是树有问题：发布器断言把 SQL 里的 `?` 直接写进正则（`?` 在正则里是量词，永远匹配不上真实的 INSERT 文本），另一条假定 `state.json` 每条 `evidence[].source` 都必须是文件路径，而历史约定里 61 个任务中有 60 个用文字定位（如 `session 2026-09-01`、`commit 7d5bf91 / Luna 独立复验 2026-08-29`、`docs/active/api/contract.md:50 + 轮询实测`）。两条都改成对真实契约的断言后重跑，本轮没有为了让检查通过而改动任何源码、日志、文档或状态文件；这段经过记在证据的 `check_history` 字段里。

## 剩余范围

没有任何页面调用者：`editor/ModeIndex.tsx`、`ItemGrid`、`RecipeCard` 仍走旧 Provider 全目录，本轮只改发布与读取链路和前端边界，接入与浏览器回归属 H04/H05；两端 dev 服务本轮未起停（共享数据目录的重启/迁移须当轮用户明示）。固定 generation 的图标字节仍缺——`registerScopedFile` 从不登记 `file_locations`，`catalog_icons.file_id` 指向无字节的对象，按 key 出图仍要改发布链路。旧 `/catalog/icon` 兼容调用未改，含 generation 的图标缓存键属 H03 的调用者侧。深层嵌套标签的逐成员证据、`mention` 与确定输入/输出的分开查询展示、成员反向分页、「这个版本没记录字节」与「这个 key 没有图标」在字节读取上的区分仍未做。H01/H02/H03 的验收都还是 pending：本段落地不等于 H02 验收，更不等于 FS-00 至 FS-07 完成。
