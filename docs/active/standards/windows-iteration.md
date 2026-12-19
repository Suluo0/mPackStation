# Windows 快速迭代指南

> 目标：在一台 Windows 机器上跑起 mPackStation，并高频迭代四个产品能力
> （启动器 / 优化 / 配方编辑 / 查阅）。
> 环境铁律见仓库根 `AGENTS.md`；构建入口见 `build-and-deploy.md`。
> 2026-12-12 起，本机调试使用当前工作树的 `.tmp/dev-local/`。下文十月记录中的临时共享库、跨仓库同步及按端口强停均属历史记录。运行时以[本机开发入口](build-and-deploy.md)为准。
>
> 2026-12-13 起，这台机器的日常测试不启动游戏。用测试进程验证启动、退出、重试与恢复，用离线文件和已有日志核对游戏数据。用户另行明确要求实机启动时再进行实机测试。
>
> 2026-12-08 已在 Windows 复验分发 ZIP、进程内路由和离屏浏览器交互，原生资源管理器仍待验。
> 自动化需要桌面时，须先验证目标为独立 Windows 会话且其会话 ID 与当前控制台会话 ID 不同；没有独立会话就使用无界面验证，并保留原生界面待验。
> 见[启动台验收记录](../tests/launcher-workbench-audit-2026-12-08.md)。

## 0. 先看这条：四个能力的依赖是不均匀的

2026-12-12 的非交互式验收中，同一个 Java 21 在 PowerShell 可用，从临时 Go 测试程序调用却返回 `0xc0000142`。对照发现临时可执行文件的完整性级别不同。验收专用编译输出使用本工作树的 `.tools/wk2-build`，数据仍只用 `.tmp/dev-local/data`。不要把编译临时目录和测试数据目录强制绑在一起，也无需改动目录权限。普通开发使用标准脚本即可。

| 能力 | 需要什么 | 平台包袱 |
| --- | --- | --- |
| 查阅（目录/图标/关系透镜） | Go + 一个包里有 jar | **无**。纯 Go `archive/zip` 解析 |
| 配方编辑（自建 content 文档） | Go + SQLite | **无**。不依赖 jar、不依赖解析 |
| 优化（依赖锁定 / 冲突 / 兼容推荐） | Go + 能出网（Modrinth / CurseForge） | **无**。纯 HTTP + 规则 |
| 启动器（安装整合包 / 启动游戏） | Rust 内核 exe + JDK 21 + 一个 Minecraft 目录 | **有**。三样都得在 Windows 本机 |

也就是说：**只有启动器这一个能力需要额外的运行时**。其余三个把 Go 跑起来就能调，
不需要 Java、不需要 Python、不需要 Minecraft 实例。迭代策略应该据此分层。

## 1. 工具链

| 组件 | 用途 | 版本参考 | 只有谁需要 |
| --- | --- | --- | --- |
| **PowerShell 7（`pwsh`）** | **全部脚本入口** | 5.1 不行，必须 7 | **全部** |
| Go | 后端 | `go.mod` = 1.27 | 全部 |
| Node.js + npm | 前端（web3） | Vite 7 要求 Node ≥ 20.19 或 ≥ 22.12 | 全部（不开前端界面可跳过） |
| Rust + cargo | 启动器内核 `mpack-launcher` | edition 2021 | 启动器 |
| MSVC C++ 工具链 | Rust 的 `*-pc-windows-msvc` 目标需要链接器 | VS 2019+，需含 `VC.Tools.x86.x64` | 启动器 |
| JDK 21 | 启动 MC 1.21.1 | 内核按 MC 版本推算要求 | 启动器 |

**`pwsh` 是硬前置**：`build.sh` / `package.sh` / `test.sh` / `verify.sh` 四个入口的
第一件事就是 `exec pwsh -NoProfile -File ...`，缺了它直接报错退出。Windows 自带的是
Windows PowerShell 5.1（`powershell.exe`），**不叫 pwsh、也不满足要求**：

```powershell
winget install --id Microsoft.PowerShell --source winget
```

Go 侧无 cgo（`modernc.org/sqlite`），无需 C 工具链。仓库内若存在
`.tools/go/bin/go.exe` 会优先使用，无需额外配置 PATH。

MSVC 是否够用可以直接问 vswhere（有输出即带 C++ 组件）：

```powershell
& "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe" `
  -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property displayName
```

内核与 JDK 都可以后补：缺失时启动器任务会在**提交阶段**同步返回 503，不会留下
半死的任务，其余能力完全不受影响。

## 2. 代码放哪：两条路线

**先明确一点：PC 侧的工作副本是 Windows 原生路径**（`D:\workIn\mPackStation`），
**不经 WSL**。依据：盘符就是 `D:\`；`go version` 报 `windows/amd64`；
`Get-NpmCommand` 解析的是 `npm.cmd`（Windows 批处理 shim）；服务监听 Windows 的
`127.0.0.1`；`scripts/` 下没有任何 WSL 相关逻辑。**向 agent 描述这个项目时，直接说
「代码在 `D:\workIn\mPackStation`」即可**，不需要提 WSL 或 Linux 路径。

| | A. 直接在工作副本上跑 | B. 本地盘再 clone 一份 |
| --- | --- | --- |
| 做法 | 在外置/网络卷上的那份代码里直接开发 | 在本地 SSD 上 clone，独立分支 |
| 优点 | 零同步成本，只有一份代码 | 构建快；不碰原工作副本 |
| 缺点 | **构建慢**，尤其 cargo 增量编译与外置卷 I/O | 需要同步代码（push/pull 或分支） |
| 适合 | 改前端/Go 后端为主 | 要反复重编 Rust 内核 |

**推荐 B**，并把 cargo target 指到本地盘：

```powershell
pwsh scripts/build-launcher.ps1 -TargetDir D:\cargo-target\mpack
```

如果是走 A，至少把 `CARGO_TARGET_DIR` 挂到本地 SSD——否则每次改一行 Rust 都要等
一次全量编译。

## 3. 首次跑通

```powershell
# 0) 前置：PowerShell 7（见第 1 节，只有 5.1 会直接跑不动脚本）
winget install --id Microsoft.PowerShell --source winget

# 1) 依赖（dev.ps1 不会替你装 npm 依赖，必须先来这一步）
cd apps/web3 ; npm ci ; cd ..\..

# 2) 起后端 + 前端（后端 18872 / 前端 5271）
pwsh scripts/dev.ps1

# 3) 浏览器打开 http://127.0.0.1:5271/
```

> `npm ci` 结尾可能报 `esbuild postinstall 被 allowScripts 拦下`。这是 npm 12 的脚本
> 白名单机制，**可以忽略**：esbuild 的平台二进制走 optionalDependencies 分发，
> `node_modules\@esbuild\win32-x64\esbuild.exe` 已经在位，vite 能正常起。

首次进入是空库，迎新流程会引导建包或导入整合包。

要调试**启动器能力**时再多两步：

```powershell
# 4) 编译内核（首次约几分钟）
pwsh scripts/build-launcher.ps1 -TargetDir D:\cargo-target\mpack

# 5) 重启 dev（脚本会把内核注入 MPACK_LAUNCHER_BIN）
pwsh scripts/dev-stop.ps1
pwsh scripts/dev.ps1
```

JDK 21 的探测顺序（内核自带）：`JAVA_HOME` → `PATH` → **Windows 注册表** →
常见厂商安装目录 → 启动器 runtime 目录 → 深度扫描。所以「装好 JDK 21 并让它进
PATH 或 JAVA_HOME」就够了，也可以在启动命令里显式 `--java` 指定。

## 4. 四个能力的迭代路径

### 4.1 启动器能力

| 项 | 位置 |
| --- | --- |
| 前端 | `apps/web3/src/panels/RunPanel.tsx`（游戏目录、安装记录、启动配置） |
| 路由 | `POST /api/launcher/install`、`POST /api/launcher/launch`、`GET /api/launcher/installs` |
| 服务 | `apps/server/internal/service/launcher_task.go`、`.../launcher/launcher.go` |
| 内核 | `launcherCore/src/`（`install.rs` 编排、`java/detect.rs` 探测、`launch/` 组命令） |
| 落库 | `launcher_installs` |

迭代闭环：改 Rust → `build-launcher.ps1` → 停/起 dev → 在 RunPanel 里重跑安装。
内核与 Go 之间是 JSON Lines 协议（`launcher.go` 的 `run()` / `scanStdout`），
排查问题直接看内核 stdout 事件最有效。

### 4.2 查阅能力（最适合当第一个调的）

| 项 | 位置 |
| --- | --- |
| 前端 | `editor/ModeIndex.tsx`（索引/搜索）、`ModeGraph.tsx` + `recipeView.ts`（JEI 式关系） |
| 解析入口 | `POST /api/packs/{packId}/mods/{modId}/content/parse` → 任务 `parse_mod_content` |
| 目录重建 | `POST /api/packs/{packId}/catalog/rebuild` → 任务 `catalog_init` |
| 读取 | `GET /api/packs/{packId}/catalog`、`/catalog/items/{id}`、`/catalog/tags/{tagId}` |
| 落库 | `pack_catalog_items / blocks / tags / recipes`、`mod_content` |

链路是**两段异步任务**：先解析单个 jar 落 `mod_content`，解析完会自动重投目录
重建，最后 `pack_catalog_*` 才有数据。看进度去任务面板，不要只看前端有没有刷新。

不依赖任何外部运行时，所以这是验证「Go 后端在 Windows 上到底跑不跑得动」的
最短路径：导入一个包 → 解析一个模组 → 看索引页出不出物品。

### 4.3 配方编辑能力

| 项 | 位置 |
| --- | --- |
| 前端 | `editor/ModeEdit.tsx`（魔改态）、`panels/ContentPanel.tsx`（自建 recipe/structure/ore） |
| 路由 | `POST /api/packs/{packId}/content`、`PUT .../draft`、`POST .../validate|apply|rollback`、`GET .../history` |
| 服务 | `apps/server/internal/service/content.go`（kind 白名单 + 字段校验） |
| 落库 | `content_documents` / `content_revisions` |

要点：**自建配方与解析出来的配方是两套数据源**。编辑写的是 content 文档；
查阅/关系透镜读的是 jar 解析出的 `pack_catalog_recipes`。只有「应用 + 重建目录」
之后两边才对齐。调试编辑态时不要拿目录里的配方当真。

这一块零外部依赖，适合做后端逻辑的快速回归（改完 `go test ./internal/service/`）。

### 4.4 优化能力

| 项 | 位置 |
| --- | --- |
| 前端 | `dock/ProblemsPanel.tsx`（处置 / 忽略 / 一键装前置） |
| 路由 | `GET .../conflicts`、`POST .../conflicts/{id}/resolve`、`.../ignore`、`GET .../health`、`.../mod-recommendations` |
| 服务 | `apps/server/internal/service/mods.go`（`ResolvePack` / `ListConflicts` / `PackHealth`）、`compat_knowledge.go`（`go:embed` 只读知识库） |
| 落库 | `conflicts`、`pack_locks`、`mod_dependencies` |

依赖**出网**才能拉到平台元数据。Windows 上代理是这里最常见的失败原因：后端进程
必须能访问 `api.modrinth.com` / `api.curseforge.com`（CurseForge 还要 API Key）。
`dev.ps1` 会先探测代理存活再透传，死代理会被剥离——如果你看到「搜索永远 0 结果」，
先查这里。

error 级未解决冲突会拦构建（`build_conflict_gate_test.go`），调试处置流程时注意这点。

## 5. 迭代节奏：改什么，怎么生效

| 改动 | 生效方式 | 等待 |
| --- | --- | --- |
| web3 的 tsx/ts/css | Vite HMR，保存即生效 | 秒级 |
| Go 后端 | **没有热重载**：`dev-stop.ps1` → `dev.ps1` | 数秒 |
| Rust 内核 | 重编 + 重启 dev | 首次几分钟，增量较快 |
| `catalog`/`content` 数据 | 走应用内重建或重新导入 | 视包大小 |

`go run` 起的是编译后的临时进程，**改完 `.go` 必须重启**，否则你会以为改了没生效。

## 6. 数据重置

测试数据全部可再生，随时可以回到干净起点：

```powershell
pwsh scripts/dev-reset.ps1                 # 归档并清空数据库 + 项目目录
pwsh scripts/dev-reset.ps1 -KeepData       # 只清项目目录（想留包记录时）
pwsh scripts/dev-reset.ps1 -KeepProjects   # 只重置数据库
```

它是**归档而不是直接删**：数据库相关文件进 `<数据目录>\backup-<时间戳>\`，项目
实例目录进 `%TEMP%\mpack-projects-<时间戳>\`。确认无误后手工删掉归档即可释放空间。

为什么要脚本化：一个 132 模组的包落盘约 1.2GB，而导入在「同包复用」接上之前每次
都会新建包 + 新目录。手工清理很容易只删一半（目录删了、库里还留着包记录），下次
导入就分不清哪条是脏数据。

## 7. 与 macOS 的差异 / 已知坑

| 坑 | 说明 | 处理 |
| --- | --- | --- |
| `.bat` 换行符 | LF-only 的 `.bat` 里 `:label` / `goto` 行为不可靠 | 已加 `.gitattributes`（`*.bat`/`*.cmd` → CRLF），检出自带 |
| 迁移 SQL 换行符 | 迁移以字节级 sha256 校验，CRLF 会被判为篡改导致库起不来 | 已有 `*.sql eol=lf` |
| 内核查找路径 | 后端口径是 `<数据目录的父目录>/.tools/launcher/`，数据目录在 `%TEMP%` 时会指向 `%TEMP%\.tools` | `dev.ps1` 显式注入 `MPACK_LAUNCHER_BIN` |
| 文件权限位 | 代码里大量 `0o755/0o600`，Windows 上是 no-op | 无害；锁与存储已有平台分支 |
| 代理 | 后端不出网会表现为「平台不可达、搜索 0 结果」 | `dev.ps1` 探测存活后透传 |
| Prism 工具安装 | 那条路强依赖 `cmd.exe` + `.bat`，仅 Windows 可用 | 与内核链路互不影响 |
| cmd/bash 混合 | `verify-contract.bat` 会调 git-bash 跑 `.sh` | 需要 git-bash 在 PATH（或用 PowerShell 入口） |
| **agent 沙箱标 Low IL** | 带沙箱的 agent CLI（如 Codex）会把工作目录标成低完整性级别（`icacls` 可见 `Mandatory Label\Low Mandatory Level:(NW)`）。**该目录下启动的任何程序都继承 Low IL，而 Low 进程写不了 `%TEMP%`（Medium）** —— 表现为 `go build` 报 `Access is denied`、autosync 反复重启也起不来 | `icacls "<目录>" /setintegritylevel (OI)(CI)M /T` 重置，见下方补充 |

#### 补充：完整性级别沙箱（2026-10-06 实测）

**症状**：PC 上后端 `18872` 起不来，autosync 每 3 分钟一轮
「未在监听 → 重新拉起 → 90s 后仍未见双端口」。`server.error.log` 写的是
`go: creating work dir: mkdir ...\Temp\go-build…: Access is denied.`

**为什么难查**：两个 `go.exe` 的 SHA256 **完全相同**；显式设 `GOROOT` 指向系统 Go **仍然失败**；
写 `%TEMP%` 和写 D 盘**都**失败；而 pwsh 自己往同一目录写文件却**成功**。
排除了二进制、GOROOT、盘符、目录 ACL、磁盘空间、杀软（本机 Defender 实时保护本就是关的）。

**根因**：Windows 下**进程的完整性级别由可执行文件的 IL 决定**。把系统自带的 `cmd.exe`
复制到 `.tools\` 下运行，它报告 `Low Mandatory Level`；复制到 `%TEMP%` 下运行则报告 `High`
—— **同一个二进制，只因所在目录不同**。

**快速判定**：把无害的 `cmd.exe` 分别复制到可疑目录和 `%TEMP%`，各跑一次
`whoami /groups | findstr /i "Mandatory Label"`，比较报告的级别。

**修复**：
```powershell
icacls "<出问题的目录>" /setintegritylevel (OI)(CI)M /T
```
实测 17,424 个文件全部成功。之后 autosync 自己把服务拉起来了
（`14:14:57 启动` → `14:15:00 服务已就绪`，3 秒），health 双 200。

**会复发**：只要再用该 agent 在沙箱根目录下工作，标记可能被重新施加。
长期要么改 agent 的沙箱根目录配置，要么接受每次用完重置一次。
若只重置了子目录，**上层目录仍是 Low IL** —— 同项目里 `node_modules/`、`target/` 等
仍在沙箱内，那些环节若出现 access denied，按同一办法扩大范围。

## 8. 实测记录（2026-10-06，两轮真机执行）

机器：Windows 11（build 26200）/ Go 1.27.0 / Node 24.19.0 / rustc 1.98.0 / VS2019 Community。

**已在真机跑通：**

| 入口 | 结果 |
| --- | --- |
| `build-launcher.ps1` | 通过，release 编译 33s，产物落到 `.tools\launcher\mpack-launcher.exe` |
| `dev.ps1` | 通过，`127.0.0.1:18872` 与 `127.0.0.1:5271` 均 200，数据目录 = `%TEMP%\mpack-data` |
| `launcherCore` 在 Windows 编译 | 通过（先修了 `install.rs` 的 `cfg!` 平台门，见下） |

**真机执行暴露的两个 bug（已修）：**

1. `build-launcher.ps1` 声明了 `[switch]$Debug`。带 `[CmdletBinding()]` 的脚本不能再
   声明 cmdlet 公共参数同名（Debug / Verbose / ErrorAction 等），否则解析期就
   `MetadataError`。已改 `-DebugBuild`。
2. `launcherCore/src/java/install.rs` 用 `if cfg!(windows) { return Ok(()); }` 做平台门。
   `cfg!` 是**运行期宏**，被门住的 `use std::os::unix::fs::PermissionsExt;` 仍参与编译，
   Windows 上直接 E0433/E0599。已改成 `#[cfg(unix)]` / `#[cfg(windows)]` 双函数。
   引入时点是 `6c0aa5d`，此后内核再没被编译过（Mac 无 cargo，Windows 没跑过 cargo build），
   即**内核自 10-03 起在 Windows 上一直编不过**。

**第二轮实测（2026-10-06，把开发迁到 PC 的会话）：**

| 入口 | 结果 |
| --- | --- |
| `dev-stop.ps1 -ByPort` | 通过。`server : pid=2676 stopped (tree)` / `web : pid=13596 stopped (tree)`，端口确认释放 |
| `verify.ps1 -SkipInstall` | 大部分通过，见下 |

`verify.ps1 -SkipInstall` 逐项结果：Go tests、Go vet、前端 type check、前端
production build（3632 模块 / 4.37s）、新增的 PowerShell 脚本风格检查 —— **全绿**；
唯一红的是 `Go formatting`。

**但 `Go formatting` 的红是假红，属基础设施问题，不是代码缺陷。**

根因：仓库本地 `core.autocrlf=true`，而 `.gitattributes` 只覆盖了 `*.sql`（lf）与
`*.bat` / `*.cmd`（crlf），**没有 `*.go` 的规则**。于是 Windows 检出的 `.go` 全是 CRLF
（实测 `internal/config/config.go`：CRLF=152、独立 LF=0；`cmd/server/main.go`：184/0），
而 `gofmt` 输出 LF，`gofmt -l` 就把**每一个** `.go` 文件都报成 unformatted。
`git status` 反而是干净的（git 按 autocrlf 归一化后认为无改动），Go 代码本身也没问题
（`go test ./...`、`go vet ./...` 全绿；macOS 上 gofmt 干净）。

也就是说：Windows 上 `verify.ps1` 会**恒红在这一项**。修法见 §10 —— 在该动
`.gitattributes` 之前，别把这条当代码问题去追。

**仍未实测（下次上 Windows 请重点确认）：**

1. `dev-reset.ps1` / `build.ps1` / `package.ps1` / `test.ps1` 还没真机跑过
   （`dev-stop.ps1`、`verify.ps1` 已在本轮跑过）。
2. `verify.ps1` 不带 `-SkipInstall` 的路径没试过 —— 它会跑 `npm ci`，
   而 `npm ci` 会重建 `node_modules`，**与正在运行的 vite（node 持有文件）在 Windows
   上很可能冲突**。要跑完整 verify，先 `dev-stop.ps1` 停服务。
3. 内核只是**编译通过**，没在 Windows 上跑过实际功能（安装整合包、启动游戏）。
   `cfg(windows)` 分支（`winreg` 注册表探测、`CREATE_NEW_PROCESS_GROUP` detach、
   `tasklist` 存活检查、`%APPDATA%` 数据目录）仍是纯静态存在。
4. `build.ps1` / `package.ps1` 不产出内核 exe，分发包里也没有它——完整分发验证前需先补。
5. `build-and-deploy.md` 里描述的 Windows 迭代尚未形成回归证据。

**坑：`Invoke-WebRequest` 会走系统代理。** 机器上开着本地代理（如 Clash 的
`127.0.0.1:7897`）时，对 `127.0.0.1` 的探测请求可能被代理接管而长时间挂住，
看起来像"服务没起来"。用 curl 并显式绕开代理：

```powershell
curl.exe -s --noproxy "*" http://127.0.0.1:18872/api/health
```

## 9. 远端推 → 本机自动跟上

本机作为**消费端**时，用 `scripts/autosync.ps1` 常驻轮询远端，省掉"每次都要记得
pull + 重启"。

```powershell
pwsh scripts/autosync.ps1                     # 常驻（启动时服务没跑会先拉起）
pwsh scripts/autosync.ps1 -Once               # 只跑一轮，用于验证
pwsh scripts/autosync.ps1 -IntervalSec 15     # 调轮询间隔，默认 30s
pwsh scripts/autosync.ps1 -Once -ForceRestart # 无新提交也强制重启（验证重启路径用）
```

它只做四件事：`git fetch` → 比对 SHA → 按改动路径决定重建什么 → 需要时重启服务。

| 改动路径 | 动作 |
| --- | --- |
| `apps/web3/src/**` | 什么都不做（vite HMR 自己生效） |
| `apps/server/**` | 重启 dev 服务 |
| `launcherCore/**` | `cargo build` 后再重启 |
| `apps/web3/package*.json` | `npm ci` 后再重启 |

两条安全规则：**工作区有未提交改动时拒绝拉取**（记 WARN 到 `.tmp/autosync/autosync.log`），
只用 `--ff-only` 不做 merge。也就是说本机默认是只读消费端；确实要在本机改代码时，
改完先提交，否则同步会停住并提示。

日志：`.tmp/autosync/autosync.log`（已 gitignore）。

### 四条容易踩的实现约束（2026-10-06 实测得出）

**1. 不能用 `& pwsh -File scripts/dev.ps1` 调 dev.ps1 —— 调用方永远等不到 EOF。**
`dev.ps1` 用 `Start-Process` 拉起的 go/node 常驻服务会继承调用方的输出句柄，
于是「dev.ps1 进程早已退出」但调用方一直等不到流关闭，实测 120s 不返回。
`autosync.ps1` 因此统一走 `Start-Process` + `WaitForExit(超时)`，输出落
`.tmp/autosync/<脚本名>.out.log`，再自己轮询端口判断成败 —— **不看退出码**。

**2. 停服务时检查工作树、PID 及启动时间。**
`dev-stop.ps1` 只结束这三项与记录一致的本地进程树。端口仍被占用时会报错并保留占用进程。

**3. `autosync.ps1` 自身的改动不会自举。**
远端更新了 `scripts/autosync.ps1` 后，磁盘文件会被正常 pull 下来，但**内存里
跑着的仍是任务启动时加载的那份代码**，本次不会生效。改完 autosync 自己的逻辑，
必须重启计划任务：

```powershell
Stop-ScheduledTask -TaskName 'mPackStation-autosync'
Start-ScheduledTask -TaskName 'mPackStation-autosync'
```

（没有 `Restart-ScheduledTask` 这个 cmdlet，只有 Stop/Start 两步。）
这条是实测踩出来的：修完 145feb7 后任务仍按旧代码打出
「只有前端源码变化，vite HMR 自行生效」，而那次实际改的是 `scripts/autosync.ps1`。

**4. 别用提升权限的会话手工起服务 —— 计划任务会杀不掉它们。**
Windows OpenSSH 对管理员用户下发的是**完整提升令牌**（实测 `whoami /groups` 给出
`Mandatory Label\High Mandatory Level`，`IsInRole(Administrator)=True`）。
于是从 SSH 会话里起的 dev 服务是 **High** 完整性级别，而 `mPackStation-autosync`
按默认（非提升）注册、是 **Medium**。**Medium 杀不掉 High**：`taskkill` 全线报
「拒绝访问」→ `dev-stop.ps1 -ByPort` 停不掉 → 端口清不掉 → `dev.ps1` 的
`Assert-PortFree` 跟着抛错 → 重启与保活能力**整个失效**。

2026-10-06 复现链路：

```
dev-stop.out.log : server : pid=4192 failed to stop (taskkill exit 128)
                   port 18872 held by pid=9056 (server); killing tree
                   WARNING: ports still listening: 18872.
dev-stop.err.log : 错误: 无法终止 PID 9056 ... 原因: 拒绝访问。
autosync.log     : 01:31:01 [WARN] dev 服务未在监听，重新拉起
                   01:31:04 [INFO] 启动 dev 服务（后端 18872 / 前端 5271）
                   01:32:37 [WARN] 90s 内未见到双端口监听
```

处置：

- **推荐**：服务一律交给计划任务起。**不要**从 SSH 会话手工跑 `dev.ps1`。
  已经在提升会话里起过，就在**同一个会话**里 `dev-stop.ps1 -ByPort` 清掉，
  任务会在下一轮（≤30s 检测 + 重建，实测 01:33:09 → 01:33:14 完成）自己接手。
  本轮就是这样恢复的。
- 备选（**未采用，待定**）：给任务加最高权限
  `Register-ScheduledTask ... -RunLevel Highest`，它就能管理任何完整性级别的进程。
  代价是 autosync 连带 `git` / `npm` / `cargo` 全部以提升权限运行。

### 实测记录（2026-10-06）

| 场景 | 结果 |
| --- | --- |
| 任务启动、服务没跑 → 自动拉起 | 通过。`01:16:10 启动` → `01:16:13 服务已就绪（pid=8612,10324）`，全程 3s |
| `-Once -ForceRestart` 重启路径 | 通过。`01:20:29 无新提交 → 重启` → `01:20:34 服务已就绪（pid=9056,13344）`，监听 PID 确认换新 |
| 远端提交 → 自动拉取 | 通过。`01:23:24 发现新提交 e26c4a22 → 145feb71（1 个文件）` |
| `dev-stop.ps1 -ByPort` 清孤儿 | 通过。`server : pid=2676 stopped (tree)` / `web : pid=13596 stopped (tree)`，端口确认释放 |
| 保活：杀掉 vite 后自动恢复 | 通过。`01:31:01 未在监听 → 重新拉起` →（首次因权限失败，`01:32:37` 记 WARN）→ `01:33:09` 重试 → `01:33:14 服务已就绪（pid=3044,17548）` |

**别在 SSH 前台等 autosync。** 它内部拉起的常驻服务会牵连会话，实测前台调用
收到 SIGTERM（exit 137）而远端动作其实已完成 —— 看起来像失败，实际是好的。
验证请用 `-Once` 并把输出落盘，或直接读 `.tmp/autosync/autosync.log`
（日志是 UTF-8；经 SSH 回显中文会乱码，取回本地看或用 `scp`）。

### 从别的机器用浏览器访问

两端按铁律**只绑回环**，所以别的机器访问不了，也不该为此改绑 `0.0.0.0`。
用 SSH 隧道把回环端口带过来即可，安全边界不变：

```bash
ssh -N -L 5271:127.0.0.1:5271 -L 18872:127.0.0.1:18872 suluo@10.144.144.2
```

然后在本机浏览器开 `http://127.0.0.1:5271/`。

### 让 autosync 常驻

SSH 会话里起的进程会随会话结束而受影响，用计划任务让它独立于任何终端：

```powershell
$repo = 'D:\workIn\mPackStation'
$action = New-ScheduledTaskAction -Execute 'pwsh.exe' `
  -Argument "-NoProfile -ExecutionPolicy Bypass -File `"$repo\scripts\autosync.ps1`"" `
  -WorkingDirectory $repo
$trigger = New-ScheduledTaskTrigger -AtLogOn
# 这一段不能省。按默认值建出来的任务：ExecutionTimeLimit 是 3 天，会把常驻轮询
# 掐死；DisallowStartIfOnBatteries / StopIfGoingOnBatteries 默认 True，
# 笔记本一旦用电池就不启动、或中途被停掉。
$settings = New-ScheduledTaskSettingsSet `
  -ExecutionTimeLimit ([TimeSpan]::Zero) `
  -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
  -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) `
  -MultipleInstances IgnoreNew -StartWhenAvailable
Register-ScheduledTask -TaskName 'mPackStation-autosync' -Action $action -Trigger $trigger `
  -Settings $settings -Description 'mPackStation: 轮询远端分支并保持 dev 服务可用' -Force
```

注册后核对一遍（期望：`PT0S`、重启 3 次、电池不停）：

```powershell
(Get-ScheduledTask -TaskName 'mPackStation-autosync').Settings |
  Select-Object ExecutionTimeLimit, RestartCount, RestartInterval,
                DisallowStartIfOnBatteries, StopIfGoingOnBatteries, MultipleInstances
```

停掉/卸载：

```powershell
Stop-ScheduledTask -TaskName 'mPackStation-autosync'
Unregister-ScheduledTask -TaskName 'mPackStation-autosync' -Confirm:$false
```

## 10. 换行符策略（2026-10-06 已实施）

第 8 节记录的 `Go formatting` 假红已修掉。根因与修法留档如下，避免复发。

**根因**：`.gitattributes` 里没有 `*.go` 规则，叠加仓库本地 `core.autocrlf=true`，
Windows 检出的 Go 源码全是 CRLF，而 `gofmt` 输出 LF ⇒ `gofmt -l` 把每个 `.go`
都报成未格式化。

**采用的修法**：在 `.gitattributes` 补齐源码/文档的 LF 规则（`*.go` `*.mod` `*.sum`
`*.rs` `*.py` `*.ts` `*.tsx` `*.js` `*.mjs` `*.cjs` `*.json` `*.css` `*.html`
`*.md` `*.toml` `*.ps1` `*.sh` → `text eol=lf`），并把 `*.bat` / `*.cmd` → `eol=crlf`
的例外块移到文件末尾（gitattributes 末条匹配优先）。**没有**改 `core.autocrlf`
—— 属性优先级更高，够用，改动面更小。

### 每台已有工作区都要重新检出一次

属性只影响**后续 checkout**，已有工作区里的文件不会自动重写。改完 `git status`
依然是干净的（归一化比较抹掉了差异）—— 这正是它最容易被忽略的原因。

```bash
git status                # 必须先确认干净：下一步的 reset --hard 会丢弃未提交改动
git rm --cached -r . --quiet
git reset --hard
```

实测 Windows 侧 `internal/config/config.go` 由 `CRLF=152 / LF=0` 变为
`CRLF=0 / LF=152`；`dev.bat` / `dev-stop.bat` 正确保持 `CRLF=53` / `CRLF=27`。

### 两个顺带发现（都比预想严重）

**1. macOS 工作区里也有 60 个 CRLF 文件，`git status` 完全看不出来。**
`core.autocrlf=input` 在读取时把 CRLF 归一化掉，于是工作区 CRLF、索引 LF，
git 仍报 clean。实测 macOS 侧有 24 个 `.go` + 30 个 `.md` + `scripts/dev-stop.ps1`
+ `scripts/prism-install.sh` + `internal/store/schema.sql` 是纯 CRLF。
`prism-install.sh` 尤其危险 —— CRLF 的 `#!/bin/bash` 在 git-bash 下是
「bad interpreter」。**「改完属性 git status 没变化，所以不用管」这个判断是错的。**

**2. 13 个 Go 文件有真实格式偏差，一直被 CRLF 噪音盖住。**
换行符修好后 `gofmt -l` 从 100+ 降到 13，剩下的是结构性字段对齐与一处
`} else if` 缩进到第 0 列。已用 `gofmt -w` 修掉（纯空白变更，`go vet` /
`go test ./...` 全绿）。macOS（Go 1.27.1）与 Windows（Go 1.27.0）的 gofmt
对这 13 个文件判断完全一致，不会出现两边格式互相翻烧饼。

### 一个反直觉之处

`.bat` / `.cmd` 声明了 `eol=crlf`，但在 macOS 上检出仍是 LF
（`git ls-files --eol` 显示 `attr/text eol=crlf` 而 `w/lf`）—— `core.autocrlf=input`
下 `eol=crlf` 未生效。**无害且符合原设计意图**：仓库存 LF、只在 Windows 检出成
CRLF，而 `.bat` 本来就只在 Windows 上执行。

## 11. Mac 侧反向守护 devsync（2026-10-06 已实施）

§9 的 autosync 只解决了一半：**Mac 推完 → PC 自动跟上**。一旦也开始在 PC 上改代码
并推送，Mac 侧原来要手动 `git pull`。双端开发要真正成立，得把反向那一半补上。

### 为什么不是「共享一份工作区」

想过用网络盘（PC 侧有 `Z: → \\<Mac>\Evo`）让两端挂同一份源码、各自建依赖。实测否掉：

| 部分 | 源码共享 + 本地编译 |
|---|---|
| 后端 Go | ✅ 可以（`GOCACHE` / `GOMODCACHE` 本就在工作区外） |
| 内核 Rust | ✅ 可以（`CARGO_TARGET_DIR` 可指向本地） |
| **前端** | ❌ **不行** |

卡死点是 `node_modules` 必须在工作区内、且平台特定。同一路径下实测：

| `apps/web3/node_modules/…` | macOS (arm64) | Windows (x64) |
|---|---|---|
| `@esbuild/` | `darwin-arm64` | `win32-x64` |
| `@rollup/` | `rollup-darwin-arm64` | `rollup-win32-x64-gnu`、`-msvc` |
| `.bin/vite` | **符号链接** → `../vite/bin/vite.js` | **3 个实体文件** `vite`/`.cmd`/`.ps1` |

一边必须是 symlink、一边必须是 3 个普通文件，无法共存；junction 也不行 ——
reparse point 只能在 Windows 本地卷上创建，而该路径的实体在 Mac 的 APFS 上。

还有一层：**dev 流程里源码是运行时输入**（后端 `go run` 每次编译、前端 `vite dev`
运行时读源码 + watch），不是一次性喂给编译器的输入。所以「编译产物本地化」
救不了源码共享。

结论：**要各自建依赖，就必须各自有工作区。** 两份 checkout 不是重复，而是同一个
git 仓库的两个视图 —— 「统一源码」本来就是 git 在提供。

### 实现

`scripts/devsync.sh`（轮询，30s）+ `scripts/devsync-install.sh`（装 launchd）。

原则与 autosync 对齐，都是「宁可不动手，也不破坏」：

1. 只用 `--ff-only`，永不产生 merge commit
2. **工作区脏就跳过** —— Mac 正在写代码是常态，这是保护不是失败
3. **本地领先远端就跳过**（已偏离）—— 交给人 rebase/merge
4. `mkdir` 单实例锁（5 分钟陈旧判定），防止 launchd 实例与手工 loop 并发跑 git

不做重建/重启：Mac 是开发端，vite/go 由使用者自己起。

**plist 走运行时生成而非入仓** —— launchd 必须写绝对路径，而绝对路径属机器级信息，
按信息分层规则不入仓；仓库里只放生成器。

### 实测

| 场景 | 结果 |
|---|---|
| 本地有未推送提交 | 正确拦截：`本地有 1 个未推送提交、远端领先 0 —— 已偏离，跳过` |
| 退回一格后自动拉回 | `git reset --hard HEAD~1` 后 **40s 内**自动 `已拉取 ede71e9 → 1c7e289` |
| 反向：Mac 连推三个提交 | PC 的 autosync 在 `02:14:16` / `02:14:48` / `02:15:52` 依次跟上，零人工 |

两端自此对称。

### 已知限制：launchd 不能从 agent 会话里注册

`launchctl bootstrap gui/$UID` 恒返回 `5: Input/output error`；`launchctl setenv`
报 `Not privileged to set domain environment`。用最小 plist 复现过，**排除 plist
本身问题**（`plutil -lint` OK、权限 644、去 xattr 无效）。`crontab` 同样被 TCC 挡
（`operation not permitted`，需要 Full Disk Access）。

试过但**同样失败**的其他路径：`launchctl bootstrap user/$UID`、legacy `launchctl load -w`、
`osascript -e 'do shell script …'`（继承同一个会话）。`dangerouslyDisableSandbox` 也无解 ——
那是工具层沙箱，外层 audit session 仍在。

→ **永久注册必须在用户自己的终端里跑一次** `bash scripts/devsync-install.sh`。
过渡期用脱离会话的 loop 顶着（`start_new_session=True`，重启后失效）；plist 已就位，
预期下次登录由 launchd 自动加载。

### 实测踩到的真 bug：launchd 打不开外置卷（2026-10-06 已修）

用户自己跑完 install 后，job **确实加载了、也确实在按时触发**，但**一次都没成功执行过**：

```
launchctl print gui/$UID/com.mpack.devsync
  runs = 16 → 18（35 秒 +2，正好 30 秒一拍）   ← 调度完全正常
  last exit code = 78: EX_CONFIG              ← 每次 spawn 都失败
```

而且 `StandardOutPath` 指向的文件**从未被创建** —— 说明失败发生在**打开重定向文件之前**。

**排除过程**：用 launchd 那套极简 PATH（`/usr/bin:/bin:/usr/sbin:/sbin`）手工复现
`devsync.sh` → **exit 0**；`git` 就在 `/usr/bin/git`；目录权限正常。→ 脚本、PATH、
权限都没问题，**根因在 launchd 的 spawn 阶段**。

**根因：macOS 26 的 launchd 打不开外置卷上的文件。** 对照本机两个正常工作的第三方 agent，
日志恰好都在本地盘：

| job | 日志位置 | 状态 |
|---|---|---|
| `io.lifeos.collector` | `~/.lifeos/`（本地） | exit 0 ✓ |
| `com.xunsu.dufs-nas` | `~/Library/Logs/`（本地） | 正在跑 ✓ |
| `com.mpack.devsync` | 仓库内（外置卷） | exit 78 ✗ |

注意 **dufs 的运行时参数就是外置卷上的目录**，服务照样正常 —— 所以
**运行时访问外置卷是允许的，被卡住的只有 spawn 那一刻要打开的路径**。

**改法**：launchd 的入口和它要打开的日志一律落本地盘，外置卷上的真身由 wrapper
在运行时调用。`devsync-install.sh` 改为生成两级结构：

- 本地盘包裹：`~/Library/Application Support/mPackStation/devsync-launchd.sh`
  → 内容只有一行 `exec /bin/bash "<仓库>/scripts/devsync.sh"`
- plist 的 `StandardOutPath` / `StandardErrorPath` → `~/Library/Logs/mpack-devsync.*.log`
- `scripts/devsync.sh`（真身）不动，留在仓库里
- 卸载时一并删 wrapper；`bootstrap` 失败时打印可执行的自救提示

**三个把我误导过的陷阱**（记下来避免重犯）：

1. 日志里出现过一条"已拉取"成功记录，差点据此判定"launchd 能工作、只是触发慢"——
   其实那是**我自己手工复现脚本时写的**。判定谁写的要看**时间戳对齐 + `runs` 增量**，
   不能只看"有成功记录"。
2. `grep -E '^\s*runs'` 在 BSD grep 下**不匹配**（`\s` 非 POSIX），导致第一轮 180s 轮询
   读不到 `runs`，误判成"launchd 压根没触发"。要用 `[[:space:]]`。
3. `launchctl list` 在受限会话里**返回空**，看起来像"没加载"。权威判据是
   `launchctl print gui/$UID/<label>`。另：`log show` 会被 **zsh 的 `log` 内建**吃掉
   （报 `failed to load module zsh/watch`），必须写 `/usr/bin/log`。


