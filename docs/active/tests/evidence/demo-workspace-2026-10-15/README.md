# 渐进索引Demo烟测证据

当前主Agent亲自实现与烟测，日期2026-10-15。范围和结论见[烟测报告](../../demo-workspace-smoke-2026-10-15.md)。所有JAR和共享缓存只读，索引在`fixture-path.txt`标识的临时Demo目录，没有服务/端口/共享库操作。

- `cold-smoke.json/log`：最终单文件+单模组优先版本，195 JAR/360529定位，首读89.822ms，基础搜索6.764s，单文件段直接被全模组段引用。
- `resume-smoke.json/log`：新进程重新验证与挂载2.776s，完整模组新建0/复用195，196段保持；JSON中的优先顺序/单文件验证布尔只用于cold场景，resume不重复该实验。
- `interactive-requests.jsonl`、`interactive-responses.jsonl`：真实命令行入口10条命令验证，编辑搜索1条、撤销后0条，索引无重写。
- `fixture-and-prior-real-tests-final.log`：最终13顶层测试PASS，含旧实包9查询对照和4种提交中断边界恢复。
- `fixture-tests.log`：增加尾部中断边界测试前的测试窗口；不作为最终完整测试数。
- `go-all.log`：首次全仓回归task锁等待测试偶发SQLITE_BUSY失败，原始失败保留。
- `unrelated-task-regression.log`：该未修改task单项连续5次PASS。
- `go-all-rerun.log`：整体复跑。最终结论与退出码记录在`summary.json`。
- `go-all-final.log`：最后检查再次复现同一task锁等待用例失败；16包通过、task失败，全仓门禁未通过，不能只引用中间17包PASS。
- `priority-edit-regression-before.log`：先索引文件再编辑时，组合索引名称元数据丢失的FAIL；最终修复及实包组合验证通过。
- `dependency-scope.json`：独立Demo不依赖生产task/store；`summary.json`绑定11个Go文件、输入及运行二进制摘要。
- `go-vet.log`、`frontend-build.reviewed.log`、`http-boundary.log`、`diff-check.log`：其他门禁。
- `summary.json`：最终结果、范围、门禁和源码/输入/二进制摘要。
- `attempt1-smoke.log`：初始实包因重复许可证ZIP条目被整包拒绝的失败。
- `mod-only-cold-smoke.json`、`mod-only-resume-smoke.json`：补单文件段前的中间窗口；不是最终性能记录。

`index-mount-demo.exe`由本轮源码构建。当前缓存只有一个`main.midx`，内部196个已提交段（195来源主段+1个优先文件段）；不存在独立临时搜索库。原型仍将索引元数据载入内存，未完成生产级分页/压缩/GC、图形界面或完整领域语义。未承诺整个生产工作台已被替换。
