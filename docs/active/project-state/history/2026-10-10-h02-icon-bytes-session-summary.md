# H02 图标字节阶段报告 · 2026-10-10 23:51:48

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。工作树 `git status --porcelain -uall` 本轮结束时 2945 条，staged 0。

## 目标与进展

本轮交付 H02 第四段，把手册第2条剩下的「固定版本的图标字节」从缺口变成事实，并在同一轮把它的正式契约先定下来再谈调用者。链路是三段式的：`service/catalog_icon_bytes.go` 的 `recordIconBlobs` 在 `rebuildItemCatalog` **发布 generation 之前**把每个渲染结果写进 `<dataDir>/blobs/<sha1[:2]>/<sha1>`，把内容地址回填到 `store.CatalogIcon` 新增的 `SHA1/Location`；发布器经已有的 `registerScopedFile` 把它落成 `file_objects.sha1` 与一条 `availability='available'` 的 `file_locations`（`apps/server/internal/store/catalog_generation_repo.go:215`）；读取侧新增 `store/catalog_query_icon_file.go:ReadCatalogIconFile` 返回**这一代自己登记的** blob 事实，`service.ReadCatalogIconBytes` 打开该地址并在出图前把长度与 SHA-256 跟本代记录逐字节比对。未新增 migration：`file_objects.sha1` 与 `file_locations(location,availability,verified_at)` 在 0015 已存在，本轮只是把本来该填的列填上真值。

写入顺序与「谁拥有地址形式」是两个有意识的决定。**先写字节、后发布**：中断只会留下不被任何行引用的孤立 blob（可回收，GC 属 FS-07/H07），而反过来会留下指向空气的行，那是不可服务的状态。**落点形式由 `blobstore.Store.Location(digest)` 单独提供**：此前 `Put/Open/Remove` 各自用 `filepath.Join` 拼路径且只校验摘要长度为 40，服务层若自己拼一次就多写了一份约定；现在四处共用同一个形状，且校验改成 `^[0-9a-f]{40}$`，从库里读出的带分隔符或大写的坏值不再有机会变成越界路径。

契约的核心是**四种「没有字节」互不等价**：404 `catalog_key_not_found`（这一代没发布过这个 key）、404 `icon_not_recorded`（没有 `catalog_icons` 行）、404 `icon_failed`（有非 `ready` 行、带渲染器原因）、404 `icon_bytes_unrecorded`（`ready` 行但这一代未登记落点——正是本轮之前发布的每一代的真实形状），另有 409 `icon_blob_unavailable`（登记了落点而本机文件已不在）与 409 `icon_blob_corrupt`（文件在但指纹或长度不符，或落点不是合法地址）。把前四种合并成一个「没有图标」是本轮最容易被写坏的地方：`icon_bytes_unrecorded` 是历史事实而不是损坏，`icon_failed` 是渲染器当时的判断，`catalog_key_not_found` 说的是版本而不是图标，任何合并都会让客户端替它没查过的东西说谎。`file_locations.availability` 有意不作为判定依据：读取每次都按本代记录的 SHA-256 重算，所以一个被标成 `missing` 或 `corrupt` 的行既不会让好字节被拒、也不会让坏字节被放行。

新端点 `GET /api/packs/{packId}/catalog/resources/{keyId}/icon` 只出字节：`Content-Type` 取该代记录的 mime，`X-Content-Type-Options: nosniff`，`ETag` 就是状态读取里已有的 `inputSha256`；带 `generation` 时 `Cache-Control: private, max-age=31536000, immutable`（一代的图标行写完不再改），省略时 `private, no-store`（跟随当前版本，下一次重建就换内容）。本轮**不实现** `If-None-Match`/304：命中 `immutable` 的客户端不再发请求，没命中时重复 200 的代价是一张固定尺寸小 PNG，加条件请求只会多一条没有测试价值的分支。单个图标超过 1 MiB 时不登记落点、只在任务 `warnings` 里说明并继续发布——渲染器只产固定尺寸小 PNG，超上限说明写入方错了而不是图标大。

## 验证

测试先行落在四层，且每一层都先见过失败再实现：blobstore 的 `TestLocationRecordsThePathPutWrites` 钉住「登记下来的地址就是 `Put` 写过、`Open` 读回的那个」，并逐个拒绝空串、大写、非十六进制、以 `..` 开头和带分隔符的 40 字符串；store 的 `TestCatalogIconFileReadReportsTheBlobItsOwnGenerationRecorded` 用两次真实发布证明被钉住的旧 generation 仍报自己那代的 `sha256`（新一代换图不回溯旧代），非 `ready` 行不声称有 blob，从未尝试的 key 返回空状态而不是替它编原因，未发布的 key 返回 `ErrCatalogKeyNotFound`；`TestCatalogIconFileReadDistinguishesNoBytesFromNoIcon` 钉住「无行」与「有非 ready 行」不互换；service 的四个用例证明写入先于发布、字节真的落在被登记的路径上、超限只警告不登记、四种 404 与两种 409 各自独立；httpapi 的 `TestCatalogIconBytesEndpoint` 从 live 响应断言响应头、字节内容与逐条错误码，并在删掉 blob 文件之后拿到 409 `icon_blob_unavailable` 而不是空图或「没有图标」——keyId 全部由 `/catalog/names` 的真实响应取得，测试没有自己重算作用域 ID。

16 道门禁全部 `exit=0`，单次顺序执行、汇总在全部完成后一次性落盘：独立模块 `GOWORK=off` 测试/vet、固定原生匹配器测试/vet、本轮与既有读取链路共 23 个 Go 文件的 `gofmt` 收窄检查、后端无缓存完整 `go test -count=1 -p 1 ./...`（13 个包 ok）、`go vet ./...`、blobstore 地址定向 5 项、store 图标定向 4 项、service 图标定向 12 项、httpapi 图标定向 2 项、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、两个契约测试文件 14 项、前端 26 个测试文件 130 项、生产构建（`tsc -b && vite build`，含类型检查）。源码指纹后端 2367 个文件相对 H02 第三段基线（2362）改动恰为本轮 6 个、新增恰为 5 个、移除 0，`changed_by_others` 为空，即这轮在共享脏树里只写了它声明碰过的文件；前端 233 个文件改动、新增、移除全为 0——本轮前端一行未动，前端三道门禁因此只证明「后端加了一个二进制端点之后，未改动的 apps/web3 仍全部通过、夹具仍逐字段匹配 live 响应、生产构建仍成功」。`MPACK_RECORD_WEB3_FIXTURES` 本轮未设置，两个 HTTP 夹具只被比对而未被重写，这也证明新端点没有改动任何 JSON 响应形状。

## 剩余范围

没有任何调用者：工作台仍用 `GET /api/packs/{packId}/catalog/icon?itemId=`（旧兼容表的 BLOB，按 `(pack_id,item_id)` 取、不带 generation），把它换成新端点并按四种「没有字节」的事实分别出话术属 H04 的页面接线；`editor/ModeIndex.tsx`、`ItemGrid`、`RecipeCard` 仍走旧 Provider 全目录，页面级与浏览器级证据仍缺。两端 dev 服务本轮未起停——`scripts/dev.ps1`/`dev-stop.ps1` 与 `%TEMP%\mpack-data` 的重启、迁移、目录重建必须拿到当轮用户明示，本轮因此没有真实包回归。旧 generation 不回填：本轮之前发布的每一代都没有 `file_locations` 行，其图标一律读作 `icon_bytes_unrecorded`，要拿到字节必须重建一代；`availability` 标记也不作为读取判定。孤立 blob 的回收未做（FS-07/H07）。`If-None-Match`/304 未实现。H02 剩余仍是：深层嵌套标签的逐成员证据（需解析器与发布器一并改）、`mention` 与确定输入/输出的分开查询展示、成员反向分页共用游标格式；H03 的调用者侧（含 generation 的缓存键实际被页面使用）与 H05—H07 未动。H01/H02/H03 的验收都还是 pending：本段落地不等于 H02 验收，更不等于 FS-00 至 FS-07 或 WK2-P01 完成。

本轮未重启或迁移共享服务、未另起实例、未加载新 schema、未导入新包、无浏览器回归、无游戏/GPU 压力/分析器/强制 GC、无提交或推送，`pack-44a01868d84cd1248352802b` 与原导入备份保留，未 reset/clean 或广泛 stage 他人既有改动。

契约：[固定版本的资源摘要、批量名称、图标状态与图标字节契约](../../api/catalog-resource-detail.md)。证据：`h02d-icon-bytes-backend-verification.json`、`h02d-icon-bytes-frontend-verification.json`、`h02d-icon-bytes-gates-summary.txt`、16 份门禁日志与 `h02d-icon-bytes-post-checkpoint-verification.json`，见[证据目录](../../tests/evidence/resourcefs-2026-10-10/)。收尾验查重算了上述两份证据记录的 2367＋233 个源码哈希（0 处不一致、0 个缺失）、把 16 道门禁的退出码与日志逐条对上汇总台账、确认没有任何门禁日志比它声称覆盖的源码更旧、状态检查全真、本轮文档无新增断链；它第一版报的 233 个「缺失文件」是校验自身写错——`apps/web3` 基线的键本来就是 web3 相对路径，却被按仓库根解析，于是每个文件都读成不存在。改成按各自基线目录重算后通过，本轮没有为了让检查通过而改动任何源码、日志、文档或状态字段，这段经过记在该文件的 `check_history` 里。`repository.status_porcelain_entries` 是状态刷新时的 2945 条，而 `status_porcelain_live_entries` 是 2946 条：多出的那一条就是这份收尾验证据自身写进目录，差额由文件自己写明。
