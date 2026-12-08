# H03 存储层阶段报告 · 2026-10-10 22:05:48

分支 `DEV_2610-WK2`，HEAD `e683b07db64bce838964451e31f8267a0db4f3db`，本机时区 Asia/Hong_Kong。

## 目标与进展

本轮交付H03的存储层：`apps/web3/src/app/catalogRequestStore.ts` 与 `apps/web3/tests/catalog-request-store.test.mjs`。它是一个不依赖React的目录请求存储，缓存键为pack、generation、locale、view与该读取的完整分页/筛选parts，逐段长度前缀拼接且parts按键排序，因此包名含分隔符也无法借用别的包/版本/视图的响应。行为按手册第1—5条实现：同键并发读合并；每个调用者独立取消/释放，最后一个等待者离开才取消底层请求；`bumpScope`推进序号让晚响应在投递时被拒（`CatalogStaleError`）而不牵连同键其它订阅者；条目/字节/过期三预算同时约束、按最近使用淘汰、被取消的请求的迟到响应不写缓存；`readGroup`把多键固定到同一generation（不一致就整体钉住重读一次，第二次仍不一致抛`CatalogGenerationConflict`）；`observe`把pending与0结果分开投递。默认预算240条/8MiB/10分钟，依据是本轮服务端已定上界（每页≤200行、批量名称≤200个ID），并记录了「字节预算实际生效、条目数只是扇出护栏、generation固定条目永不变化所以TTL只是内存释放界」的取舍理由。

本轮没有新增任何调用者：`CatalogState.ts`、`CatalogContext.tsx`、`api/catalogQuery.ts`、`api/http.ts` 一行未动，重建轮询与content change处理保持原样；不改任何Go代码、不新增migration、不加依赖。

## 验证

14道门禁全部 `exit=0`，单次顺序执行、汇总最后一次性落盘：独立模块 `GOWORK=off` 测试/vet、固定原生匹配器测试/vet、H02两段已落地13个Go文件的 `gofmt` 收窄检查、后端无缓存完整 `go test -count=1 -p 1 ./...`、`go vet ./...`、store标签成员5个顶层测试、service标签成员3个DTO契约测试、`go test -run Catalog ./internal/httpapi/`、`go mod verify`、本轮16个定向用例、前端26个测试文件130项、`npm run build`。源码指纹：后端侧2362个（`apps/server`+`modules/resourcefs`+`third_party/regexp2`）相对H02第二段基线新增0、改动0、移除0，证明本轮确实没有碰后端任何文件；前端233个新增恰为2个本轮文件、改动0、移除0。16个用例经esbuild加载生产模块本体，注入时钟与字节度量，使每条预算断言落在确切数字上。

两处失误如实记录。其一是设计回退：最初的 `bumpScope` 会取消该scope下在飞的请求，与手册「不能一个组件取消就让所有订阅者丢结果」直接冲突，改为序号拒绝+最后等待者取消，并把「被取消的请求的迟到响应不入缓存」补成断言（传输层已被告知停止，晚到正文可能截断）。其二是测试自造死锁：`evict` 用例让首个读取等待的gate直到测试后段才resolve，`node --test` 默认无超时只卡住不报错，改为冷键直接resolve并给运行加 `--test-timeout`。另修正一处门禁脚本缺陷：前端整集命令被多套了一层 `bash -c`，`$(ls ...)` 转义损坏导致退出2，修正后14道全部重跑而非只替换该行日志。

## 剩余范围

没有任何页面调用该存储，因此H03验收中的「快速输入A→B晚A不覆盖B」「切包语言后不显示旧数据」目前只在存储层成立，页面级与浏览器级证据待H04/H05。`getWorkbenchSnapshot` 未被从新读取链路去掉，该条要到H06才算落地。按key出图的读取端口仍属H02剩余（需发布器把图标字节写入内容寻址存储并登记 `file_locations`、把逐key失败/不支持原因写成非 `ready` 行）；深层嵌套标签的逐成员证据、`mention` 与确定输入/输出的分开展示同样未完成。真实包上的性能与内存占用未测量。

共享环境未触碰：未用 `scripts/dev.ps1`/`dev-stop.ps1` 起停，未迁移或重建 `%TEMP%\mpack-data`，未导入新包，无游戏/GPU压力/分析器/强制GC；`pack-44a01868d84cd1248352802b` 与原导入备份保留。无提交、无推送，未reset/clean他人既有改动。工作树共享，收尾实测 `git status --porcelain -uall` 2899条（本轮新增19条全部为自有文件：2个前端源码/测试、14道门禁日志、门禁汇总、2份本轮验证JSON，另有本历史报告与收尾验证JSON），staged为0。H03存储层不等于H03验收，也不等于FS-00至FS-07或WK2-P01完成；实现in_progress、验证partial、用户验收pending、目标active。

证据：`../../tests/evidence/resourcefs-2026-10-10/h03-request-store-backend-verification.json`、`h03-request-store-frontend-verification.json`、`h03-gates-summary.txt`、`h03-post-checkpoint-verification.json`。
