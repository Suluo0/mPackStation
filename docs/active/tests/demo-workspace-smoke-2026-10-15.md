# 渐进索引工作台Demo交付与烟测

日期：2026-10-15。用户要求继续在Demo上实现，并由当前主Agent亲自烟测，通过后通知。范围依据[工作台设计](../../backup/architecture/mounted-index-workspace-design-2026-10-15.md)。本轮只修改`apps/server/tools/index-mount-demo/`及活跃文档/证据；没有接入生产，没有改生产数据库、API或任务代码，没有起停服务或另开端口，没有改原JAR/共享缓存，没有提交或推送。

**最终版本的实包首建、独立进程重开、真实交互命令烟测均通过。** 195个JAR（194模组+Minecraft）、360,529条资源定位：无索引时89.822毫秒可打开原文；优先文件及指定模组103.717毫秒可用；全包基础搜索6.764秒就绪；独立进程重新核对并复用2.776秒。

## 本轮实现

| 能力 | 已实现及检查方式 |
|---|---|
| 索引前浏览与读取 | JAR目录和正文独立访问，不依赖主索引就绪；真实烟测验证读取前后ready仍为0、索引段没有增加 |
| 交互优先索引 | 单文件与单模组任务共用一个调度器；打开文件提升文件优先级，浏览模组提升模组优先级 |
| 请求去重 | 16个并发请求等待同一模组owner，实际只构建一次；相同归档内容的不同来源绑定复用同一段 |
| 单文件结果进入主流程 | 优先文件段直接写进主索引；全模组段引用它，构建时跳过此文件，不重复生成/保存其document |
| 一个实际主索引文件 | `main.midx`内包含所有来源段与单文件段；目录中没有第二套索引或SQL库 |
| 部分搜索可用 | 返回ready/pending/partial来源与快照revision；未完成时不冒充完整零结果 |
| 原文与局部预览 | 正文从原JAR按需读；JSON语法与type预览独立执行，不冒充完整配方/游戏语义 |
| 编辑缓冲与增量结果 | 未保存缓冲立即可读和预览，type字段进入文件级搜索增量；后台基础段发布不能覆盖缓冲，撤销恢复原文且不改JAR |
| 来源变化与取消 | 发现JAR替换时拒绝旧缓存并使旧索引失效，旧编辑缓冲标冲突；关闭取消owner和等待者，不发布假完成 |
| 恢复与单写者 | 每段长度、SHA256及提交标记；未提交尾部恢复，已提交损坏拒绝；操作系统锁阻止第二写者 |

Demo提供JSONL命令行交互，不启动HTTP服务；本轮没有制作图形界面。它验证后台索引与前台访问的核心机制，不代表生产IDE界面已经完成。

## 最终实包烟测

| 指标 | 首次无索引 | 独立进程复用 |
|---|---:|---:|
| 首次目录/正文可访问（全包索引尚未绑定） | 89.822毫秒 | 472.971毫秒 |
| 优先单文件及Mekanism完成 | 103.717毫秒 | N/A：本轮测整包复用 |
| 全包基础搜索就绪 | **6.764秒** | **2.776秒** |
| 后台期间前台读取观测最大耗时 | 1.708毫秒 | 2.132毫秒 |
| 后台期间前台搜索观测最大耗时 | 1.007毫秒 | 1.044毫秒 |
| 同时执行的前台读取样本数 | 607 | 212 |
| 完整模组段实际新建/复用 | 195/0 | 0/195 |
| 优先单文件段新建 | 1 | 0 |
| 物理索引文件/已提交段 | 1文件/196段 | 同一文件/196段，无新增写入 |

主索引大小163,581,876字节，约156MiB。单文件段的key/offset/长度在全包完成后保持不变；主模组段的documents中不含这个已完成文件，只通过dependency引用它。合并后的记录数仍为360,529，独立全扫描核对9项查询均一致。

冷烟测先故意在优先模组发布边界暂停后台，核对其他模组的直接读取和编辑；随后放开后台，在真实195来源构建期间反复读取、查询。6.764秒包含上述检查的少量开销。2.776秒是另启进程加载同一个物理索引、重新验证源归档后的结果，不是沿用原进程内存。

这些是一次实包运行的观测，OS文件缓存未清空，不能称物理磁盘冷缓存P95。搜索就绪指基础资源搜索；不是完整配方R/U、跨模组标签/条件、图标或动态注册全部完成。

## 交互命令烟测

独立进程在同一真实索引上连续执行10条命令：列目录、读102字节原版钻石模型、优先索引单文件、等待全局可用、编辑配方缓冲、JSON预览、搜索编辑结果、撤销、确认搜索结果消失、关闭。全部响应成功；编辑搜索命中1条，撤销后0条；原JAR未改，主索引长度保持不变，说明复用和编辑缓冲没有重写已有索引。

请求与响应见`interactive-requests.jsonl`和`interactive-responses.jsonl`。输入缓冲没有保存回项目文件；本轮验证的是未保存编辑覆盖与预览，不声称已完成编辑保存、全部依赖图失效和文件监听。

## 烟测中实际修复的问题

首次实包烟测在ars_nouveau遇到重复声明的`META-INF/LICENSE.txt`和`NOTICE.txt`，整包拒绝策略挡住了无关资源。改为保留重复路径歧义标记：目录可浏览，歧义路径读取仍明确拒绝；`assets/data`里有歧义资源则拒绝将该来源标成正常索引。没有静默挑选某一条。对应两种重复路径fixture通过；首次失败日志保留在`attempt1-smoke.log`，未用最终PASS覆盖它。

## 回归与全仓门禁

- 最终Demo测试包13个顶层测试全部PASS，包含原实包探针的9项独立全扫描对照；另有重复路径2子场景和中断头/正文/提交标记4子场景。
- Demo首建烟测、独立进程复用烟测、真实JSONL交互烟测全部exit 0；每种测试均核对内容或行为，不只看进程退出码。
- 全量vet、前端tsc/build、HTTP边界、diff检查exit 0。
- **首次全量Go回归exit 1**：`internal/task.TestAtomicLeaseWindowChecksClockAfterWriterLockWait`偶发`SQLITE_BUSY`。该包没有被Demo导入/修改；其fixture直接`sql.Open`未配置busy_timeout，却开启第二连接并假设会等待。代码检查支持这一不稳定来源，但本轮未修改它。单项连续5次复核PASS，首次失败证据保留；中间一次整体复跑17包PASS，但最终检查再次复现相同失败（16包PASS、task失败）；全仓门禁仍未通过，记录在summary.json，不能删除首轮失败或称其已经修复。

本轮未运行race（现有环境CGO_ENABLED=0）、Rust或全部前端契约；未改这些组件。共享环境动态验收不适用于此独立Demo，原生产解析仍是旧路径。

## 运行与复验

在`apps/server`构建：

```powershell
go build -o index-mount-demo.exe ./tools/index-mount-demo
$demoWorkspace = Join-Path ([System.IO.Path]::GetTempPath()) ('mpack-workspace-demo-' + [guid]::NewGuid().ToString('N'))
$demoManifest = 'D:/workIn/mPackStation/docs/active/tests/evidence/primary-repair-2026-10-14/real-parse-inputs.json'
./index-mount-demo.exe -manifest $demoManifest -cache $demoWorkspace -mode workspace-smoke -output cold.json
./index-mount-demo.exe -manifest $demoManifest -cache $demoWorkspace -mode workspace-resume-smoke -output resume.json
./index-mount-demo.exe -manifest $demoManifest -cache $demoWorkspace -mode interactive
```

interactive启动后逐行输入JSON：

```json
{"id":1,"op":"list","source":"minecraft","path":"assets/minecraft/models/item"}
{"id":2,"op":"read","source":"minecraft","path":"assets/minecraft/models/item/diamond.json"}
{"id":3,"op":"ensure","source":"mekanism"}
{"id":4,"op":"ensure","source":"minecraft","path":"data/minecraft/recipe/diamond.json"}
{"id":5,"op":"search","text":"钻石"}
{"id":6,"op":"stats"}
{"id":7,"op":"close"}
```

可用命令另包括`sources`、`preview`、`index`、`start`、`wait`、`edit`、`revert`、`refresh`。`index/ensure`有path时索引单文件，否则索引单模组；`index`异步排队，`ensure`等待该任务。每次响应包含请求id；搜索含快照revision与ready/pending/partial覆盖。

本轮实际可执行文件、输入/源码摘要、索引fixture路径、完整日志见[证据目录](evidence/demo-workspace-2026-10-15/README.md)。

### 最终组合回归补充

复现并修复了优先单文件已成为主索引dependency后，编辑该文件丢失名称元数据的问题：读取名称时现在遍历全部索引段，不能只看主段。新增回归先FAIL，最终PASS；实际冷烟测也改为编辑优先构建的同一模型文件，并在全包发布后核对中文名称命中数不变。后台期间反复读取另一个未编辑的钻石斧模型，避免把编辑缓冲读取冒充JAR读取。证据为priority-edit-regression-before.log及最终13项测试/冷烟测。
