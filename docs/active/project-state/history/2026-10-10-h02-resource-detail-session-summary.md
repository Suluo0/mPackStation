# 独立资源模块固定版本详情与批量名称阶段报告

记录时间：2026-10-10 20:26:16，本机时区Asia/Hong_Kong，分支DEV_2610-WK2，核对HEAD `e683b07db64bce838964451e31f8267a0db4f3db`。

## 目标与进展

完整目标“按方案推进，并在方案完成后进行测试”保持active。本轮交付手册H02第一段：`GET /api/packs/{packId}/catalog/resources/{keyId}`返回固定generation的单资源摘要与完整关系，`GET /api/packs/{packId}/catalog/names`返回有界批量显示名与图标状态，链路为`httpapi→service→store`，数据源仍是已发布查询投影（`catalog_query_entries`、`catalog_query_terms`、`catalog_query_recipe_refs`）加`catalog_entries.availability`与`catalog_icons`。两者在一个WAL读事务内解析generation并读完全部行，`generation/stale/completeness`与名称、关系、图标状态来自同一快照。

防漂移是这一段的中心要求，实现上有三处单一来源：SQL列与JOIN由`catalogQueryDisplayColumns()/catalogQueryDisplayFrom()/catalogDisplayScanTargets()`一处提供，列表页、单资源详情、批量名称共用；显示名回退链（请求语言→`en_us`→资源ID）是同一段COALESCE表达式；服务层`catalogResourceSummary`同时喂页面与详情，前端`catalogResourceDetailSchema`直接复用列表页summary的`.shape`，并由测试锁定键集相等。因此不存在第二份名称回退或摘要实现。扫描绑定改为把目标结构体地址交给调用方（原`catalogDisplayScanBase`返回结构体副本，指针指向被丢弃的临时值，会让整行读回零值），关系读取需要读回`queryRecipeRelations`追加后的切片首元素，这两处都由测试暴露并在本轮修正。

版本固定按事实而非便利：`keyId`与资源ID是两个东西，指定generation缺该key返回404`catalog_key_not_found`，不回退到别的generation、不改查最新目录，由第二次真实发布证明（旧版本保留旧名且`stale=true`、新版本显示新名、后发布的key在旧版本404在当前版本可读）。图标状态只报`ready`（该generation有`catalog_icons`行）与`none`（无行），并原样转发`mime/width/height/rendererVersion/inputSha256`，不返回字节、不把「没有行」说成「不支持」或「失败」；发布器只为渲染成功写行，所以逐key失败原因不属于任何generation的不可变事实，要报告它必须先改发布链路。批量读取的行数上限不设阈值而是由schema论证：`content_keys`带`UNIQUE(pack_id,kind,registry,resource_key,qualifier)`、发布器恒写空qualifier、投影主键是`(pack_id,generation_id,key_id)`，所以每请求ID至多一行，扫描行数由请求长度决定；语句仍按`sort_key,key_id`取首行以保持将来可复现。

本轮不新增migration、不改`catalog_generations.query_version`取值、不加依赖，也不扩展`modules/resourcefs`公开契约（批量名称与图标状态是宿主SQL适配，通用模块继续保持与MC/SQL/HTTP无关）。实际页面仍走旧Provider全目录：本轮**没有**新增任何前端调用者，只交付zod边界与夹具契约测试，接入属H04/H05。

## 验证

12道门禁全部`exit=0`（单次顺序执行、汇总在门禁完成后一次性落盘，避免并发写入污染）：独立模块在`GOWORK=off`下的测试与vet、固定原生匹配器测试与vet、本轮8个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`（13个包`ok`）、`go vet ./...`、store目录读取相关18个顶层测试逐条PASS、`go test -run Catalog ./internal/httpapi/`、`go mod verify`（all modules verified）、前端24个Node测试文件107项全过、`npm run build`（`tsc -b && vite build`通过，仅既有体积与动态导入告警）。

源码指纹后端侧2357、前端侧226，相对H01基线（2353/223）后端新增4、改动4、移除0，前端新增3、改动1、移除0，改动与新增集合恰是本轮详情与批量名称文件，无越界改动。真实HTTP响应与已提交夹具`apps/web3/src/api/fixtures/catalog-resource-detail.json`逐字节一致（Go测试把实时响应与夹具`reflect.DeepEqual`比较，仅替换per-database的generation标识）。核心不变量由测试锁定：同generation的页面行与详情响应逐字段相等（含zh_cn/en_us/ja_jp三种locale）、批量名称顺序/去重/缺失/registry与kind作用域隔离、`ready`图标元数据等于`hex(sha256(bytes))`、无图标行等于`none`、14项负面HTTP状态（400/404/409/413）与AbortSignal取消、非法输入在generation解析之前判400。

zod边界做过变异检查：把`catalogIconStatusSchema`的`status`枚举放宽成任意字符串、或让空事实分支放行，都会让`catalog-detail-contract.test.mjs`失败；恢复原文件后7项测试复绿且文件逐字节复原。中途发现一条自测无效——枚举放宽后仍全绿，原因是`superRefine`的else分支已拒绝带事实的未知状态，补了一条「无事实的`status:'failed'`也必须被拒」的断言后变异才真正暴露。同类自检也删掉了两处无断言的占位与一段不声明任何东西的`POST /catalog/rebuild`块。

测试只使用临时SQLite、内存HTTP recorder与普通Go/Node进程，不启动额外应用服务。

证据：`../../tests/evidence/resourcefs-2026-10-10/h02-detail-verification.json`、`h02-detail-frontend-verification.json`、`h02-gates-summary.txt`及12份`h02-*.txt`。契约：`../../api/catalog-resource-detail.md`；接力手册：`../../architecture/resourcefs-agent-playbook.md`。

## 剩余范围

H02尚未验收，第一段落地不等于该项通过。已知缺口按事实记录：其一，固定generation的图标字节无法提供——发布器把渲染结果算出SHA-256并登记`file_objects`元数据但从不写字节，`catalog_icons.file_id`目前指向无`file_locations`行、也无内容寻址文件的对象，字节只存在于旧兼容表`pack_catalog_item_icons`的BLOB列（无generation），要按版本出图必须改发布链路，且读取端口还要能区分「这个版本没记录字节」与「这个key没有图标」。其二，逐key的失败/不支持原因需发布器写非`ready`行（表结构允许，无需新migration）。其三，`viaTag`匹配证据与标签替代成员的有界分页未做。其四，未结构化`mention`与确定输入/输出尚未分开查询展示。其五，`/catalog/icon`旧兼容调用未改，含generation的缓存键属H03。

后续顺序：补完H02剩余或与H03（统一前端请求/取消/有限缓存，缓存键至少含pack、generation、locale、keyId或完整ID集合）并行，再H04/H05迁移物品列表、搜索、R/U与配方视图，H06才切断旧全目录主链路。两个新端点的调用者必须按`docs/active/api/catalog-resource-detail.md`已定名字接入，不另造接口名；配方视图不得为便利重新引入全量`itemById/tagById` Maps。

本轮同样没有验收实际页面、真实包性能与新包回归：未用`scripts/dev.ps1`/`dev-stop.ps1`起停共享栈，未触碰`%TEMP%\mpack-data`、未加载新schema、未导入新包、无浏览器回归、无游戏/GPU压力/分析器/强制GC。`pack-44a01868d84cd1248352802b`与原导入备份保留，无提交或推送，未reset/clean他人既有改动；工作树是共享的，本轮结束时`git status --porcelain -uall`实测2850条（含他人在途改动，不含随后写入的收尾证据文件本身），staged为0。既有前端Zod注释、混合导入与大包构建警告保持。完整FS-00至FS-07及WK2-P01仍未完成。implementation_goal=active、verification=partial、acceptance=pending、documentation=complete、context_completeness=partial。
