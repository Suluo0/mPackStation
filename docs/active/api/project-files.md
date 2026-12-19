# 项目文件读写与变更序列契约

移动后的变更序列补充（2026-10-12 15:27:12）：移动保留旧路径事件/序号为历史并supersede，再原子追加目标路径的观察事件；字节未变也需要重新解析路径对应的资源身份。元信息operationId指向当前位置最新的写入或观察，不能假定它始终是最初保存的意图。移动重放不重复追加事件。已排队的旧路径任务、删除后的旧任务在租约/配置校验后安全退出；候选解析成功仍不代表generation已发布。

当前目录接入补充（2026-10-12 14:36:22）：已有条目支持[明确批次/按需登记](project-file-registration.md)，schema48区分观察与写入、复用原变更序列。目录页每页20项、选中后登记/预览、目录右键新建已有调用者；完整后台扫描、外部变化发布与真实包验收仍未完成。条目新增writable布尔字段，表达宿主位置策略，不能当作ACL/文件权限检查结果。

当前接入状态（2026-10-12 10:34:12）：八条HTTP端点及web3统一客户端已落地，生产路由导出fixture、前端八项定向回归与完整检查通过。客户端不是目录界面；既有文件/目录登记、修改后资源发布和真实包验收仍未完成。详见[阶段记录](../project-state/history/2026-10-12-resourcefs-file-client.md)。下文早期实施记录按各自时间理解。

记录时间：2026-10-11 04:15:09；本机时区：Asia/Hong_Kong。分支：`DEV_2610-WK2`。核对 HEAD：`e683b07db64bce838964451e31f8267a0db4f3db`。

关联：[接口设计规范](standards.md)、[错误码规范](errors.md)、[鉴权与安全边界](auth.md)、[完整方案](../architecture/backend-project-filesystem.md)、[接力手册 H07](../architecture/resourcefs-agent-playbook.md)、[实施进度](../issues/backend-project-filesystem-progress.md)。

本文把[完整方案](../architecture/backend-project-filesystem.md)第 327—336 行的候选路径里属于**项目文件**的那几条定成正式契约：一条列表、一条元信息、一条取字节、三条写入（创建、保存、移动）加删除，以及一条变更序列轮询。写下这些名字的时候，代码里**一个都还不存在**，也没有任何调用者——按 standards §1「实现与本文档冲突时，改实现」与 D-9「契约先发布，代码分批追平」，先定语义再写 service／httpapi／前端，顺序不可反。本文每条都注明它依赖的真实事实与文件行号，凡是需要新增存储或模块改动才能成立的，都在「实现本契约所需的改动」里逐条列出，不当作已经存在。

## 调用边界

- 一个包只有一个已绑定的项目根：`service/project_files.go:16` 的 `projectRootID(packID)` 生成 `project-root-…`，`openBoundProject`（`service/project_files.go:45`）是宿主取得文件能力的**唯一**入口，它每次都用包当前选定的实例目录重新登记绑定，目录与绑定不符就在读任何字节之前被拒。因此本文所有端点都不接受 `rootId` 参数：草案第 327 行里的 `rootId=` 取消，多余的入参只会让调用方有机会指向另一个目录。
- 每个请求打开自己的 `*resourcefs.Project` 并在返回前 `Close()`；`Root` 内部的写锁把同一根上的写入串行化（`modules/resourcefs/files.go`）。这带来一个必须说清的代价：并发写入是 N 次打开，而不是共享句柄，代价换的是「不存在跨请求的可变文件句柄」。
- 写策略由宿主决定：`projectFileWritable`（`service/project_files.go:70-78`）拒绝首段落在 `mods`、`libraries`、`versions`、`natives`、`.git`、`logs`、`crash-reports`、`cache`、`caches`、`saves`、`screenshots` 的名字，共 11 项。本契约不放宽它，也不在错误消息里回显被拒目录的绝对路径。
- HTTP handler 不执行磁盘读写：路由只做解码、参数校验与错误翻译，磁盘与库操作都在 service 层。
- **四条 GET 一律带 `Cache-Control: private, no-store`**（列表、元信息、正文、变更序列）。理由只有一条：这个领域的事实坐在磁盘上，可能被宿主之外的人改写，而本契约没有任何「磁盘已变」的推送通道——缓存住一条元信息或一页列表，就等于让一次 `If-Match`/`If-None-Match` 拿过期凭证去比对已经不存在的字节。元信息那一节原先只在自己的表格里写了这一条，第 6 条落地时把它提到这里当本文的通则，不再逐端点重复；正文端点原先没写，现在按同一条理由补上（它带 `ETag` 与 `If-None-Match`，但没有校验器能替一次 304 证明磁盘没变）。这是定夺，不是实现顺手加的头部。
- 鉴权与来源限制沿用AGENTS当前规则：本机单用户回环部署无写令牌；Origin白名单与Host校验沿用httpapi现有链。旧standards的X-MPack-Token描述不适用于当前服务。

## 资源标识：为什么是 ID，以及 ID 从哪来

草案第 338 行要求「资源标识使用稳定不透明 key ID，避免把命名空间 ID 或任意文件路径直接拼进路由」。写下本文时做不到：`project_file_entries` 的建表块里没有任何 ID 列，主键是 `PRIMARY KEY(pack_id,root_id,path)`（`store/migrations/0035_project_file_journal.sql:11-23`，位置主键在 `:19`），只有 `path_key` 规范化唯一约束（`:20`）；目录连行都没有——生产里只有两处给它**插入**行，`store/project_file_journal.go:251`（写入完成）和 `store/project_file_rename.go:210`（移动完成），另有两处删行（`store/project_file_delete.go:147`，删除完成时条目退出索引准入；`store/project_file_rename.go:205`，将动之前那个旧位置的行），两处插入都必带 `file_id`，而 `file_id` 是 `NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT`（`0035:15`）。**存储形状后来补齐了**（0043，见「实现本契约所需的改动」第 1 条的落地标注）：目录表 `project_file_directories` 已建立，`project_file_entries` 已带可空 `entry_id`；补齐当时只到形状为止。**铸造这一半现在也落地了**（2026-10-11 07:14，同一条的落地标注里记着）：写入完成那处把 `entry_id` 写进同一句 upsert，冲突分支用 `entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)` 保住行里已有的 ID，所以一次改写只换内容版本、不换身份，而一条扫描还没触及的 `NULL` 行会在它下一次被写入时自己拿到 ID；移动完成那处**不**铸造，它把 `project_file_rename.go:58` 读到的原行 ID 原样带到新位置，原行没有 ID 就仍然写 `NULL`——一次移动不该顺手凭空造出一个身份来。于是缺口不再是「连新建的文件也没有 ID」，而收窄成两条具体的事实：目录表在生产里只有一处 INSERT（`store/project_file_identity.go:183`，在 `RegisterProjectFileDirectory` 内部），而它现在有了第一个调用者（第 5 条的目录创建，`service/project_file_service.go:348`）——但那只在**新建**目录时写行，既有目录从未被登记，所以 `project_file_directories` 里仍然没有它们的行；本次改动之前就已登记的文件行 `entry_id` 也仍然是 `NULL`。两条都见「已知缺口」第 1 条。

所以本契约的寻址规则是：

- **文件条目 ID**：`entryId = NewScopedID("pfile", packID, rootID + "\x00" + path + "\x00" + revision)`（生成器 `store/pack_scoped_repo.go:553-556`，输出 `前缀 + "-" + hex(sha256 的前12字节)`，即 24 位十六进制；`pfile-` 前缀下总长 30 字符，`pdir-` 前缀下 29 字符，不可逆、不含斜杠，因此可以安全地做成一个路径段）。实现入口是 `store/project_file_identity.go:56` 的 `projectFileEntryID`，`revision` 取**首次登记那一刻**的内容版本。关键规则是**只在首次登记时铸造一次、存进行里、此后永不重算**：移动改 `path` 不改 `entry_id`，改写只换 `file_id` 指向的版本，所以客户端手里那个 ID 在一次 `move` 之后仍然指向同一个文件。把 `revision` 掺进哈希的理由只有一个：同一位置被删掉后再用**不同字节**重建，得到的是新 ID，而不是让客户端继续拿着一个指向已经不存在的字节的 ID；旧 ID 永不复用。
- **目录条目 ID**：`directoryId = NewProjectFileDirectoryID(packID, rootID, path)`（`store/project_file_identity.go:62`，即 `NewScopedID("pdir", packID, rootID + "\x00" + path)`）。目录**不**掺内容版本，因为它没有字节可指，也就没有「版本」这一说；这条规则同时让登记扫描和 `POST` 走同一个函数，不留两套口径。ID 存在新表里（该表已由 0043 建立，见「实现本契约所需的改动」第 1 条）。目录另立一张表而不是给 `project_file_entries` 放开 `file_id NOT NULL`：那个非空约束加 `ON DELETE RESTRICT` 是「每条条目行都指向一份真实字节」的不变量，blob 回收与完整性判定都靠它，目录没有字节可指。
- 两者都是**不透明字符串**，客户端不得解析、不得由路径自行拼接，长度上限 128（与既有意图表的 `CHECK(length(id) BETWEEN 1 AND 128)` 一致，`0035:26`）。
- **尚未登记的条目返回 `null` 而不是省略键**（standards §4.3）：磁盘上有、但从未走过本宿主的写入链路的既有文件，在 `project_file_entries` 里没有行，因而没有 `entryId`；磁盘上有、但从未由 `POST …/project-files` 建过的目录没有 `directoryId`。这类条目**能被列出、能被读取吗**——列出能（列表来自磁盘真相），按 ID 保存/移动/删除不能（没有 ID 可用）。补齐需要一次登记扫描，见「已知缺口」第 1 条，这是本契约与 FS-01 目录条目之间必经的一步，不在本文里偷偷用「按路径写」绕开。这一条对**新写的文件**已经不再成立：自 2026-10-11 07:14 起，凡经写入完成落进 `project_file_entries` 的行都会当场拿到 `entry_id`，`null` 剩下的来源只有「本次改动之前登记」与「目录」两类。
- **ID 寻址的 store 端口已经有了调用者**：`ProjectFileEntryByID`（`:87`）、`ProjectFileDirectoryByID`（`:116`）、`ProjectFileDirectoryByPath`（`:127`）、`RegisterProjectFileDirectory`（`:140`）、`ProjectFileDirectoryByOrigin`（`:209`，目录创建的幂等凭证）、`ProjectFileIdentitiesByPaths`（`:249`，一次列表的两趟查询）。它们对 `ErrNotFound`／`ErrConflict` 的封装就是下文各端点的 404／409／410 判据的来源，前置第 5 条的八个 service 方法已经把它们接上了（`apps/server/internal/service/project_file_service.go`）。**HTTP 调用者现在也有了**：第 6 条的八个路由注册在 `apps/server/internal/httpapi/routes_project_files.go` 并进了 `newRouter` 的注册列表，所以这些语义今天对外一条都已可达；仍缺的是前端调用者，那是第 7 条。

## GET /api/packs/{packId}/project-files

读出**一层**目录的一个有界页面。它对应模块的 `Root.ListDirectory`（`modules/resourcefs/directory.go:135`）与 `Project.ListDirectory`（同文件 `:190`），不递归、不读正文、不解析、不建索引。

| 参数 | 语义与限制 |
|---|---|
| `directoryId` | 可省略；省略表示已绑定的项目根。给了就必须能在目录表里查到，查不到是 404，不静默当作根 |
| `cursor` | 可省略。正常请求直接使用前次响应中的 `cursor` 或 `next_cursor`，继续同一次目录观察。旧版条目名游标仍兼容，会从一次新的观察继续。游标过期或绑定的目录改变时返回 409 `project_directory_snapshot_expired`，省略游标即可刷新。 |
| `limit` | 可省略；默认 20、上限 100，越界 400 `invalid_argument`（standards §3.3 与 D-15）。注意模块内部的默认与上限是 200／500（`directory.go:17-18`），那是宿主自己的预算，不对外暴露；service 在调用前把关，绝不把越界值传给模块去换 `ErrPath` |

响应（§3.3 的信封，`total` 必须是整数）：

```json
{"items":[{"kind":"file","entryId":"pfile-…","path":"config/a.json","name":"a.json",
 "directoryId":null,"size":1024,"mode":420,"revision":"<64位小写十六进制>",
 "indexed":true,"modifiedAt":"2026-10-11T03:26:17.123Z"},
{"kind":"directory","entryId":null,"path":"assets","name":"assets",
 "directoryId":"pdir-…","size":0,"mode":null,"revision":null,"indexed":null,"modifiedAt":"…"}],
 "cursor":"pfv1.directory-….0","next_cursor":"pfv1.directory-….1","total":2}
```

- `items` 的顺序是模块给定的稳定名称序（`files.go:104` 的 `List` 与 `:113` 的 `listLevel`），不是磁盘返回序；分页游标依赖它。
- `kind` 只有 `file` 与 `directory` 两个值。`entryId` 与 `directoryId` 恰有一个非 `null`，`null` 的语义是「本机磁盘有这个条目，但宿主还没登记它」，不是「没有」。
- `revision` 是被登记文件当时的 `file_objects.sha256`；`mode` 只在宿主登记过的位置有值，**Windows 不保存 POSIX 权限**，所以 `mode` 是登记时的记录值（`0035` 的 `CHECK(mode BETWEEN 0 AND 511)`），不是权威事实，前端不得据此显示可写性。
- `indexed` 表示该条目的变更是否已被摄取为解析输入；未登记条目为 `null`。本契约**不**承诺索引就绪——模块与 store 都不宣称这件事（`project_file_journal.go:369` 注释：这是待处理版本，不是已解析资源）。
- 恢复副本永远不出现在列表里：`.resourcefs-…deleted` 暂存名的过滤只写在 `files.go` 一处（`listLevel` 内），`List` 与 `ListDirectory` 共用它，本契约不接受「把这些名字也列出来」的任何参数。
- `total` 是本层的条目总数（不含被隐藏的恢复名）。它要求模块把已算出的整层数量带出来，见「实现本契约所需的改动」第 2 条（该条已落地为 `DirectoryPage.Total`）——整层本来就扫过一遍，计数不是第二次扫描；**有界的是响应，不是扫描**，这一句在 `directory.go` 的注释里已经写明，这里对外同样不谎称大目录便宜。
- 错误：401（GET 不需要令牌）、404 `pack_not_found`、404 `project_file_directory_not_found`、400 `invalid_argument`（游标或 `limit` 形状不对）、503 `not_ready`、408 `request_canceled`。可重试性按 §6.4：408 可重试，400/404 不可。

## GET /api/packs/{packId}/project-files/{entryId}

一个已登记文件条目的元信息，带 `ETag`，供写入前取期望修订。

| 响应头 | 取值 |
|---|---|
| `ETag` | `"<file_objects.sha256>"`，即响应体里的 `revision`，与图标字节端点同源的做法（`routes_catalog.go:75`） |
| `Cache-Control` | `private, no-store`：磁盘可能被外部改写，缓存一条元信息就会让 `If-Match` 变成过期凭证 |

响应体是列表里那一行的同构对象（同一领域概念只有一份结构，§4.4），另加 `path`、`sourceId` 与 `operationId`（本路径上最新那条变更行背后的写入意图 ID；移动只把仍是 `pending` 的变更行改到新路径，`store/project_file_rename.go:200`，所以一条早已作废的行不会冒充新位置上的写入意图）。错误：404 `project_file_entry_not_found`（ID 查不到，与「文件已从磁盘消失」分开报，见下）、410 `project_file_gone`（条目曾登记、字节已不在且宿主有删除记录；判据见「已知缺口」第 8 条，存储侧已落地——退役的 ID 会先抄到 tombstone 上（`0044`、`store/project_file_delete.go:161`），读端口是 `Repository.ProjectFileGoneByEntryID`（`store/project_file_identity.go:326`）；**这一档现在对外可达**——第 5 条的 service 方法构造它（有序判定在 `service/project_file_service.go:170`），第 6 条的 `GET …/{entryId}` 与 `GET …/{entryId}/content` 把它送上线路）、503。

「ID 查不到」与「文件不在了」是两件事：前者是客户端给了一个本包从未有过的 ID，后者是记录还在、字节没了。把它们混成一条 404 会让调用方以为自己拼错了 ID 而不去查外部改动。

## GET /api/packs/{packId}/project-files/{entryId}/content

出字节，不包 JSON。响应头：`Content-Type` 固定 `application/octet-stream`（项目文件的语义由路径与解析层决定，不在这里猜）、`X-Content-Type-Options: nosniff`。`ETag` 是本次实际读取正文的 SHA-256；外部修改后可以不同于元信息端点中最后登记的修订。请求可带 `If-None-Match`，仅与本次实际正文指纹匹配才返回 304 空体。读取不会把外部修改自动登记进写入日志或索引；service 返回的正文元信息以实际指纹为 revision，漂移时 indexed=false，写操作继续执行既有冲突校验。

- 上限是被宿主传给模块的预算：`openBoundProject` 传 `MaxFileBytes: modContentMaxJarBytes`，即 200 MiB（`service/project_files.go:49`、`service/mod_content_extract.go:22`）。超过就是模块的 `ErrTooLarge`（`errors.go:10`）→ **413 `payload_too_large`**（D-14 统一用这个码）。
- 读取按期望修订校验：`Root.Read(ctx, name, expected)` 在 `expected` 非空且与磁盘不符时给 `ErrConflict`（`files.go:232-233`）。本端点不带 `If-Match` 时读当前版本；带了就把值作为 `expected` 传下去，不匹配 → 412。

## POST /api/packs/{packId}/project-files

创建**一个**条目：文件或目录。一次调用一个效果，不递归、不批量。

| 字段 | 必填 | 语义与限制 |
|---|---|---|
| `parentDirectoryId` | 否 | 省略为项目根；给出则必须是已登记的目录 ID |
| `name` | 是 | **单个条目名**，不含 `/`；长度与形状受 `resourcefs.ValidatePath`（`modules/resourcefs/path.go:11`）约束。形状不对是 400，不是 422，判据见下 |
| `kind` | 是 | `file` 或 `directory` |
| `contentBase64` | `kind=file` 必填 | 文件正文。请求体上限 8 MiB（`httpapi.go:487` 的 `8<<20`），base64 之后正文实际不超过约 6 MiB；再大就是 413，**本契约没有分片续传** |

`kind=directory` 走 `Project.CreateDirectory`（`directory.go:180`），`kind=file` 走 `Project.Save`（`project.go:195`，`expected` 传空以外的那条路径不适用于新建，新建的期望修订是不存在，由意图表的唯一约束保证）。成功 `201`，响应体是新条目对象（`directoryId` 或 `entryId` 加 `revision`）。

目录创建**刻意不写恢复意图**，这是 H07 第四段按事实偏离手册措辞的结论并已写进 `directory.go` 的注释：空目录没有可恢复内容，也没有内容版本号可供期望值比对，落一条意图只会声称这次调用已经完成它。但 standards §3.4 要求「所有会产生副作用的 POST 必须支持 `Idempotency-Key`」，重放返回原结果——这条要求靠恢复意图满足不了，于是目录的幂等记录落在**目录表自身**：新表带 `origin_key` 与 `payload_sha256`（见「实现本契约所需的改动」第 1 条），重放就是「同键同载荷 → 直接返回登记好的那条目录行」，不去碰磁盘也不新建第二张表。文件创建则不需要新表：`Project.Save` 本来就是拿调用方给的 `id` 当意图主键，命中记录后逐字段比对路径、期望修订与内容指纹（`project.go:208-216`），这正是 §3.4 要的三段式。

## PUT /api/packs/{packId}/project-files/{entryId}

整体替换一个已登记文件的正文。请求头必须同时有 `If-Match` 与 `Idempotency-Key`；请求体只有 `contentBase64`。成功 `200`，响应体是新元信息（新 `revision` 与新 `ETag`）。

- `Idempotency-Key` 就是意图 ID：`1—128` 字符（`0035:26`），作用域是 `(pack, root)`。重放与冲突规则见下节。
- 头部的读法不是新发明：本项目已经有四处在读同名请求头（`routes_imports.go:41`、`routes_publish.go:224,254,277`），本契约沿用 `Idempotency-Key` 这一个名字，不引入 `X-` 前缀的第二个键。既有的通用记录 `task_idem_keys`（`idempotency_key` 主键 + `endpoint` + `payload_hash`，`0002:289-296`）服务的是异步提交：它把一个键映射到一个 `task_id`。本领域的写入是同步的、其结果就是一条条目行，因此文件用意图行自己的主键做凭证（`0035:26`、`0040:8`、`0041:10`），目录用目录行的 `origin_key`+`payload_sha256`（第 1 条改动），都不新建一张通用幂等表——把同步写入塞进一张只为任务设计的表里，只会让「重放返回原结果」多一次跨表推断。
- 模块的 `Save` 要求非空期望修订：`id == "" || !validRevision(expected)` 一律 `ErrPath`（`project.go:202-204`），所以 `If-Match` 缺失无法用「不校验」蒙过去——宿主必须在进模块之前把它翻译成一个 400。

## POST /api/packs/{packId}/project-files/{entryId}/move

移动或重命名，请求体是 `{parentDirectoryId, name}`（两者语义与 `POST` 创建时一致），请求头必须带 `If-Match` 与 `Idempotency-Key`。成功 `200`，响应体是移动后的条目对象——**`entryId` 不变、`path` 变**，这是 ID 稳定性的全部意义。对应 `Project.Rename(ctx, id, from, to, expected)`（`modules/resourcefs/rename.go:236`），意图表与两条 pending 唯一索引在 `0040:22-28`。

- 目标父目录消失与目标被占用是不同结论：`ApplyRename` 需要原始 `os.ErrNotExist` 才能把「目标父目录不见了」定成冲突（`rename.go` 的 `renameTargetParent` 与 `directory.go:43-45` 的注释），所以本契约**没有**把它归到 404。对外就是 `409 project_file_conflict`，`details.reason` 区分 `target_exists` 与 `target_parent_missing`。
- 目标路径拼出来就等于条目当前所在的路径时，这次请求不产生任何变化，定成 **400 `invalid_argument`**，不是 200 的空成功：把一次没有效果的调用报成成功，调用方就无法分辨「移动了」和「什么都没动」。这条判定在宿主侧做，并且排在意图记录查询之后——一把已经用过的键要先把重放认出来（下一条），否则它自己的重放会被误杀成「无效请求」。
- **一条已经完成的移动**在重放时，活行已经坐在意图的终点上，而调用方重复的正是同一个目标与同一个 `If-Match`。重放判据因此是「同 destination、同期望修订，且活行要么还在意图的起点、要么已经在意图的终点」，`from` 取意图里的原值而不是活行的当前路径——`Project.Rename` 逐字段比对的就是 `from` 与 `to`（`rename.go:262-264`），把原值交回去才命中它的已完成分支（`rename.go:266-268`），不再碰磁盘；只认前一种拼法会把一次合法的重放判成 422，而那把键正是调用方自己带来的。
- 目录的移动不在本契约内：目录表刚新增，能移动的对象只有文件。

## DELETE /api/packs/{packId}/project-files/{entryId}

删除会撤销当前路径的解析缓存绑定，保留原解析记录。以后在同一路径重新创建内容相同的文件时，按当前项目修订创建独立的解析批次。对同一次编辑重试继续复用已经接纳的批次。旧修订和过期租约不能提交结果。

删除一个**空文件或已登记文件**条目。请求头必须带 `If-Match` 与 `Idempotency-Key`。成功 `204`，响应体必须为空（§4.1）。对应 `Project.Delete(ctx, id, name, expected)`（`modules/resourcefs/delete.go:270`），删除前先把字节移进 `.resourcefs-…deleted` 恢复副本，意图与 tombstone 见 `0041:13-15,32`。

- 删除非空目录不在本契约内，而且**在递归的规模预算与中断恢复定下来之前不得加入**：一次递归删除就是无界破坏面。
- 删除结果不是「查不到」：删除完成时条目行被删掉（`store/project_file_delete.go:147`），它名下的变更行改判 `superseded`（同文件 `:139`），字节先进 `.resourcefs-…deleted` 恢复副本（`0041:13-15`）。后续按 ID 读取返回 410 `project_file_gone`（沿用 D-2 之外唯一需要区分「曾经存在」的场景，与 `import_preview_expired` 同一族 410 语义）。这一档在 2026-10-11 定夺为「保留 410」并落了存储侧：条目行删掉之前先把它的 ID 抄到同一条已完成的删除意图行上（`store/project_file_delete.go:161`，列、索引与写一次不可改的触发器见 `0044:7,12,15-17`），读端口 `Repository.ProjectFileGoneByEntryID`（`store/project_file_identity.go:326`）。**判据是有序的**：先查活条目，查不到才查 tombstone——同一路径用逐字节相同的内容重建会铸出同一个 ID，顺序反了就把一个还活着的条目报成已消失。完整理由与保留策略见「已知缺口」第 8 条。**最后一程已由第 6 条走完**（2026-10-11）：那句「service 与 httpapi 尚无调用者，所以对外暂时仍到不了 410」写下时是真话，现在作废——八个路由已注册，两个读端点都会把这条 410 发出。

## GET /api/packs/{packId}/project-files/changes

变更序列轮询——本契约唯一的「知道发生了什么」机制。它把 `Repository.ListProjectFileChanges`（`store/project_file_journal.go:378`，第 5 条起由 `service.ListProjectFileChanges` 调用）暴露出来：`SELECT c.sequence,c.root_id,c.operation_id,c.path,c.before_sha256,f.sha256,c.status,c.created_at FROM project_file_changes c JOIN file_objects f …`，按 `sequence` 升序、`sequence > ?` 续读。

| 参数 | 语义与限制 |
|---|---|
| `cursor` | 可省略；不透明字符串，值是上一页最后一条的 `sequence`。草案第 336 行的 `afterSequence=` 不采用，§3.3 已把分页参数名固定为 `cursor` |
| `limit` | 默认 20、上限 100；越界 400（store 内部上限是 200，`project_file_journal.go:379`，由 service 挡在前面） |

响应 `{"items":[{"sequence":123,"path":"config/a.json","operationId":"pfileop-…","beforeSha256":"…","revision":"…","status":"pending","createdAt":"…"}],"next_cursor":"123","total":7}`。

- `status` 只有 `pending`／`indexed`／`superseded` 三个值（`0035:45` 的 CHECK）。今天生产里**没有任何一处把状态写成 `indexed`**（`'indexed'` 在非测试 Go 中出现 0 次；改判 `superseded` 只有两处，`project_file_delete.go:139` 与 `project_file_parse.go:184` 的新旧交替），而 `ProjectParseStore.PublishFile` 会把 `parse_run_id` 挂在一条仍为 `pending` 的行上（`project_file_parse.go:133`）。所以 `pending` 的实际含义是「这条变更还没被同路径的更新版本取代」，不是「还没被解析」，更不是「已经能被搜索到」；本文不新增 `indexed` 的写入者——把它真正用起来属于 FS-03 的摄取闭环，这里只把话说准。
- `total` 就是上一条那个含义的计数：本包 `status='pending'` 的行数。它回答「还有多少变更行未被取代」，**不**回答索引就绪度；靠既有索引 `project_file_changes_pending(pack_id,status,sequence)`（`0035:50`）一次 COUNT 得到，store 侧已落地为 `CountPendingProjectFileChanges`（`project_file_journal.go:398-415`，空 packID 回 `ErrInvalidArgument`，见「实现本契约所需的改动」第 4 条）。
- 游标绑定作用域：来自另一个包的游标一律 400，不静默接着读（同 [标签成员分页契约](catalog-tag-members.md) 里「游标不静默跨版本」的口径）。

## 幂等与并发的完整规则

三个写入端点（`PUT`、`move`、`DELETE`）与 `POST` 的文件分支共用同一套规则，实现体就是 `Save`/`Rename`/`Delete` 已经写好的那段（`project.go:208-216` 及其同形两例）：

| 情形 | 判定 | 对外 |
|---|---|---|
| 键第一次出现 | 走完整写入 | 201／200／204，`reused` 不出现或为 `false` |
| 键已存在，且路径、期望修订、内容指纹逐字段相同 | 重放：命中已完成记录就返回**记录里的原结果**，命中未完成的就把那笔意图做完 | 与首次同一状态码、同一响应体，`reused: true`（§3.4、D-6） |
| 键已存在，但任一字段不同 | 这不是重放，是误用 | **422 `idempotency_conflict`**（§3.4、§6.2 与代码一致：`httpapi.go:273-274`） |

- `reused` 的取值来自 service 在调用模块**之前**先读一次意图记录（journal 的按 ID 读取就是模块内部用的同一个查询），不是靠模块回传标志；模块的返回值里没有这个信息，也不该有。
- **删除的重放没有地方放 `reused`，这是本文的一处定夺而不是遗漏**：DELETE 成功是 204，而 §4.1 规定 204 的响应体必须为空，所以「同一响应体加 `reused: true`」在这条端点上无法成立。两个选择里取「不为此发明一个新响应头」：§3.4 要的是「重放返回原结果」，删除的原结果就是那个 204，重放照旧返回 204 就已满足；引入 `X-Idempotency-Reused` 之类的头部会造出本文其他地方都没有的一等概念，也比一条空体响应更难被调用方一致处理。于是上表那句 `reused: true` 的适用范围限定为**有响应体的三个写入**（`POST` 创建、`PUT` 保存、`move`），删除重放对外与首次逐字节相同（都是 204 空体）。service 的 `DeleteProjectFile` 仍然返回那个 bool——它是意图记录的读数，测试与将来的投递器要用，但第 6 条的 handler 不把它放上线路。
- 同一路径已有 `prepared` 意图在途：`0035:38` 的 `project_file_pending_path` 会在唯一索引上撞下，移动与删除各有同形状的约束兜住（`0040:27-28` 两条、`0041:32` 一条），翻译为 **409 `project_file_operation_pending`**，可重试。它和「名字被占」不是一件事，不能共用一个码。
- `If-Match` 与库里登记的修订不符：**412 `revision_conflict`**（D-2：412 专用于前置条件失败）。这个判定在宿主侧做，因为库里就有那份修订。
- `If-Match` 与登记值相符、但模块在磁盘上发现字节已变（外部写者）：**409 `project_file_external_conflict`**，`details` 带期望与实际指纹。不可重试，直到未决冲突被核对；`ErrConflict` 的文本是 "file revision conflict"（`errors.go:9`），而模块对「名字已被占」也返回同一个哨兵（`directory.go`），所以这两类必须由宿主用「是否带期望修订」的调用位置区分，不能靠错误对象本身区分——这是本契约里唯一一处「宿主必须自己判断」的映射。
- 恢复闸门：本包本根存在未清除的判定行时，任何写入意图被拒。store 的两个哨兵各有答案——`ErrProjectFileRecoveryRequired`（`store/project_file_recovery.go:16`）→ **409 `project_file_recovery_required`**（`details` 说明这是启动核对的结果，且**今天客户端无法自己清除**：`RecoverProjectFiles` 只有进程启动这一个调用点，`cmd/server/main.go:182`）；`resourcefs.ErrRecoveryConflict` → **409 `project_file_external_conflict`**。前者写进契约是为了不让调用方把「服务端要你重启」当成一次普通重试。
- 只读与关闭：`ErrReadOnly` → 403 `project_file_read_only`；`ErrClosed`／`ErrNotReady` → 503 `not_ready`（沿用 `httpapi.go:332`）；`context.Canceled`／`DeadlineExceeded` → 408 `request_canceled`（`httpapi.go:286-287`）。
- `details` 的键按码定死，唯一来源是 service 里的那几个构造函数（`service/project_file_service.go`），路由层不往里加东西：412 `revision_conflict` 带 `expected`；409 `project_file_external_conflict` 带 `expected` 与 `actual`；409 `project_file_operation_pending` 带 `retryable: true`；409 `project_file_recovery_required` 带 `reason: "startup_recovery"` 与 `retryable: false`；409 `project_file_conflict` 带 `reason`（`target_exists`／`target_parent_missing`）；422 `project_file_path_unusable` 带 `reason` 与 `path`；422 `idempotency_conflict` 带 `idempotencyKey`；403 `project_file_read_only` 带 `path`；410 `project_file_gone` 带 `path`（取 tombstone 行里的那个）。两处「没有这个信息就整个省略键」的情形是确定的：由 store 的目录行冲突（`ErrProjectFileDirectoryConflict`）翻译来的 422 拿不到调用方的键，宿主策略判定直接给出的 403 才带得到路径。所有 `path` 都是根内相对路径，绝不出现绝对路径——本文顶部那条写策略规则同样禁止在错误里回显被拒目录的绝对位置。

## revision 的形式

`If-Match`／`ETag` 的值是**带英文双引号的 64 位小写十六进制内容指纹**，例如 `If-Match: "3f2a…"`。理由全部来自事实：项目文件没有整数修订号——`file_objects` 没有 revision 列，只有 `sha256 TEXT NOT NULL UNIQUE CHECK(length(sha256)=64)`（`store/migrations/0015:23`），意图侧把同一个事实钉成 64 位小写：删除意图是一列 `revision TEXT NOT NULL CHECK(length(revision)=64 AND revision=lower(revision))`（`0041:14`），移动意图没有独立列、由 `json_extract(intent,'$.Revision')` 的长度 64 与小写两条 CHECK 守住（`0040:22`），而模块把 `expected` 当不透明字符串比较（`files.go:232`）。RFC 7232 里 ETag 本来就是不透明值，本项目也已经在图标字节端点把 `ETag` 设成 `inputSha256`。standards §3.5 的示例写的是 `If-Match: "3"`，那是内容草稿与任务书草稿的整数修订号；本契约沿用同一**头部、同一引号形式、同一 412**，只是把不透明值的内容定为指纹，并在此声明这个差异，不让它变成实现时的临时决定。既有的 `parseIfMatch`（`httpapi.go:182-192`）只解析十进制整数，本契约要求新增一个十六进制指纹版而不是把整数版改宽——两套语义都要留着。

## 名字与路径的形状错误：400 还是 422

`ValidatePath` 与模块的 `ErrPath` 把「名字不合语法」「父目录不存在」「那是个文件不是目录」「路径上有链接」四件事压成同一个哨兵（`directory.go:37-41` 的注释写明了为什么压成一个）。§5.1 与 D-3 要求区分「格式不对」（400）与「格式对但业务上不成立」（422），所以 service 必须在调用模块**之前**先用同一个 `resourcefs.ValidatePath`（导出函数，`path.go:11`）自判一次：

- 它报错的（空名、含非法字符、绝对路径、`..`、保留名等）→ **400 `invalid_argument`**，这是结构问题。
- 它通过、而模块仍返回 `ErrPath` 的 → **422 `project_file_path_unusable`**，`details` 用 `parent_missing`／`not_a_directory`／`symlink_in_path` 说明是哪一种磁盘形状。共享判定函数保证这不是「两套规则」，而是同一条规则的两个调用时刻。
- 名字命中被拒前缀（`projectFileWritable`）→ 403 `project_file_read_only`，且它排在父目录存在性**之前**，因为「不许在这里建」是调用方带来的事实，父目录缺失是可重试的路径状态。这条次序在 `directory.go:87-94` 已经是代码事实。
- **判定的输入是完整目标路径，不是叶子名。** `projectFileWritable` 看的是首段（`service/project_files.go:70-78`），而首段由父目录决定：模块收到的永远是整条相对路径（`Options.WriteAllowed` 在 `directory.go:87-94` 与 `PrepareWrite` 里拿到的都是 `name` 全串）。拿叶子名单独判定会把 `config/mods` 这一类首段可写的目标误拒掉，那是凭空 invent 一条模块并不执行的规则。由此宿主侧的次序是：`parentDirectoryId` 先解析成路径（解析不出就是 404，那比策略更早可确定），拼出目标之后再做策略判定，策略判定排在一切磁盘路径状态（`parent_missing`／`not_a_directory`／`symlink_in_path`）之前。本节上一条「403 排在父目录存在性之前」讲的正是后一层。

## 事件投递

浏览器使用 `GET …/changes` 的 `sequence` 游标查询项目文件变化。服务端每次读取至多 32 条到期的 `project.file.changed`、`project.file.moved`、`project.file.observed` 事件，按已存的项目根、路径、修订和变更序号核对后提交本地解析。队列提交和投递确认在同一事务内。暂时失败保留原事件，使用 1 分钟至 1 小时的递增延迟重试。重复处理同一失败快照只更新一次尝试次数。无效载荷保留未投递证据，实际变更可从自己的日志补排。已解析、已被取代或已移除的变更可直接确认。已投递但未解析的变更可随解析器版本变化重试。项目删除和解析完成事件提供事务证据，目录重新发布仍由已记录的项目变更驱动。

以下为引入本地消费前的历史核对。

事实核对到行：`outbox_events` 由 `0002_v7_core.sql:298-312` 创建，索引 `idx_outbox_pending(delivered_at,next_attempt_at)`；本领域有四个写入点——`store/project_file_journal.go:268`（`project.file.changed`）、`store/project_file_rename.go:221`（`project.file.moved`）、`store/project_file_delete.go:155`（`project.file.deleted`），以及解析发布那处的 `store/project_file_parse.go:129`（kind `project_file`、事件 `project_file_parsed`），四者都经 `Repository.AddOutbox`（`pack_repo.go:444-451`）落表。这四处里有两种命名风格并存：前三家的 aggregate 写作 `project-file`、事件写作 `project.file.*`，第四家写作 `project_file` 与 `project_file_parsed`——FS-07 真要把这张表清理干净时，先要决定哪一种是要留下的那个。「本领域四处」按文件名数出（`project_file_*.go` 里的 `AddOutbox(` 调用），不是整包计数：`store` 的生产 Go 里 `AddOutbox` 共出现 6 行，除去这四处还有 `mod_repo.go:355`（`pack_lock`）与方法自己的定义行。**生产代码里没有任何一处 SELECT、UPDATE 或 DELETE 这张表**：`FROM outbox_events` 在 Go 里出现 7 次，全部在 5 份测试文件中；`delivered_at` 在整个 Go 代码树出现 **0** 次，只存在于 `0002:309` 的列定义与 `:312` 的那条索引里，因此它从未被写过、也从未被读过。结论与[接力手册](../architecture/resourcefs-agent-playbook.md)第 335 行一致。

当时的契约记录：

1. 项目文件领域的「谁需要知道」由 `GET …/changes` 的 `sequence` 游标承载；`project_file_changes` 与 `outbox_events` 的 `project.file.*` 行记录的是同一个事实（同一个 `operation_id`），前者有读端设计（`0035:50` 的 pending 索引、`ListProjectFileChanges` 已实现），后者没有读者。
2. 本契约**不**承诺任何推送、订阅或 WebSocket（完整方案第 338 行也禁止重新引入），不承诺投递次数，也不承诺 `outbox_events` 会被消费。
3. 现有 INSERT 保持不变。要不要删掉这些插入、或者补一个投递器，是一个有独立影响面的决定：它同时牵动 `0002` 的这张表、9 个生产文件里的 **17 处写入**（15 处 `AddOutbox` 调用分布在 `service/api.go` 5 处、`service/mods.go` 5 处与 `store/` 的 5 处——`mod_repo.go`、`project_file_journal.go`、`project_file_rename.go`、`project_file_delete.go`、`project_file_parse.go` 各 1 处，另加 `store/content_repo.go:89` 与 `store/mod_content_repo.go:45` 两条直接 INSERT）、5 份测试里的 7 条读取，以及一份仍在描述理想投递器的架构文档（`backend-architecture.md` 第399行的 dispatcher），不该在一份写入端点契约里顺手做掉。它连同「这些行今天无人读取但持续累积」的清理责任，登记为 FS-07 的收尾项。

## 实现本契约所需的改动

以下是把本文变成代码所需的最小集合，编号即施工顺序依赖；迁移编号在实施时读目录后再定，本文不预占（完整方案第 321 行的规则）。

**落地进度（2026-10-11 05:47:34）**：第 1 条已落地为 `apps/server/internal/store/migrations/0043_project_file_directory_identity.sql`——目录表 `:7-21`（八列、主键 `(pack_id,root_id,id)`、`UNIQUE(pack_id,root_id,path_key)`、外键 CASCADE）、双向路径互斥四个触发器 `:26-37`、目录身份不可变 `:40-41`、未决意图阻止清理 `:44-46`、`entry_id` 与它的部分唯一索引 `:48-49`、身份不可变触发器 `:53-55`；`CurrentSchemaVersion` 同步为 43（`store.go:41`），回归在 `project_file_directory_identity_test.go`（11 条测试）。第 2 条已落地为 `DirectoryPage.Total`（`modules/resourcefs/directory.go:30-35`、赋值点 `:166`），回归在 `directory_test.go` 的 `TestListDirectoryTotalCountsTheWholeLevelInOnePass`。第 4 条已落地为 `CountPendingProjectFileChanges`（`store/project_file_journal.go:398-415`），回归在 `project_file_changes_pending_count_test.go`。第 3 条不需要改动：ID 一直由宿主铸造。第 5—7 条**未**落地，八个端点、service 方法与前端调用者都还不存在。**这一句在 05:47 是真话，现在已作废**：第 5 条由下面 10:22 那一节落地，第 6 条由再下面「落地进度（2026-10-11 13:43—14:02，第 6 条）」落地，只有第 7 条仍然空着。别把本节当现状读。

**落地进度（2026-10-11 07:14）**：第 1 条那句「首次登记时按本文规则铸造」这一半也落地了，但没有新增迁移——0043 的形状本来就够。改动落在写入完成那一句 upsert 里（`store/project_file_journal.go:251`），ID 由 `projectFileEntryID`（`store/project_file_identity.go:56`）从 `(pack, root, path, 首次登记时的 revision)` 铸出，冲突分支写成 `entry_id=COALESCE(project_file_entries.entry_id,excluded.entry_id)`：行里已有的 ID 永不被换掉，`NULL` 行则在下一次被写入时补上——这正是 0043:54 那个 `WHEN OLD.entry_id IS NOT NULL` 例外所服务的路径。移动完成那一句（`store/project_file_rename.go:210`）不铸造，它把 `:58` 从原行读到的 ID 原样带过去，原行没有就写 `NULL`（`nilIfEmpty`）。寻址端口同步落地在 `store/project_file_identity.go`：`ProjectFileEntryByID`、`ProjectFileDirectoryByID`、`ProjectFileDirectoryByPath`、`RegisterProjectFileDirectory`、`ProjectFileIdentitiesByPaths` 与两个 ID 生成器，回归在 `project_file_identity_test.go`（12 条）。**这些端口在生产里目前零调用者**，`RegisterProjectFileDirectory` 是 `project_file_directories` 唯一的一处 INSERT（`:183`），所以第 5—7 条的状态不变：八个端点、service 方法与前端调用者都还不存在，目录表仍然是空的。**这句「零调用者／都还不存在」已被本文件后面两节推翻**（10:22 那节给它们装了 service 这个调用者，13:43—14:02 那节再装了 httpapi 这一级）；仍然成立的一半是目录表：登记扫描没做，`RegisterProjectFileDirectory` 至今仍是那张表唯一的一处 INSERT，既有目录依旧没有行。本轮的两处插入把行号推了：`project_file_journal.go` 在写入完成那一句之后 +4（`:236` 插入、`:253` outbox、`:354-358` 变更注释、`:362-380` 序列查询、`:390-399` pending 计数），`project_file_rename.go` 在重插那一句之后 +2（`:210` 插入、`:221` outbox）；本文其余段落引用的都已是更正后的行号。顺带更正一处早先少写的数字：`outbox_events` 在本领域的写入点是**四处**不是三处，`store/project_file_parse.go:129` 那条 `project_file_parsed`（kind `project_file`）此前没算进去，结论不变——这张表在生产里仍然只写不读。时间戳按文件实测写下而不是取一个整数点：`project_file_journal.go` 07:14:21、`project_file_rename.go` 07:14:42（这两处就是「铸造落地」本身）、`project_file_identity.go` 07:29:49 与 `project_file_identity_test.go` 07:29:44（端口文件的最后一次改动是一处注释更正）、进度条目 07:33:50、命令门禁的落盘时刻按每行自己的采集时间实测为 07:35:34 → 08:26:09（07:46:06 之前是第一批命令；08:11:40 与 08:12:01 是文档门禁在收尾重测里的一红一绿；08:26:09 是收尾脚本第一次崩溃的 console 被归档进 `h07g7a-close-first-attempt-crashed.txt` 的时刻。其中五道门禁因为第一次采集没带退出标记而在 07:42—07:45 重跑过一次，代码树在这期间逐字节未变：指纹记录器在重跑后又跑了一遍，2389＋233 个哈希与第一份记录逐个相同、差异 0。台账由此是 **25 行＝22 行命令（16 道 pass/fail 门禁全部 `exit=0`、2 行快照、4 行保留下来的脚本自身失败）＋3 行按已落盘记录求值的断言**）、「说的必须是现在的真话」那道文档门禁本身跑了六遍，其中三遍的时刻盘上可指认（红 07:53:57、红 08:11:40、绿 08:12:01），另两遍只留下内容或连日志都没留下：第一红（把 `AddOutbox` 按整个 store 包数却要求 4，实测 6 行 = 本领域 4 处 + `mod_repo.go:355` 的 pack_lock + 方法定义行）的日志被后一遍覆盖、没能留下，这一点按事实登记为疏失；第二红（把裸串 `07:21` 当成陈旧说法禁止，而本文有权在记录「07:21 是个错的宣称」时留下这个串）留在 `h07g7a-doc-anchors-red-timestamp-assertion.txt`，改禁完整日期形态后转绿；第三红是收尾重测才抓到的——改成只禁完整日期形态仍然过宽，因为记录那次推翻的句子本身就必须把被推翻的串写出来，于是断言从「这个串不许出现」变成「每一处出现都必须在同一行里被推翻」（检查的文件从 3 份增到 5 份：契约、playbook、进度记录、HANDOFF、本段阶段报告），红原件留在 `h07g7a-doc-anchors-red-overbroad-timestamp-ban.txt`，被取代的那一遍绿原件按内容留在 `h07g7a-doc-anchors-green-before-the-close-rerun.txt`（那份文件的 mtime 是复制时刻 08:11:34，不是运行时刻）。三红的修法都是改脚本、不放松断言。盘上留存的**第四份**失败不在门禁而在本段收尾脚本自己：它把 `state.json` 里那栏**字符串**状态 `task.verification` 当成数组来 `push`，在两处 HANDOFF 措辞纠正落盘之后、写 `state.json` 之前抛异常而死（trace 留在 `h07g7a-close-first-attempt-crashed.txt`、exit=1），崩的那一遍没碰 `state.json`、没碰两份源码指纹记录、也没碰台账；改法是删掉那次 push（每段的验收结论本来就走 `task.evidence` 四条，并且收尾新增一条「载体任务仍是 `partial`、本段不提升任何验收状态」的断言），两句纠正按原锚点手工还原后重跑才留下收尾记录。本节原先写的是 07:21，那既不是任何一个实测写入时刻，也不是任何一道门禁的时刻，已按上面的数字全部改成本来就存在的 07:14。

**落地进度（2026-10-11 08:41—08:42，「已知缺口」第 8 条的定夺）**：410 有了可查的东西。本轮新增一份迁移 `0044_project_file_delete_entry_identity.sql`：删除意图表上加可空 `entry_id`（`:7`，named CHECK 长度 1—128，形状照 `0043:48`）、一条**故意不唯一**的查找索引 `(pack_id,root_id,entry_id,created_at,id)`（`:12`）、以及写一次不可改的触发器（`:15-17`，带与 `0043:53-55` 同一条例外——`NULL`→值放行，理由就是上面登记的那份：登记扫描之前填进去的值必须进得去）。写入点在 `FinishDelete`：条目行删掉（`store/project_file_delete.go:147`）之后、同一事务里把 `:128` 从 `entryAt` 读到的 ID 以 `entry_id=COALESCE(entry_id,?)` 记到这条已完成的意图行上（`store/project_file_delete.go:161`）。读端口是 `Repository.ProjectFileGoneByEntryID`（`store/project_file_identity.go:326`，记录类型 `:316`），它只认 `status='complete'`，按 `created_at DESC,id DESC` 取最新一条。`CurrentSchemaVersion` 由 43 推到 44（`store.go:41`），`migration_test` 的 `MAX(version)` 与 `COUNT(*)` 两处断言随之对上，实测 0001—0044 连续无缺号。回归 4 条在 `project_file_delete_identity_test.go`：完成删除把退役 ID 记上（`TestCompletedDeleteRecordsTheRetiredEntryID`）、铸造之前登记的行不该凭空获得一个 ID（`TestTombstoneOfAnUnregisteredEntryRecordsNoIdentity`）、写上之后改写被 schema 拒而重复确认同一值放行（`TestTombstoneIdentityIsWrittenOnce`）、同路径逐字节相同的内容重建复得同一个 ID 因而合法地留下两行 tombstone 且查找报最新那条（`TestIdenticalRecreationAfterDeleteReturnsTheSameEntryID`）。第 5—7 条的状态不变：这个端口在生产里零调用者，八个端点、service 方法与前端调用者都还不存在，所以对外仍然到不了 410。**这三句到 13:43—14:02 那一节全部作废**：`ProjectFileGoneByEntryID` 现在有 service（10:22 那节的有序判定）与 httpapi（经由它出 410）两级调用者，八个端点已在树上，410 也真的能从 HTTP 响应里拿到。**共享运行库没有应用 0044**：本轮不起停共享栈，那边实测仍是 39，0040—0044 只在代码树里。

**落地进度（2026-10-11 10:22—10:25，第 5 条）**：service 的八个方法落地在 `apps/server/internal/service/project_file_service.go`，回归在 `apps/server/internal/service/project_file_service_test.go`（8 条：一层有界列表、按 ID 的元信息与正文、创建的形状族、保存与四种冲突、移动与身份携带、删除与 tombstone、变更序列、以及那张错误表的逐行点名）。签名依次是 `ListProjectFiles(ctx, packID, directoryID, cursor, limit)`、`GetProjectFile(ctx, packID, entryID)`、`ReadProjectFileContent(ctx, packID, entryID, ifMatch)`、`CreateProjectFile(ctx, packID, CreateProjectFileInput)`、`SaveProjectFile(ctx, packID, entryID, key, ifMatch, content)`、`MoveProjectFile(ctx, packID, entryID, key, ifMatch, parentDirectoryID, name)`、`DeleteProjectFile(ctx, packID, entryID, key, ifMatch)`、`ListProjectFileChanges(ctx, packID, cursor, limit)`；四个写入方法各自多回一个 `reused bool`，由 handler 注进响应体（本仓库既有的 `reused` 就是这个位置）。store 侧本轮补的是四个方法要用的字段与端口：`ProjectFileEntryRecord.Size`、`ProjectFileChangeRecord.CreatedAt`、导出的 `ProjectFileJournal.UnfinishedPathsOn`（`store/project_file_journal.go:131`）与 `Repository.ProjectFileDirectoryByOrigin`（`store/project_file_identity.go:209`），回归 5 条在 `apps/server/internal/store/project_file_service_ports_test.go`。**「零调用者」这句话从本段起不再成立**：上面两处 07:14 与 08:41 的落地进度都写过 `ProjectFileEntryByID`、`ProjectFileDirectoryByID/ByPath`、`ProjectFileIdentitiesByPaths`、`RegisterProjectFileDirectory`、`ProjectFileGoneByEntryID`、`ListProjectFileChanges`、`CountPendingProjectFileChanges` 零调用者——那在当时是真话，现在它们各自有了第一个调用者，410 `project_file_gone` 在 service 侧已经可达（仍差第 6 条才对外）。
翻译的分工按本文的规则落实：`projectFileFailure` 只翻「不需要额外事实」的哨兵，`ErrPath` 与 `ErrConflict` 这两族必须判断的先由四个助手判断——`parentState`（先 `Root.ListDirectory` 再 `Root.Revision`，把 `requireDirectory` 压成同一个 `ErrPath` 的三种磁盘形状分开说明 `parent_missing`／`not_a_directory`／`symlink_in_path`）、`occupation`（「什么都没有」与「被占住但读不出指纹」是两件事）、`pendingOn`（导出的 `UnfinishedPathsOn`，即 `Prepare`/`PrepareRename`/`PrepareDelete` 自己用的那三条计数）与收尾的 `writeFailure`／`moveFailure`。两次形状探测与一次 `Revision` 都不读正文。所有「在途意图」与「名字被占」的预检都排在调用模块之前，为的是不被拒的请求不要在根里留下暂存字节；而需要读盘才能做的漂移核对（期望指纹与磁盘实际指纹不符）排在模块失败之后，只在错误路径上花一次哈希。`reused` 按本文规则来自 service 在调用模块之前读的那一条意图记录，不是模块回传的标志。
>
一处对第 5 条措辞的说明，不是新增语义：那句「每个都经 `openBoundProject` 取得并关闭项目」在两个纯读方法上按字面之外的方式满足——`GetProjectFile`（答案全部来自登记行）与 `ListProjectFileChanges`（纯 `project_file_changes` 序列查询）不开磁盘句柄，因为这条规则约束的是「谁都不能绕过 `openBoundProject` 摸磁盘」，而这两个方法根本不摸磁盘；其余六个都经 `boundProjectFiles`（`openBoundProject` + `Close`）取得访问并把项目关掉。移动的两条新判定（无变化目标 → 400、已完成意图的重放拼法）见上文移动一节。
>
门禁事实：`gofmt` 干净、`go vet ./internal/service/` 无输出、`go build ./...` 无输出；`go test ./internal/service/ -run ProjectFile -count=1 -v` 里本轮 8 条与既有同族 6 条（`TestProjectFilesDurableSaveUsesBoundRootAndProtectsDependencies` 与 5 条 `TestRecoverProjectFiles…`）全部 PASS，`ok mpackstation/internal/service 2.532s`；整包 `go test ./internal/service/ -count=1` `ok 59.737s`。**没有跑 `-race`**（本机 cgo 需要 gcc，此前已登记），因此本段不声称任何竞态证据。第 6、7 条当时仍未落地：没有新路由文件、`httpapi.go` 的 `newRouter` 注册列表未变、`writeHTTPError` 的大 switch 未加任何 case、`apps/web3` 无调用者。**这四句的前两句已被下一节推翻**——新路由文件 `routes_project_files.go` 已在树上，注册列表也多了一行；后两句仍然成立，而且第 6 条落地时也没有动它们：`DomainError` 本来就是那张表的第一档，加 case 是不必要的，`apps/web3` 要等第 7 条才有调用者。共享运行库未起停、未迁移，`%TEMP%\mpack-data` 未触碰，暂存区仍是 0。

**落地进度（2026-10-11 13:43—14:02，第 6 条）**：八个端点落地在新文件 `apps/server/internal/httpapi/routes_project_files.go`（277 行），注册函数 `registerProjectFileRoutes`（`:21`）由 `newRouter` 在 `httpapi.go:120` 调用，位置紧跟 `registerFSRoutes`。地址与方法按本文的拼法逐条落地（括号里是文件内行号）：`GET /api/packs/{packId}/project-files`（`:25`）、`GET …/project-files/changes`（`:38`）、`GET …/project-files/{entryId}`（`:50`）、`GET …/project-files/{entryId}/content`（`:62`）、`POST …/project-files`（`:94`）、`PUT …/project-files/{entryId}`（`:128`）、`POST …/project-files/{entryId}/move`（`:155`）、`DELETE …/project-files/{entryId}`（`:179`）；注册表由此从 137 条变成 **145 条**，其中 8 条带 `project-files`。十六进制指纹版的解析器是新增的 `parseIfMatchFingerprint`（`:215`），配 `etagToken`（`:231`，把带引号实体标签剥成裸值）与 `requireIfMatchFingerprint`（`:242`）；既有的整数版 `parseIfMatch`（`httpapi.go:182`）**原样留着**，两条并存是刻意的——同一个头名下若有一个解析器同时接受整数与指纹，一个陈旧的整数期望就会被当成指纹放行。传输规则全部按本文落地：四个 GET 一律经 `projectFileNoStore`（`:201`）带 `Cache-Control: private, no-store`，ETag 由 `setProjectFileETag`（`:205`）写成带引号形态，正文端点出 `application/octet-stream` 加 `X-Content-Type-Options: nosniff`、`If-None-Match` 命中就回空体 304（`:82-85`）。`reused` 落在三个写入响应体上——`projectFileWriteResponse`（`:196`）内嵌 `service.ProjectFileEntry` 再多一个 `reused` 键；DELETE 是 204 空体，`reused` 无处可搭，这正是本文删除一节记下的那条定夺，handler 里 `_, err := app.DeleteProjectFile(…)`（`:184`）把那个 bool 丢弃。**410 `project_file_gone` 从这里开始真的出得来**：它由 service 的 `DomainError` 经 `writeError` → `writeHTTPError` 的第一档 `errors.As(err, &de)`（`httpapi.go:250-251`）写成信封，本文件里没有任何 410 字面量、那张大 switch 一行未加；回归在 `TestProjectFileDeleteEndpointIsNoContentThenGone`（测试 `:482`），它在 HTTP 侧两次断言 410（`:499`、`:504`）并要求 details 报出被退役的路径（`:501`）。handler 自己的结构性拒绝（缺的或畸形的 `If-Match`、缺 `contentBase64`、base64 解不开）一律用 `service.ErrInvalidArgument`，落到既有的 `case` 上出 400 `invalid_argument`（`httpapi.go:320-321`）——选它是因为那条分支不带 `details`，而本文把 details 的键的唯一来源钉在 service 的那几个构造函数上；需要带键的拒绝都由 service 自己发。`queryLimit(r, "limit", 0)`（`:28`、`:39`）把「省略」交给 service 的默认 20，把非十进制/负数/溢出/越界交给 service 的 400。幂等键对创建也是必需的：`CreateProjectFile` 的第一道守卫就是 `projectFileKeyError(in.IdempotencyKey)`（`service/project_file_service.go:309-312`）。回归 10 条在 `apps/server/internal/httpapi/routes_project_files_test.go`（589 行）：`TestProjectFileFingerprintIfMatchParser`（`:149`）、`TestProjectFileListEndpointIsOneBoundedLevelWithHeaders`（`:189`）、`TestProjectFileMetadataEndpointCarriesETagAndNoStore`（`:254`）、`TestProjectFileContentEndpointServesBytesAndHonorsConditionals`（`:283`）、`TestProjectFileCreateEndpointReplayAndConflict`（`:321`）、`TestProjectFileSaveEndpointReplacesBytesAndMovesTheRevision`（`:381`）、`TestProjectFileMoveEndpointCarriesIdentity`（`:431`）、`TestProjectFileDeleteEndpointIsNoContentThenGone`（`:482`）、`TestProjectFileChangesEndpointPollsTheSequence`（`:509`）、`TestProjectFileRoutesCoverTheEightEndpoints`（`:551`）。

一处**必须登记的疏失**，以及抓住它的手段：`TestProjectFileRoutesCoverTheEightEndpoints` 的第一版在负分支里断言了一个**本仓库根本不存在的错误码** `route_not_found`——全树唯一的这个串就写在我那条测试里。测试先行的红只是编译失败（`h07g7d-httpapi-red.txt`，13:43:16，`[build failed]` + `undefined: parseIfMatchFingerprint`，`exit=1`），从没跑到过任何断言，所以这句假断言一路活到绿。抓它的不是重读测试，而是**注销实验**：把 `registerProjectFileRoutes(mux, app)` 那一行删掉再跑整族。这一实验已被做成门禁 `h07g7d-unregistered-copy.txt`（14:30:05；在临时副本里删那一行，仓库未动），实测 **9 FAIL / 1 PASS、9 个 `not_found` 信封**、`exit=1`；正向对照留在测试里：一个未定义的子路径也必须同样拿到 404 `not_found`，因为兜底中间件（`httpapi.go:594-606`）只发 `not_found` 与 `method_not_allowed` 两种形状。修法是把断言改成这棵树真的会发的码，而不是放松那条断言。第二处后果是行号：`httpapi.go` 只多了一行，该文件 121 行往后的每个引用点都 +1、`newRouter` 的结束花括号由 121 推到 122，四份在跑的文档里 **15 处** `httpapi.go:` 引用被机械平移（脚本与逐条记录 `h07g7d-doc-citation-repair.txt`，14:10:00）；其中 `HANDOFF.md` 的一处 `httpapi.go:258` 平移后指到一个孤立右花括号、且脚本只平移了带前缀的那半个数字，已按它自己捕获的原样回退，理由记在这里而不是偷偷改掉。红日志的行号也是实测的：原件指向 `routes_project_files_test.go:167`，而现在那一行在 173——差的 6 行是红之后新加的 1 个 import 与 5 行 fixture；本轮不在原树上重造红，改为在临时副本重跑一遍（`h07g7d-routes-red.txt`，14:29:56），副本报的正是 173 与 `httpapi.go:120:2: undefined: registerProjectFileRoutes`，两个数都对得上现状。门禁事实：`gofmt -l` 对本轮三个 Go 文件无输出、`go vet ./...` 与 `go build ./...` 无输出；`go test ./internal/httpapi/ -run TestProjectFile -count=1 -v` **10 PASS / 0 FAIL**（`ok mpackstation/internal/httpapi 2.061s`），整包 `ok 25.518s`，store 整包 `ok 38.469s`，service 整包 `ok 67.228s`，后端 `go test -count=1 -p 1 ./...` 13 个包全 `ok`、0 个 FAIL；`modules/resourcefs` 与 `regexp2` 的测试与 vet 全绿（模块侧 `GOWORK=off`），两份 `go mod verify` 全部 `all modules verified`；`apps/web3` 契约套件 130 tests / 130 pass / 0 fail，`tsc --noEmit`、`tsc -b`、`vite build` 三关全过。命令门禁落盘时刻实测 14:29:56 → 14:35:19（台账每行各带自己的采集时间），**电池 console 索引 23 道 spawned 门禁 = 20 行命令（含 2 行按形状验收的预期红）+ 3 行快照，意外失败 0**；汇编出来的台账 `h07g7d-gates-summary.txt` 是 **35 行**（2 行索引＋21 行 gate＋4 行快照＋5 行保留的失败原件＋1 行保留的中间绿＋2 行按已落盘记录求值的断言），汇编脚本自己 **56 条断言 0 红**，其中包含「盘上 34 份 `h07g7d-*.txt` 无一无人认领」与「本文档引用的每个数字都从日志里读回来对上」两条。**没有跑 `-race`**（本机 cgo 需要 gcc，此前已登记），本段不声称任何竞态证据。本轮不新增迁移：`CurrentSchemaVersion` 仍是 44，实测 0001—0044 连续无缺号；共享运行库只 stat 过（`mpackstation.db` 9453961216 字节、mtime 2026-10-08T11:08:05.468Z，wal 486460792 / 2026-10-08T18:15:09.794Z，`opened=no migrated=no written=no`），那边 schema 仍是 39；本轮未起停任何栈，`%TEMP%\mpack-data` 未被写入，暂存区仍是 0。第 7 条仍未落地：`apps/web3/src/api/projectFiles.ts` 不在树上，`apps/web3` 里没有任何 `project-files` 调用者——八条地址现在对外可达，但还没有前端认它们，而真实包里的既有文件仍受「登记扫描未实现」那条缺口限制（下面第 1 条）。

一处**有意偏离本文措辞**的实现选择必须登记：第 1 条要求 `entry_id` 的不可变触发器「形状照 `0035:63`」，而 `0035:63` 是无条件的 `BEFORE UPDATE OF …`；实现加了 `WHEN OLD.entry_id IS NOT NULL AND NEW.entry_id IS NOT OLD.entry_id`（`0043:54`）。理由是可执行性的：SQLite 在迁移里算不出 sha256，既有行只能带着 `NULL` 升级，沿用无条件触发器会让之后那次「把 `NULL` 填成正式 ID」的登记扫描被这条约束自己拒绝。对外语义不变——**铸好过的 ID 永不改写**，本文的寻址规则仍成立。同理，`entry_id` 用可空列＋部分唯一索引（`WHERE entry_id IS NOT NULL`）而不是表内 `UNIQUE(...)`：`ALTER TABLE` 加不了表级唯一约束，而 `0015:14` 已经给过同一个先例。

1. **新迁移：目录条目表与文件条目 ID。** 目录表至少含 `pack_id`、`root_id`、`id`（`CHECK(length(id) BETWEEN 1 AND 128)`）、`path`、`path_key`、`origin_key`（可空；建它的那把幂等键）、`payload_sha256`（可空、64 位小写）、`created_at`，主键 `(pack_id,root_id,id)`，`UNIQUE(pack_id,root_id,path_key)`，外键指向 `project_roots` 并 `ON DELETE CASCADE`；文件侧给 `project_file_entries` 增加 `entry_id`（同长度 CHECK，`UNIQUE(pack_id,root_id,entry_id)`），首次登记时按本文规则铸造，移动与更新不得改写它——这条需要一个 `BEFORE UPDATE OF entry_id` 触发器，形状照 `0035:63` 的 `project_file_intent_immutable`。保留策略：目录行只在该目录被删除后清理，未决意图引用的路径不得清理。
2. **模块：`DirectoryPage` 带出整层计数。** 加 `Total int`（同一次扫描的条目数，不含被隐藏的恢复名），或等价地把整层长度交给宿主；不改变「有界的是响应不是扫描」这一事实。
3. **模块：目录创建返回可登记的 ID 所需的稳定值。** `CreateDirectory` 现在返回 `Entry`（`directory.go:78`），宿主需要 `(path, Entry)` 之外的 nothing-more：ID 由宿主铸造，所以本条只要求宿主能在创建成功后原子地落一行目录表；失败时目录仍在但无 ID 是可接受中间态，由下一次同键重放补齐（这就是 `origin_key` 的作用）。
4. **store：`ListProjectFileChanges` 的 pending 计数查询**，以及一个不改变现有分页语义的 total。
5. **service：八个新方法**，每个都经 `openBoundProject` 取得并关闭项目，把 `resourcefs` 与 store 的哨兵翻译成 `*service.DomainError{Status, Code, Message, Details}`——用 `DomainError` 而不是往 `writeHTTPError` 的大 switch 里加八个 case，因为那张表的第一条分支就是 `errors.As(err, &de)`（`httpapi.go:251-254`），这是既有的、优先级的最高一档。
6. **httpapi：`routes_project_files.go`** 注册上面八个端点并进入 `newRouter` 的注册列表（`httpapi.go:104-122`），新增一个十六进制指纹版的 `parseIfMatch`。**本条已于 2026-10-11 落地**，落地标注见上文「落地进度（第 6 条）」。
7. **web3客户端已落地（2026-10-12 10:34:12）：** `src/api/projectFiles.ts`提供八条端点、zod schema、调用者保留的幂等凭证与带引号SHA-256修订；`fixtures/project-files.json`由生产HTTP路由测试在临时库/目录导出。`tests/project-files-contract.test.mjs`编译真实TS并验证方法、URL、正文、编码、错误、304、取消与预算。GET不使用HTTP缓存，单页上限100；JSON响应512KiB，单次正文默认/最高8MiB，写入正文6MiB减4096字节为编码后的8MiB请求保留开销；8秒截止，无自动重试。目录界面调用者与已有文件登记仍缺，不据此宣布真实管理流程完成。

## 已知缺口

1. **既有文件与既有目录没有 ID，登记扫描仍未实现。** 自 2026-10-11 07:14 起，写入完成那处会当场铸造 `entry_id`，所以**此后经本宿主写过或新建的文件都有 ID 了**；剩下的两件事没变：07:14 之前就已登记的那些行仍是 `NULL`（`project_file_entries` 由 0035 建、由 0043 补列，升级时 SQLite 算不出 sha256，只能留 `NULL`），而 `project_file_directories` 唯一的 INSERT 在 `RegisterProjectFileDirectory` 里，这方法只在**新建**目录时被调用（`service/project_file_service.go:348`），所以既有目录在表里仍然没有行。结论：已导入包里的既有文件今天按本契约**仍然只能列出、不能按 ID 保存/移动/删除**，既有目录连 `directoryId` 也没有。补齐是登记扫描（读磁盘、用本文那两个生成器铸 ID、落两张表、不动字节、不宣称已解析），它是 FS-01 目录条目的收尾，也是本契约能否覆盖真实包的关键一步。这条缺口不接受「改成按路径写」的临时绕法，因为那会把路径塞进路由并让 ID 稳定性失去意义。
2. **没有递归。** 单层创建与单层有界列表已落地；`Save` 仍不创建父目录，也没有递归删除。递归的前置是规模预算与中断中段的恢复规则，未定之前本契约不提供递归形状的参数。
3. **超过 8 MiB 的正文无法写入。** 这是请求体上限的直接后果；分片或带签名的直传都还没有契约，本文不为它留占位端点（D-10/D-11 的理由同样适用：占位即演戏）。
4. **恢复判定由进程启动清除。** 启动时重放未完成的项目写入、移动、删除意图。完成写入的私有暂存文件则在成功提交后清理。若当次清理失败，宿主在运行中按小批量重试，只处理当前绑定的项目根目录，并保留原操作回执供重复提交。回收不会再次应用文件写入。
5. **再索引队列不存在。** 已 `indexed` 的文件被移动或删除后，引用方的解析要到各自下次重解析才改口；`status` 字段描述的是字节被摄取与否，不是资源可见性。
6. **两处文档不一致，本文明确取其一。** [错误码规范](errors.md)的表格把 `idempotency_conflict` 放在 409，而 standards §3.4 与 §6.2（第 186 行）以及既有实现（`httpapi.go:273-274`、`httpapi.go:299-300`）都是 422。本文按 422 定契约，理由是裁决顺序里 standards 在 errors 之上、且代码与之一致；errors.md 那一行是待纠正文本，本文不擅自改它的语义结论，只在此登记冲突。
7. **standards §8.1 要求新增接口同步更新 `contract.md`。** 本文是领域契约文档，沿用 H02 四段的做法（`catalog-*.md`、`workbench-folders.md` 都这样落），并在 `contract.md` 顶部指针段加一行；逐接口的完整表格仍只写在这一份里，不在两处重复定义。
8. **删除后区分不了「从未有过这个 ID」与「曾经存在」——本条已在 2026-10-11 定夺，取「保留 410」。** 选这一边的理由只有一个：410 `project_file_gone` 已经写进本文的错误表并且被前端契约引用，把它并进 404 是拿一个**已发布的语义**去迁就实现缺口。落法是给已知的删除记一份 ID 备忘：新 migration `0044_project_file_delete_entry_identity.sql` 给 0041 的意图表加可空 `entry_id`（`0044:7`，形状照 `0043:48` 的 named CHECK）、一条**故意不唯一**的查找索引（`0044:12`），以及那条写一次不可改的触发器（`0044:15-17`，形状照 `0043:53-55`：只放行「空值填一次」）；`FinishDelete` 在同一事务里、删掉条目行（`store/project_file_delete.go:147`）之后，把 `:128` 从 `entryAt` 读到的 ID 通过 `entry_id=COALESCE(entry_id,?)` 写上（`store/project_file_delete.go:161`），读端口是 `Repository.ProjectFileGoneByEntryID`（`store/project_file_identity.go:326`，返回记录类型在 `:316`）。索引为什么不唯一：同一路径删掉再用**逐字节相同**的内容重建，`projectFileEntryID` 的两个输入（路径＋首次登记时的内容版本）都没变，同一个 ID 会合法地再次出现，两次合法删除必须各留一行——回归 `project_file_delete_identity_test.go` 里那条 `TestIdenticalRecreationAfterDeleteReturnsTheSameEntryID` 就钉住这件事，并断言查找报最新的一条。**由此 410 的判据是有序的**：先查活条目，查不到再查 tombstone；顺序反了就把一个复活的 ID 报成已消失。保留策略沿用 0041 自己写明的两条——未决意图不许擦掉（`0041:45-47`），已完成的 tombstone 随根目录级联退出（根都没了就没有 ID 空间可回答 410），本条不新增任何清理任务。**仍然成立的一半**：这个端口现在有了调用者（`service/project_file_service.go:170` 那条有序判定），410 在 service 侧已经可达；八个 HTTP 端点已由第 6 条建成，所以**对外也可达**——`GET …/{entryId}` 与 `GET …/{entryId}/content` 都会答这一档，实测在 `apps/server/internal/httpapi/routes_project_files_test.go` 的删除用例里；剩下的只有第 7 条让前端认这个状态。测试覆盖四件事：完成删除把 ID 记上（`TestCompletedDeleteRecordsTheRetiredEntryID`）、登记于铸造之前的行没有 ID 可记也不该凭空造一个（`TestTombstoneOfAnUnregisteredEntryRecordsNoIdentity`）、写上之后改写被 schema 拒而重复确认同一值放行（`TestTombstoneIdentityIsWrittenOnce`）、以及上面那条复活情形。
9. **「来自另一个包的游标一律 400」这一条用裸整数游标兑现不了。** §变更序列要求跨包游标必须 400、不得静默续读（同[标签成员分页契约](catalog-tag-members.md)「游标不静默跨版本」的口径）。事实是 `project_file_changes.sequence` 是 pack 内整数，游标里不带任何来源信息，`ListProjectFileChanges(ctx, packID, after, limit)`（`project_file_journal.go:378`）也无从判断一个整数是不是别的包发出来的。今天落地的是可兑现的一半：非十进制、负数、溢出与越界 `limit` 一律 400，查询本身带 `pack_id=?`，所以跨包游标不会读到别包的数据——它只是被当成本包的一个续读点，这一条本文不再宣称已经做到「识别出来」。要做完，游标必须换成带作用域的不透明值（`NewScopedID` 那一族形态），那是对外契约的一次改形，不在写入端点契约里顺手做掉；本轮登记为缺口而不是偷偷放宽。

## 证据与回归入口

| 层 | 位置 | 本文用到的事实 |
|---|---|---|
| 模块 | `modules/resourcefs/directory.go:16-18,30-35,46,78,87-94,135,147-151,180,190` | 分页默认与上限、`DirectoryPage`（含本轮新增的 `Total`）、`requireDirectory` 的合并判定、写策略排在父目录缺失之前、游标只能是本层一个条目名、两个 `Project` 转发方法 |
| 模块 | `modules/resourcefs/files.go:104,113,160,228-233,239,255,326-327` | `List`/`listLevel` 共用、`entryOf`、`Read` 的期望修订比较、`Mkdir` 已是 `CreateDirectory` 的包装 |
| 模块 | `modules/resourcefs/path.go:11,38`、`modules/resourcefs/errors.go:6-14` | `ValidatePath` 与 `parentOf`；八个稳定哨兵的名字与文本 |
| 模块 | `modules/resourcefs/project.go:195-216`、`rename.go:236-263`、`delete.go:270-297` | `Save`/`Rename`/`Delete` 的 `id` 与逐字段重放比对——§3.4 的实现体 |
| store | `store/migrations/0035_project_file_journal.sql:11-23,15,19-20,26,38,45,50,63` | 0035 建表时条目表无 ID 列（`entry_id` 由 0043 以 `ALTER` 补成可空列）与其位置主键、`file_id` 的 RESTRICT、意图 ID 长度、pending 路径唯一索引、`status` 三值、pending 索引、不可变触发器 |
| store | `store/migrations/0043_project_file_directory_identity.sql:7-21,26-37,40-41,44-46,48-49,53-55`（本轮落地） | 目录表八列与其 CHECK/主键/`UNIQUE`/外键 CASCADE、双向路径互斥四个触发器、目录身份不可变（`path`/`path_key` 仍可改，移动靠它）、未决意图阻止清理、可空 `entry_id` 与部分唯一索引、`entry_id` 不可变（`NULL`→值例外） |
| store | `0040:22,27-28`、`0041:13-15,32`、`0042_project_file_recovery.sql:6-25`、`0015:23`、`0002_v7_core.sql:289-296,298-312` | 移动意图把修订钉在 `intent.$.Revision`（64、小写）与两条 pending 唯一索引、删除意图的 recovery/revision/size 列与 pending 索引、恢复判定表、`file_objects.sha256`、`task_idem_keys`（键+endpoint+`payload_hash`）与 `outbox_events` |
| store | `store/migrations/0044_project_file_delete_entry_identity.sql:7,12,15-17`（本轮落地） | 删除意图表上的可空 `entry_id`（named CHECK 长度 1—128）、**故意不唯一**的 tombstone 查找索引 `(pack_id,root_id,entry_id,created_at,id)`、写一次不可改的触发器（只放行 `NULL`→值） |
| store | `store/project_file_journal.go:131,143,251,255,268,369,378-395,398-415`、`project_file_rename.go:210,221`、`project_file_delete.go:147,155,161`、`project_file_recovery.go:16` | 在途意图计数端口（两条 409 的判据来源）、被取代内容的读取点、条目与变更的写入点、删除完成时条目行的退出与 outbox、把退役 ID 抄上 tombstone 那一句、恢复闸门的两个哨兵、变更序列查询的列与上限、pending 计数 |
| store | `store/project_file_identity.go:56,62,87,101,116,127,140,209,249,316,326` | 两个 ID 生成器（文件掺首次登记的 `revision`、目录只掺 `root+path`）、按 ID 解析条目（记录里带上大小与在途意图）、按 ID/路径解析目录（路径走折叠过的 `path_key`）、目录登记与幂等重放、按 origin key 读回那一次已经建过的目录、一页两条查询的批量寻址、`ProjectFileGoneRecord` 与按 ID 读 tombstone 的端口；`OperationID` 取本路径最新变更行、`Indexed` 取该 `file_id` 是否被 `project_file_parses` 认过 |
| service | `service/project_files.go:16,23,45,49,70-78`、`service/mod_content_extract.go:22`、`service/project_recovery.go` | 唯一入口与每次重登记、200 MiB 预算、被拒前缀清单、恢复报告形状 |
| httpapi | `httpapi.go:69,104-122,182-192,251-254,273-274,286-287,312-313,332,487`、`routes_catalog.go:65-84`、`routes_workbench_folders.go:30-43`、`routes_fs.go:9`、`routes_project_files.go:21`（`registerProjectFileRoutes`，八条注册在 `:25,38,50,62,94,128,155,179`）与 `:215`（`parseIfMatchFingerprint`） | 错误信封与四字段、注册表与 145 条已注册路由（其中指向项目文件的 8 条由本契约写下）、整数版 `parseIfMatch` 与新增的十六进制版并存、`DomainError` 优先、422/408/412/503 既有映射、8 MiB 上限、出字节端点与同前缀 `POST` 路由的既有形状 |
| web3 | `apps/web3/src/api/http.ts:7-16,29-51`、`src/api/folders.ts:22-25`、`tests/folder-contract.test.mjs:13,18,41-45` | `ApiError{status,code}` 与信封解析、一个真实 mutation 模块的写法、契约测试的断言形状 |

本文**写下时**不带运行时证据：那时八个端点还不存在，没有任何请求打过它们，所以本轮的回归入口是文档与事实核对本身。**这一句从第 6 条落地起作废了一半**：现在每条端点都有真实请求经 `httptest` 打进去（`apps/server/internal/httpapi/routes_project_files_test.go` 的 10 条），本文的错误表因此第一次有了逐条对应的传输层用例；仍**不**成立的是浏览器级证据——前端调用者要到第 7 条才存在，共享栈也未起停。实现段的验收以本文的错误表为准，每条都要有真实用例，包括「同键不同载荷」与「名字已占用 vs 在途意图」这两组极易混为一谈的情形。

## 保存物品配方的项目覆盖

`GET /api/packs/{packId}/catalog/recipe-override?id={recipeId}` 返回 `{path, canSave, entry, definition}`。未登记覆盖时 `entry` 为 null，`definition` 为空字符串。已有覆盖使用项目文件端点的条目结构与内容指纹。路径保留配方命名空间和子路径。

`PUT` 使用相同地址与 `Idempotency-Key`。JSON 请求的 `definition` 是完整原生 JSON 字符串，最多 256 KiB UTF-8。新建替换需提供 `generation`、`keyId` 和 `definitionId`，服务端核对当前选中的原生定义。新配方使用 `mpackstation:custom/` 开头的独立 ID。再次保存已有覆盖时带 `revision`，使用项目文件服务的并发冲突和恢复语义。成功返回保存后的同结构响应。使用项目文件 DELETE 接口及该条目的修订删除覆盖，目录重新发布后读回原静态配方。

当前实现支持 Minecraft 1.21.1、NeoForge 21.1、已启用且已选定的 KubeJS 2101 组合，以及有形和无形工作台配方。1.21.1 的数据包格式为 48，原生配方目录为单数 `recipe`。KubeJS 负责将 `kubejs/data` 挂载为运行时数据源，无需创建独立 `pack.mcmeta`。[KubeJS 数据目录文档](https://kubejs.com/wiki/folder-structure/data) · [KubeJS 2101 加载顺序](https://github.com/KubeJS-Mods/KubeJS/blob/2101/src/main/java/dev/latvian/mods/kubejs/server/ServerScriptManager.java#L58-L74)。

保存复用项目文件日志并创建可导航目录身份。文件解析完成后自动排队刷新目录。移除覆盖也会自动排队。可通过已有刷新入口重新提交失败的刷新。静态发布只证明项目覆盖相对于模组归档的顺序，同层模组之间仍可未决，也不能预判世界专属数据包和运行时脚本。双端导出的 `.mrpack` 从现有文件修订读取同一字节至 `overrides/kubejs/data/…`，删除后新版本导出不再携带该文件。

### 创建目录后的恢复

目录创建先持久化意图，再在同一父目录的内部暂存目录写入收据。Windows、Linux 和 macOS 使用原子且拒绝覆盖的同目录改名将其移至请求路径。已有目录（包括空目录）返回冲突。重启会按原意图完成暂存或登记，并在登记后清理收据。文件系统不支持这种改名时，创建请求返回错误。

### 外部文件核对

后台分批轮询已登记的可写文件。修改时间和长度相同的文件仍核对 SHA-256。内容变化沿用文件 ID，进入普通索引队列。路径确认消失后，原 ID 登记为已删除；改名得到的新路径在目录列表中可见，可按普通未登记文件登记。目录替代、链接及访问错误保留既有登记，等待下次核对。单批最多 12 项，单文件核对上限 200 MiB，与项目根的单文件读取上限一致。

### 项目资源发布与导出

普通项目资源的已接受解析，以及同一资源的移动、删除，触发新目录版本。待解析的更新保留旧版本的过期状态，完成后通过会话租约和当前配置修订发布。目录中可搜索已解析的项目定义。

.mrpack 构建核对当前实例中已登记在 `data/`、`assets/`、`datapacks/`、`kubejs/data/` 和 `kubejs/assets/` 下的文件。现行路径和 SHA-256 进入持久构建输入。相同字节的重复路径合并，冲突、缺失或外部替换会阻止构建。数据包文件可随制品交付。实际启用和加载顺序由 Minecraft 世界和加载器决定。
