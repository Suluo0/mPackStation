# 第三批主Agent独立复核：原回归通过，B-14仍未整体验收

日期：2026-10-14，Asia/Hong_Kong。审查与测试由当前主Agent本人完成，未委托子代理。范围是核查WorkBuddy第三批报告；本轮只追加文档与隔离复核fixture，没有修复生产代码、原有测试或依赖，没有操作共享服务、迁移、真实凭据或游戏。

**结论：第二批的4项B-14失败回归现在全部通过，B-13/B-12/B-18原5项仍通过。这些改善成立，但不能据此关闭整个B-14。共享服务对象携带执行权限造成跨请求串用，已通过真实生产发布handler复现。启动器持久准入还存在源码确认的缺口；B-10仍未实施，其计划正文仍有相反依赖与过时提交接口。**

## 已确认的改善

- `task.assertAuthority`增加租约过期检查，`Authorize`及事务内提交共用。
- `fencedBusinessCommit`将任务读取、fence核对、业务回调、attempted/applied事件放进同一事务。原先“授权读与审计写之间被取消仍放行”的独立回归已通过。
- 构建摘要包含包版本和快照内容，等长不同JSON不再同号。生产摘要函数还纳入文件内容、远端版本等字段。
- import建包及实例目录绑定、build输入及产物登记、publish新release登记、安装完成记录存在真实业务事务回调，不能继续用“所有Commit都只写审计”的旧描述概括现状。
- 原5项凭据仓库继承、遗留handler监督、终态与心跳竞争回归通过。这只确认其已复现路径的修复，不代表凭据轮换/ACL、全部进程监督等剩余治理完成。

## 阻断1：执行权限属于共享服务，跨请求串用（B-14，根问题 / P1）

定位：`apps/server/internal/service/api.go:62,69,76,110`，`publish.go:60,64,67`，`publish_task.go:172`，`launcher_task.go:105`。

`bindFenced`将本轮execution/auth/inputVersion闭包写入服务对象的`commitFn`字段，返回函数在退出时恢复之前的字段。`runCommit`不区分当前请求的身份，只使用服务当前字段。

这不是每个任务独享的对象：`application/composition/composition.go:25,30,59,70,80`将同一个API/P7Service同时注册为队列handler并交给HTTP；`httpapi/routes_publish.go:200,256`仍支持同步发布。因此即使只有一个队列worker，HTTP与尚未退出的handler也能同时使用对象。

本轮新增独立overlay使用真实`handlePublishTask`、真实Submit/RunOnce/Cancel和真实`PublishPack`。仅将provider替换为内存中可控暂停的fixture，数据、制品、密钥都在`t.TempDir()`；不启动HTTP服务，不联网，不使用共享数据。

1. **跨包借用权限，FAIL**：包A的异步发布已创建release，停在fixture provider内；包B的新同步本地发布成功，却在A任务内新增一条`business commit applied`。A的applied事件由1变2，而第二笔业务是B的release。授权的pack/key/inputVersion和实际写入不对应。
2. **取消串到无关请求，FAIL**：A在上述位置被Cancel，provider尚未退出、defer尚未恢复；B用独立且存活的context同步发布，得到“A任务为canceled，期待running”的`ErrCommitNotAuthorized`。
3. **交错恢复残留旧权限，FAIL**：绑定A→绑定B→A退出恢复→B退出恢复，最后仍保留A闭包。此项是绑定生命周期的最小单元fixture，不宣称复现了两个真实发布worker竞争。
4. **对照，PASS**：相同包B、制品及同步调用，在没有其他任务绑定时发布成功。排除了fixture输入无效导致前述拒绝。

源码中字段读写没有同步，真实并发还具有数据竞争风险；本轮未运行race检测，不把它计作已由race工具证实的事故。

收口原则：执行权限必须随一次调用或该轮独享的业务执行对象传递，不能存进进程共享服务再依靠defer恢复。build handler目前新建局部API，是可参考的已有隔离方式。仅给字段加锁，不能证明读到的权限属于当前请求。业务准入应核对实际操作身份与输入，而不是让任意业务回调借用一个有效任务的fence。

验收要求：无关同步请求不使用其他任务审计或权限；取消A不影响B；两个不同包/操作的任务相互隔离；交错结束与遗留handler退出不覆盖新执行权限；上述3条失败回归转PASS并成为正式回归。

## 阻断2：启动器的持久准入描述与实现不一致（B-14 / R-08 / R-11）

这是源码确认的架构缺口，**没有运行游戏，也没有复现重复启动事故**。

- 安装路径`launcher_task.go:107`在外部安装前调用`Commit(...,nil)`，只留任务审计。`Install/InstallFromMrpack`在141–143行执行后，153行才登记安装完成记录。完成记录受fence保护是改善，但它不是“外部动作前已持久化的安装准入/恢复意图”。取消或崩溃后的半成品恢复仍属R-08等未完成范围。
- 启动路径`launcher_task.go:256`也是空业务回调的Commit；317行另行调用`StartRunSession`，随后才`LaunchManaged`。`run_session_api.go:13`通过普通repo创建会话，没有与本轮fence共事务绑定；`store/run_session_repo.go:26`明确写入`run_sessions`。创建会话失败后handler仅记录warning并继续启动。
- 因此新ADR表格所称“launcher launch无库写入，Commit即准入”不符合源码。任务审计还不是绑定实际会话/实例/输入、可供重试恢复的单次业务准入。

需要明确安装operation/阶段以及启动task→session→process的持久身份与权限移交；短事务完成准入，外部动作在事务外，长期会话拥有自己的观察和终态规则。不能为了加fence把游戏全生命周期放进队列租约或长SQL事务。

验收要求：准入失败不启动外部动作；授权后取消与实际准入之间的竞争被拒；安装中断恢复同一operation；已启动/结果未知时重试不会再启动第二个进程；会话创建失败的政策明确。需要先用fixture验证，真实共享环境验收仍需单独授权。

## 阻断3：B-10候选实施契约没有完整更新（B-10，架构准备 / P2）

`ADR-2026-10-13-commit-authority-and-task-persistence-plan.md:59–76`新增修正，正确要求`task → store`，与基线和开发规范一致。**但同一文件88–93行“目标结构”仍要求task声明端口、store→task、task不import store；不能称整份计划已经改回同一方向。**

该文件135行仍只有`RecordCommit(...auth)`，157行仍描述“核对+审计”。它没有定义本批`CommitEffect`所需的“业务写入与fence共用一个store事务”端口。照这份清单机械搬SQL，可能重新退回审计通过后业务另行写入的旧边界。

实施前必须统一DTO/端口归属、composition注入、业务事务回调/事务视图契约以及SQL谓词fence，避免相反依赖或迁移后再次拆开提交。此处只记录要求，本轮没有修改候选ADR或搬生产SQL。

## 验证与证据范围

| 本轮亲自执行 | 结果 |
|---|---|
| 原B-14独立overlay | 4/4 PASS，exit 0 |
| 原B-13/B-12/B-18独立overlay | 5/5 PASS，exit 0 |
| 新共享权限overlay | 对照1 PASS，3条缺陷回归FAIL，exit 1 |
| 原有Go全量测试，无新增overlay | 16包ok，exit 0 |
| Go vet | exit 0 |
| git diff --check | exit 0 |
| 后端394个Go文件审查前后SHA-256 | 文件集合及内容均一致 |

全部命令、日志、overlay与指纹见[独立证据目录](evidence/batch3-independent-review-2026-10-14/README.md)。当前证据绑定工作区源码，不能用旧门禁覆盖未来改动。

resourcefs、Rust、Node24前端结果本轮只读取WorkBuddy证据与报告，未重新执行，不冒充当前主Agent独立复跑。共享schema、旧凭据行升级、真实HTTP竞争、真实安装/启动没有本轮验证。

B-10源码搬迁、B-16、B-20、B-11、R-05剩余、R-13及凭据剩余治理仍未完成。发布`SetReleasePublishing/FinishRelease`和长期会话更新等也仍有直接repo路径，因此“所有库写入统一经runCommit”不应作为已验证事实；它们是否由持久业务operation接管，应在相应恢复/未知结果设计中明确，而不是无差别延长任务权限。

本轮审查到此交付；修复交给后续实施会话。优先收口权限的调用归属及启动器准入契约，再依据统一后的B-10设计迁移，保留所有已经通过的回归。
