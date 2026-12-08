# 架构重构第二依赖批次复核

日期：2026-10-13，Asia/Hong_Kong。完整目标进行中；当前40项缺陷未关闭，尚无本批真实包/游戏验收。

## 架构判断

主Agent继续沿数据权威、身份、发布和资源所有权审查，而非按局部测试数量判断完成。

1. 真实函数fixture确认同一worldgen文件的项目与模组adapter使用不同registry。原始组件、投影视图和来源定位必须分开；身份解释改变需要提升parser/adapter版本，不能改写旧parse run。
2. 当前普通资源前段已经调用纯ProjectContributions，但结果未完整传入repository，publisher仍按collapsed key再次选择。原始组件key在纯层与service还存在字段数量差异，未知/unsupported诊断可能漏掉；这属于下一切片的明确验收项。
3. lang/tag尚未完成领域resolver，tag成员仍可能被固定写为confirmed。必须保留不确定性并从同一解析结果生成名称、关系、正文和图标计划。
4. 文件预算不能发生持有句柄再等提交句柄的互锁。暂存owner和账户由进程装配共享；普通构造不隐含删除旧暂存，启动回收由已持单实例锁的宿主显式调用。
5. 下载取消后阻塞磁盘任务必须继续持有实例/目标锁直到退出。下载之外的版本JSON、natives、installer和override阻塞调用也已补充owner；installer主动取消/进程树及持久安装恢复仍缺。

这些判断写入[五组契约](../../architecture/architecture-judgments-2026-10-13.md)和[同一缺陷台账](../../issues/architecture-defects-2026-10-13.md)，不新增竞争清单或把关联细节重复计数。

## 当前源码验证

主Agent在代理冻结窗口验证：Go服务17包、vet、resourcefs独立模块2包通过；Rust130通过/1既有忽略；web3构建、191契约通过。新增Rust取消fixture和旧compact响应兼容各曾失败，失败原件保留；只修fixture断言/实算摘要及decoder可选字段输出，未弱化生产校验或原业务断言。

原始日志、源指纹、范围及未完成项见[第二批验证](../../tests/evidence/architecture-review-2026-10-13/integration/README-second-batch.md)。只证明该窗口，不覆盖随后实施的代码。

## 下一步与环境

- 资源：统一组件身份和诊断key，实际传递ResolvedView到publisher，取消二次重选；完成lang/tag、per-key completeness/certainty及所有已支持kind的纯投影。
- 启动器：完善installer取消/回收；以固定InstallPlan、受控根、同卷stage及durable Journal建立安装恢复，再统一Java要求与认证/能力链。
- 后端：完成生产图标pin消费者、流式文件访问的其他真实消费者和恢复；按真实用例逐步拆分领域，而非只移动目录。
- 共享开发环境未起停/迁移/重建，源码50未加载；未提交/推送，已有工作区改动保留。完整真实包、性能、长期回收和游戏矩阵继续保持未验收。
