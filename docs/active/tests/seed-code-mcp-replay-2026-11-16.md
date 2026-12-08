# Multica · Trae Seed-Code 独立复现

## 结果

Multica 前端为 `127.0.0.1:3000`，本机对应后端为 `127.0.0.1:8081`。任务 `LOCA-67` 由本机 `traecli 0.214.1` ACP 运行时执行，daemon 确认成功切到 `Seed-Code`。Trae 从 Multica 收到并初始化 Minecraft MCP，原生调用 `mc_sessions` 获得正确的新实例视图。

Seed-Code 自行创建项目 `pack-49541319a8721fdadc740012`，名为 `AE2-Mek-SeedCode-QA`，并构建出 `artifact-f66500f9a21c02abba20387a`。安装任务 `t-1794766127749590200-153` 和 AI 启动任务 `t-1794766260318607200-177` 均成功。新调试会话 `6fc74843-9dd8-4528-a927-8700eed928dd` 进入 `New World`，原生服务日志确认 `SeedCode` 于 02:13:12 登入。它随后通过 MCP 建了测试平台。Seed-Code 的 AE2 调用缺少 `op` 参数。日志没有搭网、样板编码、下单或取货证据。

02:15:03 停止 Multica 任务。它在批量供应中向游戏请求了禁发的加工中间件。原生服务日志确认发放终极控制电路。发放记录还包含灌注、强化、原子合金各 32 个，进阶、精英、终极控制电路各 32 个，进阶与精英熔炼工厂各 1 台。一次直接请求终极熔炼工厂被测试入口拦截。存档留作证据，正式生产验收未通过。Seed-Code 新实例保持运行并停在暂停菜单，首轮验收的原游戏也仍在世界内。

## 对照发现

- Seed-Code 的两次早期 GUI 点击没有传 `observationId`，得到通用参数错误。它使用了两次游戏原生截图，随后正确使用节点和观察 ID 建档。工具轨迹未使用 Computer Use。
- 七次运行时配方查询均没获得配方。调用先后传入未支持的 `modid`、`item`、`query`、`filter`、`search` 和 `keyword`，或缺少有效筛选。管理员另外从**同一运行实例、同一 MCP** 发送 `mc_recipes(output="mekanism:ultimate_smelting_factory")`，得到 `mekanism:factory/ultimate/smelting`，数据源为 `integrated-server-recipe-manager`。该对照调用单独记录，未纳入 Seed-Code 指标。
- 游戏 MCP 共 1,026 次调用，218 次错误，2 次截图，返回 60,445 文本字节和 867,427 完整结果 JSON 字节。其中 966 次为物品发放请求，763 次被游戏桥接受，203 次报错。另有 306 次经作用域入口记录的整合包 API 调用，包含安装轮询。实际模型 token 未测量。
- 首轮使用实例级供应白名单。本轮在游戏阶段记录并拦截目标成品请求，未向新实例复制完整原料白名单，所以已成功发放不合规的中间件。现有证据确认跨模型透传、建图和配方读取接口可用。合规自动生产阶段无法从本轮估计跨模型通过率。

## 人工介入及环境差异

1. 初次 Trae ACP 启动遇到 Windows 权限错误，为私有测试 agent 指定本机隔离的 `TRAE_HOME`。随后将日志写入 daemon 可写的临时目录，MCP 握手成功。
2. mPackStation 标准开发后端的重启完整性检查耗时 45 分 26 秒，完成后才开始新包阶段。工作台的 AI 启动 HTTP 路由在本轮以实际启动通过验证。
3. Seed-Code 首次运行混用了旧项目 ID，提交了旧项目的安装任务，并启动了一次额外的客户端。取消该次运行并关闭额外客户端。首轮原世界一直保持运行。随后测试管理员创建空的新实例目录，放入三个固定版本的原始 JAR，并给整合包接口加上单项目范围限制。项目创建、构建、安装提交和启动仍由 Seed-Code 执行。
4. 新实例下载了 3,890 个原版资源。NeoForge 安装器直接访问依赖服务器反复连接超时。取消该新包的两笔安装重试后，按官方安装器清单的路径、文件大小和 SHA-1 校验了 70 项依赖，其中从本机缓存补齐 53 项。Seed-Code 重新提交安装并继续。测试管理员未提供机器布局、配方解法、样板或游戏世界。

## 审计材料

- Multica 任务 `LOCA-67`，创建项目的运行 `01a1e04e-343c-767e-9d91-7d956a55973e`，建图并在供应阶段停止的运行 `01a1e064-c690-703d-9ae7-a798bdff61c9`。
- `D:/workIn/mPackStation/.tools/seed-code-replay/seed-code-audit.jsonl` 保存透传 MCP 参数、返回数据量、主要游戏动作结果和错误。
- `D:/workIn/mPackStation/.tools/seed-code-replay/neo-cache.json` 保存官方依赖校验结果。`control-mcp.jsonl` 单独记录人工对照调用。
