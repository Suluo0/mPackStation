# 单机部署说明

mPackStation 的分发包在本机回环地址上运行，用户数据保存在单独指定的目录。

## 生成分发包

Windows 使用 `scripts/package.ps1`，macOS 和 Linux 使用 `scripts/package.sh`（需要 PowerShell 7）。在目标系统上运行打包入口，需要 Go、Node.js/npm 和 Rust。默认 ZIP 路径为 `dist/mpackstation-<version>.zip`。

ZIP 根目录包含服务程序、同平台的 `mpack-launcher` 启动内核、`web/`、`VERSION`、`BUILD.txt`、`README.txt` 和 `LICENSE`。Windows 程序名带 `.exe`。如需随包分发匹配目标 NeoForge 版本的调试桥，请用 `-AiDebugBridgePath` 指定已构建的 JAR。

## 部署

将 ZIP 解压到程序目录，保留程序、启动内核和 `web/` 的相对位置。Windows 示例：

```powershell
.\mpackstation.exe -addr 127.0.0.1:18872 -data 'C:/Users/<user>/AppData/Local/mPackStation/data'
```

macOS 和 Linux 示例：

```sh
chmod +x ./mpackstation ./mpack-launcher
./mpackstation -addr 127.0.0.1:18872 -data "$HOME/.local/share/mpackstation"
```

在浏览器打开 `http://127.0.0.1:18872`。首次运行初始化数据目录。AI 调试模式需要匹配版本的 `mpack-ai-bridge.jar`，放在启动内核旁。

## 升级

1. 停止当前安装运行的服务。
2. 备份 SQLite 数据库和配置元数据。
3. 替换程序文件，保留数据目录。
4. 启动新版本并等待 `/api/readyz` 返回就绪。若迁移或检查失败，保留现场以便排查。
