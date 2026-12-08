# 当前主Agent性能排查证据

日期：2026-10-14。生产代码由主Agent亲自排查和修改；未委派其他Agent，未重启或迁移共享服务。输入为同一组194个本地JAR及已有Minecraft/中文缓存，只有读取；持久化与blob写入均在测试的`t.TempDir()`。

结果和限制见[排查报告](../../catalog-performance-investigation-2026-10-14.md)，结构决定见[写放大ADR](../../../decisions/ADR-2026-10-14-parse-and-publication-write-amplification.md)。最终完整耗时、门禁与当前源码摘要写入`summary.json`和`source-fingerprints.json`。

## 文件

- `batching-before.log`：两个真实模板/真实publisher回归，修复前均因400条SQL失败。
- `batching-after.log`：模板修复后与排序屏障、回滚、取消、generation fence等回归通过。
- `batching-final.log`：最终源码的100条实际投影、SQL/事务计数与相关回归。
- `parse-before.log`、`parse-before.cpu`、`parse-before.test.exe`、`parse-before-*.txt`：75模组生产解析/入库CPU采样；69.3387323秒。可用对应二进制查看CPU profile。
- `parse-after.log`、`parse-after.cpu`、`parse-after.test.exe`、`parse-after-all.txt`：事务内prepare缓存后，同样75模组、同样采样参数；47.0104617秒。
- `parse-cache-regressions.log`：原解析范围、失败原子性、mod_content回归。
- `row-invalidation-ablation.log`：仅在临时fixture去掉3个raw行失效触发器的诊断，不是生产修复/功能验收；114,174条双份正文及约860MB数据库观测。此轮未采CPU profile，不能把与47.01秒的差值全部归因于触发器。
- `full-pipeline-after.log`：全部194模组，从生产解析到generation发布返回；常规触发器/约束全启用。诊断预算1200秒仅用于取得完整耗时，60秒验收门限不变。
- `go-all.log`、`go-vet.log`、`frontend-build.reviewed.log`、`http-boundary.log`、`diff-check.log`：最终门禁。

原输入manifest与9.220秒提取探针、480秒未完成探针保留在`../primary-repair-2026-10-14/`。480秒的最后一个recipes阶段为预算耗尽时的部分测量，不是完整配方阶段；不能与本轮完整recipes耗时直接对比。旧共享运行555秒也不属于本轮冷语义空库基准。

## 复跑

在`apps/server`，给当前PowerShell进程设置下面环境变量后运行正式opt-in测试；默认全量门禁跳过本机实包探针。

```powershell
$env:MPACK_REAL_PARSE_INPUTS = 'D:/workIn/mPackStation/docs/active/tests/evidence/primary-repair-2026-10-14/real-parse-inputs.json'
$env:MPACK_REAL_PARSE_BUDGET_SECONDS = '1200'
go test -count=1 -timeout 1260s -run '^TestRealPackParseAndCatalogPerformance$' -v ./internal/service
```

75模组parse-only诊断另外设置`MPACK_REAL_PARSE_LIMIT=75`、`MPACK_REAL_PARSE_PHASE=parse`；CPU采样加`-cpuprofile <path> -o <matching-test.exe>`。完整复跑必须清除这两个限制变量及`MPACK_PARSE_DIAG_NO_ROW_INVALIDATION`，不能以局部诊断代替全包。

OS文件缓存、后台负载未严格控制；一次实测不等于P95，也不是共享24.8GB历史库端到端体验。未测网络、排队、服务启动完整性扫描、真实游戏或动态脚本注册。功能测试通过和60秒性能达标分开记。

## 轻量索引Demo补充

用户要求直接实现小Demo验证。本轮新增独立工具及测试，未改生产接口/数据库。首建5.341秒、独立进程挂载1.931秒、360529定位/9项全扫描对照通过；详见[Demo报告](../../index-mount-demo-2026-10-14.md)。`index-demo-cold.json`/`index-demo-warm.json`保存阶段、查询和lazy正文；`index-demo-tests-final.log`保存真实全量对照，`index-demo-summary.json`绑定源码、输入和二进制摘要。生产全链路未因此变为5秒。临时索引缓存路径在`index-demo-fixture-path.txt`，用于复跑，不是共享数据目录或新开发服务。
