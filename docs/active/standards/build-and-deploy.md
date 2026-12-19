# 构建与部署规范

## 统一入口

开发脚本最多等待 5 分钟，检查后端健康接口与前端页面的 HTTP 响应。等待期间约每 30 秒提示启动阶段。大型本机库首次检查可能超过 90 秒，保留原进程和完整性检查，按工作树内的日志判断状态。

所有工程构建命令从仓库根目录执行。macOS/Linux 用 bash 脚本，Windows 用 PowerShell/bat，两套入口端口、数据目录、代理口径完全一致（2026-10-05 对齐）：

```bash
./scripts/dev.sh                 # macOS/Linux：后端 18872 + 前端 5271
./scripts/dev-stop.sh
```

```powershell
./scripts/dev.ps1                # Windows：同口径
./scripts/dev-stop.ps1           # 只停止本工作树登记的进程
./scripts/build.ps1 -Version 0.1.0-dev
./scripts/build-launcher.ps1     # 编译启动器内核 → .tools/launcher/
./scripts/dev-reset.ps1          # 归档并清空测试数据，回到干净起点
./scripts/test.ps1
./scripts/verify.ps1 -AllowIncomplete
./scripts/package.ps1 -Version 0.1.0-dev
```

> 唯一权威口径见仓库根 `AGENTS.md`「服务与环境铁律」：后端 `127.0.0.1:18872`、前端 `5271`（`apps/web3`）。`5173/5273/5274/5275/5276/18871/18880` 一律作废。`scripts/dev.sh` 曾单方面声明「Windows 版退役」，2026-10-05 已恢复双入口——Windows 脚本此前一直指向已作废的 `apps/web`（web1）与 `18871/5273`，直接运行会起错前端、写错数据目录。

`verify.ps1` 默认是严格模式：除构建和静态检查外，还会检查 v7 预期 HTTP 路由；尚未实现的能力会使验证失败。开发基座尚未完成时，可使用 `-AllowIncomplete`，但输出中的缺口必须记录，不能作为完整验收通过。

## 构建约束

- 前端使用 `npm ci` 和 lockfile；不得使用 `npm install` 作为可重复构建步骤。
- Go 使用仓库内 `.tools/go/bin/go.exe`（存在时）或 PATH 中的 Go。
- 版本只能由 `-Version` 或 `MPACK_VERSION` 提供；默认值 `0.1.0-dev` 只用于本地开发。
- 构建会记录 Git commit 和 UTC 构建时间，但运行时不从工作树推断版本。
- 工程构建输出到 `dist/build`，分发输出到 `dist/package` 和 `dist/mpackstation-<version>.zip`。
- 分发包不包含 `data/`、数据库、缓存、JAR、导出物、API Key、token 或开发环境文件。
- 启动器内核（`launcherCore`，Rust）不在 `build.ps1` 的构建范围内，需单独 `cargo build --release`（或 `scripts/build-launcher.ps1`）。cargo 的 target 目录不要放在网络盘或外置卷上，增量编译会慢一个数量级。

## 开发环境

`dev.sh` 和 `dev.ps1` 在当前工作树启动开发服务。它们检查 18872 与 5271，若端口被其他进程占用则停止操作。`dev-stop.sh` 和 `dev-stop.ps1` 只停止当前工作树已登记且 PID 与启动时刻相符的进程。旧调用方即使传入 `-ByPort` 也不能按端口终止其他服务。

脚本固定将 `MPACK_DEV_ROOT` 设为当前工作树的 `.tmp/dev-local`。数据库与缓存位于 `data/`，默认项目位于 `projects/`，配置与凭据位于 `config/`，启动日志和进程归属位于 `logs/`。调试桥和 MCP 使用同一根目录下的 `ai-debug/`，调用 MCP 时将 `MPACK_AI_DEBUG_DIR` 设为该目录的绝对路径。脚本忽略旧的 `MPACK_DEV_DATA`，拒绝指向其他目录的 `-DataDir`。不读取或迁移共享库。原有文件需要保留，仅在明确要求重置时使用 `dev-reset.ps1` 将本地开发数据归档到同一根目录的 `archive/` 下。

两端脚本都会检查本地目录和数据库文件、日志、配置等固定文件名，拒绝链接重定向。可用 `pwsh -NoProfile -File scripts/test-dev-local.ps1` 或 `bash scripts/test-dev-local.sh` 验证路径检查，无需启动服务。启动过程中每 30 秒报告一次状态，最多等待 300 秒。若仍未就绪，命令返回失败并保留进程与日志，先检查当前目录的日志，避免重复启动。

脚本优先将当前工作树的 `.tools/launcher/mpack-launcher[.exe]` 传给后端。没有本地内核时仍按原有的环境变量、相邻安装目录和 PATH 查找。找不到内核时，「安装整合包」和「启动游戏」在提交时返回 503，其他功能可继续使用。

## 部署边界

- 默认只监听 `127.0.0.1`。
- `data/` 必须使用绝对路径；数据和程序文件分离。
- 升级前先备份 SQLite 与配置元数据，再替换程序并等待就绪探针。
- migration、quick check 或 foreign key check 失败时不得报告 ready。
- 卸载程序不删除用户数据和导出物。
- 正式部署验收必须在干净临时目录执行 [单机部署 Smoke 验收](../deploy/smoke-test.md)。

## 配置与验收边界

开发脚本检查服务就绪与页面响应。项目读写、构建、安装恢复和发布需要分别验收，范围见[本机工作台记录](../tests/workbench-local-2026-12-12.md)。

有效配置按默认值、用户配置文件、环境变量、显式命令行参数合并后再校验。后端拒绝其他监听地址，Vite 拒绝其他 Host 或端口及自动换端口。后端代理目标固定为 `127.0.0.1:18872`。两端配置通过后才进入服务启动。旧外部代理与绕过平台起停入口的重启脚本已停止启动进程。

## 启动状态与离线验收

双端只通过标准脚本启动。经过首轮观察后，健康检查通过才显示就绪。数据库迁移或完整性检查仍在进行时，脚本报告启动中并保留已启动进程。确认退出才报失败。已有活动进程或数据库锁时，脚本报告当前实例状态。主库缺失且目录存在其他文件时，启动前拒绝并保留现场。

`scripts/verify-contract.sh` 和 `scripts/chain-test-run.sh` 使用无产品监听的 Go HTTP 夹具与前端契约测试。`scripts/verify-terminal-chain.sh` 使用 Go 启动器契约与 Rust 内核测试。本机日常测试不启动游戏，使用模拟进程、离线数据和已有记录复验。
