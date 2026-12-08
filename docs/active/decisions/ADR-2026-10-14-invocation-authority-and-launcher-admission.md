# ADR：调用级提交权限与启动器持久准入

日期：2026-10-14。状态：源码已接入，fixture验证；共享环境未加载。此决定收口[第三批独立复核](../tests/batch3-independent-review-2026-10-14.md)的权限归属与启动器准入缺陷，不宣称完整B-10/R-08/R-11/B-14重构完成。

共享API/P7Service只持基础设施，`commitFn`保持nil。`withFencedCommit`复制服务值并绑定该轮execution/auth/inputVersion，worker只用自己的视图；没有全局写字段或defer恢复栈。长期session hub仍共享，执行权限不会随它共享。

schema51新增`launcher_operations`：task_id唯一，绑定kind、pack、实际输入摘要、目标目录、版本与可选session。它表示外部动作的单次准入，admitted没有完成证明时按结果未知对待。它保留跨epoch事实；同一task重试不得重新准入，不新建第二个会话或进程。

- 安装：fence事务中登记operation后才能调用Rust；完成记录、未绑定的实例目录及operation succeeded在同一个后续fence事务提交。安装或记录失败保留unknown/admitted，禁止当作未发生后自动重放。
- 启动：准备实际内存/JVM参数后形成输入摘要；fence事务同时创建starting session及operation。失败整笔回滚并返回，不允许只warning后继续启动。事务外激活hub、调用launcher；已取消的调用进入内核前被拒。
- 观察：持久准入后，session/operation接管已启动事实与结果观察，不用队列租约包住整个游戏生命周期。无启动结果证明时operation unknown、session lost，不伪造确定的游戏失败。未知不能覆盖已证明的started/succeeded。

安装制品在启动安装前核对登记的SHA256/大小，完整payload进入输入身份；路径在后续外部动作中仍可能改变，固定句柄/不可变安装计划与磁盘Journal归R-08后续设计，不能把本次校验冒充已解决全部安装信任问题。

2026-10-14 的实现拒绝同一 task 重放并给出`launcher_operation_recovery_required`，没有实现自动修复半成品、任意崩溃后的PID认领或人工核对界面。新task也不被此唯一键视为同一个operation；实例级并发/跨operation恢复需在R-08/R-11继续收口。避免为消除报错而猜测外部动作未发生。

B-10只修正候选实施契约：端口/DTO归store，task→store；迁移必须保留业务回调、完整fence与审计共事务，不能搬成只写审计再另写业务。源码SQL搬迁本轮未实施。

门禁及性能实测见[本轮交付报告](../tests/primary-repair-and-performance-2026-10-14.md)。新迁移仅在测试fixture应用；不修改历史migration，不重启或迁移共享schema49。

## 2026-12-08 后续实现

运行栏提供可核实的 Windows 会话控制。普通与 AI 调试启动共同使用按实例的持久准入，
新安装也会检查该实例的运行会话。无法核实的旧会话须由用户确认游戏已关闭。
恢复安装用同一任务输入与制品鉴别值创建受幂等约束的后续任务。完成时，安装记录与
原安装及恢复任务的完成证明在同一事务记录。回放会重新核对原安装目标和制品，
继续使用内核原有校验、文件缓存和目录锁。此实现尚未提供跨整包原子回滚或
安装下载临时文件的全面巡检清理。当前行为见[启动器生命周期契约](../api/launcher-lifecycle-contract.md)。
