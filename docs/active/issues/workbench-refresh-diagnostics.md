# 工作台刷新来源记录

记录时间：2026-10-08 14:58:19。本轮新增开发期证据机制，S01原故障仍未结案。

入口为web3的main.tsx，仅在DEV模式安装。当前标签页sessionStorage的web3.refreshTrace.v1保存最多40项且最多32768字符；超额丢弃最旧项，禁用存储/容量错误不影响工作台。检查器可从html的data-development-refresh-trace读取同份记录，无界面控件，无定时器或网络请求；生产构建已确认不含该记录代码及标记。

- document-start包含实际导航类型及performance.timeOrigin，区分同一文档的局部更新和新文档启动。
- full-reload-request记录Vite发来的整页重载请求及triggeredBy；module-invalidated记录失效模块；module-update记录局部更新模块。
- dev-disconnected/dev-connected记录开发服务连接变化，不等同于后端服务离线。后端状态仍由原readyz链路负责，恢复只重读数据。
- HMR释放时清理监听，避免重复记录；只保留有限来源字段，不保存API响应、编辑正文或凭据。

下一次异常刷新时保留该标签页的记录和开发服务日志，再对照导航启动、模块路径、连接变化及操作时刻。没有记录不能推断原因；记录某次源码更新也不能证明用户此前故障同源。

本轮捕获14:47:01.857源码更新请求重载，triggeredBy为developmentRefreshTrace.ts，14:47:02.049新文档启动；到14:55:29现场读出时未新增启动。三项自动回归覆盖容量、跨文档保留、坏数据/存储拒绝及监听释放；浏览器原始记录见[现场观察](../tests/evidence/workbench-2026-10-08/refresh-context-observation.json)。

## 2026-10-09 03:28:17 · 运行源码一致性观察

前端CatalogContext源码新增reload后，唯一Vite服务提供的模块仍无该字段，恢复夹具点击报reload is not a function。读取服务模块与磁盘源码明确证实不一致；Windows原生同字节写入该源文件触发正常文件更新后，运行模块包含reload，9项恢复验证通过。HTTP及两页提供的模块也已检查。没有重启Vite、修改监听配置或开启轮询，根因尚未确定；不能以该开发期间现象解释用户全部S01自动刷新。以后涉及前端验收必须确认服务提供的相关模块与本次源码一致，不能只依赖构建成功。证据：`../tests/evidence/workbench-2026-10-08-wk2/served-catalog-recovery-source.json`。
