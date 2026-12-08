# 独立资源模块固定版本标签成员分页与匹配证据阶段报告

记录时间：2026-10-10 2026-10-10 21:19:12，本机时区Asia/Hong_Kong，分支DEV_2610-WK2，核对HEAD `e683b07db64bce838964451e31f8267a0db4f3db`。

## 目标与进展

完整目标“按方案推进，并在方案完成后进行测试”保持active。本轮交付手册H02第二段：`GET /api/packs/{packId}/catalog/tag-members`返回固定generation内某一个标签的成员有界分页与逐成员匹配证据，链路为`httpapi→service→store`，数据源是已发布查询投影加`catalog_tag_members`与`catalog_tag_member_evidence`（migration 0015既有表）和`catalog_icons`。成员先按完整集合计数（仅当请求`total=1`）再按`sort_key,key_id`做keyset翻页，不用`OFFSET`、不逐页拉取后丢弃、不把标签全部成员装进Go内存；证据只为本页成员读取。整个读取在一个WAL读事务内解析generation并读完成员页与本页证据，`generation/stale/completeness`、显示名、图标状态与证据来自同一快照。

防漂移沿用第一段的两处单一来源并再向下复用它：成员页的列与JOIN是`catalogQueryDisplayColumns()/catalogQueryDisplayFrom()`再加`catalog_tag_members`与`catalog_icons`两处本读取自己的连接，扫描仍走`catalogDisplayScanTargets()`，因此同一个key在列表页、单资源详情与标签成员页给出逐字段相同的显示值。该不变量由三层测试分别锁住：store层把成员行与`ReadCatalogResourceDetail`逐字段比对，service层用反射把成员DTO的JSON键集合固定为页面summary键集合并断言取值与`catalogResourceSummary`相等，httpapi层把live成员行与live列表页行、live详情行对比。成员响应有意**不带`relations`字段**：本读取端口从不加载关系，返回一个恒为空数组的同名字段会被前端读成「这个成员没有关系」，而真实语义是「本次没有问」；要成员的关系证据须按成员自己的`keyId`走`/catalog/resources/{keyId}`。前端`catalogTagMemberSchema`直接展开`catalogResourceSummarySchema.shape`去掉`relations`，键集相等由契约测试断言，因此不存在第二份成员显示模型。

匹配证据按事实而非便利表达。`entry_ordinal`与`nested_path`原样转发发布器写入的值（当前生产写入恒为`0`与`'[]'`），不伪造深层路径，因而本轮不声称支持`values[*].items`这类嵌套标签。每个成员最多4条证据，只有出现第5条时才置`evidenceTruncated=true`（恰好4条且无更多时该标记为`false`，是完整列表而非被裁剪）；一次请求的证据行总量超1000行整次返回413`catalog_query_too_large`、不返回部分结果，该预算属于本页成员，缩小`limit`不能绕过，同时测试证明兄弟标签仍只为自己的成员负责。`evidence: []`是该generation记录了成员关系但没有定义证据的事实（典型来源是发布器为标签成员补建的引用条目），不是失败也不是「还没加载」。证据行的定义身份经`content_definitions→parse_runs→pack_content_sources`链读取并以LEFT JOIN保留缺失，store层用真实解析链路（`PublishFile`写出`Kind:'tag'`定义→`winners`→证据行）读回验证，而不是手工插入证据行冒充。`certainty`按行原样转发且**不提供过滤参数**：当前发布器只写`confirmed`，一个只能返回空页或全页的开关不是能力。

一处真实语义缺口由测试暴露并修正：游标签发时的generation此前只在显式传`generation`时才校验，调用方省略该参数时旧游标会被静默接受并在新目录上继续翻页，等于把两个版本的行为拼成一页；store层补为解析完版本后一律比对游标内的generation，并在store与httpapi两层各加一条断言（省略`generation`的旧游标读取判409`catalog_cursor_conflict`）。同时按实测校正两处预期：游标范围指纹含packId，因此别的包的游标是400坏输入而非404；空标签返回200空数组加`total:0`而不是缺key。前端zod边界另有一处自测暴露的真实错误：原规则把「恰好4条且未声明截断」也判为非法，会拒绝服务端正常返回的完整证据列表，改为只拒绝「未填满却声明截断」，并补了对称断言。

本轮不新增migration、不改`catalog_generations.query_version`取值、不加依赖，也不扩展`modules/resourcefs`公开契约（成员分页与证据读取是宿主SQL适配）。实际页面仍走旧Provider全目录：本轮**没有**新增任何前端调用者，只交付zod边界与真实HTTP夹具契约测试，接入属H04/H05。

## 验证

13道门禁全部`exit=0`（单次顺序执行、汇总在全部完成后一次性落盘）：独立模块在`GOWORK=off`下的测试与vet、固定原生匹配器测试与vet、本轮6个Go文件的`gofmt`收窄检查、后端无缓存完整`go test -count=1 -p 1 ./...`、`go vet ./...`、store标签成员5个顶层测试逐条PASS、service标签成员3个DTO契约测试逐条PASS（本轮把service层DTO测试单列为一道门禁，因为它锁的是响应键集合而非行为）、`go test -run Catalog ./internal/httpapi/`、`go mod verify`（all modules verified）、前端25个Node测试文件114项全过、`npm run build`。

源码指纹后端侧2362、前端侧231，相对H02第一段基线（2357/226）后端新增5、改动1、移除0，前端新增3、改动0、移除0，改动与新增集合恰是本轮成员分页与证据文件，无越界改动；前端集合另有`index.html`与`public/paper-noise.svg`两项，是本轮把采集口径统一为「`apps/web3`下全部文件」而纳入的既有文件，已在证据JSON里注明非本轮改动。真实HTTP响应与已提交夹具`apps/web3/src/api/fixtures/catalog-tag-members.json`逐字段一致（Go测试把实时响应与夹具`reflect.DeepEqual`比较，仅替换per-database的generation与游标，漂移即失败）：夹具记录的5个响应覆盖默认页、`limit=1`翻页、另一标签的en_us回退（显示名落回ID、`resolvedLocale`为空）、显式钉住旧generation（`stale=true`且保留旧名）与当前generation。已提交夹具里的标签是纯目录标签，因此`evidence: []`是诚实取值，真实发布器写出的证据行由store层经真实解析链路的测试覆盖，文档已写明这一点。一条收尾自检确认没有任何门禁日志晚于被测源码文件的修改时间，证明门禁记录对应的就是当前这棵树。

测试只使用临时SQLite、内存HTTP recorder与普通Go/Node进程，不启动额外应用服务。

证据：`../../tests/evidence/resourcefs-2026-10-10/h02b-tag-members-verification.json`、`h02b-tag-members-frontend-verification.json`、`h02b-gates-summary.txt`、`h02b-post-checkpoint-verification.json`及13份`h02b-*.txt`。契约：`../../api/catalog-tag-members.md`；接力手册：`../../architecture/resourcefs-agent-playbook.md`。

## 剩余范围

H02尚未验收，第二段落地不等于该项通过。已知缺口按事实记录：其一，固定generation的图标字节仍拿不到——发布器登记`file_objects`元数据却从不写字节，`catalog_icons.file_id`指向无`file_locations`行的对象，字节只存在于无generation概念的旧兼容表BLOB里。其二，逐key失败/不支持原因需发布器写非`ready`行。其三，深层嵌套标签的逐成员证据（真实`nested_path`与多条目`entry_ordinal`）需解析器与发布器一并改造，读取端口只转发已有事实。其四，成员计数与成员集合分属两个端点且口径已在契约写明：`/catalog/tag-suggestions`的`members`只算`certainty='confirmed'`，本端点`total`算该标签在本generation的全部成员行；今天发布器只写`confirmed`故两数必然相等，但语义不同，调用方不得假定两端口径永久一致。其五，「某成员属于哪些标签」的反向分页未与本端点共用游标格式，属H3统一请求层时一并整理。其六，未结构化`mention`与确定输入/输出尚未分开查询展示。其七，含generation的缓存键属H03。

后续顺序：H02剩余两项都要改发布链路（图标字节入内容寻址存储并登记`file_locations`、逐key失败/不支持原因写非`ready`行），可与H03（统一前端请求/取消/有限缓存，缓存键至少含pack、generation、locale、keyId或完整ID集合）并行，再H04/H05迁移物品列表、搜索、R/U与配方视图，H06才切断旧全目录主链路。新端点的调用者必须按`docs/active/api/catalog-tag-members.md`已定名字接入，不另造接口名；配方视图不得为便利重新引入全量`itemById/tagById` Maps。

本轮同样没有验收实际页面、真实包性能与新包回归：未用`scripts/dev.ps1`/`dev-stop.ps1`起停共享栈，未触碰`%TEMP%\mpack-data`、未加载新schema、未导入新包、无浏览器回归、无游戏/GPU压力/分析器/强制GC。`pack-44a01868d84cd1248352802b`与原导入备份保留，无提交或推送，未reset/clean他人既有改动；工作树是共享的，本轮结束时`git status --porcelain -uall`实测2877条（含他人在途改动；该数在写收尾证据之前测得，state.json本已在列表内、随后刷新只改内容，收尾证据JSON是唯一新增条目，故收尾后为2878条），staged为0。完整FS-00至FS-07及WK2-P01仍未完成。implementation_goal=active、verification=partial、acceptance=pending、documentation=complete、context_completeness=partial。
