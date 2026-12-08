# 原包定位索引正式接入证据

报告：[正式接入与验证](../../archive-index-production-2026-10-27.md)。原 JAR 只读，测试数据库隔离，未另起服务/端口或迁移共享库。

- `real-production.json/log`：正式 service/router、195 JAR、496021 个唯一文件独立 ZIP 计数与 196 次原字节 HTTP 对照；重开复用无追加。
- `go-all.log`、`go-vet.log`：全量 Go 与静态检查。
- `frontend-contracts.reviewed.log`：195/195 前端契约通过；新增 archive fixture 由真实 Go handler 生成。
- `frontend-build.reviewed.log`：TypeScript 与 Vite 构建。
- `task-before.log`：旧监督清理竞争确定性失败证据；`task-regressions.log`：三组回归连续 10 次通过。
- `browser.json`、`browser-desktop.png`、`browser-mobile.png`：headless Chromium 的拦截 fixture 交互与桌面/手机布局；不是共享服务整页 E2E。
- `live-readonly.json`：10 月 27 日只读访问现有服务，真实包的 archive 目录成功；未触发起停、迁移或索引提交。

历史 Demo 的 360529 只统计 assets/data，本轮扩展到所有唯一原文件；旧语义全量发布 661.628 秒基线不能与轻量索引范围互换。
