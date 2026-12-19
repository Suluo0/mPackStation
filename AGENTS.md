# mPackStation 项目记忆

## 服务与环境铁律（2026-12-13 用户修订，优先级高于本文件其余各节）

- **当前对话所在工作树就是开发范围**。只在本机当前仓库目录改动、构建和调试。不要读取、写入、重启、迁移或重建共享库，不操作其他工作树、共享仓库或他人的进程。不要为了本机调试请求共享库授权。
- **本机调试不要启动游戏**。电脑内存有限，除非用户后续明确要求实机启动，否则普通启动、AI 调试和大包验证都用模拟进程、离线样例和已有日志做回归。不要通过工作台、启动器或脚本拉起游戏。高内存检查错开执行，报告中区分模拟验证与已有实机证据。
- **唯一开发服务**为后端 `http://127.0.0.1:18872` 和前端 `http://127.0.0.1:5271`（`apps/web3`，代理回 18872）。开发脚本使用本工作树内已忽略的 `.tmp/dev-local/`，其中 `data/` 存数据库，`projects/` 存测试包，`config/` 存开发配置，`logs/` 存进程记录和启动日志。
- **两端都必须只绑回环**。后端 `-addr 127.0.0.1:18872`、`apps/web3/vite.config.ts` 的 `server.host: '127.0.0.1'`。
  本工具是本机单用户 IDE，**无写令牌**（X-MPack-Token 已于 2026-10-03 移除，理由见 `docs/active/api/auth.md`）。
  把任一端改成 `0.0.0.0` 等于把数据库开放给整个局域网且没有任何凭据能拦住 —— 那种情况下必须先把写鉴权加回来。
  `scripts/dev.sh` 不再传 `--host`，以免命令行覆盖 vite 配置。
- **禁止另开开发实例、禁止使用任何历史端口**。5173 / 5273 / 5274 / 5275 / 5276 / 18871 / 18880 一律不再使用。端口已被其他目录的服务占用时保留对方进程，继续进程内测试，不连接对方服务。
- `scripts/dev.sh` / `dev-stop.sh` 是 macOS/Linux 的唯一起停方式；Windows 对应 `scripts/dev.ps1` / `dev-stop.ps1`（或 `.bat` 版），两套端口与数据目录口径一致。
  **2026-10-05 修订**：Windows 脚本此前一直指向已作废的 `apps/web`(web1) 与 `18871/5273`，且 `dev.sh` 曾单方面声明「Windows 版退役」——现按本文铁律重新对齐，Windows 侧恢复为受支持入口（详见 `docs/active/standards/windows-iteration.md`）。
  改动会话不得绕过这些入口手工起服务。
- 可按当前任务直接初始化本工作树的开发目录、应用正常迁移并起停本轮调试服务。不得回退到 `/tmp/mpack-data`、`%TEMP%\mpack-data` 或继承外部数据目录。保留已有数据。重置、删除或覆盖已有项目仍需用户明确要求。
- 并行会话共用此工作区时：迁移编号先 `ls apps/server/internal/store/migrations/` 再取号；
  改任何文件前先重读（对方可能已改）；不碰对方正在跑的进程。
- 历史背景：2026-10-03 因双会话并行 + 环境重置，/tmp/mpack-data 与 /tmp/mpack-chain 数据被清空
  （见 `docs/active/tests/incident-2026-10-03-shared-env-wipe.md`）。本节即为防再发而设。

## 权威文档

- 后端架构基线：`docs/active/architecture/backend-architecture-v7.md`
- 开发规范：`docs/active/standards/development-standards.md`
- 测试验收：`docs/active/standards/test-acceptance-standards.md`
- 开发顺序：`docs/active/standards/development-priority.md`
- 页面规格：`docs/active/specs/**`、`docs/active/design/dashboard-page-prompt.md`

开始任何开发任务前，先读取与任务相关的上述文档；文档冲突时，以最终 v7 和本文件为准。

## 文档维护（2026-10-05 用户定稿）

docs/ 目录为双区结构：`docs/active/`（唯一可编辑区）与 `docs/backup/`（非活跃归档区，同构镜像），细则见 `docs/README.md`。两条硬规则：

1. **文档只允许维护到 `docs/active/`**：修改、新增一律发生在 active；`backup/` 只读，禁止直接编辑历史原件。
2. **任务完成提交时，应当对活跃的文档归档为非活跃状态**：把本次任务中已被取代或执行完毕的文档，从 `active/` 移到 `backup/` 的同构路径下，随本次提交一起入库。

## 当前产品边界

- 先做本机单实例版本。
- 不引入 tenant/workspace 数据隔离。
- 前期只使用本机启动 token，不做本地账号管理。
- 为未来 GitHub OAuth/API identity 保留可替换入口，但不提前实现账号、协作和 GitHub 业务。
- 前端视觉瑕疵暂缓，后端真实闭环优先。

## 前端表达约束（2026-10-05 用户定稿）

- **用户侧无需感知的内容，不要在前端留下**：UI 文案只陈述用户要做的决策与可直接感知的状态；实现细节（存哪里、重启是否丢失、内部机制、字段口径、技术计数）属于提交说明与 docs/active 文档，不属于界面。
- 例：健康面板写「CurseForge 密钥：未配置」即可；「会存进用户目录、重启不再丢」是给 Agent/开发者的说明，写进提交日志。

## 不可违反的工程规则

- `httpapi` 不写 SQL、不调用 Provider、不直接操作业务文件。
- `store` 是唯一直接访问 SQL 的层。
- `service` 承担业务规则、事务编排和授权入口。
- `task` 只负责队列语义，不包含领域逻辑。
- `provider` 是唯一外部平台 HTTP 边界。
- 所有数据库演进使用新 migration；已应用 migration 禁止修改。
- API、数据库、任务状态或 Provider DTO 变化必须同步契约、fixture 和测试。
- 不得为了通过测试删除约束、放宽安全检查或跳过恢复路径。

## 固定验证

完成任何后端变更前，至少运行：

```text
go test ./...
go vet ./...
npm run build
```

详细规则见 `docs/active/standards/development-standards.md`。
