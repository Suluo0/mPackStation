# 第一依赖批次：主Agent整体验证

范围：冻结后的当前工作树源码和fixture；不包括共享服务加载、真实包重建或游戏启动。

| 检查 | 结果 | 原件 |
|---|---|---|
| Go全仓无缓存测试 | 17个包通过，cmd无测试 | go-test-all.log |
| 删除无效自赋值后Go全仓测试 | 17个包通过，部分未变包复用缓存 | go-test-final.log |
| Go全仓vet | 首次发现自赋值；修正后exit 0 | go-vet-all.log、go-vet-final.log |
| Rust cargo test | 127通过、1既有ignored、0失败 | cargo-test.log |
| web3构建 | exit 0 | frontend-build.log |
| web3契约测试 | 189通过、0失败、0跳过 | frontend-contracts.log |
| Git diff格式检查 | 清理HANDOFF末尾多余空行后exit 0 | diff-check.log |

Rust通过数：lib90、bin4、cli9、lock3、platform11、protocol10；忽略项仍不构成验证。Windows suspended Job/立即派生后代的fixture随Go launcher包测试运行，不能代替真实Java/loader/game矩阵。

`source-before.json`记录最初检查的702个源码/契约文件摘要；`source-final.json`记录最终摘要及前端测试文件。期间唯一生产源码变化为删除`catalog_generation_repo.go`的无效自赋值，之后重新执行了Go全仓tests/vet。Rust和前端源码没有变化。`verification-summary.json`记录日志摘要、exit和变化范围。

共享服务通过只读identity确认PID35380、标准数据目录；SQLite只读查询确认应用schema49，源码要求50。见`shared-service-identity.json`、`shared-schema-readonly.json`。未重启、迁移、重建、另开实例或运行真实游戏。

模块代理此前的独立日志保留在相邻`resource/`、`launcher/`及`docs/active/tests/evidence/backend-architecture-2026-10-13/`。launcher早期README的40字符值被误标SHA256，不能作为SHA256证据；以本目录完整文件摘要和日志原件为准。此前失败窗口不因本次通过而删除。
