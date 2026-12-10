# 工作台按需搜索验收 · 2026-12-09

输入为 Project Kindling 的 194 个已选模组，加 Minecraft 1.21.1 客户端。清单 SHA-256 为 `d2885df03ee276289202ba72cf61a1687daf4a0f3a8a4b9f4c9e4fc05b1da0a8`。每个后端用例从独立临时测试库开始，原始归档只读。计时来自同一台 Windows 开发机，未控制操作系统文件缓存和并发负载。

## 从工作台打开真实配方

离屏 Chromium 加载 web3 生产构建，成员匹配、目录状态、搜索和原文预览使用同一个真实 Go HTTP 路由及测试数据库。浏览器拦截请求后经标准输入输出交给进程内路由。首页和无关面板使用固定响应，整个过程无需启动开发服务。

| 在索引搜索框输入 | 实际打开的文件 | 原文结果 | 三次从输入到看见原文 |
| --- | --- | --- | --- |
| `ae2:network/parts/cable_anchor` | `data/ae2/recipe/network/parts/cable_anchor.json` | `ae2:quartz_cutting` 产出 4 个线缆锚 | 775、1,216、604 ms |
| `mekanism:steel_casing` | `data/mekanism/recipe/steel_casing.json` | 有序合成产出 1 个钢制机壳 | 407、873、426 ms |

三次浏览器复验均只取一次成员清单，按所选成员 ID 查询和预览。两次独立的 HTTP 用例都从空测试库开始，比对了预览和 ZIP 原字节。AE2 首次查询为 160.1、140.7 ms，Mekanism 为 56.4、102.4 ms，重复查询为 5.0–8.8 ms。两种入口都未发起跨来源原文件搜索或整包语义准备，测试库中整包文件索引、来源解析记录和语义目录均为零。

只输入模组名 `Mekanism` 也能打开该模组的配方列表。在列表中按原料标签 `#c:ingots/osmium` 搜索，381 ms 后打开 `mekanism:chemical_tank/basic` 原文并核对到该标签。随后在同一个模组中搜 `steel_casing`，原文显示中心格使用锇锭标签。两次都只访问了 Mekanism 的配方和原文。

另一次在 194 个真实模组的测试副本中替换 Mekanism JAR，把同一配方的产量从 1 改为 2。从新选择登记完成到查询并打开新原文为 123.3 ms，旧修订的预览返回 409。这个时间衡量替换后局部读取，整包语义发布单独计时。

## 搜索与后台构建同时发生

- 跨来源输入 `network/parts/cable_anchor` 时，浏览器先显示 195 个待准备来源。两次从输入到打开 AE2 的同一份配方分别为 5.816 和 5.810 秒，每次只提交一次语义准备。独立 HTTP 测试连续输入超过五秒，已建好文件索引的来源数保持为零。停止输入后，195 个来源分别在 15.34 和 23.10 秒内全部可查，包含等待空闲的时间。
- 单 SQLite 写连接回归在已有完整目录和 100 条新暂存条目的情况下发起前台操作。后台任务让路期间，旧目录可读，前台写入成功。恢复后新目录原子发布。
- 对真实 194 模组运行后台目录发布，在已有暂存数据时查询钢制机壳。两次分别在 87.6、30.9 ms 内返回目标配方。持续输入五秒，两次的暂存记录数分别稳定在 500、1,500 条。最终复验中，后台从同一次执行继续，发布了 37,447 个物品和 43,216 条配方，执行次数为 1、恢复重试次数为 0。运行期间持有的租约在成功后正常释放。

### 完整冷建耗时

最终复验从空库到结束用了 661.85 秒。194 个模组的解析和入库占 184.92 秒，接着处理原版与发布目录用了 476.08 秒，包含主动暂停。目录发布本身占 449.73 秒，其中名称排序占 164.58 秒。全量语义目录仍超过 60 秒目标。较早一轮在同机并行验收期间用了 1,087.88 秒，也产出了相同的物品和配方数。那轮验收把任务成功后释放租约判成失败，修正断言后重新从空库运行，最终用例通过。

该包的静态目录标为 `partial`。发布完成且目录可查，游戏运行时才注册的配方及整合包实际覆盖结果需要在游戏加载后核对。

## 复验入口

在 `apps/server` 运行以下用例。`MPACK_REAL_ARCHIVE_INPUTS` 和 `MPACK_REAL_PARSE_INPUTS` 指向同一份包含模组、原版客户端及语言文件的本地清单。

```text
go test ./internal/httpapi -run '^TestRealArchiveForegroundDemand$' -count=1 -v
go test ./internal/store -run '^TestForegroundActivityYieldsDuringCatalogPublication$' -count=1
```

设置 `MPACK_REAL_INDEX_INTERACTION=1` 和 `MPACK_REAL_PARSE_BUDGET_SECONDS=1800` 后执行真实目录发布验收。

```text
go test ./internal/service -run '^TestRealPackParseAndCatalogPerformance$' -count=1 -timeout 35m -v
```

生产页面交互回归使用 `apps/web3` 的 `npm run build` 和 `npm run test:run-workbench`，覆盖单源、歧义关键词、跨源结果、目录切换、失败恢复和原文预览。这两项、204 项前端测试、`apps/server` 的 `go test ./...` 和 `go vet ./...`、`modules/resourcefs` 的 Go 测试均已通过。

现有真实原文件回归另行遍历了全部 496,021 个唯一文件，对 196 次 HTTP 读取按字节核对。重开后复用已有索引，新增索引字节数为零。

随后补验了跨模组合成与用途、标签、单模组更换，以及同包完整目录的前后对照。[跨模组配方与目录耗时实测](recipe-lookup-and-catalog-cost-2026-12-09.md)
