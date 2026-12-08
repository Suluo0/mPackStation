# 第二依赖批次：主Agent冻结窗口验证

日期：2026-10-13，Asia/Hong_Kong。这里只证明所记录的冻结源码及fixture行为，不证明完整架构重构、共享服务加载、真实包性能或游戏能力已经完成。

## 最终验证

| 范围 | 原始日志 | 结果 |
|---|---|---|
| Go服务端全仓，无缓存 | `go-second-test.log` | 17个包通过；cmd无测试 |
| Go服务端静态检查 | `go-second-vet.log` | exit 0 |
| 独立resourcefs模块，无缓存 | `resourcefs-second-test.log` | 模块及smallhost示例2包通过 |
| Rust全部targets | `cargo-second-test-after-fixture-fix.reviewed.log` | 130通过、0失败、1既有忽略 |
| web3全部Node契约 | `frontend-second-contracts-final.reviewed.log` | 191通过、0失败、0跳过 |
| web3构建 | `frontend-second-build-final.reviewed.log` | exit 0；保留既有bundle警告 |
| 工作区diff检查 | `second-diff-check.log` | exit 0 |

Go验证覆盖composition、blobstore staging/import、generation兼容接口、pure resolver/projector当前切片和Go启动器桥接。Rust验证覆盖实际下载调用、Range、校验、竞速和阻塞磁盘取消fixture。前端验证覆盖可选generation/并行itemKeyIds兼容解码及图标pin URL。上述范围之外不作通过结论。

## 失败及修正原件

- `cargo-second-test.reviewed.log`、`cargo-second-test-final.reviewed.log`：新增取消fixture用`unwrap_err`要求生产`StagedFile`实现Debug。修正测试分支断言，未给生产类型增加无关实现。
- `cargo-second-test-verified.reviewed.log`：92通过、1失败、1忽略；新增reuse fixture的`new`字节SHA-1硬编码错误，首次校验拒绝后重试显示HTTP502。最终由主Agent按实际字节计算摘要修正，未放宽生产摘要或代理规则。
- `frontend-second-contracts.reviewed.log`：190通过、1失败；旧wire缺generation时解码器额外输出`generation: undefined`，破坏原完整对象断言。修正可选字段的条件输出，保留旧fixture及完整断言。
- `frontend-second-build.reviewed.log`为decoder修正前的成功构建；后续变更已由final构建再次验证。

## 源码与边界

- `rust-second-before.json`、`rust-second-final.json`、`rust-second-verification.json`记录37份Rust源码/manifest指纹及六套计数。重试期间仅cache.rs测试取消断言及fixture摘要变化，生产源码未变。
- `go-frontend-second-before.json`、`go-frontend-second-final.json`记录670份Go/前端源码及契约/config文件指纹。Go从测试开始至vet结束未变；唯一前端变化为catalogWire.ts可选字段修正，该版本重新通过全部契约及构建。
- migrations和运行服务的状态分别查看首批[共享schema只读记录](shared-schema-readonly.json)及模块设计；本窗口没有应用migration50，没有重启/迁移/重建共享数据，也没有新开开发实例或启动真实游戏。
- 所有测试来源与已有未提交改动共存。这份指纹固定验证输入，不将整个工作区差异归为本批所有。

## 仍然未验收的根问题

F-11/B-09仍有publisher按collapsed key二次选择、完整纯投影尚未进入repository、raw component key口径不一致、lang/tag条件及逐成员certainty等缺口；后续不得把本次绿测试当作这些规则已成立。B-02/B-08仅实际迁入import文件下载，其他消费者和持久target-temp恢复仍缺。R-05仍缺installer主动取消/进程树、上游HTTP帧硬预算、清理失败持久恢复等；R-06/R-08安装事务和R-09 Java要求未完成。

当前40项缺陷均未通过完整验收。下一依赖切片继续关联[台账](../../../../issues/architecture-defects-2026-10-13.md)和[工作包](../../../../architecture/architecture-implementation-workpackages-2026-10-13.md)。
