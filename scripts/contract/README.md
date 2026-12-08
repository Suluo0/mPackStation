# 契约验收

运行 `bash scripts/verify-contract.sh`，Windows 也可使用 `scripts/verify-contract.bat`。Go 端通过进程内 HTTP router 和临时夹具验证请求、响应、错误与任务事务。前端执行 TypeScript 检查及契约回归。旧参数 `--skip-proxy` 仍可使用。

`scripts/chain-test-run.sh` 复用上述入口。测试脚本不启动产品服务、绑定开发端口或重建共享目录。历史 curl、Python 和直连前端脚本保留为早期报告的参考。运行时游戏验收由标准工作台在获得授权后执行。
