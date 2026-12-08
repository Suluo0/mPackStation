# 主Agent修复及性能核查证据

[交付报告](../../primary-repair-and-performance-2026-10-14.md)。本轮生产改动限service调用权限、launcher准入/观察和新store迁移；B-10只修候选契约。没有共享环境动作、提交或推送。

| 文件 | 结果 |
|---|---|
| authority-regressions.log | 正式service权限隔离、准入/取消/回滚/未知结果回归PASS |
| prior-four-regressions.log | 原B-14 4项PASS |
| prior-five-regressions.log | 前批5项PASS |
| migration-49-50-to-51.log | 两个版本升级及重复打开PASS |
| go-all.log / go-vet.log | 16包通过 / vet exit0 |
| resourcefs-tests.log | 2包通过，缓存结果 |
| frontend-build.log | tsc+build exit0 |
| http-boundary.log / diff-check.log | PASS / exit0 |
| real-parse-inputs.json | 只读取得的194个实际选中JAR路径/摘要及原版缓存来源，不含凭据 |
| real-extraction.log | 全部194个非原版JAR提取9.220秒，范围限定见报告 |
| real-full-pipeline.log | 生产解析/持久化/目录发布在临时空库跑到480秒，预算耗尽仍未完整发布 |
| source-fingerprints.json | 本轮关键修复及性能路径源码17个SHA256 |
| summary.json | 完成范围、门禁与性能门限状态分开记录 |

正式回归位于`apps/server/internal/service/commit_scope_test.go`、`launcher_admission_test.go`、`service/launcher/launch_cancel_admission_test.go`与`store/launcher_operation_migration_test.go`，都使用临时数据库及内存runner，不运行真实游戏。

性能探针是`apps/server/internal/service/mod_content_performance_test.go`的两个opt-in测试；默认测试不读取实际包。复跑（cwd `D:/workIn/mPackStation/apps/server`）：

```powershell
$env:MPACK_REAL_PARSE_INPUTS = 'D:/workIn/mPackStation/docs/active/tests/evidence/primary-repair-2026-10-14/real-parse-inputs.json'
go test -count=1 -timeout 300s -run '^TestRealSelectedArchiveExtractionPerformance$' -v ./internal/service
go test -count=1 -timeout 540s -run '^TestRealPackParseAndCatalogPerformance$' -v ./internal/service
```

第二项内部预算8分钟，当前触及时返回失败；它是性能未达标证据，不得标为整链路PASS。先不把超时阈值放宽后通过当成性能改善。未来完整结束计时可以另设预算，但必须保留本次未达标事实。

真实字节数据仅只读。原版缓存复制与SQL/图标写入全部位于`t.TempDir()`，测试退出清理；不是另起开发服务或共享实例。源库本轮只读确认schema49，源码测试schema51；不混淆两个版本窗口。
