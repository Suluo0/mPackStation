# 文件与资源管理模块独立进度复核

记录时间：2026-10-11 22:23:25（Asia/Hong_Kong）。分支DEV_2610-WK2，HEAD e683b07db64bce838964451e31f8267a0db4f3db；上下文partial。按用户给出的capability-status.md复核，约27小时为用户报告的开发时长，不据此推算完成百分比。本轮未改运行代码。

结论：有实质性底座推进；实际前端尚未接入，性能问题与完整模块不能标完成。H01统计/辅助端口已落地；H02详情、标签与固定版本图标大部落地，但逐资源parse/runtime/诊断与mention展示仍有缺口；H03有独立请求存储且无组件调用；H07已有目录原语、移动/删除、启动恢复、身份存储与八条HTTP端点。H04/H05/H06页面迁移、H08完整来源/变化/增量发布、H09统一预算、H10修改/Git/固定构建、H11其他资源与完整回归未完成。文件候选解析接受不能写成完整增量索引已经完成。

## 代码与证据

- 最新h07g7d指纹2396个后端/模块/第三方文件、233个前端文件，本轮逐个重算完全一致。后端相对交接时sort基线新增48、修改19、删除0；路径分隔符和hash大小写已规范化后计算。Git仍无新提交，新增能力都在脏工作树，不能靠提交日志恢复这一阶段。
- 原日志可确认后端13包通过、前端130/130及构建通过；这是前一Agent的对应源码基线，未声称本次重跑了全量门禁。
- 本次重跑10项既有项目文件HTTP测试均通过，16项请求存储测试通过；增加临时Go overlay复现外部修改场景，两个子用例失败，组合HTTP命令exit=1。测试仅临时库/目录/HTTP recorder，没有新应用实例。
- 本次18872、5271均未监听，healthz与system/status连接被拒绝；报告中的“服务正在跑旧binary”不是当前事实。共享schema39只是继承记录，本次未打开共享库验证；代码schema44可从源码确认。没有运行时、浏览器、真实包性能与新包回归结论。

## 本次新增确认的缺陷

1. **P1 文件正文与版本标识不一致。** 外部把已登记文件从before改为after后，无If-Match读取返回200、新正文after、旧ETag；If-None-Match旧ETag错误返回304。service.ReadProjectFileContent读取实际File后仍用rec.Revision构造响应，HTTP据此判断304。将导致调用者继续用旧缓存或用错修订。先定外部冲突语义，再保证正文/指纹一致，并覆盖带/不带If-Match及If-None-Match。
2. **P2 缓存默认字节预算被低估。** CatalogRequestStore默认measure使用字符串/JSON的.length，计量单位为UTF-16 code unit而非字节，也不代表JS对象实际内存。预算3时“汉汉”（UTF-8为6字节）仍进入缓存、stats.bytes=2。另观察TTL到期但没有再次访问时不会主动清理。既有预算测试大多注入measure，未检出默认度量缺口；不能据此宣称8MiB真实内存上限。需明确定义预算单位和度量、淘汰/到期生命周期，再迁移调用者。

复现与日志：[核对记录](../../tests/evidence/resourcefs-review-2026-10-11/review-verification.json)、[HTTP复现测试](../../tests/evidence/resourcefs-review-2026-10-11/http-etag-repro.go.txt)、[HTTP结果](../../tests/evidence/resourcefs-review-2026-10-11/httpapi-review.txt)、[缓存探针](../../tests/evidence/resourcefs-review-2026-10-11/cache-probe.mjs)、[探针结果](../../tests/evidence/resourcefs-review-2026-10-11/cache-probe.txt)。Go复现通过overlay将文本测试挂到httpapi包，不改真实源码。Node探针在apps/web3目录执行其文本（esbuild来自该目录）。

## 文档与排期判断

- H02不能因详情/图标端口存在就全项完成；目录分页只限制响应，仍扫描和排序整层，不能宣称扫描成本有界。
- 旧文件entryId为空、旧目录无directoryId，需要登记/核对，甚至目录下钻也尚不完整。新文件夹具通过不证明原导入项目已可管理。
- outbox无消费者、indexed没有生产写入者、移动删除依赖重索引和完整发布仍缺，说明文件→资源视图的一致闭环没有完成。
- AGENTS要求的是共享栈起停/迁移/重建的当轮授权；源码开发、客户端、临时测试不因这一条自动被阻挡。文档将H04实施整体推迟到授权之后扩大了限制。
- 只运行后端八个端点也不能回答卡顿是否修复，必须先完成实际页面迁移与浏览器/真实包性能回归。
- 本轮不运行h07g7d-close.mjs，原阶段自动收尾仍未执行；本次用简短独立记录同步核对结论，保留历史与失败件，不再复制长台账。capability-status与机器状态需要分别看当前记录。系统get_goal实测paused，旧state的active本次据实校正；任务仍in_progress、验证partial、用户验收pending、Gitworking_tree。

## 建议下一步

先修上述正文/版本和缓存预算缺陷；随后优先H04—H06，把统计、物品列表、R/U及详情真正接上新查询并停止常规全量下载。既有文件登记与项目文件客户端是文件管理UI的前置，可作为另一明确小阶段，不必阻挡目录只读页面的按需迁移。共享环境运行验收按AGENTS另取得当轮授权；新包、修改/Git/构建和备份处理保留完整范围。实施目标当前暂停，本轮只是核对，不擅自恢复开发或标完成。
